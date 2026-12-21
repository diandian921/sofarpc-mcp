package cli

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/diandian921/sofarpc-mcp/skills"
)

func TestInstallVersionGuard(t *testing.T) {
	for _, tc := range []struct{ incoming, installed string }{
		{"main-6be664b", "v0.1.2-rc.1"}, {"dev", "v1.0.0"}, {"v2.0.0+dirty", "v1.0.0"},
		{"v1.0.1-3-gabc123", "v1.0.0"}, {"v1.0.0", "probe-error"}, {"v1.0.0", ""},
		{"v3.0.0-", "v1.0.0"}, {"v2.0.0-beta.01", "v1.0.0"}, {"v2.0.0", "garbage"},
	} {
		t.Run(tc.incoming+"-"+tc.installed, func(t *testing.T) {
			root := t.TempDir()
			src := newFakeSource(t)
			stubExecutable(t, src.sofarpc)
			target := testInstalledBinary(root, "sofarpc")
			if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(target, []byte("preserve"), 0755); err != nil {
				t.Fatal(err)
			}
			orig := binVersion
			t.Cleanup(func() { binVersion = orig })
			binVersion = func(string, string) (string, error) {
				if tc.installed == "probe-error" {
					return "", errors.New("timeout")
				}
				return tc.installed, nil
			}
			code, _, msg := runSI(t, root, tc.incoming)
			if code != 1 || !strings.Contains(msg, "--allow-downgrade") {
				t.Fatalf("code=%d message=%q", code, msg)
			}
			if got, _ := os.ReadFile(target); string(got) != "preserve" {
				t.Fatal("overwrote installed binary")
			}
			if _, err := os.Stat(filepath.Join(root, "config.json")); !os.IsNotExist(err) {
				t.Fatal("created config while blocked")
			}
			if code, _, msg := runSI(t, root, tc.incoming, "--allow-downgrade"); code != 0 {
				t.Fatal(msg)
			}
		})
	}
}

func TestInstallFromLegacyBinary(t *testing.T) {
	root := t.TempDir()
	legacy := newFakeSource(t)
	current := newFakeSource(t)
	stubExecutable(t, current.sofarpc)
	if err := os.WriteFile(current.sofarpc, []byte("current"), 0755); err != nil {
		t.Fatal(err)
	}
	if code, _, msg := runSI(t, root, "v0.1.2-rc.2"); code != 0 {
		t.Fatal(msg)
	}
	saved := binVersion
	defer func() { binVersion = saved }()
	binVersion = func(p, verb string) (string, error) {
		if verb != "version" {
			t.Fatal(verb)
		}
		if p == testInstalledBinary(root, "sofarpc") {
			return "v0.1.2-rc.2", nil
		}
		return "main-6be664b", nil
	}
	var stderr bytes.Buffer
	env := Env{BuildVersion: "v0.1.2-rc.2", Stdout: &bytes.Buffer{}, Stderr: &stderr}
	if code := runInstall([]string{"codex", "--from", legacy.sofarpc}, env); code != 1 || !strings.Contains(stderr.String(), "main-6be664b") {
		t.Fatalf("code=%d stderr=%s", code, &stderr)
	}
	if got, _ := os.ReadFile(testInstalledBinary(root, "sofarpc")); string(got) != "current" {
		t.Fatal("changed before approval")
	}
	if code := runInstall([]string{"--from", legacy.sofarpc, "--allow-downgrade"}, env); code != 0 {
		t.Fatal(stderr.String())
	}
	if got, _ := os.ReadFile(testInstalledBinary(root, "sofarpc")); string(got) != "#sofarpc-binary" {
		t.Fatal("wrong source")
	}
}

func skillRoots(t *testing.T, host string) (string, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude"))
	project := t.TempDir()
	t.Chdir(project)
	return filepath.Join(home, host, "skills"), filepath.Join(project, host, "skills")
}

func TestSkillDuplicateGuard(t *testing.T) {
	for _, host := range []string{".agents", ".claude"} {
		t.Run(host, func(t *testing.T) {
			user, project := skillRoots(t, host)
			skillResult(t, 0, "export", "--root", user)
			if d := skillResult(t, 0, "export", "--root", project); d["reused"] != true {
				t.Fatal(d)
			}
			if _, err := os.Stat(project); !os.IsNotExist(err) {
				t.Fatal("created duplicate")
			}
			file := filepath.Join(user, skills.Name, "SKILL.md")
			if err := os.WriteFile(file, []byte("user customization"), 0600); err != nil {
				t.Fatal(err)
			}
			if d := skillResult(t, 1, "export", "--root", project); d["status"] != "conflict" {
				t.Fatal(d)
			}
			if _, err := os.Stat(project); !os.IsNotExist(err) {
				t.Fatal("created duplicate")
			}
			if err := exportSkill(filepath.Join(project, skills.Name)); err != nil {
				t.Fatal(err)
			}
			if d := skillResult(t, 1, "check", "--root", project); d["status"] != "duplicate" {
				t.Fatal(d)
			}
			skillResult(t, 2, "dedupe", "--root", project, "--archive-root", user, "--apply")
			if got, _ := os.ReadFile(file); string(got) != "user customization" {
				t.Fatal("modified user file")
			}
		})
	}
}

func TestSkillHostScope(t *testing.T) {
	user, project := skillRoots(t, ".agents")
	skillResult(t, 0, "export", "--root", project)
	// Staging and Claude Code do not share Codex discovery.
	for _, root := range []string{filepath.Join(t.TempDir(), "skills"), filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "skills")} {
		if d := skillResult(t, 0, "export", "--root", root); d["created"] != true {
			t.Fatal(d)
		}
	}
	// A project copy is visible from nested directories and user-root checks.
	child := filepath.Join(filepath.Dir(filepath.Dir(project)), "nested")
	if err := os.Mkdir(child, 0755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(child)
	for _, root := range []string{user, filepath.Join(child, ".agents", "skills")} {
		if d := skillResult(t, 0, "export", "--root", root); d["reused"] != true {
			t.Fatal(d)
		}
	}
	if err := os.WriteFile(filepath.Join(child, ".git"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if d := skillResult(t, 0, "export", "--root", filepath.Join(child, ".agents", "skills")); d["created"] != true {
		t.Fatal(d)
	}
}

func TestInstallRejectsInvalidSource(t *testing.T) {
	root := t.TempDir()
	for _, tc := range []struct {
		args []string
		code int
	}{
		{[]string{"--from="}, 2},
		{[]string{"--from", "other", "--uninstall"}, 2},
		{[]string{"--from", filepath.Join(root, "missing"), "--force"}, 1},
	} {
		if got, _, msg := runSI(t, root, "v1.0.0", tc.args...); got != tc.code {
			t.Fatalf("exit=%d stderr=%s", got, msg)
		}
	}
	if entries, err := os.ReadDir(root); err != nil || len(entries) > 0 {
		t.Fatalf("unexpected writes: %v (%v)", entries, err)
	}
}
