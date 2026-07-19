package claudecode

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/BahtiyarB/ccmon/internal/store"
)

// InstallResult reports what an Install call did.
type InstallResult struct {
	Changed    bool
	BackupPath string // set to "<settings>.bak" on the first change only
}

// eventSpec is a managed Claude Code hook event. Tool-use events carry the
// "Bash|Workflow" matcher (both tools ccmon tracks); all other events carry
// no matcher.
type eventSpec struct {
	name    string
	matcher string // "" when the event has no matcher
}

// toolMatcher matches every tool ccmon tracks: Bash shell commands and
// Workflow runs. Claude Code treats the matcher as a regex alternation.
const toolMatcher = "Bash|Workflow"

// managedEvents lists every hook event ccmon installs, in spec §5.1 order.
func managedEvents() []eventSpec {
	return []eventSpec{
		{"SessionStart", ""},
		{"SessionEnd", ""},
		{"UserPromptSubmit", ""},
		{"Stop", ""},
		{"SubagentStart", ""},
		{"SubagentStop", ""},
		{"TaskCreated", ""},
		{"TaskCompleted", ""},
		{"Notification", ""},
		{"PreToolUse", toolMatcher},
		{"PostToolUse", toolMatcher},
		{"PostToolUseFailure", toolMatcher},
	}
}

type hookCmd struct {
	Type    string   `json:"type"`
	Command string   `json:"command"`
	Args    []string `json:"args,omitempty"`
	Async   bool     `json:"async,omitempty"`
	Timeout int      `json:"timeout,omitempty"`
}

type hookGroup struct {
	Matcher string    `json:"matcher,omitempty"`
	Hooks   []hookCmd `json:"hooks"`
}

// hookIsOurs reports whether a hook command is one ccmon installed:
// args[0]=="emit" and the command basename is exactly "ccmon" or "ccmon.exe"
// (case-sensitive exact match, per the locked master contract
// basename(command)∈{ccmon,ccmon.exe}).
func hookIsOurs(h hookCmd) bool {
	if len(h.Args) == 0 || h.Args[0] != "emit" {
		return false
	}
	base := filepath.Base(h.Command)
	return base == "ccmon" || base == "ccmon.exe"
}

// groupIsOurs reports whether a raw matcher group contains a ccmon hook.
func groupIsOurs(raw json.RawMessage) bool {
	var g hookGroup
	if err := json.Unmarshal(raw, &g); err != nil {
		return false
	}
	for _, h := range g.Hooks {
		if hookIsOurs(h) {
			return true
		}
	}
	return false
}

// ourGroup builds the ccmon matcher group for one event.
func ourGroup(spec eventSpec, binPath string) hookGroup {
	return hookGroup{
		Matcher: spec.matcher,
		Hooks: []hookCmd{{
			Type:    "command",
			Command: binPath,
			Args:    []string{"emit"},
			Async:   true,
			Timeout: 5,
		}},
	}
}

// readOrEmpty reads a settings file, treating a missing file as empty content.
func readOrEmpty(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return []byte{}, nil
		}
		return nil, fmt.Errorf("read settings: %w", err)
	}
	return data, nil
}

// utf8BOM is the byte order mark Windows editors and PowerShell often prepend
// to settings.json; encoding/json rejects it, so it is stripped before parsing.
var utf8BOM = []byte{0xEF, 0xBB, 0xBF}

