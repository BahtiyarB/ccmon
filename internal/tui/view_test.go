package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/BahtiyarB/ccmon/internal/engine"
)

func TestFmtElapsedSubSecond(t *testing.T) {
	cases := []struct {
		d    time.Duration
		want string
	}{
		{0, "<1s"},
		{-5 * time.Second, "<1s"},
		{500 * time.Millisecond, "<1s"},
		{999 * time.Millisecond, "<1s"},
		{time.Second, "1s"},
		{90 * time.Second, "1m30s"},
		{2*time.Hour + 3*time.Minute, "2h03m"},
	}
	for _, c := range cases {
		if got := fmtElapsed(c.d); got != c.want {
			t.Errorf("fmtElapsed(%v) = %q, want %q", c.d, got, c.want)
		}
	}
}

func TestGroupHeaderTitleAndFallback(t *testing.T) {
	// With a title: "▾ <title> · <project leaf>".
	titled := engine.Session{ID: "sess-1", Title: "My session", Project: `D:\proj\alpha`}
	if got, want := groupHeader(titled), "▾ My session · alpha"; got != want {
		t.Errorf("groupHeader(titled) = %q, want %q", got, want)
	}

	// No title: never a bare id — project leaf plus a short (8-char) id.
	noTitle := engine.Session{ID: "sess-abcdef123456789", Project: `D:\proj\beta`}
	if got, want := groupHeader(noTitle), "▾ beta sess-abc"; got != want {
		t.Errorf("groupHeader(noTitle) = %q, want %q", got, want)
	}

	// No title and no project: literal "session" + short id, never the raw id.
	bare := engine.Session{ID: "0123456789abcdef"}
	if got, want := groupHeader(bare), "▾ session 01234567"; got != want {
		t.Errorf("groupHeader(bare) = %q, want %q", got, want)
	}
}

func TestSessionPrimaryLabelClampsAndFallsBack(t *testing.T) {
	long := strings.Repeat("x", 60)
	s := engine.Session{ID: "sess-1", Title: long}
	if got := sessionPrimaryLabel(s); len([]rune(got)) != 48 {
		t.Errorf("sessionPrimaryLabel len = %d runes, want 48 (clamped)", len([]rune(got)))
	}

	noTitle := engine.Session{ID: "abcdefghijklmnop", Project: `D:\proj\gamma`}
	if got, want := sessionPrimaryLabel(noTitle), "gamma abcdefgh"; got != want {
		t.Errorf("sessionPrimaryLabel(noTitle) = %q, want %q", got, want)
	}
}
