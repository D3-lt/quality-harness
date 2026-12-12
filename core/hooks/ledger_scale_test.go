package hooks

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSessionVetoReadsEveryRow(t *testing.T) {
	t.Setenv("QUALITY_HARNESS_STATE_DIR", t.TempDir())
	dir := t.TempDir()
	file := filepath.Join(stateDir(dir), "sessions", "one.jsonl")
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	prefix := strings.Repeat(`{"event":"file.written","observable":true}`+"\n", 1000)
	for _, tc := range []struct {
		line string
		veto bool
	}{
		{`{"event":"file.written","observable":true}`, false},
		{`{"event":"file.written","observable":"false"}`, false},
		{`{"event":"file.written","observable":true`, true},
		{`{"event":"file.written","observable":false}`, true},
		{`{"event":"file.\u0077ritten","obser\u0076able":false}`, true},
		{`{"event":"file.written","observable":false,"observable":true}`, false},
	} {
		if err := os.WriteFile(file, []byte(prefix+tc.line+"\r\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if got := unseenWriteSince(dir, "checksSeen", 100, nowMs()); got != tc.veto {
			t.Errorf("%s veto=%v, want %v", tc.line, got, tc.veto)
		}
	}
}

func BenchmarkDailyLedger(b *testing.B) {
	b.Setenv("QUALITY_HARNESS_STATE_DIR", b.TempDir())
	dir := b.TempDir()
	state := stateDir(dir)
	sessions := filepath.Join(state, "sessions")
	if err := os.MkdirAll(sessions, 0700); err != nil {
		b.Fatal(err)
	}
	var ledger, events strings.Builder
	date := isoTime(time.Now())
	for i := range 2000 {
		obs := O("ok", true, "tree", fmt.Sprintf("%040d", i), "index", "0000000000000000000000000000000000000000", "head", "0000000000000000000000000000000000000000", "at", date)
		ledger.WriteString(stringify(O("id", randomUUID(), "command", "project check", "git", true, "origin", "declared", "before", obs, "after", obs, "verdict", "pass", "exit", 0, "signal", nil, "elapsed", 120)) + "\n")
	}
	for i := range 1000 {
		events.WriteString(stringify(O("event", "file.written", "at", date, "path", filepath.Join(dir, fmt.Sprintf("src/%d.go", i)), "observable", true, "checksSeen", 1000, "fastSeen", 500)) + "\n")
	}
	if err := os.WriteFile(filepath.Join(state, "checks.jsonl"), []byte(ledger.String()), 0600); err != nil {
		b.Fatal(err)
	}
	for i := range 20 {
		if err := os.WriteFile(filepath.Join(sessions, fmt.Sprintf("s%d.jsonl", i)), []byte(events.String()), 0600); err != nil {
			b.Fatal(err)
		}
	}
	b.Run("reuse", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			p := ledgerPass(dir, "checks.jsonl", "checksSeen", func(r *Obj) bool { return strict(r.Get("command"), "project check") }, dir)
			if p == nil || p.count != 2000 {
				b.Fatal(p)
			}
		}
	})
	b.Run("count", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if !strict(ledgerRecordCount(dir, "checks.jsonl"), float64(2000)) {
				b.Fatal("count mismatch")
			}
		}
	})
	b.Run("veto", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if unseenWriteSince(dir, "checksSeen", 2000, nowMs()) {
				b.Fatal("veto unexpected")
			}
		}
	})
}
