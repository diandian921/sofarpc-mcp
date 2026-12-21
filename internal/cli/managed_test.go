package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/diandian921/sofarpc-mcp/skills"
)

type lifecycle struct {
	root    string
	entries map[string]string
	calls   *[]hostCall
}

func newLifecycle(t *testing.T) lifecycle {
	t.Helper()
	skillRoots(t, ".agents")
	root := t.TempDir()
	t.Setenv("SOFARPC_HOME", root)
	stubExecutable(t, newFakeSource(t).sofarpc)
	stubVersions(t, map[string]string{testBinaryName("sofarpc"): "v1.0.0"})
	stubPreflight(t)
	entries := map[string]string{}
	calls := stubHost(t, func(host string, args []string) (string, string, int, error) {
		switch args[1] {
		case "get":
			if data, ok := entries[host]; ok {
				return data, "", 0, nil
			}
			return "", "No MCP server found with name sofarpc", 1, nil
		case "add":
			if host == "claude" {
				entries[host] = claudeRegistration(root)
			} else {
				entries[host] = codexRegistration(root)
			}
		case "remove":
			if host == "claude" && strings.Join(args, " ") != "mcp remove --scope user sofarpc" {
				t.Fatal(args)
			}
			delete(entries, host)
		default:
			t.Fatal(args)
		}
		return "", "", 0, nil
	})
	return lifecycle{root, entries, calls}
}

func claudeRegistration(root string) string {
	return fmt.Sprintf("Scope: User config (available in all your projects)\n  Type: stdio\n  Command: %s\n  Args: mcp\n  Environment:\n    SOFARPC_HOME=%s", testInstalledBinary(root, "sofarpc"), root)
}

