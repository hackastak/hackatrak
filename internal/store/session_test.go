package store

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func sessionEvent(transcript, slug, subject string) Event {
	day := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	return Event{
		Kind:        KindSession,
		Hash:        SessionHash("claude-code", "s1", "2026-12-08", slug),
		RepoPath:    transcript,
		ProjectSlug: slug,
		OccurredAt:  day,
		Subject:     subject,
		Body:        "/repo/a.go",
		FileCount:   1,
		Tool:        "claude-code",
		Models:      "claude-opus-5-5",
		SessionID:   "s1",
		Bucket:      "Hackastak",
	}
}

func TestSessionHashIsStableAndDistinct(t *testing.T) {
	a := SessionHash("pi", "s1", "2026-12-08", "repo")
	if a != SessionHash("pi", "s1", "2026-12-08", "repo") {
		t.Fatal("SessionHash is not stable")
	}
	if a == SessionHash("pi", "s1", "2026-12-08", "other") || a == SessionHash("claude-code", "s1", "2026-12-08", "repo") {
		t.Fatal("SessionHash collides across fields")
	}
	if len(a) != 64 {
		t.Fatalf("SessionHash length = %d, want 64 hex chars", len(a))
	}
}

func TestReplaceSessionEventsUpdatesInPlace(t *testing.T) {
	db := openTestDB(t)
	const transcript = "/t/s1.jsonl"

	if err := db.ReplaceSessionEvents(transcript, []Event{sessionEvent(transcript, "repo", "first prompt")}); err != nil {
		t.Fatal(err)
	}
	grown := sessionEvent(transcript, "repo", "first prompt\nsecond prompt")
	grown.Models = "claude-opus-5-5,claude-haiku-5-5"
	if err := db.ReplaceSessionEvents(transcript, []Event{grown}); err != nil {
		t.Fatal(err)
	}

	got, err := db.EventsByRepo(transcript)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("rows = %d, want 1: %+v", len(got), got)
	}
	e := got[0]
	if e.Subject != grown.Subject || e.Models != grown.Models || e.Tool != "claude-code" || e.SessionID != "s1" || e.Bucket != "Hackastak" || e.Kind != KindSession {
		t.Fatalf("row = %+v", e)
	}
}

func TestReplaceSessionEventsDropsStaleProjects(t *testing.T) {
	db := openTestDB(t)
	const transcript = "/t/s1.jsonl"
	if err := db.ReplaceSessionEvents(transcript, []Event{sessionEvent(transcript, "ideas", "x")}); err != nil {
		t.Fatal(err)
	}
	if err := db.ReplaceSessionEvents(transcript, []Event{sessionEvent(transcript, "repo", "x")}); err != nil {
		t.Fatal(err)
	}
	got, err := db.EventsByRepo(transcript)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ProjectSlug != "repo" {
		t.Fatalf("rows = %+v, want only repo", got)
	}
}

