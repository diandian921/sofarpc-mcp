#!/usr/bin/env python3
"""Verify freshly built release assets before upload. Run only on trusted builds."""

import hashlib
import json
import os
from pathlib import Path
import subprocess
import tarfile
import tempfile
import zipfile


ROOT = Path(__file__).resolve().parents[1]
DIST = Path(os.environ.get("DIST_ROOT", ROOT / "dist"))
PLATFORMS = "darwin/amd64 darwin/arm64 linux/amd64 linux/arm64 windows/amd64 windows/arm64"


def require(ok, message):
    if not ok:
        raise SystemExit(f"release check failed: {message}")


def verify_checksums():
    # Match the release workflow's upload globs, including any stale files.
    assets = [p for pattern in ("sofarpc-*.tar.gz", "sofarpc-*.zip", "mcpb/*.mcpb")
              for p in DIST.glob(pattern)]
    sums = [f"{hashlib.sha256(p.read_bytes()).hexdigest()}  {p.name}" for p in assets]
    require(sorted(sums) == sorted((DIST / "SHA256SUMS").read_text().splitlines()),
            "SHA256SUMS has missing, duplicate, unexpected or incorrect entries")
    return set(assets)


def archive_binary(path, member):
    if path.suffix == ".zip":
        with zipfile.ZipFile(path) as archive:
            return archive.read(member)
    with tarfile.open(path, "r:gz") as archive:
        info = archive.getmember(member)
        require(info.isfile() and info.mode & 0o111, f"{member} is not executable")
        return archive.extractfile(info).read()


def verify_pair(version, target, host, skill, work):
    system, arch = target.split("/")
    windows = system == "windows"
    base = f"sofarpc-{version}-{system}-{arch}"
    binary = "sofarpc.exe" if windows else "sofarpc"
    archive = DIST / (base + (".zip" if windows else ".tar.gz"))
    bundle = DIST / "mcpb" / f"sofarpc-mcp-{version[1:]}-{system}-{arch}.mcpb"
    for path in (archive, bundle):
        require(path.is_file(), f"missing {path.name}")
    body = archive_binary(archive, f"{base}/{binary}")
    require(skill in body, f"{archive.name} lacks the current SKILL.md")

    with zipfile.ZipFile(bundle) as package:
        manifest = json.loads(package.read("manifest.json"))
        entry = f"server/{binary}"
        require(manifest["version"] == version[1:], f"{bundle.name} version")
        require(manifest["compatibility"]["platforms"] == ["win32" if windows else system],
                f"{bundle.name} platform")
        require(manifest["server"]["entry_point"] == entry, f"{bundle.name} entry point")
        config = manifest["server"]["mcp_config"]
        require(config["command"] == "${__dirname}${/}server${/}" + binary
                and config["args"] == ["mcp"], f"{bundle.name} launch command")
        require(package.read(entry) == body, f"{bundle.name} binary differs from {archive.name}")

    exe = work / binary
    exe.write_bytes(body)
    metadata = subprocess.check_output(["go", "version", "-m", exe], text=True)
    for setting in (f"GOOS={system}", f"GOARCH={arch}", f'-ldflags="-X main.BuildVersion={version}"'):
        require(f"\tbuild\t{setting}\n" in metadata, f"{archive.name} expected {setting}")

    if target == host:
        exe.chmod(0o700)
        env = dict(os.environ, SOFARPC_HOME=str(work / "home"))
        result = json.loads(subprocess.check_output(
            [exe, "skill", "check", "--root", ROOT / "skills"], env=env, timeout=15))
        require(result["ok"] and result["data"]["status"] == "match"
                and result["data"]["version"] == version
                and result["data"]["embeddedDigest"] == "sha256:" + hashlib.sha256(skill).hexdigest(),
                f"{archive.name} runtime Skill mismatch")
        subprocess.check_output([exe, "mcp", "--selftest"], env=env, timeout=15)
    print(f"- {target} archive and MCPB match" + (" (native Skill and MCP checks passed)" if target == host else ""))
    return archive, bundle


def main():
    version = os.environ["VERSION"]
    require(version.startswith("v"), "VERSION must include the v prefix")
    targets = os.environ.get("PLATFORMS", PLATFORMS).split()
    host = "/".join(subprocess.check_output(["go", "env", "GOHOSTOS", "GOHOSTARCH"], text=True).split())
    require(host in targets, f"include {host} for the native Skill check")
    skill = (ROOT / "skills/using-sofarpc/SKILL.md").read_bytes()
    require(skill, "empty SKILL.md")
    print(f"### Release checks for {version}\n\nSkill `sha256:{hashlib.sha256(skill).hexdigest()}`\n")
    assets = verify_checksums()
    with tempfile.TemporaryDirectory() as tmp:
        for target in targets:
            assets.difference_update(verify_pair(version, target, host, skill, Path(tmp)))
    require(not assets, f"unexpected files in upload set: {sorted(p.name for p in assets)}")
    print("- SHA256SUMS matches the upload set")
    print("\nHost Skill loading, the JVM oracle and deployment compatibility require separate evidence.")


if __name__ == "__main__":
    main()
