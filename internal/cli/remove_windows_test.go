package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestWindowsSelfRemoval(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if target := os.Getenv("SOFARPC_TEST_SELF_REMOVE"); target != "" {
		if target != self {
			t.Fatalf("test child path mismatch %s vs %s", self, target)
		}
		if err = removeInstalledBinary(self); err != nil {
			t.Fatal(err)
		}
		return
	}
	dir := filepath.Join(t.TempDir(), "path with spaces & punctuation")
	if err = os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	child := filepath.Join(dir, "sofarpc.exe")
	if err = new(installState).copyExecutable(self, child); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(child, "-test.run=^TestWindowsSelfRemoval$")
	cmd.Env = append(os.Environ(), "SOFARPC_TEST_SELF_REMOVE="+child)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if _, err = os.Stat(child); !os.IsNotExist(err) {
		t.Fatalf("installed path remains: %v", err)
	}
	if err = os.WriteFile(child, []byte("replacement"), 0600); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(8 * time.Second)
	for {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) == 1 && entries[0].Name() == "sofarpc.exe" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("leftover files: %v", entries)
		}
		time.Sleep(50 * time.Millisecond)
	}
	checkBody(t, child, []byte("replacement"))
}
