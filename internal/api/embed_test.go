package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/BahtiyarB/ccmon/internal/api"
	"github.com/BahtiyarB/ccmon/internal/paths"
	"github.com/BahtiyarB/ccmon/internal/store"
)

// S4: `ccmon serve` serves the embedded panel at the site root and exposes
// its static assets on the same origin.
//
// Server.Run blocks for the life of the server (it only returns after ctx is
// cancelled and shutdown completes), so it must run in a goroutine here; the
// port is learned by polling serve.json, same as Run's other lifecycle tests.
func TestServeEmbeddedPanel(t *testing.T) {
	t.Setenv("CCMON_DIR", t.TempDir())
	st := store.New(t.TempDir())
	srv := api.NewServer(st, nil)

	ctx, cancel := context.WithCancel(context.Background())
	runDone := make(chan error, 1)
	go func() {
		_, err := srv.Run(ctx, 0)
		runDone <- err
	}()
	t.Cleanup(func() {
		cancel()
		if err := <-runDone; err != nil {
			t.Errorf("Run: %v", err)
		}
	})

	port := waitForServePort(t)
	base := fmt.Sprintf("http://127.0.0.1:%d", port)

	cases := []struct {
		path        string
		wantStatus  int
		wantBodySub string // substring expected in body ("" = skip body check)
		wantCTSub   string // substring expected in Content-Type ("" = skip check)
	}{
		{"/", http.StatusOK, `id="app"`, "text/html"},
		{"/app.js", http.StatusOK, "", "javascript"},
		{"/style.css", http.StatusOK, "", "css"},
		{"/does-not-exist", http.StatusNotFound, "", ""},
	}
	for _, tc := range cases {
		resp, err := http.Get(base + tc.path)
		if err != nil {
			t.Fatalf("GET %s: %v", tc.path, err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()

		if resp.StatusCode != tc.wantStatus {
			t.Errorf("GET %s: status = %d, want %d", tc.path, resp.StatusCode, tc.wantStatus)
		}
		if tc.wantCTSub != "" {
			if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, tc.wantCTSub) {
				t.Errorf("GET %s: Content-Type = %q, want substring %q", tc.path, ct, tc.wantCTSub)
			}
		}
		if tc.wantBodySub != "" && !strings.Contains(string(body), tc.wantBodySub) {
			t.Errorf("GET %s: body missing %q", tc.path, tc.wantBodySub)
		}
	}
}

// waitForServePort polls serve.json (written by Server.Run once its listener
// is bound) until a port appears, failing the test if it never does.
func waitForServePort(t *testing.T) int {
	t.Helper()
	path, err := paths.ServeFile()
	if err != nil {
		t.Fatalf("serve file: %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if data, err := os.ReadFile(path); err == nil {
			var info api.ServeInfo
			if json.Unmarshal(data, &info) == nil && info.Port > 0 {
				return info.Port
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("serve.json did not appear with a port in time")
	return 0
}