func TestLegacyClaudeMigration(t *testing.T) {
	for _, tc := range []struct{ field, replacement string }{
		{"", ""}, {"Scope: User", "Scope: Project"}, {"Scope:", "Unknown:"},
		{"Type: stdio", "Type: http"}, {"Args: mcp", "Args: other"}, {"SOFARPC_HOME=", "OTHER="},
	} {
		t.Run(tc.replacement, func(t *testing.T) {
			l := newLifecycle(t)
			bin := testInstalledBinary(l.root, "sofarpc")
			if err := os.MkdirAll(filepath.Dir(bin), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(bin, []byte("legacy"), 0755); err != nil {
				t.Fatal(err)
			}
			original := strings.Replace(claudeRegistration(l.root), tc.field, tc.replacement, 1)
			l.entries["claude"] = original
			if tc.field != "" {
				runLifecycle(t, 1, "install", "claude")
				checkBody(t, bin, []byte("legacy"))
			} else {
				runLifecycle(t, 0, "install", "claude")
				checkBody(t, localSkill(t, "claude"), skills.UsingSofaRPC)
				runLifecycle(t, 0, "uninstall")
				checkBody(t, bin, []byte("#sofarpc-binary"))
			}
			checkBody(t, localSkill(t, "claude"), nil)
			for _, c := range *l.calls {
				if isAdd(c) || isRemove(c) {
					t.Fatalf("mutated external registration: %v", c)
				}
			}
			if l.entries["claude"] != original {
				t.Fatal("changed external registration")
			}
		})
	}
}

func codexRegistration(root string) string {
	data, _ := json.Marshal(map[string]any{"transport": map[string]any{
		"command": testInstalledBinary(root, "sofarpc"), "args": []string{"mcp"},
		"env": map[string]string{"SOFARPC_HOME": root},
	}})
	return string(data)
}

func runLifecycle(t *testing.T, want int, args ...string) string {
	t.Helper()
	var out, stderr bytes.Buffer
	code := Run(args, Env{BuildVersion: "v1.1.0", Stdout: &out, Stderr: &stderr})
	if code != want {
		t.Fatalf("%v got %d: %s %s", args, code, &out, &stderr)
	}
	return out.String() + stderr.String()
}

func localSkill(t *testing.T, host string) string {
	t.Helper()
	root, err := userSkillsRoot(host)
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(root, skills.Name, "SKILL.md")
}

func checkBody(t *testing.T, path string, want []byte) {
	t.Helper()
	got, err := os.ReadFile(path)
	if want == nil && os.IsNotExist(err) {
		return
	}
	if err != nil || want == nil || !bytes.Equal(got, want) {
		t.Fatalf("unexpected file %s (%v)", path, err)
	}
}

func TestManagedLifecycle(t *testing.T) {
	l := newLifecycle(t)
	original := skills.UsingSofaRPC
	t.Cleanup(func() { skills.UsingSofaRPC = original })
	skills.UsingSofaRPC = []byte("first release")
	runLifecycle(t, 0, "install", "all")
	runLifecycle(t, 0, "install", "all")
	adds := 0
	for _, call := range *l.calls {
		if isAdd(call) {
			adds++
		}
	}
	if adds != 2 {
		t.Fatalf("got %d registrations", adds)
	}
	for _, host := range hostNames {
		checkBody(t, localSkill(t, host), skills.UsingSofaRPC)
	}
	config := filepath.Join(l.root, "config.json")
	saved, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	before := len(*l.calls)
	skills.UsingSofaRPC = original
	runLifecycle(t, 0, "install")
	for _, host := range hostNames {
		checkBody(t, localSkill(t, host), original)
	}
	if !strings.Contains(runLifecycle(t, 0, "doctor"), `"managed":true`) {
		t.Fatal("no managed Skill")
	}
	if len(*l.calls) != before {
		t.Fatal("unrequested host CLI calls")
	}
	runLifecycle(t, 0, "uninstall", "claude")
	checkBody(t, localSkill(t, "claude"), nil)
	checkBody(t, localSkill(t, "codex"), original)
	bin := testInstalledBinary(l.root, "sofarpc")
	if len(l.entries) != 1 || l.entries["codex"] == "" || !fileExists(bin) {
		t.Fatal("other host was disrupted")
	}
	runLifecycle(t, 0, "uninstall")
	runLifecycle(t, 0, "uninstall")
	checkBody(t, localSkill(t, "codex"), nil)
	checkBody(t, bin, nil)
	checkBody(t, statePath(l.root), nil)
	checkBody(t, config, saved)
	if len(l.entries) != 0 {
		t.Fatal("registration left behind")
	}
}

func TestManagedPreservesExternalContent(t *testing.T) {
	for _, kind := range []string{"preexisting", "edited", "extra", "linked", "project", "registration"} {
		t.Run(kind, func(t *testing.T) {
			l := newLifecycle(t)
			file := localSkill(t, "codex")
			other := filepath.Join(".agents", "skills", skills.Name, "SKILL.md")
			if kind == "project" || kind == "preexisting" {
				path := file
				if kind == "project" {
					path = other
				}
				if err := exportSkill(filepath.Dir(path)); err != nil {
					t.Fatal(err)
				}
			}
			if kind == "registration" {
				l.entries["codex"] = codexRegistration(l.root)
			}
			runLifecycle(t, 0, "install", "codex")
			want := skills.UsingSofaRPC
			switch kind {
			case "edited":
				want = []byte("local changes")
				if err := os.WriteFile(file, want, 0600); err != nil {
					t.Fatal(err)
				}
			case "extra":
				if err := os.WriteFile(filepath.Join(filepath.Dir(file), "extra"), nil, 0600); err != nil {
					t.Fatal(err)
				}
			case "linked":
				// Keep the target outside the managed directory. An extra
				// file there would independently trigger custom-file protection.
				target := filepath.Join(t.TempDir(), "original.md")
				if err := os.Rename(file, target); err != nil {
					t.Fatal(err)
				}
				makeSkillSymlink(t, target, file)
			case "registration", "project":
				want = nil
			}
			runLifecycle(t, 0, "install")
			if kind == "edited" || kind == "extra" || kind == "linked" {
				runLifecycle(t, 1, "doctor", "codex")
			}
			runLifecycle(t, 0, "self-install", "--uninstall")
			checkBody(t, file, want)
			if kind == "project" {
				checkBody(t, other, skills.UsingSofaRPC)
			}
			if kind == "registration" && (len(l.entries) != 1 || !fileExists(testInstalledBinary(l.root, "sofarpc"))) {
				t.Fatal("deleted preexisting registration or its binary")
			}
		})
	}
}

func TestManagedRejectsChangedRegistration(t *testing.T) {
	for _, host := range hostNames {
		t.Run(host, func(t *testing.T) {
			l := newLifecycle(t)
			runLifecycle(t, 0, "install", host)
			l.entries[host] = strings.ReplaceAll(l.entries[host], "sofarpc", "other")
			runLifecycle(t, 1, "uninstall")
			checkBody(t, localSkill(t, host), skills.UsingSofaRPC)
			if len(l.entries) != 1 || !fileExists(testInstalledBinary(l.root, "sofarpc")) {
				t.Fatal("unsafe cleanup")
			}
		})
	}
}

func TestManagedSourceMustExportSkill(t *testing.T) {
	l := newLifecycle(t)
	runLifecycle(t, 0, "install", "codex")
	bin := testInstalledBinary(l.root, "sofarpc")
	src := filepath.Join(t.TempDir(), "legacy")
	if err := os.WriteFile(src, []byte("legacy"), 0755); err != nil {
		t.Fatal(err)
	}
	runLifecycle(t, 1, "install", "--from", src, "--allow-downgrade")
	checkBody(t, bin, []byte("#sofarpc-binary"))
	checkBody(t, localSkill(t, "codex"), skills.UsingSofaRPC)
}

func TestManagedDuplicateDiagnostic(t *testing.T) {
	l := newLifecycle(t)
	runLifecycle(t, 0, "install", "codex")
	extra := filepath.Join(".agents", "skills", skills.Name)
	if err := exportSkill(extra); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(runLifecycle(t, 1, "doctor"), "duplicate") {
		t.Fatal("missing conflict diagnostic")
	}
	runLifecycle(t, 0, "uninstall")
	checkBody(t, filepath.Join(extra, "SKILL.md"), skills.UsingSofaRPC)
	checkBody(t, testInstalledBinary(l.root, "sofarpc"), nil)
}

func TestManagedKeepsReplacedBinary(t *testing.T) {
	l := newLifecycle(t)
	runLifecycle(t, 0, "install", "codex")
	target := testInstalledBinary(l.root, "sofarpc")
	if err := os.WriteFile(target, []byte("user binary"), 0755); err != nil {
		t.Fatal(err)
	}
	runLifecycle(t, 0, "uninstall")
	checkBody(t, target, []byte("user binary"))
}

func TestManagedRegistrationReadFailure(t *testing.T) {
	newLifecycle(t)
	stubHost(t, func(_ string, args []string) (string, string, int, error) {
		if args[1] != "get" {
			t.Fatalf("unexpected mutation %q", args)
		}
		return "", "permission denied", 1, nil
	})
	runLifecycle(t, 1, "install", "codex")
	checkBody(t, localSkill(t, "codex"), nil)
}

func TestManagedBinaryOnly(t *testing.T) {
	l := newLifecycle(t)
	runLifecycle(t, 0, "install")
	runLifecycle(t, 0, "uninstall")
	checkBody(t, testInstalledBinary(l.root, "sofarpc"), nil)
	if len(*l.calls) != 0 {
		t.Fatal("contacted a host")
	}
}

func TestUninstallPreviousBinary(t *testing.T) {
	for _, kind := range []string{"recorded", "modified", "unmanaged"} {
		t.Run(kind, func(t *testing.T) {
			l := newLifecycle(t)
			runLifecycle(t, 0, "install")
			old := testInstalledBinary(l.root, "sofarpc") + ".old"
			want := []byte("previous")
			if err := os.WriteFile(old, want, 0700); err != nil {
				t.Fatal(err)
			}
			if kind != "unmanaged" {
				state, err := readInstallState(l.root)
				if err != nil {
					t.Fatal(err)
				}
				state.PreviousDigest, err = binaryDigest(old)
				if err != nil {
					t.Fatal(err)
				}
				if err = state.save(l.root); err != nil {
					t.Fatal(err)
				}
			}
			if kind == "modified" {
				want = []byte("user file")
				if err := os.WriteFile(old, want, 0600); err != nil {
					t.Fatal(err)
				}
			}
			runLifecycle(t, 0, "uninstall")
			if kind == "recorded" {
				want = nil
			}
			checkBody(t, old, want)
		})
	}
}
