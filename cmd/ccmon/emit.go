package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/BahtiyarB/ccmon/internal/paths"
	"github.com/BahtiyarB/ccmon/internal/source/claudecode"
	"github.com/BahtiyarB/ccmon/internal/store"
)

// runEmit reads a Claude Code hook payload from stdin, appends the parsed
// generic event to the spool, and best-effort nudges a running serve. It never
// fails the calling hook: every path returns exit code 0.
func runEmit(stdin io.Reader, now time.Time) int {
	// NFR1: exit 0 under every condition, including unexpected panics; not
	// reachable through public seams today, guarded as insurance.
	defer func() {
		if r := recover(); r != nil {
			logEmit(fmt.Sprintf("panic recovered: %v", r))
		}
	}()
	data, err := io.ReadAll(stdin)
	if err != nil {
		logEmit(fmt.Sprintf("read stdin: %v", err))
		return 0
	}
	e, ok := claudecode.ParseHookInput(data, now)
	if !ok {
		return 0 // unrecognized/irrelevant payload: silently skip
	}
	dir, err := paths.EventsDir()
	if err != nil {
		logEmit(fmt.Sprintf("events dir: %v", err))
		return 0
	}
	if err := store.New(dir).Append(e); err != nil {
		logEmit(fmt.Sprintf("append: %v", err))
		return 0
	}
	nudge()
	return 0
}

// nudge posts to a running serve instance if serve.json exists. All errors are
// swallowed; the request has a 100ms timeout so emit stays within budget.
func nudge() {
	f, err := paths.ServeFile()
	if err != nil {
		return
	}
	data, err := os.ReadFile(f)
	if err != nil {
		return // no serve.json => no nudge
	}
	var info struct {
		Port int `json:"port"`
		PID  int `json:"pid"`
	}
	if err := json.Unmarshal(data, &info); err != nil || info.Port == 0 {
		return
	}
	client := &http.Client{Timeout: 100 * time.Millisecond}
	target := fmt.Sprintf("http://127.0.0.1:%d/api/nudge", info.Port)
	req, err := http.NewRequest(http.MethodPost, target, nil)
	if err != nil {
		return
	}
	resp, err := client.Do(req)
	if err != nil {
		return // unreachable nudge => swallow
	}
	_ = resp.Body.Close()
}

// logEmit writes a single ccmon-prefixed line to stderr.
func logEmit(msg string) {
	fmt.Fprintln(os.Stderr, "ccmon: "+msg)
}
