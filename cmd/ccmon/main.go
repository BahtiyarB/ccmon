package main

import (
	"fmt"
	"io"
	"os"
)

// version is the ccmon build version. It defaults to "dev" and is overridden at
// build time via -ldflags "-X main.version=<tag>".
var version = "dev"

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run dispatches a single subcommand and returns the process exit code. It is
// split out of main so the dispatch logic is testable without spawning a
// process. Per the master cmd/ccmon contract the switch routes each subcommand
// to its own runInstall/runUninstall/runDoctor/runEmit/runServe/runTui
// function; those bodies and flags are added in issues 003–008.
func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 1
	}
	switch args[0] {
	case "--version", "version":
		fmt.Fprintln(stdout, version)
		return 0
	case "-h", "--help", "help":
		fmt.Fprint(stdout, usage)
		return 0
	case "install":
		return runInstall(args[1:], stdout, stderr)
	case "uninstall":
		return runUninstall(args[1:], stdout, stderr)
	case "doctor":
		return runDoctor(args[1:], stdout, stderr)
	case "emit":
		return runEmit(args[1:], stdout, stderr)
	case "serve":
		return runServe(args[1:], stdout, stderr)
	case "tui":
		return runTui(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "ccmon: unknown subcommand %q\n\n", args[0])
		fmt.Fprint(stderr, usage)
		return 1
	}
}

// The runX functions below are the per-subcommand seams named by the master
// cmd/ccmon contract. In this skeleton each returns "not implemented"; issues
// 005 (install/uninstall/doctor), 003 (emit), 006 (serve) and 008 (tui) fill
// in the bodies and parse their own flags (--settings/--bin/--port) over the
// args slice, without changing the dispatch in run.

// runInstall installs the Claude Code hooks into settings.json (issue 005).
func runInstall(args []string, stdout, stderr io.Writer) int {
	fmt.Fprintln(stderr, "ccmon: install not implemented")
	return 1
}

// runUninstall removes ccmon hooks from settings.json (issue 005).
func runUninstall(args []string, stdout, stderr io.Writer) int {
	fmt.Fprintln(stderr, "ccmon: uninstall not implemented")
	return 1
}

// runDoctor diagnoses installation and spool health (issue 005).
func runDoctor(args []string, stdout, stderr io.Writer) int {
	fmt.Fprintln(stderr, "ccmon: doctor not implemented")
	return 1
}

// runEmit appends a hook event to the spool (issue 003). It must never fail the
// calling hook: it returns 0 under all conditions (NFR1).
func runEmit(args []string, stdout, stderr io.Writer) int {
	fmt.Fprintln(stderr, "ccmon: emit not implemented")
	return 0
}

// runServe runs the local web panel on 127.0.0.1 (issue 006).
func runServe(args []string, stdout, stderr io.Writer) int {
	fmt.Fprintln(stderr, "ccmon: serve not implemented")
	return 1
}

// runTui runs the terminal UI (issue 008).
func runTui(args []string, stdout, stderr io.Writer) int {
	fmt.Fprintln(stderr, "ccmon: tui not implemented")
	return 1
}

const usage = `ccmon — Claude Code session & background-task monitor

Usage:
  ccmon <command> [flags]

Commands:
  install     Install Claude Code hooks into settings.json
  uninstall   Remove ccmon hooks from settings.json
  doctor      Diagnose installation and spool health
  emit        Append a hook event to the spool (used by hooks)
  serve       Run the local web panel (127.0.0.1)
  tui         Run the terminal UI

Flags:
  --version   Print version and exit
  -h, --help  Show this help
`
