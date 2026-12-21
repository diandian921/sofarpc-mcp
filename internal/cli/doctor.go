package cli

import (
	"fmt"
	"path/filepath"

	"github.com/diandian921/sofarpc-mcp/internal/app"
	"github.com/diandian921/sofarpc-mcp/internal/appconfig"
	"github.com/diandian921/sofarpc-mcp/skills"
)

// Inspect both host search paths without invoking a host or modifying files.
func runDoctor(args []string, env Env) int {
	selected, ok := hostSelection(args)
	if !ok {
		fmt.Fprintln(env.Stderr, "usage: sofarpc doctor [claude|codex|all]")
		return 2
	}
	root, err := appconfig.Home()
	if err != nil {
		return installError(env, err)
	}
	state, err := readInstallState(root)
	if err != nil {
		return installError(env, err)
	}
	hosts := map[string]any{}
	data := map[string]any{"version": env.BuildVersion, "embeddedDigest": skills.Digest(skills.UsingSofaRPC), "hosts": hosts}
	mismatch := false
	for _, host := range hostNames {
		if selected != "all" && selected != host {
			continue
		}
		r, known := state.Hosts[host]
		dir, err := userSkillsRoot(host)
		if err != nil {
			return installError(env, err)
		}
		status, digest, err := inspectSkill(filepath.Join(dir, skills.Name))
		if err != nil {
			return installError(env, err)
		}
		copies, err := otherSkillCopies(dir)
		if err != nil {
			return installError(env, err)
		}
		if len(copies) > 0 {
			if status == "missing" && len(copies) == 1 {
				status = copies[0].Status
			} else {
				status = "duplicate"
			}
		}
		if status != "match" && (status != "missing" || known || selected == host) {
			mismatch = true
		}
		hosts[host] = map[string]any{"root": dir, "status": status, "localDigest": digest, "managed": digest != "" && digest == r.Digest, "otherCopies": copies}
	}
	if mismatch {
		return emitResult(env, "doctor", app.RenderFailure("SKILL_MISMATCH", "Review the listed Skill paths and preserve local edits.", data))
	}
	return emitResult(env, "doctor", app.RenderSuccess(data))
}
