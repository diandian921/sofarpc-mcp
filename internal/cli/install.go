package cli

import (
	"flag"
	"fmt"
)

func runInstall(args []string, env Env) int {
	fs := flag.NewFlagSet("install", flag.ContinueOnError)
	fs.SetOutput(env.Stderr)
	opts := installFlags{}
	opts.bind(fs)
	rest, err := parseMixed(fs, args)
	if err != nil {
		return 2
	}

	var host string
	switch len(rest) {
	case 0:
	case 1:
		host = rest[0]
		switch host {
		case "claude", "codex", "all":
		default:
			fmt.Fprintf(env.Stderr, "install: unknown host %q (want claude|codex|all)\n", host)
			return 2
		}
	default:
		fmt.Fprintln(env.Stderr, "usage: sofarpc install [claude|codex|all]")
		return 2
	}

	opts.host = host
	opts.showHint = host == ""
	return installBinary(env, opts, false)
}
