package cli

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/diandian921/sofarpc-mcp/skills"
)

// Receipts live outside the discovered Skill. Never infer ownership from
// matching contents or from a registration pointing to the expected path.
type hostReceipt struct {
	Root       string `json:"root"`
	Registered bool   `json:"registered"`
	Digest     string `json:"digest,omitempty"`
}

type installState struct {
	PreviousDigest string                 `json:"previousDigest,omitempty"`
	BinaryDigest   string                 `json:"binaryDigest,omitempty"`
	Hosts          map[string]hostReceipt `json:"hosts"`
	KeepBinary     bool                   `json:"keepBinary,omitempty"`
}

var hostNames = []string{"claude", "codex"}

func installError(env Env, err error) int {
	fmt.Fprintf(env.Stderr, "sofarpc: %v\n", err)
	return 1
}

func statePath(root string) string { return filepath.Join(root, "state", "hosts.json") }

func readInstallState(root string) (installState, error) {
	var state installState
	data, err := os.ReadFile(statePath(root))
	if os.IsNotExist(err) {
		state.Hosts = make(map[string]hostReceipt)
		return state, nil
	}
	if err != nil {
		return state, err
	}
	if err = json.Unmarshal(data, &state); err != nil || state.Hosts == nil {
		return state, fmt.Errorf("invalid installation record %s", statePath(root))
	}
	for host, r := range state.Hosts {
		dir, err := userSkillsRoot(host)
		if err != nil {
			return state, err
		}
		if dir != r.Root {
			return state, fmt.Errorf("%s: host directory changed, expected %s, found %s", host, r.Root, dir)
		}
	}
	return state, nil
}

func (s installState) save(root string) error {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return replaceFile(statePath(root), data, 0600)
}

func binaryDigest(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

func replaceFile(path string, data []byte, mode os.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".sofarpc-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }()
	_, err = f.Write(data)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err = os.Chmod(f.Name(), mode); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func userSkillsRoot(host string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	var dir string
	switch host {
	case "codex":
		dir = os.Getenv("CODEX_HOME")
		if dir == "" || filepath.Clean(dir) == filepath.Join(home, ".codex") {
			dir = filepath.Join(home, ".agents")
		}
	case "claude":
		dir = os.Getenv("CLAUDE_CONFIG_DIR")
		if dir == "" {
			dir = filepath.Join(home, ".claude")
		}
	default:
		return "", fmt.Errorf("unknown host %q", host)
	}
	return filepath.Abs(filepath.Join(dir, "skills"))
}

// --from may supply a different version. Require it to export its own Skill
// before touching a managed installation.
func sourceSkill(src string) ([]byte, error) {
	tmp, err := os.MkdirTemp("", "sofarpc-source-*")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err = exec.CommandContext(ctx, src, "skill", "export", "--root", tmp).Run(); err != nil {
		return nil, fmt.Errorf("cannot export matching Skill from %s: %w", src, err)
	}
	dir := filepath.Join(tmp, skills.Name)
	if _, digest, err := inspectSkill(dir); err != nil || digest == "" {
		return nil, fmt.Errorf("invalid Skill export from %s", src)
	}
	body, err := os.ReadFile(filepath.Join(dir, "SKILL.md"))
	if err == nil && len(body) == 0 {
		return nil, fmt.Errorf("empty Skill export from %s", src)
	}
	return body, err
}

func syncHosts(env Env, root, requested string, state installState, body []byte) int {
	entry, err := desiredEntryAt(root, "sofarpc")
	if err != nil {
		return installError(env, err)
	}
	if err = mcpPreflight(entry.command); err != nil {
		return installError(env, err)
	}
	result := 0
	for _, host := range hostNames {
		r, known := state.Hosts[host]
		if requested == host || requested == "all" {
			r.Root, err = userSkillsRoot(host)
			if err != nil {
				return installError(env, err)
			}
			owned, code := registerHost(env, host, entry, "user", false, false, r.Registered)
			if code != 0 {
				result = 1
				continue
			}
			r.Registered = owned
			state.Hosts[host] = r
			// Keep a failed Skill write recoverable by reinstall or uninstall.
			if err = state.save(root); err != nil {
				return installError(env, err)
			}
		} else if !known {
			continue
		}
		if err = r.syncSkill(env, host, body); err != nil {
			result = installError(env, err)
			continue
		}
		if state.Hosts[host] != r {
			state.Hosts[host] = r
			if err = state.save(root); err != nil {
				return installError(env, err)
			}
		}
	}
	return result
}

// Reject redirected roots as well as linked Skill directories and files.
// These paths must stay in the same host profile that created the receipt.
func plainRoot(root string) error {
	for _, p := range []string{filepath.Dir(root), root} {
		info, err := os.Lstat(p)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return fmt.Errorf("refusing linked or non-directory Skill root %s", p)
		}
	}
	return nil
}

func (r *hostReceipt) syncSkill(env Env, host string, body []byte) error {
	if err := plainRoot(r.Root); err != nil {
		return err
	}
	dir := filepath.Join(r.Root, skills.Name)
	status, digest, err := inspectSkillBody(dir, body)
	if err != nil {
		return err
	}
	copies, err := otherSkillCopies(r.Root)
	if err != nil {
		return err
	}
	if len(copies) > 0 {
		fmt.Fprintf(env.Stderr, "%s: another %s exists under %s. Review with sofarpc doctor %s.\n", host, skills.Name, copies[0].Root, host)
		if status == "missing" {
			r.Digest = ""
			return nil
		}
	}
	switch {
	case status == "missing":
		if err := writeNewSkill(dir, body); err != nil {
			return err
		}
	case r.Digest == "" || digest != r.Digest:
		fmt.Fprintf(env.Stderr, "%s: preserved unmanaged or modified Skill at %s (%s).\n", host, dir, status)
		r.Digest = ""
		return nil
	case status == "match":
		return nil
	default:
		if err := replaceFile(filepath.Join(dir, "SKILL.md"), body, 0644); err != nil {
			return err
		}
	}
	r.Digest = skills.Digest(body)
	fmt.Fprintf(env.Stdout, "%s: installed Skill at %s\n", host, dir)
	return nil
}
