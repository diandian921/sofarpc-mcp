package cli

import (
	"encoding/json"
	"flag"
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/diandian921/sofarpc-mcp/internal/appconfig"
)

// hostExec runs a host CLI command. It is a package var so tests can stub the
// real claude/codex invocations.
var hostExec = func(name string, args ...string) (stdout string, stderr string, code int, err error) {
	cmd := exec.Command(name, args...)
	var out, errBuf strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	err = cmd.Run()
	code = 0
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			code = exitErr.ExitCode()
			err = nil
		}
	}
	return out.String(), errBuf.String(), code, err
}

type desiredEntry struct {
	name    string
	command string
	// args is the argv tail passed to command; for the single-binary layout
	// the MCP host launches `sofarpc mcp`, so args is ["mcp"].
	args    []string
	homeEnv string // non-empty only when SOFARPC_HOME is non-default
}

func runSetup(args []string, env Env) int {
	fs := flag.NewFlagSet("setup", flag.ContinueOnError)
	fs.SetOutput(env.Stderr)
	name := fs.String("name", "sofarpc", "MCP server name to register")
	dryRun := fs.Bool("dry-run", false, "print the host commands that would run; mutate nothing")
	force := fs.Bool("force", false, "replace an existing entry that exists but does not match desired")
	claudeScope := fs.String("claude-scope", "user", "Claude registration scope: user|local|project")
	rest, err := parseMixed(fs, args)
	if err != nil {
		return 2
	}
	if len(rest) != 1 {
		fmt.Fprintln(env.Stderr, "usage: sofarpc setup claude|codex|all [flags]")
		return 2
	}

	entry, err := buildDesiredEntry(*name)
	if err != nil {
		fmt.Fprintf(env.Stderr, "setup: %v\n", err)
		return 1
	}

	var targets []string
	switch rest[0] {
	case "claude":
		targets = []string{"claude"}
	case "codex":
		targets = []string{"codex"}
	case "all":
		targets = []string{"claude", "codex"}
	default:
		fmt.Fprintf(env.Stderr, "setup: unknown target %q (want claude|codex|all)\n", rest[0])
		return 2
	}
	if slicesContains(targets, "claude") && !validClaudeScope(*claudeScope) {
		fmt.Fprintf(env.Stderr, "setup: invalid --claude-scope %q (want user|local|project)\n", *claudeScope)
		return 2
	}

	// Verify the binary layer before mutating any host config: never register a
	// missing or broken sofarpc binary. Skipped for --dry-run (no mutation).
	if !*dryRun {
		if err := mcpPreflight(entry.command); err != nil {
			fmt.Fprintf(env.Stderr, "setup: binary check failed: %v\n", err)
			return 1
		}
	}

	exitCode := 0
	for _, target := range targets {
		_, code := registerHost(env, target, entry, *claudeScope, *force, *dryRun, false)
		if code != 0 {
			exitCode = 1
		}
	}
	return exitCode
}

// mcpPreflight verifies the binary layer before registering: the command must
// exist and `command mcp --selftest` must pass. Package var so tests can stub it.
var mcpPreflight = func(command string) error {
	if !fileExists(command) {
		return fmt.Errorf("%s does not exist; run `sofarpc self-install` first", command)
	}
	out, errOut, code, err := hostExec(command, "mcp", "--selftest")
	if err != nil {
		return fmt.Errorf("cannot run %s mcp --selftest: %v", command, err)
	}
	if code != 0 {
		return fmt.Errorf("%s mcp --selftest failed: %s", command, strings.TrimSpace(errOut+out))
	}
	return nil
}

func buildDesiredEntry(name string) (desiredEntry, error) {
	// Home() (not InstallRoot()) so a binary run from a custom-home install
	// self-locates correctly even when SOFARPC_HOME is unset.
	root, err := appconfig.Home()
	if err != nil {
		return desiredEntry{}, err
	}
	return desiredEntryAt(root, name)
}

func desiredEntryAt(root, name string) (desiredEntry, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return desiredEntry{}, err
	}
	command := filepath.Join(abs, "bin", "sofarpc"+exeExt())
	entry := desiredEntry{name: name, command: command, args: []string{"mcp"}}
	def, err := defaultRootPath()
	if err == nil && abs != def {
		entry.homeEnv = abs
	}
	return entry, nil
}

func defaultRootPath() (string, error) {
	root, err := appconfig.DefaultInstallRoot()
	if err != nil {
		return "", err
	}
	return filepath.Abs(root)
}

func validClaudeScope(scope string) bool {
	switch scope {
	case "user", "local", "project":
		return true
	default:
		return false
	}
}

