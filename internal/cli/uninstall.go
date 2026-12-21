package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/diandian921/sofarpc-mcp/internal/appconfig"
	"github.com/diandian921/sofarpc-mcp/skills"
)

func hostSelection(args []string) (string, bool) {
	if len(args) == 0 {
		return "all", true
	}
	if len(args) != 1 {
		return "", false
	}
	return args[0], args[0] == "all" || slicesContains(hostNames, args[0])
}

func runUninstall(args []string, env Env) int {
	requested, ok := hostSelection(args)
	if !ok {
		fmt.Fprintln(env.Stderr, "usage: sofarpc uninstall [claude|codex|all]")
		return 2
	}
	root, err := appconfig.Home()
	if err != nil {
		return installError(env, err)
	}
	return uninstallHosts(env, root, requested, false)
}

func uninstallHosts(env Env, root, requested string, legacy bool) int {
	return withInstallLock(env, root, func() int {
		state, err := readInstallState(root)
		if err != nil {
			return installError(env, err)
		}
		if len(state.Hosts) == 0 && (state.BinaryDigest == "" || requested != "all") {
			if legacy && state.BinaryDigest == "" {
				return removeBinaries(env, root)
			}
			fmt.Fprintln(env.Stdout, "No managed hosts. No changes.")
			return 0
		}
		entry, err := desiredEntryAt(root, "sofarpc")
		if err != nil {
			return installError(env, err)
		}
		if err := state.clearPrevious(entry.command); err != nil {
			return installError(env, err)
		}
		for _, host := range hostNames {
			r, ok := state.Hosts[host]
			if !ok || requested != "all" && requested != host {
				continue
			}
			if r.Registered {
				if err := unregisterHost(host, entry); err != nil {
					return installError(env, err)
				}
			} else {
				fmt.Fprintf(env.Stdout, "%s: keeping existing registration and binary.\n", host)
				state.KeepBinary = true
			}
			if err := r.removeSkill(env); err != nil {
				return installError(env, err)
			}
			delete(state.Hosts, host)
			if len(state.Hosts) > 0 {
				if err := state.save(root); err != nil {
					return installError(env, err)
				}
			}
			fmt.Fprintf(env.Stdout, "%s: uninstalled managed components.\n", host)
		}
		if len(state.Hosts) > 0 {
			return 0
		}
		if !state.KeepBinary {
			digest, err := binaryDigest(entry.command)
			if err != nil && !os.IsNotExist(err) {
				return installError(env, err)
			}
			if digest != "" && digest == state.BinaryDigest {
				if err = removeInstalledBinary(entry.command); err != nil {
					return installError(env, err)
				}
				fmt.Fprintf(env.Stdout, "Uninstalled %s. Kept config and cache.\n", entry.command)
			} else if err == nil {
				fmt.Fprintf(env.Stderr, "Preserved unmanaged or modified binary at %s\n", entry.command)
			}
		}
		if err := os.Remove(statePath(root)); err != nil {
			return installError(env, err)
		}
		return 0
	})
}

func unregisterHost(host string, entry desiredEntry) error {
	out, stderr, code, err := getHostEntry(host, entry.name)
	if err != nil {
		return err
	}
	if code != 0 {
		// A missing entry permits retry after a partial uninstall. Other CLI
		// failures must not strand a registration by removing its binary.
		if registrationMissing(out, stderr) {
			return nil
		}
		return fmt.Errorf("%s: cannot verify registration: %s", host, strings.TrimSpace(stderr))
	}
	args := []string{"mcp", "remove"}
	if host == "claude" {
		if !claudeEntryMatches(out, entry) {
			return fmt.Errorf("claude: registration changed or unverifiable, keeping installation")
		}
		args = append(args, "--scope", "user")
	} else if !exactCodexEntry(out, entry) {
		return fmt.Errorf("codex: registration changed or unverifiable, keeping installation")
	}
	_, stderr, code, err = hostExec(host, append(args, entry.name)...)
	if err != nil {
		return err
	}
	if code != 0 {
		return fmt.Errorf("%s: cannot unregister: %s", host, strings.TrimSpace(stderr))
	}
	return nil
}

// Removal requires an exact command and argv in a single transport.
func exactCodexEntry(out string, entry desiredEntry) bool {
	type transport struct {
		Command string                        `json:"command"`
		Args    []string                      `json:"args"`
		Env     map[string]string             `json:"env"`
		EnvVars []struct{ Key, Value string } `json:"env_vars"`
	}
	var doc struct {
		transport
		Transport *transport `json:"transport"`
	}
	if json.Unmarshal([]byte(out), &doc) != nil {
		return false
	}
	t := doc.transport
	if doc.Transport != nil {
		t = *doc.Transport
	}
	if t.Command != entry.command || len(t.Args) != 1 || t.Args[0] != "mcp" {
		return false
	}
	if len(t.Env) > 1 || len(t.Env) == 1 && t.Env[appconfig.EnvHome] == "" {
		return false
	}
	home := t.Env[appconfig.EnvHome]
	for _, v := range t.EnvVars {
		if v.Key != appconfig.EnvHome || home != "" {
			return false
		}
		home = v.Value
	}
	return home == entry.homeEnv
}

func (r hostReceipt) removeSkill(env Env) error {
	if r.Digest == "" {
		return nil
	}
	if err := plainRoot(r.Root); err != nil {
		return err
	}
	dir := filepath.Join(r.Root, skills.Name)
	status, digest, err := inspectSkill(dir)
	if err != nil || status == "missing" {
		return err
	}
	if digest != r.Digest {
		fmt.Fprintf(env.Stderr, "Preserved modified Skill at %s\n", dir)
		return nil
	}
	if err := os.Remove(filepath.Join(dir, "SKILL.md")); err != nil {
		return err
	}
	return os.Remove(dir)
}
