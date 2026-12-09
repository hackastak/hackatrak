package derive

import (
	"reflect"
	"testing"
	"time"

	"github.com/hackastak/hackatrak/internal/store"
)

var day8 = time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)

func commitEvent(hash, branch string, at time.Time) store.Event {
	return store.Event{Kind: store.KindCommit, Hash: hash, ProjectSlug: "repo", OccurredAt: at, Branch: branch}
}

func fileEvent(count int, sample string, at time.Time) store.Event {
	return store.Event{Kind: store.KindFileTouch, ProjectSlug: "repo", OccurredAt: at, FileCount: count, FileSample: sample}
}

func sessionEvent(id, branch string, files int, body string) store.Event {
	return store.Event{
		Kind: store.KindSession, Hash: "h-" + id, ProjectSlug: "repo", OccurredAt: day8,
		Branch: branch, FileCount: files, Body: body, SessionID: id, Tool: "claude-code",
	}
}

func TestFromEventsSourcePriority(t *testing.T) {
	at := day8.Add(10 * time.Hour)
	tests := []struct {
		name   string
		events []store.Event
		want   DayPresence
	}{
		{
			name:   "session only",
			events: []store.Event{sessionEvent("s1", "feat/x", 2, "/r/a.go\n/r/sub/b.go")},
			want: DayPresence{
				ProjectSlug: "repo", Day: "2026-12-08", Worked: true, Source: SourceSession,
				Branch: "feat/x", FileCount: 2, FileSample: "a.go, b.go",
			},
		},
		{
			name:   "commits only",
			events: []store.Event{commitEvent("c1", "main", at)},
			want: DayPresence{
				ProjectSlug: "repo", Day: "2026-12-08", Worked: true, Source: SourceCommit,
				Branch: "main", CommitHashes: []string{"c1"},
			},
		},
		{
			name:   "files only",
			events: []store.Event{fileEvent(3, "x.md", at)},
			want: DayPresence{
				ProjectSlug: "repo", Day: "2026-12-08", Worked: true, Source: SourceFile,
				FileCount: 3, FileSample: "x.md",
			},
		},
		{
			name: "session and commits reports session and keeps the hashes",
			events: []store.Event{
				commitEvent("c1", "main", at),
				sessionEvent("s1", "feat/x", 1, "/r/a.go"),
				commitEvent("c2", "main", at.Add(time.Hour)),
			},
			want: DayPresence{
				ProjectSlug: "repo", Day: "2026-12-08", Worked: true, Source: SourceSession,
				Branch: "main", CommitHashes: []string{"c1", "c2"}, FileCount: 1, FileSample: "a.go",
			},
		},
		{
			name: "file touches win over session edits for file presence",
			events: []store.Event{
				sessionEvent("s1", "", 5, "/r/a.go"),
				fileEvent(2, "real.go", at),
			},
			want: DayPresence{
				ProjectSlug: "repo", Day: "2026-12-08", Worked: true, Source: SourceSession,
				FileCount: 2, FileSample: "real.go",
			},
		},
		{
			name: "two sessions sum their edits and take the last non-empty branch",
			events: []store.Event{
				sessionEvent("s1", "feat/a", 1, "/r/a.go"),
				sessionEvent("s2", "feat/b", 2, "/r/b.go\n/r/c.go"),
				sessionEvent("s3", "", 0, ""),
			},
			want: DayPresence{
				ProjectSlug: "repo", Day: "2026-12-08", Worked: true, Source: SourceSession,
				Branch: "feat/b", FileCount: 3, FileSample: "a.go, b.go, c.go",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := FromEvents(tt.events, time.UTC)
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != 1 || !reflect.DeepEqual(got[0], tt.want) {
				t.Fatalf("FromEvents() =\n  %+v\nwant\n  %+v", got, tt.want)
			}
		})
	}
}

func TestFromEventsRejectsSessionWithoutHash(t *testing.T) {
	bad := sessionEvent("s1", "", 0, "")
	bad.Hash = ""
	if _, err := FromEvents([]store.Event{bad}, time.UTC); err == nil {
		t.Fatal("FromEvents(session without hash) error = nil")
	}
}