func slicesContains(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func hostAddArgs(host string, entry desiredEntry, scope string) []string {
	add := []string{"mcp", "add"}
	if host == "claude" {
		// Claude's -e consumes all following values up to --, including a
		// misplaced server name. Codex expects its name after --env.
		add = append(add, "--scope", scope, entry.name)
		if entry.homeEnv != "" {
			add = append(add, "-e", "SOFARPC_HOME="+entry.homeEnv)
		}
	} else {
		if entry.homeEnv != "" {
			add = append(add, "--env", "SOFARPC_HOME="+entry.homeEnv)
		}
		add = append(add, entry.name)
	}
	add = append(add, "--", entry.command)
	return append(add, entry.args...)
}

// registerHost returns whether this installation owns the entry. A matching
// pre-existing registration can be reused but must never become ours to remove.
func registerHost(env Env, host string, entry desiredEntry, scope string, force, dryRun, owned bool) (bool, int) {
	add := hostAddArgs(host, entry, scope)
	if dryRun {
		printPlanned(env, host, add)
		return false, 0
	}
	out, stderr, code, err := getHostEntry(host, entry.name)
	if err != nil {
		return false, missingHostCLI(env, host, entry, err)
	}
	if code != 0 && !registrationMissing(out, stderr) {
		fmt.Fprintf(env.Stderr, "%s: cannot read existing registration: %s\n", host, strings.TrimSpace(stderr))
		return false, 1
	}
	if code == 0 {
		if (host == "codex" && codexEntryMatches(out, entry)) || (host == "claude" && scope == "user" && !force && claudeEntryMatches(out, entry)) {
			fmt.Fprintf(env.Stdout, "%s: %q already points at %s; no change.\n", host, entry.name, entry.command)
			return owned, 0
		}
		if !force {
			if host == "claude" {
				fmt.Fprintf(env.Stderr, "claude: %q already exists and has no JSON read-back to confirm ownership. Use setup claude --force only to replace it.\n", entry.name)
			} else {
				fmt.Fprintf(env.Stderr, "codex: %q exists but differs from desired; use setup codex --force to replace.\n", entry.name)
			}
			return false, 1
		}
		if code := runHostRemoval(env, host, entry); code != 0 {
			return false, code
		}
	}
	code = runHostMutation(env, host, add, entry)
	return code == 0, code
}

func registrationMissing(out, stderr string) bool {
	msg := strings.ToLower(strings.TrimSpace(out + stderr))
	return msg == "not found" || strings.Contains(msg, "no mcp server found") || strings.Contains(msg, "no mcp server named")
}

func getHostEntry(host, name string) (string, string, int, error) {
	args := []string{"mcp", "get", name}
	if host == "codex" {
		args = append(args, "--json")
	}
	return hostExec(host, args...)
}

// Claude has no JSON read-back. Only reuse an unambiguous user-level stdio
// entry. Matching it never grants ownership to remove it.
func claudeEntryMatches(out string, entry desiredEntry) bool {
	fields := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		field := strings.TrimSpace(line)
		for _, key := range []string{"Scope: ", "Type: ", "Command: ", "Args: ", "SOFARPC_HOME="} {
			if value, ok := strings.CutPrefix(field, key); ok {
				if _, seen := fields[key]; seen {
					return false
				}
				fields[key] = value
			}
		}
	}
	scope := fields["Scope: "]
	return (scope == "User config" || strings.HasPrefix(scope, "User config (")) &&
		fields["Type: "] == "stdio" && fields["Command: "] == entry.command &&
		fields["Args: "] == strings.Join(entry.args, " ") && fields["SOFARPC_HOME="] == entry.homeEnv
}

// Older installations lack receipts. Check for a conflicting registration
// before replacing their binary. Registration is rechecked after the copy.
func checkLegacyHosts(root, requested string, state installState) error {
	entry, err := desiredEntryAt(root, "sofarpc")
	if err != nil {
		return err
	}
	for _, host := range hostNames {
		if _, known := state.Hosts[host]; known || (requested != "all" && requested != host) {
			continue
		}
		out, stderr, code, err := getHostEntry(host, entry.name)
		if err != nil {
			return err
		}
		if code != 0 && registrationMissing(out, stderr) {
			continue
		}
		if code == 0 && ((host == "claude" && claudeEntryMatches(out, entry)) || (host == "codex" && exactCodexEntry(out, entry))) {
			continue
		}
		return fmt.Errorf("%s: cannot verify existing %q registration, keeping the old binary. Review '%s mcp get %s' before upgrading", host, entry.name, host, entry.name)
	}
	return nil
}

func runHostRemoval(env Env, host string, entry desiredEntry) int {
	_, stderr, code, err := hostExec(host, "mcp", "remove", entry.name)
	if err != nil {
		return missingHostCLI(env, host, entry, err)
	}
	if code != 0 {
		fmt.Fprintf(env.Stderr, "%s: remove existing %q failed: %s\n", host, entry.name, strings.TrimSpace(stderr))
		return 1
	}
	return 0
}

func runHostMutation(env Env, host string, addArgs []string, entry desiredEntry) int {
	_, stderr, code, err := hostExec(host, addArgs...)
	if err != nil {
		return missingHostCLI(env, host, entry, err)
	}
	if code != 0 {
		fmt.Fprintf(env.Stderr, "%s: registration failed: %s\n", host, strings.TrimSpace(stderr))
		return 1
	}
	fmt.Fprintf(env.Stdout, "%s: registered %q -> %s\n", host, entry.name, entry.command)
	verifyRegistration(env, host, entry.name)
	return 0
}

