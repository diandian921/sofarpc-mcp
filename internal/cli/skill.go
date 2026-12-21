package cli

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/diandian921/sofarpc-mcp/internal/app"
	"github.com/diandian921/sofarpc-mcp/skills"
)

func runSkill(args []string, env Env) int {
	const usage = "usage: sofarpc skill check [--root DIR] | export --root DIR"
	if len(args) == 0 || (args[0] != "check" && args[0] != "export") {
		fmt.Fprintln(env.Stderr, usage)
		return 2
	}
	fs := flag.NewFlagSet("skill", flag.ContinueOnError)
	fs.SetOutput(env.Stderr)
	root := fs.String("root", "", "parent directory of using-sofarpc")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	export := args[0] == "export"
	if fs.NArg() != 0 || (*root == "" && (export || fs.NFlag() != 0)) {
		fmt.Fprintln(env.Stderr, usage)
		return 2
	}
	exe, err := executablePath()
	if err != nil {
		return emitResult(env, "skill", app.RenderFailure("SKILL_IO_ERROR", err.Error(), nil))
	}
	data := map[string]any{
		"binary": exe, "version": env.BuildVersion, "name": skills.Name,
		"embeddedDigest": skills.Digest(skills.UsingSofaRPC), "status": "embedded",
	}
	if *root == "" {
		return emitResult(env, "skill", app.RenderSuccess(data))
	}
	dir, err := filepath.Abs(filepath.Join(*root, skills.Name))
	if err != nil {
		return emitResult(env, "skill", app.RenderFailure("SKILL_IO_ERROR", err.Error(), data))
	}
	file := filepath.Join(dir, "SKILL.md")
	data["path"] = file
	status, digest, err := inspectSkill(dir)
	if err != nil {
		return emitResult(env, "skill", app.RenderFailure("SKILL_IO_ERROR", err.Error(), data))
	}
	copies, err := otherSkillCopies(filepath.Dir(dir))
	if err != nil {
		return emitResult(env, "skill", app.RenderFailure("SKILL_IO_ERROR", err.Error(), data))
	}
	if digest != "" {
		data["localDigest"] = digest
	}
	data["status"] = status
	if len(copies) > 0 {
		data["otherCopies"] = copies
		if export && status == "missing" && len(copies) == 1 && copies[0].Status == "match" {
			data["requestedPath"] = file
			data["path"] = filepath.Join(copies[0].Root, skills.Name, "SKILL.md")
			data["status"] = "match"
			data["localDigest"] = copies[0].Digest
			data["reused"] = true
			return emitResult(env, "skill", app.RenderSuccess(data))
		}
		data["requestedStatus"] = status
		data["status"] = "duplicate"
		if status == "missing" {
			data["status"] = "conflict"
		}
		if status == "missing" && !export && len(copies) == 1 && copies[0].Status == "match" {
			data["status"] = "missing"
			return emitResult(env, "skill", app.RenderFailureAdvised("SKILL_MISMATCH",
				"The requested directory is missing, but another copy matches.", data, "", "Use the matching copy in otherCopies instead of creating a duplicate."))
		}
		return emitResult(env, "skill", app.RenderFailureAdvised("SKILL_MISMATCH",
			"Another local Skill exists in this host's search paths.", data, "", "Review otherCopies. Keep one matching copy and preserve any local edits."))
	}
	if export && status == "missing" {
		if err = exportSkill(dir); err == nil {
			data["created"] = true
			status, digest, err = inspectSkill(dir)
			data["status"], data["localDigest"] = status, digest
		}
	}
	if err != nil {
		return emitResult(env, "skill", app.RenderFailure("SKILL_IO_ERROR", err.Error(), data))
	}
	if status != "match" {
		return emitResult(env, "skill", app.RenderFailureAdvised("SKILL_MISMATCH",
			"Local Skill status: "+status, data, "", "Export to a fresh skills root and review any local changes before switching."))
	}
	return emitResult(env, "skill", app.RenderSuccess(data))
}

// Only a single regular SKILL.md is an exact installation of this bundle.
// A different digest alone cannot distinguish an old release from a local edit.
func inspectSkill(dir string) (status, digest string, err error) {
	return inspectSkillBody(dir, skills.UsingSofaRPC)
}

func inspectSkillBody(dir string, body []byte) (status, digest string, err error) {
	info, err := os.Lstat(dir)
	if os.IsNotExist(err) {
		return "missing", "", nil
	}
	if err != nil {
		return "", "", err
	}
	if !info.IsDir() {
		return "custom", "", nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", "", err
	}
	if len(entries) != 1 || entries[0].Name() != "SKILL.md" || !entries[0].Type().IsRegular() {
		return "custom", "", nil
	}
	local, err := os.ReadFile(filepath.Join(dir, "SKILL.md"))
	if err != nil {
		return "", "", err
	}
	digest = skills.Digest(local)
	if digest != skills.Digest(body) {
		return "different", digest, nil
	}
	return "match", digest, nil
}

// Claim a new directory before writing. Never replace a pre-existing file,
// even if another exporter wins the race after the initial check.
func exportSkill(dir string) error {
	return writeNewSkill(dir, skills.UsingSofaRPC)
}

func writeNewSkill(dir string, body []byte) error {
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return err
	}
	if err := os.Mkdir(dir, 0o755); err != nil {
		return err
	}
	path := filepath.Join(dir, "SKILL.md")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		_ = os.Remove(dir)
		return err
	}
	_, err = f.Write(body)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(path)
		_ = os.Remove(dir)
	}
	return err
}
