package sessions

import (
	"errors"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

// centralish is a fixed UTC-6 zone, so 2026-12-09T06:30Z is 00:30 local on
// the 9th and the fixtures cross local midnight without depending on tzdata.
var centralish = time.FixedZone("UTC-6", -6*60*60)

func TestParseClaudeFixture(t *testing.T) {
	got := parseFile(t, "testdata/claude.jsonl", ParseClaude)

	want := []SessionDay{
		{
			Tool:      ToolClaude,
			SessionID: "c-1",
			Day:       "2026-12-08",
			CWD:       "/work/repo",
			Branch:    "main",
			Models:    []string{"claude-opus-5-5"},
			Prompts:   []string{"Add a parser for transcripts", "/blog-draft seo tips"},
			Edited: []string{
				"/work/repo/a.go",
				"/work/repo/b.go",
				"/work/repo/n.ipynb",
				"/work/repo/rel/m.go",
			},
		},
		{
			Tool:      ToolClaude,
			SessionID: "c-1",
			Day:       "2026-12-09",
			CWD:       "/work/repo",
			Branch:    "feat/x",
			Models:    []string{"claude-sonnet-5-5"},
			Prompts:   []string{"Continue tomorrow"},
			Edited:    []string{},
		},
	}
	assertDays(t, got.Days, want)
	assertSkippedLines(t, got.Skipped, 19, 20)
}

func TestParseClaudeSkipsSidechainRecords(t *testing.T) {
	in := `{"type":"user","isSidechain":true,"sessionId":"s","timestamp":"2026-12-08T15:00:00Z","cwd":"/r","message":{"role":"user","content":"sub"}}
{"type":"assistant","isSidechain":true,"sessionId":"s","timestamp":"2026-12-08T15:00:01Z","cwd":"/r","message":{"role":"assistant","model":"m","content":[{"type":"tool_use","name":"Write","input":{"file_path":"/r/x"}}]}}
`
	got, err := ParseClaude(strings.NewReader(in), centralish)
	if err != nil {
		t.Fatalf("ParseClaude() error = %v", err)
	}
	if len(got.Days) != 0 {
		t.Fatalf("ParseClaude() days = %+v, want none for a sidechain-only transcript", got.Days)
	}
}

func TestParseClaudeEmptyInput(t *testing.T) {
	got, err := ParseClaude(strings.NewReader(""), centralish)
	if err != nil {
		t.Fatalf("ParseClaude() error = %v", err)
	}
	if got.Days == nil || len(got.Days) != 0 {
		t.Fatalf("ParseClaude() days = %#v, want empty non-nil slice", got.Days)
	}
}

func TestParseClaudeNoiseOnlyDayIsDropped(t *testing.T) {
	in := `{"type":"user","sessionId":"s","timestamp":"2026-12-08T15:00:00Z","cwd":"/r","message":{"role":"user","content":"<command-name>/clear</command-name>"}}
{"type":"user","sessionId":"s","timestamp":"2026-12-08T15:00:01Z","cwd":"/r","message":{"role":"user","content":"<local-command-stdout></local-command-stdout>"}}
`
	got, err := ParseClaude(strings.NewReader(in), centralish)
	if err != nil {
		t.Fatalf("ParseClaude() error = %v", err)
	}
	if len(got.Days) != 0 {
		t.Fatalf("ParseClaude() days = %+v, want none for housekeeping-only input", got.Days)
	}
}

func TestParseClaudeReaderError(t *testing.T) {
	_, err := ParseClaude(errReader{}, centralish)
	if !errors.Is(err, errBoom) {
		t.Fatalf("ParseClaude() error = %v, want wrapped read error", err)
	}
}

func TestParseClaudeNilLocationUsesLocal(t *testing.T) {
	in := `{"type":"user","sessionId":"s","timestamp":"2026-12-08T12:00:00Z","cwd":"/r","message":{"role":"user","content":"hi"}}`
	got, err := ParseClaude(strings.NewReader(in), nil)
	if err != nil {
		t.Fatalf("ParseClaude() error = %v", err)
	}
	wantDay := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC).In(time.Local).Format(dayLayout)
	if len(got.Days) != 1 || got.Days[0].Day != wantDay {
		t.Fatalf("ParseClaude() days = %+v, want one day %s", got.Days, wantDay)
	}
}

// --- helpers shared by the parser tests ---

var errBoom = errors.New("boom")

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errBoom }

func parseFile(t *testing.T, path string, parse func(io.Reader, *time.Location) (Parsed, error)) Parsed {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer f.Close()
	got, err := parse(f, centralish)
	if err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	return got
}

func assertDays(t *testing.T, got, want []SessionDay) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %d days, want %d:\n got  %+v\n want %+v", len(got), len(want), got, want)
	}
	for i := range want {
		if !reflect.DeepEqual(got[i], want[i]) {
			t.Errorf("day %d:\n got  %+v\n want %+v", i, got[i], want[i])
		}
	}
}

func assertSkippedLines(t *testing.T, got []LineError, lines ...int) {
	t.Helper()
	if len(got) != len(lines) {
		t.Fatalf("skipped = %+v, want lines %v", got, lines)
	}
	for i, line := range lines {
		if got[i].Line != line || got[i].Err == nil {
			t.Errorf("skipped[%d] = %+v, want line %d with an error", i, got[i], line)
		}
	}
}
