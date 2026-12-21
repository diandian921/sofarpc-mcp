package skills

import (
	"os/exec"
	"strings"
	"testing"
)

// Exercise the actual filter shipped in the skill, not a Go reimplementation.
func TestBusinessResultExample(t *testing.T) {
	_, block, ok := strings.Cut(strings.ReplaceAll(string(UsingSofaRPC), "\r\n", "\n"), "```jq\n")
	filter, _, closed := strings.Cut(block, "\n```")
	if !ok || !closed {
		t.Fatal("missing jq filter in embedded skill")
	}
	jq, err := exec.LookPath("jq")
	if err != nil {
		t.Skip("install jq to run the skill example")
	}
	for _, tc := range []struct{ name, input, want string }{
		{"false without message", `{"ok":true,"data":{"result":{"success":false}}}`, "failure"},
		{"missing flag", `{"ok":true,"data":{"result":{}}}`, "unknown"},
		{"false with message", `{"ok":true,"data":{"result":{"success":false,"errorMsg":"invalid"}}}`, "failure"},
		{"true", `{"ok":true,"data":{"result":{"success":true}}}`, "success"},
		{"no result", `{"ok":false}`, "unknown"},
		{"non boolean", `{"ok":true,"data":{"result":{"success":"true"}}}`, "unknown"},
		{"scalar", `{"ok":true,"data":{"result":1}}`, "unknown"},
		{"assertion failed", `{"ok":false,"code":"ASSERTION_FAILED","data":{"result":{"success":true}}}`, "success"},
		{"miss", `{"ok":true,"data":{"resultPathMatched":false,"result":null}}`, "unknown"},
		{"nested flag", `{"ok":true,"data":{"resultPathMatched":true,"result":{"success":true}}}`, "unknown"},
		{"uncertain", `{"ok":false,"code":"RPC_TIMEOUT","error":{"details":{"executionState":"unknown"}}}`, "unknown"},
		{"old failure", `{"ok":false,"code":"INVOKE_FAILED","data":{"result":{"success":true}}}`, "unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := exec.Command(jq, "-r", filter)
			cmd.Stdin = strings.NewReader(tc.input)
			out, err := cmd.CombinedOutput()
			if err != nil || strings.TrimSpace(string(out)) != tc.want {
				t.Fatalf("jq got %q (%v), want %q", out, err, tc.want)
			}
		})
	}
}
