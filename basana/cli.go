package main

import (
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"
)

// Command line:
//
//	basana [flags]                  run the server (same as `basana serve [flags]`)
//	basana healthcheck              probe the local server (Docker HEALTHCHECK)
//	basana <command> [flags] ...    one of the commands registered in `commands`
//
// Every setting is an environment variable (config.go). The flags below are a convenience for running
// natively: a flag that is given overrides its environment variable, so there is still one source of truth.

// commonFlags are accepted by the server and by every command that opens the database.
var commonFlags = []struct{ name, env, usage string }{
	{"listen", "LISTEN_ADDR", "address to listen on, e.g. :8880 or 192.168.1.10:8880 (env LISTEN_ADDR, default :PORT)"},
	{"port", "PORT", "port when -listen is not given (env PORT, default 8880)"},
	{"data", "DATA_DIR", "data folder: attachments and backups (env DATA_DIR, default ./data)"},
	{"db", "DB_PATH", "database file (env DB_PATH, default DATA_DIR/basana.db)"},
	{"tls-cert", "TLS_CERT", "TLS certificate file (PEM); with -tls-key serves HTTPS (env TLS_CERT)"},
	{"tls-key", "TLS_KEY", "TLS private key file (PEM) (env TLS_KEY)"},
}

// parseFlags parses args with the common flags (plus any the caller added to fs) and copies the
// flags that were given into the environment, where loadConfig reads them.
func parseFlags(fs *flag.FlagSet, args []string) error {
	vals := map[string]*string{}
	for _, f := range commonFlags {
		vals[f.name] = fs.String(f.name, "", f.usage)
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	var err error
	fs.Visit(func(fl *flag.Flag) {
		for _, f := range commonFlags {
			if f.name == fl.Name && err == nil {
				err = os.Setenv(f.env, *vals[f.name])
			}
		}
	})
	return err
}

// cliCommand is a one-shot command such as `basana backup PATH`.
type cliCommand struct {
	usage string
	run   func(args []string) int
}

// commands is filled in by the files that implement each command (init functions), so this file stays small.
var commands = map[string]cliCommand{}

// runCLI dispatches os.Args. It returns -1 when the server should start.
func runCLI(args []string) (code int, serveArgs []string) {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return -1, args
	}
	switch args[0] {
	case "serve":
		return -1, args[1:]
	case "healthcheck":
		return healthcheck(), nil
	case "help", "-h", "--help":
		usage()
		return 0, nil
	}
	if c, ok := commands[args[0]]; ok {
		return c.run(args[1:]), nil
	}
	fmt.Fprintf(os.Stderr, "basana: unknown command %q\n\n", args[0])
	usage()
	return 2, nil
}

func usage() {
	fmt.Fprintf(os.Stderr, "Remeberall %s\n\nUsage:\n  basana [flags]              run the server\n  basana healthcheck          check the local server is healthy\n", Version)
	names := make([]string, 0, len(commands))
	for n := range commands {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		fmt.Fprintf(os.Stderr, "  basana %s\n", commands[n].usage)
	}
	fmt.Fprintln(os.Stderr, "\nFlags (each also an environment variable):")
	for _, f := range commonFlags {
		fmt.Fprintf(os.Stderr, "  -%-9s %s\n", f.name, f.usage)
	}
}
