package cli

import (
	"os"
	"path/filepath"

	"github.com/diandian921/sofarpc-mcp/skills"
)

type skillCopy struct {
	Root   string `json:"root"`
	Status string `json:"status"`
	Digest string `json:"digest,omitempty"`
}

func sameDir(a, b string) bool {
	if a == b {
		return true
	}
	left, err := os.Stat(a)
	if err != nil {
		return false
	}
	right, err := os.Stat(b)
	return err == nil && os.SameFile(left, right)
}

// Only compare roots in one host's discovery scope. Plain export/staging
// directories aren't discovery roots, even if a user Skill is installed.
func otherSkillCopies(root string) ([]skillCopy, error) {
	if filepath.Base(root) != "skills" {
		return nil, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	userRoot := func(key, subdir string) string {
		if d := os.Getenv(key); d != "" {
			return filepath.Join(d, "skills")
		}
		return filepath.Join(home, subdir, "skills")
	}
	codex := userRoot("CODEX_HOME", ".codex")
	claude := userRoot("CLAUDE_CONFIG_DIR", ".claude")
	agents := filepath.Join(home, ".agents", "skills")
	parent := filepath.Dir(root)
	host := filepath.Base(parent)
	switch {
	case sameDir(root, codex):
		host = ".agents"
	case sameDir(root, claude):
		host = ".claude"
	case host != ".agents" && host != ".claude":
		return nil, nil
	}
	roots := []string{claude}
	if host == ".agents" {
		roots = []string{agents, codex}
	}
	start := filepath.Dir(parent)
	for _, user := range roots {
		if sameDir(user, root) {
			start, err = os.Getwd()
			if err != nil {
				return nil, err
			}
			break
		}
	}
	for dir := start; ; dir = filepath.Dir(dir) {
		roots = append(roots, filepath.Join(dir, host, "skills"))
		if dir == filepath.Dir(dir) || sameDir(dir, home) {
			break
		}
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			break
		}
	}
	var copies []skillCopy
	for _, candidate := range roots {
		if sameDir(root, candidate) {
			continue
		}
		status, digest, err := inspectSkill(filepath.Join(candidate, skills.Name))
		if err != nil {
			return nil, err
		}
		if status == "missing" {
			continue
		}
		duplicate := false
		for _, c := range copies {
			if sameDir(c.Root, candidate) {
				duplicate = true
				break
			}
		}
		if !duplicate {
			copies = append(copies, skillCopy{candidate, status, digest})
		}
	}
	return copies, nil
}