// parseTop parses the top-level settings object, preserving unknown keys as
// raw JSON. A leading UTF-8 BOM is stripped; empty/whitespace-only input is
// treated as an empty object.
func parseTop(data []byte) (map[string]json.RawMessage, error) {
	data = bytes.TrimPrefix(data, utf8BOM)
	if len(bytes.TrimSpace(data)) == 0 {
		return map[string]json.RawMessage{}, nil
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(data, &top); err != nil {
		return nil, fmt.Errorf("invalid settings JSON: %w", err)
	}
	if top == nil {
		top = map[string]json.RawMessage{}
	}
	return top, nil
}

// parseHooks parses the "hooks" section into event -> raw matcher groups,
// preserving foreign groups byte-for-byte.
func parseHooks(top map[string]json.RawMessage) (map[string][]json.RawMessage, error) {
	hooks := map[string][]json.RawMessage{}
	raw, ok := top["hooks"]
	if !ok {
		return hooks, nil
	}
	if err := json.Unmarshal(raw, &hooks); err != nil {
		return nil, fmt.Errorf("invalid hooks section: %w", err)
	}
	if hooks == nil {
		hooks = map[string][]json.RawMessage{}
	}
	return hooks, nil
}

// encodeTop re-attaches the hooks section and marshals the settings object.
// An empty hooks map drops the "hooks" key entirely.
func encodeTop(top map[string]json.RawMessage, hooks map[string][]json.RawMessage) ([]byte, error) {
	if len(hooks) == 0 {
		delete(top, "hooks")
	} else {
		rawHooks, err := json.Marshal(hooks)
		if err != nil {
			return nil, fmt.Errorf("marshal hooks: %w", err)
		}
		top["hooks"] = json.RawMessage(rawHooks)
	}
	out, err := json.MarshalIndent(top, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshal settings: %w", err)
	}
	out = append(out, '\n')
	return out, nil
}

// buildInstalled returns the canonical settings content with ccmon hooks
// installed for binPath. Foreign top-level keys and foreign hook groups are
// preserved; existing ccmon groups are replaced.
func buildInstalled(data []byte, binPath string) ([]byte, error) {
	top, err := parseTop(data)
	if err != nil {
		return nil, err
	}
	hooks, err := parseHooks(top)
	if err != nil {
		return nil, err
	}
	for _, spec := range managedEvents() {
		groups := hooks[spec.name]
		kept := make([]json.RawMessage, 0, len(groups)+1)
		for _, g := range groups {
			if !groupIsOurs(g) {
				kept = append(kept, g)
			}
		}
		rawGroup, err := json.Marshal(ourGroup(spec, binPath))
		if err != nil {
			return nil, fmt.Errorf("marshal hook group: %w", err)
		}
		kept = append(kept, json.RawMessage(rawGroup))
		hooks[spec.name] = kept
	}
	return encodeTop(top, hooks)
}

// writeFileAtomic writes data to path atomically: it writes a temp file in the
// SAME directory (so the final step is a same-volume metadata rename, never a
// cross-device copy) then renames it over path. A concurrent reader — Claude
// Code re-reading settings.json — therefore always sees either the old complete
// file or the new complete file, never a torn one. os.Rename maps to
// MoveFileEx(MOVEFILE_REPLACE_EXISTING) on Windows, so it replaces an existing
// target there too; a leftover temp file from a failed write is removed.
func writeFileAtomic(path string, data []byte, perm os.FileMode) (err error) {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".ccmon-"+filepath.Base(path)+".*.tmp")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tmpName := tmp.Name()
	defer func() {
		if err != nil {
			_ = os.Remove(tmpName) // best-effort cleanup: never leave a partial temp behind
		}
	}()
	if _, err = tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("write temp file: %w", err)
	}
	if err = tmp.Close(); err != nil {
		return fmt.Errorf("close temp file: %w", err)
	}
	if err = os.Chmod(tmpName, perm); err != nil {
		return fmt.Errorf("chmod temp file: %w", err)
	}
	if err = os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("replace %s: %w", path, err)
	}
	return nil
}

