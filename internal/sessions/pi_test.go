package sessions

import (
	"errors"
	"strings"
	"testing"
)

func TestParsePiFixture(t *testing.T) {
	got := parseFile(t, "testdata/pi.jsonl", ParsePi)

	want := []SessionDay{
		{
			Tool:      ToolPi,
			SessionID: "p-1",
			Day:       "2026-12-08",
			CWD:       "/home/u",
			Branch:    "",
			Models:    []string{"xai/grok-4.7", "openai-codex/gpt-6-luna"},
			Prompts: []string{
				"Brainstorm a work tracker",
				"/blog-draft write about trackers",
				"/what-next",
			},
			Edited: []string{"/home/u/notes/idea.md", "/home/u/drafts/post.md"},
		},
		{
			Tool:      ToolPi,
			SessionID: "p-1",
			Day:       "2026-12-09",
			CWD:       "/home/u",
			Models:    []string{"xai/grok-4.7"},
			Prompts:   []string{"Pick it up after midnight"},
			Edited:    []string{},
		},
	}
	assertDays(t, got.Days, want)
	assertSkippedLines(t, got.Skipped, 13)
}

func TestParsePiModelChangeAloneIsNotWork(t *testing.T) {
	in := `{"type":"session","id":"p","timestamp":"2026-12-08T15:00:00Z","cwd":"/h"}
{"type":"model_change","timestamp":"2026-12-08T15:00:01Z","provider":"xai","modelId":"grok-4.7"}
`
	got, err := ParsePi(strings.NewReader(in), centralish)
	if err != nil {
		t.Fatalf("ParsePi() error = %v", err)
	}
	if len(got.Days) != 0 {
		t.Fatalf("ParsePi() days = %+v, want none without prompts or replies", got.Days)
	}
}

func TestParsePiWithoutHeaderKeepsRelativeEdits(t *testing.T) {
	in := `{"type":"message","timestamp":"2026-12-08T15:00:00Z","message":{"role":"assistant","provider":"xai","model":"grok-4.7","content":[{"type":"toolCall","name":"write","arguments":{"path":"rel.md"}}]}}`
	got, err := ParsePi(strings.NewReader(in), centralish)
	if err != nil {
		t.Fatalf("ParsePi() error = %v", err)
	}
	if len(got.Days) != 1 {
		t.Fatalf("ParsePi() days = %+v, want one", got.Days)
	}
	if want := []string{"rel.md"}; !equalStrings(got.Days[0].Edited, want) {
		t.Fatalf("Edited = %v, want %v (no cwd to resolve against)", got.Days[0].Edited, want)
	}
}

func TestParsePiReaderError(t *testing.T) {
	_, err := ParsePi(errReader{}, centralish)
	if !errors.Is(err, errBoom) {
		t.Fatalf("ParsePi() error = %v, want wrapped read error", err)
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