func TestReplaceSessionEventsLeavesOtherRowsAlone(t *testing.T) {
	db := openTestDB(t)
	commit, err := db.InsertEvent(Event{Kind: KindCommit, Hash: "abc", RepoPath: "/t/s1.jsonl", OccurredAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	other := sessionEvent("/t/s2.jsonl", "repo", "other")
	other.Hash = SessionHash("pi", "s2", "2026-12-08", "repo")
	if err := db.ReplaceSessionEvents("/t/s2.jsonl", []Event{other}); err != nil {
		t.Fatal(err)
	}
	if err := db.ReplaceSessionEvents("/t/s1.jsonl", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := db.EventByHash(commit.Hash); err != nil {
		t.Errorf("commit row gone: %v", err)
	}
	if rows, _ := db.EventsByRepo("/t/s2.jsonl"); len(rows) != 1 {
		t.Errorf("other transcript rows = %d, want 1", len(rows))
	}
}

func TestReplaceSessionEventsValidatesAtomically(t *testing.T) {
	db := openTestDB(t)
	const transcript = "/t/s1.jsonl"
	if err := db.ReplaceSessionEvents(transcript, []Event{sessionEvent(transcript, "repo", "kept")}); err != nil {
		t.Fatal(err)
	}
	bad := sessionEvent(transcript, "repo", "x")
	bad.Hash = ""
	if err := db.ReplaceSessionEvents(transcript, []Event{bad}); err == nil {
		t.Fatal("ReplaceSessionEvents(no hash) error = nil")
	}
	wrongPath := sessionEvent("/t/other.jsonl", "repo", "x")
	if err := db.ReplaceSessionEvents(transcript, []Event{wrongPath}); err == nil {
		t.Fatal("ReplaceSessionEvents(other repo_path) error = nil")
	}
	got, _ := db.EventsByRepo(transcript)
	if len(got) != 1 || got[0].Subject != "kept" {
		t.Fatalf("rows after failed replace = %+v, want the original", got)
	}
}

func TestInsertEventRejectsSessionKind(t *testing.T) {
	db := openTestDB(t)
	if _, err := db.InsertEvent(sessionEvent("/t/s1.jsonl", "repo", "x")); err == nil {
		t.Fatal("InsertEvent(session) error = nil; sessions go through ReplaceSessionEvents")
	}
}

func TestOpenMigratesV1ToV2KeepingData(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hackatrak.db")
	raw, err := sql.Open("sqlite", sqliteDSN(path))
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		schemaV1SQL,
		"PRAGMA user_version = 1",
		`INSERT INTO events (kind, hash, repo_path, project_slug, occurred_at, subject)
		 VALUES ('commit', 'abc', '/repo', 'repo', '2026-12-01T10:00:00Z', 'feat: v1 row')`,
		`INSERT INTO sync_state (repo_path, cursor, updated_at) VALUES ('/repo', 'c1', '2026-12-01T10:00:00Z')`,
		`INSERT INTO day_presence (project_slug, day, worked, source) VALUES ('repo', '2026-12-01', 1, 'commit')`,
	} {
		if _, err := raw.Exec(stmt); err != nil {
			t.Fatalf("seed v1: %v", err)
		}
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}

	db, err := Open(path)
	if err != nil {
		t.Fatalf("Open(v1) error = %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	if v, err := db.SchemaVersion(); err != nil || v != schemaVersionLatest {
		t.Fatalf("SchemaVersion() = %d, %v; want %d", v, err, schemaVersionLatest)
	}
	got, err := db.EventByHash("abc")
	if err != nil {
		t.Fatal(err)
	}
	if got.Subject != "feat: v1 row" || got.Tool != "" || got.Models != "" || got.SessionID != "" || got.Bucket != "" {
		t.Fatalf("migrated row = %+v", got)
	}
	if state, err := db.SyncState("/repo"); err != nil || state.Cursor != "c1" {
		t.Fatalf("SyncState = %+v, %v", state, err)
	}
	if _, err := db.DayPresence("repo", "2026-12-01"); err != nil {
		t.Fatalf("DayPresence: %v", err)
	}
	if err := db.ReplaceSessionEvents("/t/s1.jsonl", []Event{sessionEvent("/t/s1.jsonl", "repo", "x")}); err != nil {
		t.Fatalf("session write after migration: %v", err)
	}
	if _, err := db.EventByHash("nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("EventByHash(missing) = %v", err)
	}
}

func TestEventsByKindReturnsOnlyThatKind(t *testing.T) {
	db := openTestDB(t)
	if _, err := db.InsertEvent(Event{Kind: KindCommit, Hash: "abc", RepoPath: "/r", OccurredAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := db.ReplaceSessionEvents("/t/s1.jsonl", []Event{sessionEvent("/t/s1.jsonl", "repo", "x")}); err != nil {
		t.Fatal(err)
	}
	got, err := db.EventsByKind(KindSession)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Kind != KindSession {
		t.Fatalf("EventsByKind(session) = %+v", got)
	}
}

func TestDayPresenceAcceptsSessionSource(t *testing.T) {
	db := openTestDB(t)
	if _, err := db.UpsertDayPresence(DayPresence{ProjectSlug: "repo", Day: "2026-12-08", Worked: true, Source: PresenceSession}); err != nil {
		t.Fatalf("UpsertDayPresence(session) error = %v", err)
	}
}

func TestSessionFieldDecoders(t *testing.T) {
	e := Event{Subject: "first\n\nsecond", Body: "/r/a.go\n/r/b.go", Models: "m1, m2"}
	if got := e.SessionPrompts(); len(got) != 2 || got[0] != "first" || got[1] != "second" {
		t.Errorf("SessionPrompts() = %q", got)
	}
	if got := e.SessionEdited(); len(got) != 2 || got[1] != "/r/b.go" {
		t.Errorf("SessionEdited() = %q", got)
	}
	if got := e.SessionModels(); len(got) != 2 || got[1] != "m2" {
		t.Errorf("SessionModels() = %q", got)
	}
	if got := (Event{}).SessionModels(); got == nil || len(got) != 0 {
		t.Errorf("empty SessionModels() = %#v, want empty non-nil", got)
	}
}

func TestSessionEventsBySlug(t *testing.T) {
	db := openTestDB(t)
	a := sessionEvent("/t/s1.jsonl", "repo", "x")
	b := sessionEvent("/t/s1.jsonl", "other", "y")
	if err := db.ReplaceSessionEvents("/t/s1.jsonl", []Event{a, b}); err != nil {
		t.Fatal(err)
	}
	got, err := db.SessionEventsBySlug("repo")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ProjectSlug != "repo" {
		t.Fatalf("SessionEventsBySlug(repo) = %+v", got)
	}
	if _, err := db.SessionEventsBySlug(""); err == nil {
		t.Fatal("SessionEventsBySlug(\"\") error = nil")
	}
}
