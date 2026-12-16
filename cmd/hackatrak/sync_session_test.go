package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hackastak/hackatrak/internal/store"
	"github.com/hackastak/hackatrak/internal/vault"
)

// sessionSyncFixture is a writer home with one repo and a Claude Code
// transcript directory under the default ~/.claude/projects.
type sessionSyncFixture struct {
	home, vault, repo, transcript string
}

func newSessionSyncFixture(t *testing.T) sessionSyncFixture {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	f := sessionSyncFixture{
		home:       home,
		vault:      filepath.Join(home, "vault"),
		repo:       filepath.Join(home, "Developer", "demo"),
		transcript: filepath.Join(home, ".claude", "projects", "-demo", "c-1.jsonl"),
	}
	if err := os.MkdirAll(f.repo, 0o755); err != nil {
		t.Fatal(err)
	}
	copyWeeklyTemplate(t, f.vault)
	gitCmd(t, f.repo, "init", "-b", "main")
	writeWriterConfig(t, home, f.vault, filepath.Join(home, "Developer"))
	return f
}

// writeSession writes a one-prompt Claude Code session in the repo that
// edits a file which does not exist on disk, so no file touch is recorded.
func (f sessionSyncFixture) writeSession(t *testing.T, prompt string) {
	t.Helper()
	at := commitOnToday(-time.Minute).UTC().Format(time.RFC3339)
	edited := filepath.Join(f.repo, "plan.go")
	lines := []string{
		fmt.Sprintf(`{"type":"user","sessionId":"c-1","timestamp":%q,"cwd":%q,"gitBranch":"main","message":{"role":"user","content":%q}}`, at, f.repo, prompt),
		fmt.Sprintf(`{"type":"assistant","sessionId":"c-1","timestamp":%q,"cwd":%q,"gitBranch":"main","message":{"role":"assistant","model":"claude-opus-5-5","content":[{"type":"tool_use","name":"Write","input":{"file_path":%q}}]}}`, at, f.repo, edited),
	}
	if err := os.MkdirAll(filepath.Dir(f.transcript), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.transcript, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (f sessionSyncFixture) presence(t *testing.T) store.DayPresence {
	t.Helper()
	db, err := store.Open(defaultDB(f.home))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	row, err := db.DayPresence("demo", time.Now().Format("2006-01-02"))
	if err != nil {
		t.Fatalf("DayPresence(demo, today): %v", err)
	}
	return row
}

func TestSyncSessionOnlyDay(t *testing.T) {
	f := newSessionSyncFixture(t)
	f.writeSession(t, "Plan the session tracker")

	out, err := execute(t, "sync")
	if err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
	if !strings.Contains(out, "sync: recorded 1 session rows from 1 transcripts") {
		t.Errorf("output = %q, want the session count", out)
	}
	if row := f.presence(t); row.Source != store.PresenceSession {
		t.Errorf("presence source = %q, want session", row.Source)
	}
	notePath, err := vault.NotePath(f.vault, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	section := weekdaySection(t, readNote(t, notePath), "Hackastak", time.Now().Weekday().String())
	if !strings.Contains(section, "- [[demo]]: plan the session tracker <!-- ht:demo -->") {
		t.Errorf("section = %q, want the session's prompt bullet", section)
	}

	again, err := execute(t, "sync")
	if err != nil {
		t.Fatalf("second sync: %v\n%s", err, again)
	}
	if strings.Contains(again, "session rows") {
		t.Errorf("second sync re-read an unchanged transcript: %q", again)
	}
}

func TestSyncSessionAndCommitDay(t *testing.T) {
	f := newSessionSyncFixture(t)
	gitCommitAt(t, f.repo, commitOnToday(-2*time.Minute), "me@example.com", "Me", "wire the tracker")
	f.writeSession(t, "Plan the wiring")

	out, err := execute(t, "sync")
	if err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
	row := f.presence(t)
	if row.Source != store.PresenceSession {
		t.Errorf("presence source = %q, want session", row.Source)
	}
	if len(row.CommitHashes) != 1 {
		t.Errorf("commit hashes = %v, want the commit kept", row.CommitHashes)
	}
	notePath, err := vault.NotePath(f.vault, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	note := readNote(t, notePath)
	if strings.Count(note, "<!-- ht:demo -->") != 1 || !strings.Contains(note, "- [[demo]]: wire the tracker <!-- ht:demo -->") {
		t.Errorf("note = %q, want one demo bullet from the commit", note)
	}
}

func TestSyncDryRunDoesNotIngestSessions(t *testing.T) {
	f := newSessionSyncFixture(t)
	f.writeSession(t, "Plan the session tracker")

	if out, err := execute(t, "sync", "--dry-run"); err != nil {
		t.Fatalf("sync --dry-run: %v\n%s", err, out)
	}
	db, err := store.Open(defaultDB(f.home))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.EventsByKind(store.KindSession)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 0 {
		t.Fatalf("session rows after dry-run = %d, want 0", len(rows))
	}
}

func TestSyncSessionSecretNeverReachesNote(t *testing.T) {
	f := newSessionSyncFixture(t)
	const secret = "sk-proj-0123456789abcdefghijKLMN"
	f.writeSession(t, "Please rotate "+secret+" in the deploy config")

	if out, err := execute(t, "sync"); err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
	notePath, err := vault.NotePath(f.vault, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	note := readNote(t, notePath)
	if strings.Contains(note, secret) {
		t.Fatalf("secret reached the weekly note:\n%s", note)
	}
	if !strings.Contains(note, "- [[demo]]: rotate [redacted] in the deploy config <!-- ht:demo -->") {
		t.Errorf("note = %q, want the redacted prompt bullet", note)
	}

	out, err := execute(t, "today", "--json")
	if err != nil {
		t.Fatalf("today --json: %v\n%s", err, out)
	}
	if strings.Contains(out, secret) || !strings.Contains(out, `"work": "rotate [redacted] in the deploy config"`) {
		t.Errorf("today --json = %s, want the same redacted line", out)
	}
	if !strings.Contains(out, `"source": "session"`) {
		t.Errorf("today --json = %s, want source session", out)
	}
}

func TestSyncDryRunListsSessionDaysWithTheRule(t *testing.T) {
	f := newSessionSyncFixture(t)
	f.writeSession(t, "Plan the session tracker")

	out, err := execute(t, "sync", "--dry-run")
	if err != nil {
		t.Fatalf("sync --dry-run: %v\n%s", err, out)
	}
	want := "demo session claude " + time.Now().Format("2006-01-02") + " edit\n"
	if !strings.Contains(out, want) {
		t.Errorf("output = %q, want the line %q", out, want)
	}
	if strings.Contains(out, "Plan the session tracker") {
		t.Errorf("dry-run printed a prompt: %q", out)
	}
}

func TestSyncDryRunLogsAMissingSessionDir(t *testing.T) {
	f := newSessionSyncFixture(t)
	missing := filepath.Join(f.home, "elsewhere", "claude")
	writeConfigBody(t, f.home, writerConfigBody(f.vault, filepath.Join(f.home, "Developer"))+
		"\n[sessions]\nclaude_dir = "+quote(missing)+"\n")
	out, err := execute(t, "sync", "--dry-run")
	if err != nil {
		t.Fatalf("sync --dry-run: %v\n%s", err, out)
	}
	if want := "sessions: skip " + missing + ": not found\n"; !strings.Contains(out, want) {
		t.Errorf("output = %q, want the line %q", out, want)
	}
	if strings.Contains(out, ".pi") {
		t.Errorf("output = %q, want the unset, missing pi_dir to stay silent", out)
	}
}

func TestSyncDryRunListsRepeatSessionsOnce(t *testing.T) {
	f := newSessionSyncFixture(t)
	f.writeSession(t, "Plan the session tracker")
	data, err := os.ReadFile(f.transcript)
	if err != nil {
		t.Fatal(err)
	}
	second := filepath.Join(filepath.Dir(f.transcript), "c-2.jsonl")
	if err := os.WriteFile(second, []byte(strings.ReplaceAll(string(data), "c-1", "c-2")), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := execute(t, "sync", "--dry-run")
	if err != nil {
		t.Fatalf("sync --dry-run: %v\n%s", err, out)
	}
	line := "demo session claude " + time.Now().Format("2006-01-02") + " edit\n"
	if got := strings.Count(out, line); got != 1 {
		t.Errorf("output = %q, want %q exactly once, got %d", out, line, got)
	}
}
