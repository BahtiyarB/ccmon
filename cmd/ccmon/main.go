package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/BahtiyarB/ccmon/internal/api"
	"github.com/BahtiyarB/ccmon/internal/paths"
	"github.com/BahtiyarB/ccmon/internal/source"
	"github.com/BahtiyarB/ccmon/internal/source/claudecode"
	"github.com/BahtiyarB/ccmon/internal/store"
	"github.com/BahtiyarB/ccmon/internal/tui"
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
		return runEmit(os.Stdin, time.Now())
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

// defaultSettingsPath returns ~/.claude/settings.json, the default --settings
// value for install/uninstall/doctor per the master cmd/ccmon contract.
func defaultSettingsPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home directory: %w", err)
	}
	return filepath.Join(home, ".claude", "settings.json"), nil
}

// resolveSettings returns flagVal if set, else defaultSettingsPath().
func resolveSettings(flagVal string) (string, error) {
	if flagVal != "" {
		return flagVal, nil
	}
	return defaultSettingsPath()
}

// runInstall installs the Claude Code hooks into settings.json (issue 005).
func runInstall(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("install", flag.ContinueOnError)
	fs.SetOutput(stderr)
	settings := fs.String("settings", "", "path to Claude Code settings.json (default: ~/.claude/settings.json)")
	bin := fs.String("bin", "", "absolute path to the ccmon binary (default: this executable)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	settingsPath, err := resolveSettings(*settings)
	if err != nil {
		fmt.Fprintln(stderr, "ccmon:", err)
		return 1
	}
	binPath := *bin
	if binPath == "" {
		binPath, err = os.Executable()
		if err != nil {
			fmt.Fprintln(stderr, "ccmon:", err)
			return 1
		}
	} else {
		binPath, err = filepath.Abs(binPath)
		if err != nil {
			fmt.Fprintln(stderr, "ccmon:", err)
			return 1
		}
	}
	res, err := claudecode.Install(settingsPath, binPath)
	if err != nil {
		fmt.Fprintln(stderr, "ccmon: install failed:", err)
		return 1
	}
	if res.Changed {
		fmt.Fprintf(stdout, "hooks installed in %s\n", settingsPath)
		if res.BackupPath != "" {
			fmt.Fprintf(stdout, "backup written to %s\n", res.BackupPath)
		}
	} else {
		fmt.Fprintf(stdout, "hooks already up to date in %s\n", settingsPath)
	}
	return 0
}

// runUninstall removes ccmon hooks from settings.json (issue 005).
func runUninstall(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("uninstall", flag.ContinueOnError)
	fs.SetOutput(stderr)
	settings := fs.String("settings", "", "path to Claude Code settings.json (default: ~/.claude/settings.json)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	settingsPath, err := resolveSettings(*settings)
	if err != nil {
		fmt.Fprintln(stderr, "ccmon:", err)
		return 1
	}
	res, err := claudecode.Uninstall(settingsPath)
	if err != nil {
		fmt.Fprintln(stderr, "ccmon: uninstall failed:", err)
		return 1
	}
	if res.Changed {
		fmt.Fprintf(stdout, "ccmon hooks removed from %s\n", settingsPath)
	} else {
		fmt.Fprintf(stdout, "no ccmon hooks found in %s\n", settingsPath)
	}
	return 0
}

// runDoctor diagnoses installation and spool health (issue 005).
func runDoctor(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	fs.SetOutput(stderr)
	settings := fs.String("settings", "", "path to Claude Code settings.json (default: ~/.claude/settings.json)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	settingsPath, err := resolveSettings(*settings)
	if err != nil {
		fmt.Fprintln(stderr, "ccmon:", err)
		return 1
	}
	binPath, err := os.Executable()
	if err != nil {
		fmt.Fprintln(stderr, "ccmon:", err)
		return 1
	}
	eventsDir, err := paths.EventsDir()
	if err != nil {
		fmt.Fprintln(stderr, "ccmon:", err)
		return 1
	}
	serveFile, err := paths.ServeFile()
	if err != nil {
		fmt.Fprintln(stderr, "ccmon:", err)
		return 1
	}
	checks := claudecode.Doctor(claudecode.DoctorInput{
		BinPath:      binPath,
		SettingsPath: settingsPath,
		ClaudeDir:    filepath.Dir(settingsPath),
		EventsDir:    eventsDir,
		ServeFile:    serveFile,
	})
	// "serve running" is informational: `ccmon serve` may legitimately be down
	// while the install itself is healthy, so it prints as `i` (info) when down
	// and never gates the exit code. Only the 5 core checks decide pass/fail.
	coreOK := true
	for _, c := range checks {
		mark := "✓" // check mark
		if !c.OK {
			if c.Name == "serve running" {
				mark = "i" // info — down is not a failure
			} else {
				mark = "✗" // ballot X
				coreOK = false
			}
		}
		fmt.Fprintf(stdout, "%s %s - %s\n", mark, c.Name, c.Detail)
	}
	if !coreOK {
		return 1
	}
	return 0
}

// runEmit is implemented in emit.go (issue 003). It must never fail the
// calling hook: it returns 0 under all conditions (NFR1).

// runServe runs the local web panel on 127.0.0.1 (issue 006).
func runServe(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	port := fs.Int("port", 0, "TCP port to listen on (0 = choose automatically)")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	eventsDir, err := paths.EventsDir()
	if err != nil {
		fmt.Fprintln(stderr, "ccmon:", err)
		return 1
	}
	// TranscriptSource discovers sessions started before hooks were installed
	// (FR7): empty ProjectsDir defaults to ~/.claude/projects; a missing
	// directory yields no matches (filepath.Glob tolerates it), so serve
	// still starts cleanly.
	extra := []source.Source{&claudecode.TranscriptSource{}}
	srv := api.NewServer(store.New(eventsDir), extra)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if _, err := srv.Run(ctx, *port); err != nil {
		fmt.Fprintln(stderr, "ccmon:", err)
		return 1
	}
	return 0
}

// runTui runs the standalone terminal UI (issue 008). It needs no HTTP
// server: store.Tail + engine feed the model directly, so it works whether
// or not `ccmon serve` is running. No flags.
func runTui(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("tui", flag.ContinueOnError)
	fs.SetOutput(stderr)
	if err := fs.Parse(args); err != nil {
		return 2
	}

	eventsDir, err := paths.EventsDir()
	if err != nil {
		fmt.Fprintln(stderr, "ccmon:", err)
		return 1
	}
	st := store.New(eventsDir)
	if err := st.Prune(time.Now(), 7*24*time.Hour); err != nil {
		fmt.Fprintln(stderr, "ccmon: prune spool:", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := tui.Run(ctx, st); err != nil {
		fmt.Fprintln(stderr, "ccmon:", err)
		return 1
	}
	return 0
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
