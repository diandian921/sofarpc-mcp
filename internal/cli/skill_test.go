package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"

	"github.com/diandian921/sofarpc-mcp/internal/app"
	"github.com/diandian921/sofarpc-mcp/skills"
)

func skillResult(t *testing.T, exit int, args ...string) map[string]any {
	t.Helper()
	var out, stderr bytes.Buffer
	got := Run(append([]string{"skill"}, args...), Env{BuildVersion: "test", Stdout: &out, Stderr: &stderr})
	if got != exit {
		t.Fatalf("%v: exit %d, stdout %s, stderr %s", args, got, &out, &stderr)
	}
	if exit == 2 {
		return nil
	}
	var result app.Result
	if err := json.Unmarshal(out.Bytes(), &result); err != nil || result.OK != (exit == 0) {
		t.Fatalf("unexpected result: %s", &out)
	}
	if !result.OK {
		if result.Error == nil || result.Code != "SKILL_MISMATCH" {
			t.Fatalf("unexpected failure: %s", &out)
		}
		return result.Error.Details
	}
	var data map[string]any
	if err := json.Unmarshal(result.Data, &data); err != nil {
		t.Fatal(err)
	}
	return data
}

func TestSkillCheckAndExport(t *testing.T) {
	home, _ := tempHome(t)
	root := filepath.Join(t.TempDir(), "skills")
	file := filepath.Join(root, "using-sofarpc", "SKILL.md")
	digest := skills.Digest(skills.UsingSofaRPC)
	if data := skillResult(t, 0, "check"); data["version"] != "test" || data["binary"] == "" || data["embeddedDigest"] != digest {
		t.Fatalf("embedded identity: %v", data)
	}
	if data := skillResult(t, 1, "check", "--root", root); data["status"] != "missing" {
		t.Fatalf("missing: %v", data)
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatal("check created the root")
	}
	if data := skillResult(t, 0, "export", "--root", root); data["created"] != true || data["path"] != file {
		t.Fatalf("export: %v", data)
	}
	for _, action := range []string{"check", "export"} {
		data := skillResult(t, 0, action, "--root", root)
		if data["status"] != "match" || data["localDigest"] != digest || data["created"] != nil {
			t.Fatalf("%s: %v", action, data)
		}
	}
	if items, err := os.ReadDir(home); err != nil || len(items) != 0 {
		t.Fatalf("unexpected config writes: %v %v", items, err)
	}
}

// Some Wine versions report success without creating a link. Check the
// fixture before running the installer, including for dangling links.
func makeSkillSymlink(t *testing.T, target, link string) {
	t.Helper()
	err := os.Symlink(target, link)
	const privilegeNotHeld = syscall.Errno(1314) // Windows ERROR_PRIVILEGE_NOT_HELD
	optional := runtime.GOOS == "windows" && os.Getenv("SOFARPC_REQUIRE_SYMLINKS") != "1"
	if optional && errors.Is(err, privilegeNotHeld) {
		t.Skipf("Windows symlink privilege unavailable: %v", err)
	}
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(link)
	if optional && os.IsNotExist(err) {
		t.Skipf("symlink creation reported success but Lstat found no link: %v", err)
	}
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("invalid symlink fixture %s: %v, %v", link, info, err)
	}
	// Never skip a failed check after the operation under test.
	t.Cleanup(func() {
		if got, err := os.Readlink(link); err != nil || got != target {
			t.Errorf("expected %s to still link to %s, got %q (%v)", link, target, got, err)
		}
	})
}

func TestSkillPreservesExistingContent(t *testing.T) {
	for _, kind := range []string{"different", "extra", "empty", "linked-file", "linked-dir"} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, "using-sofarpc")
			file := filepath.Join(dir, "SKILL.md")
			want := "custom"
			if kind == "linked-dir" {
				makeSkillSymlink(t, t.TempDir(), dir)
			} else if err := os.Mkdir(dir, 0755); err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "different":
				want = "different"
				if err := os.WriteFile(file, []byte("local edit"), 0600); err != nil {
					t.Fatal(err)
				}
			case "extra":
				for _, name := range []string{file, filepath.Join(dir, "notes.md")} {
					if err := os.WriteFile(name, skills.UsingSofaRPC, 0600); err != nil {
						t.Fatal(err)
					}
				}
			case "linked-file":
				makeSkillSymlink(t, filepath.Join(t.TempDir(), "missing"), file)
			}
			for _, action := range []string{"check", "export"} {
				data := skillResult(t, 1, action, "--root", root)
				if data["status"] != want || data["created"] != nil {
					t.Fatalf("%s: %v", action, data)
				}
			}
			if kind == "different" {
				if content, err := os.ReadFile(file); err != nil || string(content) != "local edit" {
					t.Fatalf("modified local content: %v", err)
				}
			}
		})
	}
}

func TestSkillRequiresExplicitExportRoot(t *testing.T) {
	for _, args := range [][]string{nil, {"export"}, {"export", "--root", ""}, {"check", "--root="}, {"update"}, {"export", "unexpected"}} {
		skillResult(t, 2, args...)
	}
}
