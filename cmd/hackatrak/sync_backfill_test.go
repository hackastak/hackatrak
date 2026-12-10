package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hackastak/hackatrak/internal/vault"
)

// writeSessionsOn writes one Claude Code transcript per prompt, all on day.
func (f sessionSyncFixture) writeSessionsOn(t *testing.T, day time.Time, prompts ...string) {
	t.Helper()
	for i, prompt := range prompts {
		at := time.Date(day.Year(), day.Month(), day.Day(), 10, i, 0, 0, day.Location()).UTC().Format(time.RFC3339)
		id := fmt.Sprintf("c-%d", i)
		edited := filepath.Join(f.repo, "plan.go")
		lines := []string{
			fmt.Sprintf(`{"type":"user","sessionId":%q,"timestamp":%q,"cwd":%q,"gitBranch":"main","message":{"role":"user","content":%q}}`, id, at, f.repo, prompt),
			fmt.Sprintf(`{"type":"assistant","sessionId":%q,"timestamp":%q,"cwd":%q,"gitBranch":"main","message":{"role":"assistant","model":"claude-opus-5-5","content":[{"type":"tool_use","name":"Write","input":{"file_path":%q}}]}}`, id, at, f.repo, edited),
		}
		path := filepath.Join(filepath.Dir(f.transcript), id+".jsonl")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSyncDateBackfillsAPastDayFromStoredEvents(t *testing.T) {
	f := newSessionSyncFixture(t)
	past := time.Now().AddDate(0, 0, -2)
	f.writeSessionsOn(t, past, "Store session events", "Add the resolver", "Tidy the parser")

	if out, err := execute(t, "sync"); err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
	notePath, err := vault.NotePath(f.vault, past)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(notePath); err == nil && strings.Contains(readNote(t, notePath), "<!-- ht:demo -->") {
		t.Fatal("a plain sync wrote a past day")
	}

	out, err := execute(t, "sync", "--date", past.Format("2006-01-02"))
	if err != nil {
		t.Fatalf("backfill: %v\n%s", err, out)
	}
	if !strings.Contains(out, "sync: wrote 1 bullet for ") {
		t.Errorf("output = %q, want one bullet written", out)
	}
	section := weekdaySection(t, readNote(t, notePath), "Hackastak", past.Weekday().String())
	for _, want := range []string{
		"- [[demo]]: store session events <!-- ht:demo -->",
		"\t- add the resolver <!-- ht-detail:demo -->",
		"\t- tidy the parser <!-- ht-detail:demo -->",
	} {
		if !strings.Contains(section, want) {
			t.Errorf("section missing %q:\n%s", want, section)
		}
	}

	again, err := execute(t, "sync", "--date", past.Format("2006-01-02"))
	if err != nil {
		t.Fatalf("second backfill: %v\n%s", err, again)
	}
	if after := weekdaySection(t, readNote(t, notePath), "Hackastak", past.Weekday().String()); after != section {
		t.Errorf("backfill is not idempotent:\n%s\nvs\n%s", after, section)
	}
}
