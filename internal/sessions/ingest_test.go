package sessions

import (
	"bytes"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/hackastak/hackatrak/internal/config"
	"github.com/hackastak/hackatrak/internal/store"
)

type ingestFixture struct {
	resolveFixture
	db        *store.DB
	claudeDir string
	piDir     string
	cfg       config.Config
	logs      *bytes.Buffer
}

func newIngestFixture(t *testing.T) ingestFixture {
	t.Helper()
	f := ingestFixture{resolveFixture: newResolveFixture(t), logs: &bytes.Buffer{}}
	f.claudeDir = filepath.Join(f.home, ".claude", "projects")
	f.piDir = filepath.Join(f.home, ".pi", "agent", "sessions")
	f.cfg = f.config()
	f.cfg.Sessions.ClaudeDir = f.claudeDir
	f.cfg.Sessions.PiDir = f.piDir
	db, err := store.Open(filepath.Join(t.TempDir(), "hackatrak.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	f.db = db
	return f
}

func (f ingestFixture) ingest(t *testing.T) IngestResult {
	t.Helper()
	got, err := Ingest(f.db, f.resolver(f.cfg), f.cfg.Sessions, time.UTC, log.New(f.logs, "", 0))
	if err != nil {
		t.Fatalf("Ingest() error = %v", err)
	}
	return got
}

func claudeUser(at, cwd, text string) string {
	return fmt.Sprintf(`{"type":"user","sessionId":"c-1","timestamp":%q,"cwd":%q,"gitBranch":"main","message":{"role":"user","content":%q}}`, at, cwd, text)
}

func claudeEdit(at, cwd, path string) string {
	return fmt.Sprintf(`{"type":"assistant","sessionId":"c-1","timestamp":%q,"cwd":%q,"gitBranch":"main","message":{"role":"assistant","model":"claude-opus-5-5","content":[{"type":"tool_use","name":"Edit","input":{"file_path":%q}}]}}`, at, cwd, path)
}

// writeTranscript writes lines and bumps the mtime so a rewrite within the
// filesystem's clock resolution still counts as a change.
func writeTranscript(t *testing.T, path string, mtime time.Time, lines ...string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, mtime, mtime); err != nil {
		t.Fatal(err)
	}
}

func TestIngestGrowingTranscriptUpdatesRow(t *testing.T) {
	f := newIngestFixture(t)
	path := filepath.Join(f.claudeDir, "-repo-a", "c-1.jsonl")
	t0 := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	first := []string{
		claudeUser("2026-12-08T10:00:00Z", f.repoA, "Add the resolver"),
		claudeEdit("2026-12-08T10:01:00Z", f.repoA, filepath.Join(f.repoA, "a.go")),
	}
	writeTranscript(t, path, t0, first...)

	if got := f.ingest(t); got.Read != 1 || got.Events != 1 {
		t.Fatalf("first Ingest() = %+v", got)
	}
	if got := f.ingest(t); got.Read != 0 || got.Unchanged != 1 {
		t.Fatalf("unchanged Ingest() = %+v, want the transcript skipped", got)
	}

	grown := append(append([]string{}, first...),
		claudeUser("2026-12-08T11:00:00Z", f.repoA, "Now store it"),
		claudeEdit("2026-12-08T11:01:00Z", f.repoA, filepath.Join(f.repoA, "b.go")),
	)
	writeTranscript(t, path, t0.Add(time.Minute), grown...)
	if got := f.ingest(t); got.Read != 1 || got.Events != 1 {
		t.Fatalf("grown Ingest() = %+v", got)
	}

	rows, err := f.db.EventsByRepo(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1: %+v", len(rows), rows)
	}
	e := rows[0]
	wantBody := filepath.Join(f.repoA, "a.go") + "\n" + filepath.Join(f.repoA, "b.go")
	switch {
	case e.Kind != store.KindSession, e.ProjectSlug != "repo-a", e.Bucket != "Hackastak":
		t.Errorf("identity = %+v", e)
	case e.Subject != "Add the resolver\nNow store it":
		t.Errorf("Subject = %q", e.Subject)
	case e.Body != wantBody || e.FileCount != 2:
		t.Errorf("Body = %q FileCount = %d", e.Body, e.FileCount)
	case e.Tool != "claude-code" || e.SessionID != "c-1" || e.Models != "claude-opus-5-5" || e.Branch != "main":
		t.Errorf("session fields = %+v", e)
	case e.Hash != store.SessionHash("claude-code", "c-1", "2026-12-08", "repo-a"):
		t.Errorf("Hash = %q", e.Hash)
	case !e.OccurredAt.Equal(time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)):
		t.Errorf("OccurredAt = %s, want the start of the day", e.OccurredAt)
	}
}