// Install installs ccmon hooks into settingsPath for binPath. It is idempotent
// (no change → Changed=false, no backup), touches no non-ccmon entries, and on
// invalid JSON returns an error without modifying the file. On the first change
// to an existing file it writes a "<settings>.bak" backup.
func Install(settingsPath, binPath string) (InstallResult, error) {
	orig, err := readOrEmpty(settingsPath)
	if err != nil {
		return InstallResult{}, err
	}
	next, err := buildInstalled(orig, binPath)
	if err != nil {
		return InstallResult{}, err
	}
	if bytes.Equal(orig, next) {
		return InstallResult{Changed: false}, nil
	}
	res := InstallResult{Changed: true}
	origExists := true
	if _, statErr := os.Stat(settingsPath); os.IsNotExist(statErr) {
		origExists = false
	}
	bakPath := settingsPath + ".bak"
	if origExists {
		if _, statErr := os.Stat(bakPath); os.IsNotExist(statErr) {
			if err := os.WriteFile(bakPath, orig, 0o644); err != nil {
				return InstallResult{}, fmt.Errorf("write backup: %w", err)
			}
			res.BackupPath = bakPath
		}
	}
	if err := writeFileAtomic(settingsPath, next, 0o644); err != nil {
		return InstallResult{}, fmt.Errorf("write settings: %w", err)
	}
	return res, nil
}

// Uninstall removes every ccmon hook group from settingsPath, leaving all
// non-ccmon entries intact. If no ccmon group is present the file is left
// untouched and Changed=false.
func Uninstall(settingsPath string) (InstallResult, error) {
	orig, err := readOrEmpty(settingsPath)
	if err != nil {
		return InstallResult{}, err
	}
	top, err := parseTop(orig)
	if err != nil {
		return InstallResult{}, err
	}
	hooks, err := parseHooks(top)
	if err != nil {
		return InstallResult{}, err
	}
	removed := false
	for name, groups := range hooks {
		kept := make([]json.RawMessage, 0, len(groups))
		for _, g := range groups {
			if groupIsOurs(g) {
				removed = true
				continue
			}
			kept = append(kept, g)
		}
		if len(kept) == 0 {
			delete(hooks, name)
		} else {
			hooks[name] = kept
		}
	}
	if !removed {
		return InstallResult{Changed: false}, nil
	}
	next, err := encodeTop(top, hooks)
	if err != nil {
		return InstallResult{}, err
	}
	if err := writeFileAtomic(settingsPath, next, 0o644); err != nil {
		return InstallResult{}, fmt.Errorf("write settings: %w", err)
	}
	return InstallResult{Changed: true}, nil
}

// eventHasCurrentOurs reports whether groups contain a ccmon group with the
// given matcher whose command equals binPath (i.e. installed and up to date).
func eventHasCurrentOurs(groups []json.RawMessage, matcher, binPath string) bool {
	for _, raw := range groups {
		var g hookGroup
		if err := json.Unmarshal(raw, &g); err != nil {
			continue
		}
		if g.Matcher != matcher {
			continue
		}
		for _, h := range g.Hooks {
			if len(h.Args) > 0 && h.Args[0] == "emit" && h.Command == binPath {
				return true
			}
		}
	}
	return false
}

// HooksUpToDate reports whether settingsPath already contains a current ccmon
// hook entry (command == binPath) for every managed event. A missing file
// reports (false, nil); invalid JSON reports an error.
func HooksUpToDate(settingsPath, binPath string) (bool, error) {
	data, err := os.ReadFile(settingsPath)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, fmt.Errorf("read settings: %w", err)
	}
	top, err := parseTop(data)
	if err != nil {
		return false, err
	}
	hooks, err := parseHooks(top)
	if err != nil {
		return false, err
	}
	for _, spec := range managedEvents() {
		if !eventHasCurrentOurs(hooks[spec.name], spec.matcher, binPath) {
			return false, nil
		}
	}
	return true, nil
}

// Check is a single doctor health check result.
type Check struct {
	Name   string
	OK     bool
	Detail string
}

// DoctorInput carries every path Doctor needs; all are injected so Doctor is
// testable without touching the real home directory or the network stack
// beyond a localhost dial.
type DoctorInput struct {
	BinPath      string // path to the ccmon binary to verify
	SettingsPath string // ~/.claude/settings.json
	ClaudeDir    string // ~/.claude
	EventsDir    string // spool events directory
	ServeFile    string // serve.json path
}