func verifyRegistration(env Env, host, name string) {
	_, _, code, err := hostExec(host, "mcp", "get", name)
	if err != nil || code != 0 {
		fmt.Fprintf(env.Stderr, "%s: warning: post-setup verification could not confirm %q\n", host, name)
		return
	}
	fmt.Fprintf(env.Stdout, "%s: verified %q is registered. Run 'sofarpc mcp --selftest' to validate the binary.\n", host, name)
}

// codexEntryMatches parses codex's --json output (its own machine-readable
// contract, which we are allowed to read) and compares the registered command
// and SOFARPC_HOME env. The tree is walked rather than bound to one exact
// path, so it works whether codex reports flat or nested under "transport".
// Invalid JSON is not considered a match; setup then requires --force.
func codexEntryMatches(jsonOut string, entry desiredEntry) bool {
	var doc interface{}
	if err := json.Unmarshal([]byte(jsonOut), &doc); err != nil {
		return false
	}
	if !jsonHasStringField(doc, "command", entry.command) {
		return false
	}
	// All desired argv tail values must be present in the registered args.
	// A stale entry pointing at the same binary but without "mcp" would
	// otherwise falsely match yet fail to launch the MCP server.
	for _, arg := range entry.args {
		if !jsonArgsContain(doc, arg) {
			return false
		}
	}
	if entry.homeEnv != "" && !jsonEnvHas(doc, "SOFARPC_HOME", entry.homeEnv) {
		return false
	}
	return true
}

// jsonArgsContain reports whether any "args" array in the tree contains the
// given string value, accommodating flat or transport-nested codex shapes.
func jsonArgsContain(node interface{}, value string) bool {
	switch n := node.(type) {
	case map[string]interface{}:
		if args, ok := n["args"].([]interface{}); ok {
			for _, v := range args {
				if s, ok := v.(string); ok && s == value {
					return true
				}
			}
		}
		for _, v := range n {
			if jsonArgsContain(v, value) {
				return true
			}
		}
	case []interface{}:
		for _, v := range n {
			if jsonArgsContain(v, value) {
				return true
			}
		}
	}
	return false
}

// jsonHasStringField reports whether any object in the tree has key mapping to
// the exact string value.
func jsonHasStringField(node interface{}, key, value string) bool {
	switch n := node.(type) {
	case map[string]interface{}:
		if s, ok := n[key].(string); ok && s == value {
			return true
		}
		for _, v := range n {
			if jsonHasStringField(v, key, value) {
				return true
			}
		}
	case []interface{}:
		for _, v := range n {
			if jsonHasStringField(v, key, value) {
				return true
			}
		}
	}
	return false
}

// jsonEnvHas reports whether the tree carries key=value as an environment
// variable. Codex has used both env maps and env_vars lists across versions, so
// accept either structured shape.
func jsonEnvHas(node interface{}, key, value string) bool {
	switch n := node.(type) {
	case map[string]interface{}:
		if s, ok := n[key].(string); ok && s == value {
			return true
		}
		if k, ok := n["key"].(string); ok && k == key {
			if v, ok := n["value"].(string); ok && v == value {
				return true
			}
		}
		if env, ok := n["env"].(map[string]interface{}); ok {
			if s, ok := env[key].(string); ok && s == value {
				return true
			}
		}
		for _, v := range n {
			if jsonEnvHas(v, key, value) {
				return true
			}
		}
	case []interface{}:
		for _, v := range n {
			if jsonEnvHas(v, key, value) {
				return true
			}
		}
	}
	return false
}

func missingHostCLI(env Env, host string, entry desiredEntry, cause error) int {
	fmt.Fprintf(env.Stderr, "%s: cannot drive %q CLI (%v). Register manually:\n", host, host, cause)
	fmt.Fprintf(env.Stderr, "  %s\n", formatDisplayCommand(host, hostAddArgs(host, entry, "user")))
	return 1
}

func printPlanned(env Env, host string, args []string) {
	fmt.Fprintf(env.Stdout, "[dry-run] %s\n", formatDisplayCommand(host, args))
}

func formatDisplayCommand(name string, args []string) string {
	parts := make([]string, 0, len(args)+1)
	parts = append(parts, quoteDisplayArg(name))
	for _, arg := range args {
		parts = append(parts, quoteDisplayArg(arg))
	}
	return strings.Join(parts, " ")
}

func quoteDisplayArg(arg string) string {
	if arg == "" {
		return "''"
	}
	if !strings.ContainsAny(arg, " \t\r\n'\"\\$`!#&;()|<>*?[]{}") {
		return arg
	}
	if runtime.GOOS == "windows" {
		return "'" + strings.ReplaceAll(arg, "'", "''") + "'"
	}
	return "'" + strings.ReplaceAll(arg, "'", "'\\''") + "'"
}