func TestIngestShrunkTranscriptIsReReadIdempotently(t *testing.T) {
	f := newIngestFixture(t)
	path := filepath.Join(f.claudeDir, "-home", "c-1.jsonl")
	t0 := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	writeTranscript(t, path, t0,
		claudeUser("2026-12-08T10:00:00Z", f.home, "brainstorm session tracking"),
		claudeEdit("2026-12-08T10:01:00Z", f.home, filepath.Join(f.repoB, "b.go")),
	)
	f.ingest(t)

	// Rewritten shorter, with an older mtime: the repo edit is gone, so the
	// session-day now falls back to ideas and the repo-b row must not linger.
	writeTranscript(t, path, t0.Add(-time.Hour),
		claudeUser("2026-12-08T10:00:00Z", f.home, "brainstorm session tracking"),
	)
	for i := 0; i < 2; i++ {
		f.ingest(t)
		rows, err := f.db.EventsByRepo(path)
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != 1 || rows[0].ProjectSlug != "ideas" || rows[0].FileCount != 0 {
			t.Fatalf("pass %d rows = %+v, want one ideas row", i, rows)
		}
	}
}

func TestIngestPiTranscript(t *testing.T) {
	f := newIngestFixture(t)
	path := filepath.Join(f.piDir, "--repo-b--", "p.jsonl")
	writeTranscript(t, path, time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC),
		fmt.Sprintf(`{"type":"session","id":"p-1","timestamp":"2026-12-08T09:00:00Z","cwd":%q}`, f.repoB),
		`{"type":"message","timestamp":"2026-12-08T09:01:00Z","message":{"role":"user","content":"tidy the parser"}}`,
		`{"type":"message","timestamp":"2026-12-08T09:02:00Z","message":{"role":"assistant","provider":"xai","model":"grok-5","content":[{"type":"text","text":"ok"}]}}`,
	)
	if got := f.ingest(t); got.Events != 1 {
		t.Fatalf("Ingest() = %+v", got)
	}
	rows, _ := f.db.EventsByRepo(path)
	if len(rows) != 1 || rows[0].Tool != "pi" || rows[0].SessionID != "p-1" || rows[0].ProjectSlug != "repo-b" || rows[0].Models != "xai/grok-5" {
		t.Fatalf("rows = %+v", rows)
	}
}

func TestIngestSkipsSubagentsAndNonTranscripts(t *testing.T) {
	f := newIngestFixture(t)
	when := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	line := claudeUser("2026-12-08T10:00:00Z", f.repoA, "x")
	writeTranscript(t, filepath.Join(f.claudeDir, "-repo-a", "c-1", "subagents", "agent-1.jsonl"), when, line)
	writeTranscript(t, filepath.Join(f.claudeDir, "-repo-a", "notes.txt"), when, line)
	if got := f.ingest(t); got.Read != 0 || got.Events != 0 {
		t.Fatalf("Ingest() = %+v, want nothing read", got)
	}
}

func TestIngestMissingDirsAreSkipped(t *testing.T) {
	f := newIngestFixture(t)
	f.cfg.Sessions.ClaudeDir = filepath.Join(f.home, "nope")
	f.cfg.Sessions.PiDir = ""
	if got := f.ingest(t); got != (IngestResult{}) {
		t.Fatalf("Ingest() = %+v, want zero", got)
	}
}

func TestIngestLogsAMissingDir(t *testing.T) {
	f := newIngestFixture(t)
	missing := filepath.Join(f.home, "nope")
	f.cfg.Sessions.ClaudeDir = missing
	f.cfg.Sessions.PiDir = ""
	f.ingest(t)
	if got := f.logs.String(); !strings.Contains(got, missing) || !strings.Contains(got, "not found") {
		t.Errorf("log = %q, want the missing dir named", got)
	}
	if strings.Count(f.logs.String(), "\n") != 1 {
		t.Errorf("log = %q, want one line: an unset pi_dir is not a missing dir", f.logs.String())
	}
}