// Doctor runs every install health check and returns them in Issue 005 Kapsam
// report order: binary, hooks installed, spool writable, claude directory,
// serve running, spool integrity. spoolWritableCheck runs before
// spoolIntegrityCheck so the events dir exists when integrity reads it.
func Doctor(in DoctorInput) []Check {
	return []Check{
		binaryCheck(in.BinPath),
		hooksCheck(in.SettingsPath, in.BinPath),
		spoolWritableCheck(in.EventsDir),
		claudeDirCheck(in.ClaudeDir),
		serveCheck(in.ServeFile),
		spoolIntegrityCheck(in.EventsDir),
	}
}

func claudeDirCheck(dir string) Check {
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return Check{Name: "claude directory", OK: false, Detail: dir + " not found"}
	}
	return Check{Name: "claude directory", OK: true, Detail: dir}
}

func binaryCheck(binPath string) Check {
	info, err := os.Stat(binPath)
	if err != nil {
		return Check{Name: "binary", OK: false, Detail: fmt.Sprintf("%s: %v", binPath, err)}
	}
	if info.IsDir() {
		return Check{Name: "binary", OK: false, Detail: binPath + " is a directory"}
	}
	return Check{Name: "binary", OK: true, Detail: binPath}
}

func hooksCheck(settingsPath, binPath string) Check {
	ok, err := HooksUpToDate(settingsPath, binPath)
	if err != nil {
		return Check{Name: "hooks installed", OK: false, Detail: err.Error()}
	}
	if !ok {
		return Check{Name: "hooks installed", OK: false, Detail: "run: ccmon install"}
	}
	return Check{Name: "hooks installed", OK: true, Detail: settingsPath}
}

func spoolWritableCheck(eventsDir string) Check {
	if err := os.MkdirAll(eventsDir, 0o755); err != nil {
		return Check{Name: "spool writable", OK: false, Detail: err.Error()}
	}
	probe := filepath.Join(eventsDir, ".ccmon-doctor-probe")
	if err := os.WriteFile(probe, []byte("x"), 0o644); err != nil {
		return Check{Name: "spool writable", OK: false, Detail: err.Error()}
	}
	_ = os.Remove(probe)
	return Check{Name: "spool writable", OK: true, Detail: eventsDir}
}

func spoolIntegrityCheck(eventsDir string) Check {
	// A blocking file at eventsDir must be reported as broken. store.ReadAll
	// delegates to os.ReadDir, whose error for "path exists but is not a
	// directory" is indistinguishable from IsNotExist on Windows (both surface
	// as ERROR_PATH_NOT_FOUND), so ReadAll silently reports zero events/zero
	// skipped in that case. Stat first so this check does not depend on that
	// OS-specific errno collision.
	if info, err := os.Stat(eventsDir); err == nil && !info.IsDir() {
		return Check{Name: "spool integrity", OK: false, Detail: eventsDir + " is not a directory"}
	}
	_, skipped, err := store.New(eventsDir).ReadAll()
	if err != nil {
		return Check{Name: "spool integrity", OK: false, Detail: err.Error()}
	}
	return Check{Name: "spool integrity", OK: true, Detail: fmt.Sprintf("%d corrupt line(s) skipped", skipped)}
}

func serveCheck(serveFile string) Check {
	data, err := os.ReadFile(serveFile)
	if err != nil {
		return Check{Name: "serve running", OK: false, Detail: "no serve.json (serve not running)"}
	}
	var info struct {
		Port int `json:"port"`
		PID  int `json:"pid"`
	}
	if err := json.Unmarshal(data, &info); err != nil || info.Port <= 0 {
		return Check{Name: "serve running", OK: false, Detail: "invalid serve.json"}
	}
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(info.Port))
	conn, err := net.DialTimeout("tcp", addr, 200*time.Millisecond)
	if err != nil {
		return Check{Name: "serve running", OK: false, Detail: fmt.Sprintf("serve.json present but port %d not reachable", info.Port)}
	}
	_ = conn.Close()
	return Check{Name: "serve running", OK: true, Detail: fmt.Sprintf("listening on 127.0.0.1:%d", info.Port)}
}
