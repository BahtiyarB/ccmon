package event_test

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/BahtiyarB/ccmon/internal/event"
)

func TestMarshalUnmarshalRoundTrip(t *testing.T) {
	ts := time.Date(2026, 7, 17, 12, 0, 0, 0, time.UTC)
	orig := event.Event{
		V:         1,
		TS:        ts,
		Harness:   "claude-code",
		SessionID: "abc",
		Project:   `D:\AI\Projects\X`,
		Kind:      event.KindTaskStarted,
		Task: &event.TaskRef{
			ID:        "t1",
			Type:      event.TaskSubagent,
			Title:     "docs deep-dive",
			OutputRef: `C:\out\t1.output`,
		},
		Raw: json.RawMessage(`{"agent_type":"docs"}`),
	}

	line, err := event.Marshal(orig)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	if bytes.Contains(line, []byte{'\n'}) {
		t.Fatalf("Marshal output must not contain a newline, got %q", line)
	}

	got, err := event.Unmarshal(line)
	if err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if !got.TS.Equal(orig.TS) {
		t.Errorf("TS: got %v, want %v", got.TS, orig.TS)
	}
	if got.V != orig.V || got.Harness != orig.Harness || got.SessionID != orig.SessionID ||
		got.Project != orig.Project || got.Kind != orig.Kind {
		t.Errorf("scalar mismatch: got %+v, want %+v", got, orig)
	}
	if got.Task == nil {
		t.Fatalf("Task is nil after round-trip")
	}
	if got.Task.ID != orig.Task.ID || got.Task.Type != orig.Task.Type ||
		got.Task.Title != orig.Task.Title || got.Task.OutputRef != orig.Task.OutputRef {
		t.Errorf("Task mismatch: got %+v, want %+v", got.Task, orig.Task)
	}
	var gotRaw, wantRaw map[string]any
	if err := json.Unmarshal(got.Raw, &gotRaw); err != nil {
		t.Fatalf("got.Raw not valid JSON: %v", err)
	}
	if err := json.Unmarshal(orig.Raw, &wantRaw); err != nil {
		t.Fatalf("orig.Raw not valid JSON: %v", err)
	}
	if !reflect.DeepEqual(gotRaw, wantRaw) {
		t.Errorf("Raw not preserved: got %v, want %v", gotRaw, wantRaw)
	}
}

func TestUnmarshalIgnoresUnknownFields(t *testing.T) {
	line := []byte(`{"v":1,"ts":"2026-07-17T12:00:00Z","harness":"claude-code","session_id":"abc","kind":"turn_ended","future_field":{"nested":true},"another":42}`)
	got, err := event.Unmarshal(line)
	if err != nil {
		t.Fatalf("Unmarshal must ignore unknown fields, got error: %v", err)
	}
	if got.Kind != event.KindTurnEnded {
		t.Errorf("Kind: got %q, want %q", got.Kind, event.KindTurnEnded)
	}
	if got.SessionID != "abc" {
		t.Errorf("SessionID: got %q, want %q", got.SessionID, "abc")
	}
}