func TestIngestMissingDefaultDirIsSilent(t *testing.T) {
	f := newIngestFixture(t)
	f.cfg.Sessions.PiDir = filepath.Join(f.home, "no-pi")
	f.cfg.Sessions.PiDirDefault = true
	f.ingest(t)
	if got := f.logs.String(); got != "" {
		t.Errorf("log = %q, want nothing: a default dir that does not exist is not worth a line", got)
	}
}

func TestPreviewCollapsesRepeatSessions(t *testing.T) {
	f := newIngestFixture(t)
	at := "2026-12-08T10:00:00Z"
	mod := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	for _, id := range []string{"c-1", "c-2", "c-3"} {
		writeTranscript(t, filepath.Join(f.claudeDir, "-a", id+".jsonl"), mod,
			strings.ReplaceAll(claudeUser(at, f.repoA, "work "+id), "c-1", id),
			strings.ReplaceAll(claudeEdit(at, f.repoA, filepath.Join(f.repoA, "x.go")), "c-1", id))
	}
	from := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	got, err := Preview(f.resolver(f.cfg), f.cfg.Sessions, time.UTC, from, from.AddDate(0, 0, 1), log.New(f.logs, "", 0))
	if err != nil {
		t.Fatalf("Preview() error = %v", err)
	}
	want := []PreviewDay{{Tool: ToolClaude, Day: "2026-12-08", Slug: "repo-a", Bucket: "Hackastak", Rule: RuleEdit}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Preview() =\n  %+v\nwant one row\n  %+v", got, want)
	}
}

func TestPreviewListsSessionDaysWithTheRule(t *testing.T) {
	f := newIngestFixture(t)
	at := "2026-12-08T10:00:00Z"
	writeTranscript(t, filepath.Join(f.claudeDir, "-a", "a.jsonl"), time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC),
		claudeUser(at, f.repoA, "work in a repo"),
		claudeEdit(at, f.repoA, filepath.Join(f.repoA, "x.go")))
	writeTranscript(t, filepath.Join(f.claudeDir, "-h", "h.jsonl"), time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC),
		strings.Replace(claudeUser(at, f.home, "an idea"), "c-1", "c-2", 1))
	writeTranscript(t, filepath.Join(f.claudeDir, "-old", "o.jsonl"), time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC),
		claudeUser("2026-12-01T10:00:00Z", f.repoA, "last week"))

	from := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	got, err := Preview(f.resolver(f.cfg), f.cfg.Sessions, time.UTC, from, from.AddDate(0, 0, 1), log.New(f.logs, "", 0))
	if err != nil {
		t.Fatalf("Preview() error = %v", err)
	}
	want := []PreviewDay{
		{Tool: ToolClaude, Day: "2026-12-08", Slug: "ideas", Bucket: "Hackastak", Rule: RuleFallback},
		{Tool: ToolClaude, Day: "2026-12-08", Slug: "repo-a", Bucket: "Hackastak", Rule: RuleEdit},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Preview() =\n  %+v\nwant\n  %+v", got, want)
	}
}

func TestIngestUnreadableTranscriptAdvancesCursor(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can read a 000 file")
	}
	f := newIngestFixture(t)
	path := filepath.Join(f.claudeDir, "-repo-a", "locked.jsonl")
	writeTranscript(t, path, time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC), claudeUser("2026-12-08T10:00:00Z", f.repoA, "x"))
	if err := os.Chmod(path, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0o644) })

	if got := f.ingest(t); got.Failed != 1 {
		t.Fatalf("first Ingest() = %+v, want one failure", got)
	}
	if !strings.Contains(f.logs.String(), "locked.jsonl") {
		t.Errorf("log = %q, want the transcript named", f.logs.String())
	}
	if got := f.ingest(t); got.Failed != 0 || got.Unchanged != 1 {
		t.Fatalf("second Ingest() = %+v, want it skipped, not retried", got)
	}
}

func TestSubjectIsCappedOnARuneBoundary(t *testing.T) {
	long := strings.Repeat("é", maxSubjectBytes) // 2 bytes each
	got := joinCapped([]string{"a", long}, "\n", maxSubjectBytes)
	if len(got) > maxSubjectBytes || !strings.HasPrefix(got, "a\n") {
		t.Fatalf("len = %d prefix = %q", len(got), got[:4])
	}
	if !utf8.ValidString(got) {
		t.Fatal("subject was cut inside a rune")
	}
}

func TestSessionIDFallsBackToFileName(t *testing.T) {
	if got := sessionID(SessionDay{}, "/x/abc.jsonl"); got != "abc" {
		t.Fatalf("sessionID() = %q", got)
	}
}
