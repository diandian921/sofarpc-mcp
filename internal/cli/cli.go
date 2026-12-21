// Package cli wires argv to subcommand handlers. Every subcommand receives the same Env so
// tests can drive the CLI with in-memory buffers instead of real OS streams.
package cli

import (
	"flag"
	"fmt"
	"io"
)

// Env carries process-wide dependencies that subcommands need.
type Env struct {
	BuildVersion string
	Stdin        io.Reader
	Stdout       io.Writer
	Stderr       io.Writer
}

// Handler is the signature every subcommand implements.
type Handler func(args []string, env Env) int

// Run dispatches to the handler matching args[0]. Unknown or missing commands print usage.
func Run(args []string, env Env) int {
	if len(args) == 0 {
		printUsage(env.Stderr)
		return 2
	}
	switch args[0] {
	case "ping":
		return runPing(args[1:], env)
	case "project":
		return runProject(args[1:], env)
	case "server":
		return runServer(args[1:], env)
	case "install":
		return runInstall(args[1:], env)
	case "uninstall":
		return runUninstall(args[1:], env)
	case "doctor":
		return runDoctor(args[1:], env)
	case "self-install":
		return runSelfInstall(args[1:], env)
	case "setup":
		return runSetup(args[1:], env)
	case "skill":
		return runSkill(args[1:], env)
	case "mcp":
		return runMCP(args[1:], env)
	case "version", "--version", "-v":
		fmt.Fprintln(env.Stdout, env.BuildVersion)
		return 0
	case "help", "--help", "-h":
		printUsage(env.Stdout)
		return 0
	default:
		fmt.Fprintf(env.Stderr, "unknown command: %s\n", args[0])
		printUsage(env.Stderr)
		return 2
	}
}

// parseMixed parses args into flags and positionals allowing any order.
// Stdlib flag.Parse stops at the first non-flag token, which forces users to
// put all flags before positionals. parseMixed loops over the remaining
// tokens after each Parse, peeling one positional at a time.
func parseMixed(fs *flag.FlagSet, args []string) ([]string, error) {
	var positional []string
	rest := args
	for len(rest) > 0 {
		// A "--" terminator means every following token is positional, verbatim.
		// Handle it here because the per-iteration re-Parse below would otherwise
		// only honor "--" on the first pass and re-interpret later "-x" as flags.
		if rest[0] == "--" {
			positional = append(positional, rest[1:]...)
			break
		}
		if err := fs.Parse(rest); err != nil {
			return nil, err
		}
		if fs.NArg() == 0 {
			break
		}
		positional = append(positional, fs.Arg(0))
		rest = fs.Args()[1:]
	}
	return positional, nil
}

func printUsage(w io.Writer) {
	fmt.Fprint(w, `sofarpc — MCP-first SofaRPC CLI

Usage:
  sofarpc install [claude|codex|all] [--from FILE] [--allow-downgrade]
                                       Install MCP and its Skill. Omit hosts to upgrade existing installations.
  sofarpc uninstall [claude|codex|all] Remove managed registrations and Skills. Keep config and cache.
  sofarpc doctor [claude|codex|all]    Check installed Skills and report conflicting copies.
  sofarpc ping <host:port|server>      Probe a target TCP address.
  sofarpc project add|list|use|remove  Manage local source projects.
  sofarpc server add|list|remove       Manage configured RPC servers.
  sofarpc self-install [flags]         (advanced) Install the binary and refresh managed Skills.
  sofarpc setup claude|codex|all       (advanced) Register the MCP server with agent hosts.
  sofarpc skill export --root DIR     (advanced) Export the embedded Skill to a skills directory.
  sofarpc mcp                          Run the stdio MCP server (invoked by hosts).
  sofarpc version                      Print build version.
`)
}
