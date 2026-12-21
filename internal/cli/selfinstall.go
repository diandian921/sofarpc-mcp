package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/diandian921/sofarpc-mcp/internal/appconfig"
	"github.com/diandian921/sofarpc-mcp/skills"
)

// executablePath resolves the running binary. Package var so tests can stub it.
var executablePath = os.Executable

// binVersion runs "<path> <versionArg>" and returns the trimmed output. It is a
// package var so tests can stub external version probing.
var binVersion = func(path string, versionArg string) (string, error) {
	// Bound the probe: a corrupt/hung installed binary must not stall self-install
	// forever. An unknown installed version requires explicit replacement.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, versionArg).Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

var mkdirAll = os.MkdirAll

type installFlags struct {
	host           string
	showHint       bool
	from           string
	allowDowngrade bool
}

func (o *installFlags) bind(fs *flag.FlagSet) {
	fs.Func("from", "install a trusted local sofarpc executable using this installer's checks", func(path string) error {
		if path == "" {
			return fmt.Errorf("expected a non-empty executable path")
		}
		o.from = path
		return nil
	})
	fs.BoolVar(&o.allowDowngrade, "allow-downgrade", false, "allow older or incomparable versions to replace the installation")
	fs.BoolVar(&o.allowDowngrade, "force", false, "alias for --allow-downgrade")
}

func runSelfInstall(args []string, env Env) int {
	fs := flag.NewFlagSet("self-install", flag.ContinueOnError)
	fs.SetOutput(env.Stderr)
	opts := installFlags{}
	opts.bind(fs)
	uninstall := fs.Bool("uninstall", false, "remove managed hosts, Skills and binaries, keep config and cache")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	if fs.NArg() != 0 || (*uninstall && (opts.from != "" || opts.allowDowngrade)) {
		fs.Usage()
		return 2
	}
	return installBinary(env, opts, *uninstall)
}

func installBinary(env Env, opts installFlags, uninstall bool) int {
	root, err := appconfig.InstallRoot()
	if err != nil {
		fmt.Fprintf(env.Stderr, "self-install: resolve install root: %v\n", err)
		return 1
	}
	binDir := filepath.Join(root, "bin")
	ext := exeExt()

	if uninstall {
		return uninstallHosts(env, root, "all", true)
	}

	var selfSrc string
	version := env.BuildVersion
	if opts.from == "" {
		selfSrc, err = executablePath()
	} else {
		// Probe the supplied program, never delegate installation to a legacy CLI.
		selfSrc, err = filepath.Abs(opts.from)
		if err == nil {
			version, err = binVersion(selfSrc, "version")
		}
		if err != nil || version == "" || strings.ContainsAny(version, "\r\n") {
			fmt.Fprintf(env.Stderr, "self-install: cannot verify source version for %q\n", opts.from)
			return 1
		}
	}
	if err != nil {
		fmt.Fprintf(env.Stderr, "self-install: locate running binary: %v\n", err)
		return 1
	}
	if resolved, rerr := filepath.EvalSymlinks(selfSrc); rerr == nil {
		selfSrc = resolved
	}

	target := filepath.Join(binDir, "sofarpc"+ext)
	return withInstallLock(env, root, func() int {
		decision := decideInstall(version, target, opts.allowDowngrade)
		switch decision {
		case installBlocked:
			fmt.Fprintf(env.Stderr, "self-install: refusing to install older version %s over a newer one; pass --allow-downgrade or --force\n", version)
			return 1
		case installUncertain:
			fmt.Fprintf(env.Stderr, "self-install: cannot compare %q with the installed version at %q; verify both binaries before using --allow-downgrade\n", version, target)
			return 1
		}

		records, err := readInstallState(root)
		if err != nil {
			return installError(env, err)
		}
		if opts.host != "" && decision == installProceed && fileExists(target) {
			if err := checkLegacyHosts(root, opts.host, records); err != nil {
				return installError(env, err)
			}
		}
		body := skills.UsingSofaRPC
		managed := opts.host != "" || len(records.Hosts) > 0
		if managed && (opts.from != "" || decision == installNoop) {
			// Never pair another binary with this installer's embedded Skill.
			if decision == installNoop {
				selfSrc = target
			}
			body, err = sourceSkill(selfSrc)
			if err != nil {
				return installError(env, err)
			}
		}
		if err := ensureScaffold(root, binDir); err != nil {
			return installError(env, err)
		}
		if records.PreviousDigest != "" {
			if err := records.clearPrevious(target); err != nil {
				return installError(env, err)
			}
			if err := records.save(root); err != nil {
				return installError(env, err)
			}
		}
		if decision == installNoop {
			fmt.Fprintf(env.Stdout, "Already installed at version %s.\n", version)
		} else {
			if err := records.copyExecutable(selfSrc, target); err != nil {
				return installError(env, err)
			}
			deQuarantine(target)
			fmt.Fprintf(env.Stdout, "Installed:\n  %s\n", target)
			printPathHint(env, binDir)
		}
		removeLegacyBinaries(binDir, ext)
		// Only a binary we copied is eligible for automatic removal.
		if decision == installProceed {
			records.BinaryDigest, err = binaryDigest(target)
			if err != nil {
				return installError(env, err)
			}
			if err = records.save(root); err != nil {
				return installError(env, err)
			}
		}
		if managed {
			return syncHosts(env, root, opts.host, records, body)
		}
		if opts.showHint {
			fmt.Fprintln(env.Stdout, "\nNext: register the MCP server and install its Skill:")
			fmt.Fprintln(env.Stdout, "  sofarpc install claude    # or codex, or all")
		}
		return 0
	})
}

func withInstallLock(env Env, root string, action func() int) int {
	var code int
	err := appconfig.WithFileLock(filepath.Join(root, "state", "install.lock"), func() error {
		code = action()
		return nil
	})
	if err != nil {
		return installError(env, err)
	}
	return code
}

func removeBinaries(env Env, root string) int {
	binDir := filepath.Join(root, "bin")
	ext := exeExt()
	var failures []string
	for _, name := range installedBinaryNames() {
		p := filepath.Join(binDir, name+ext)
		if err := removeInstalledBinary(p); err != nil && !os.IsNotExist(err) {
			failures = append(failures, fmt.Sprintf("%s: %v", p, err))
		}
	}
	if len(failures) > 0 {
		fmt.Fprintf(env.Stderr, "self-install: failed to remove: %s\n", strings.Join(failures, "; "))
		return 1
	}
	fmt.Fprintf(env.Stdout, "Uninstalled binaries. Kept config and cache under %s\n", root)
	return 0
}

type installDecision int

const (
	installProceed installDecision = iota
	installNoop
	installBlocked
	installUncertain
)

// Only a missing target is a fresh install. Fail closed on probe failures.
func decideInstall(srcVersion, sofarpcTarget string, downgradeAllowed bool) installDecision {
	if _, err := os.Lstat(sofarpcTarget); os.IsNotExist(err) {
		return installProceed
	}
	tgtVersion, err := binVersion(sofarpcTarget, "version")
	if err == nil && tgtVersion != "" && tgtVersion == srcVersion {
		return installNoop
	}
	if downgradeAllowed {
		return installProceed
	}
	if err != nil {
		return installUncertain
	}
	cmp, comparable := compareSemver(srcVersion, tgtVersion)
	if !comparable {
		// Keep the supported upgrade from a git-describe build to a later
		// release. Never give a development source the reverse exemption.
		if suffix := gitDescribeDev.FindString(tgtVersion); suffix != "" {
			if order, ok := compareSemver(srcVersion, strings.TrimSuffix(tgtVersion, suffix)); ok && order > 0 {
				return installProceed
			}
		}
		return installUncertain
	}
	if cmp < 0 {
		return installBlocked
	}
	return installProceed
}

func ensureScaffold(root, binDir string) error {
	for _, dir := range []string{binDir, filepath.Join(root, "cache", "schema")} {
		if err := mkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	configPath := filepath.Join(root, "config.json")
	lockPath := filepath.Join(root, "state", "config.lock")
	if err := appconfig.EnsureExists(configPath, lockPath); err != nil {
		return fmt.Errorf("create config.json: %w", err)
	}
	return nil
}

func installedBinaryNames() []string {
	return []string{"sofarpc", "sofarpc-mcp", "sofarpc-cli"}
}

// removeLegacyBinaries best-effort deletes binaries from previous layouts.
// Only fixed names that we ourselves used to install are touched — no
// recursive scan, never any user-placed file.
func removeLegacyBinaries(binDir, ext string) {
	for _, name := range []string{"sofarpc-mcp", "sofarpc-cli"} {
		_ = os.Remove(filepath.Join(binDir, name+ext))
	}
}

// An upgrade may leave a running Windows image behind. Only clean up the
// copy recorded by that upgrade, after the old host has released it.
func (state *installState) clearPrevious(target string) error {
	if state.PreviousDigest == "" {
		return nil
	}
	old := target + ".old"
	info, err := os.Lstat(old)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if err == nil && info.Mode().IsRegular() {
		digest, err := binaryDigest(old)
		if err != nil {
			return err
		}
		if digest == state.PreviousDigest {
			if err := os.Remove(old); err != nil {
				return fmt.Errorf("close the previous MCP process and retry: %w", err)
			}
		}
	}
	state.PreviousDigest = ""
	return nil
}

func (state *installState) copyExecutable(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".install-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := io.Copy(tmp, in); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Chmod(tmpName, 0o755); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, dst); err != nil {
		defer func() { _ = os.Remove(tmpName) }()
		if runtime.GOOS != "windows" {
			return err
		}
		// A running Windows image can be renamed but not overwritten. Never
		// discard an unrelated .old file or the live binary on a failed swap.
		old := dst + ".old"
		if _, e := os.Lstat(old); !os.IsNotExist(e) {
			return fmt.Errorf("cannot move running binary to occupied %s: %w", old, err)
		}
		digest, e := binaryDigest(dst)
		if e != nil {
			return err
		}
		if e = os.Rename(dst, old); e != nil {
			return e
		}
		if e = os.Rename(tmpName, dst); e != nil {
			if restore := os.Rename(old, dst); restore != nil {
				return fmt.Errorf("install: %v, restore: %w", e, restore)
			}
			return e
		}
		if e = os.Remove(old); e != nil {
			state.PreviousDigest = digest
		}
	}
	return nil
}

// deQuarantine best-effort strips the macOS quarantine attribute from freshly
// copied binaries. The running binary already passed Gatekeeper, so it may
// de-quarantine its siblings. Errors are ignored by design.
func deQuarantine(paths ...string) {
	if runtime.GOOS != "darwin" {
		return
	}
	for _, p := range paths {
		_ = exec.Command("xattr", "-d", "com.apple.quarantine", p).Run()
	}
}

func printPathHint(env Env, binDir string) {
	for _, entry := range filepath.SplitList(os.Getenv("PATH")) {
		if entry == binDir {
			return
		}
	}
	if runtime.GOOS == "windows" {
		fmt.Fprintf(env.Stdout, "\n%s is not on PATH. Add it to your user PATH, e.g. in PowerShell:\n  $userPath = [Environment]::GetEnvironmentVariable('Path', 'User'); [Environment]::SetEnvironmentVariable('Path', \"$userPath;%s\", 'User')\n", binDir, binDir)
		return
	}
	fmt.Fprintf(env.Stdout, "\n%s is not on PATH. Add this to your shell rc:\n  export PATH=\"%s:$PATH\"\n", binDir, binDir)
}

func exeExt() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// gitDescribeDev matches a git-describe development version suffix ("-<commits>-g<hash>",
// optionally "-dirty"), e.g. v0.1.0-beta.9-18-gdd32f79. These do not order cleanly against
// release tags under semver precedence (semver ranks a numeric prerelease identifier below
// an alphanumeric one, so beta.10 sorts below beta.9-18-gHASH).
var gitDescribeDev = regexp.MustCompile(`-\d+-g[0-9a-f]+(-dirty)?$`)
var versionPattern = regexp.MustCompile(`^v?(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?(\+[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?$`)

func compareSemver(a, b string) (int, bool) {
	if gitDescribeDev.MatchString(a) || gitDescribeDev.MatchString(b) {
		return 0, false
	}
	pa, oka := parseSemver(a)
	pb, okb := parseSemver(b)
	if !oka || !okb {
		return 0, false
	}
	for i := 0; i < 3; i++ {
		if pa.core[i] != pb.core[i] {
			if pa.core[i] < pb.core[i] {
				return -1, true
			}
			return 1, true
		}
	}
	if cmp := comparePrerelease(pa.pre, pb.pre); cmp != 0 {
		return cmp, true
	}
	return 0, true
}

type semVersion struct {
	core [3]int
	pre  string
}

func parseSemver(v string) (semVersion, bool) {
	var out semVersion
	if !versionPattern.MatchString(v) || strings.HasSuffix(v, "+dirty") || strings.HasSuffix(v, "-dirty") {
		return out, false
	}
	v = strings.TrimPrefix(v, "v")
	if i := strings.IndexByte(v, '+'); i >= 0 {
		v = v[:i]
	}
	if i := strings.IndexByte(v, '-'); i >= 0 {
		out.pre = v[i+1:]
		for _, id := range strings.Split(out.pre, ".") {
			if strings.Trim(id, "0123456789") == "" {
				if _, valid := parsePrereleaseNumber(id); !valid || (len(id) > 1 && id[0] == '0') {
					return out, false
				}
			}
		}
		v = v[:i]
	}
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return out, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			return out, false
		}
		out.core[i] = n
	}
	return out, true
}

func comparePrerelease(a, b string) int {
	switch {
	case a == "" && b == "":
		return 0
	case a == "":
		return 1
	case b == "":
		return -1
	}
	ap := strings.Split(a, ".")
	bp := strings.Split(b, ".")
	for i := 0; i < len(ap) && i < len(bp); i++ {
		if ap[i] == bp[i] {
			continue
		}
		an, aNum := parsePrereleaseNumber(ap[i])
		bn, bNum := parsePrereleaseNumber(bp[i])
		switch {
		case aNum && bNum:
			if an < bn {
				return -1
			}
			return 1
		case aNum:
			return -1
		case bNum:
			return 1
		case ap[i] < bp[i]:
			return -1
		default:
			return 1
		}
	}
	if len(ap) < len(bp) {
		return -1
	}
	if len(ap) > len(bp) {
		return 1
	}
	return 0
}

func parsePrereleaseNumber(s string) (int, bool) {
	if s == "" {
		return 0, false
	}
	n, err := strconv.Atoi(s)
	return n, err == nil
}
