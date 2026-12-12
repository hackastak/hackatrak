package main

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/hackastak/hackatrak/internal/query"
	"github.com/hackastak/hackatrak/internal/store"
)

func TestToolLabel(t *testing.T) {
	tests := []struct {
		name     string
		sessions []query.Session
		want     string
	}{
		{"git-only day", nil, "-"},
		{"claude", []query.Session{{Tool: "claude-code"}}, "claude"},
		{"pi", []query.Session{{Tool: "pi"}}, "pi"},
		{"both, pi first", []query.Session{{Tool: "pi"}, {Tool: "claude-code"}}, "claude+pi"},
		{"repeats collapse", []query.Session{{Tool: "pi"}, {Tool: "pi"}}, "pi"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := toolLabel(tt.sessions); got != tt.want {
				t.Errorf("toolLabel() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestToolsAndModelsAreNeverNil(t *testing.T) {
	if got := toolNames(nil); got == nil || len(got) != 0 {
		t.Errorf("toolNames(nil) = %#v, want empty non-nil", got)
	}
	if got := modelNames(nil); got == nil || len(got) != 0 {
		t.Errorf("modelNames(nil) = %#v, want empty non-nil", got)
	}
	sessions := []query.Session{
		{Tool: "pi", Models: []string{"m2", "m1"}},
		{Tool: "claude-code", Models: []string{"m1", "m3"}},
	}
	if got, want := toolNames(sessions), []string{"claude", "pi"}; !reflect.DeepEqual(got, want) {
		t.Errorf("toolNames() = %v, want %v", got, want)
	}
	if got, want := modelNames(sessions), []string{"m2", "m1", "m3"}; !reflect.DeepEqual(got, want) {
		t.Errorf("modelNames() = %v, want %v", got, want)
	}
}

func TestTodayShowsToolColumnAndJSONArrays(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	writeValidConfig(t, home)
	db := openCLIStore(t, home)
	now := time.Now().In(time.Local)
	today := now.Format("2006-01-02")
	for _, tool := range []struct{ name, models string }{{"claude-code", "claude-opus-5-5"}, {"pi", "gpt-x"}} {
		path := "/t/" + tool.name + ".jsonl"
		if err := db.ReplaceSessionEvents(path, []store.Event{{
			Kind: store.KindSession, Hash: "s-" + tool.name, RepoPath: path,
			ProjectSlug: "both", OccurredAt: now, Subject: "plan it",
			Tool: tool.name, Models: tool.models, SessionID: "id-" + tool.name,
		}}); err != nil {
			t.Fatal(err)
		}
	}
	seedCLIPresence(t, db, store.DayPresence{ProjectSlug: "both", Day: today, Worked: true, Source: store.PresenceSession})
	seedCLIEvent(t, db, store.Event{Kind: store.KindCommit, Hash: "g1", RepoPath: home, ProjectSlug: "gitonly", OccurredAt: now, Subject: "fix"})
	seedCLIPresence(t, db, store.DayPresence{ProjectSlug: "gitonly", Day: today, Worked: true, Source: store.PresenceCommit, CommitHashes: []string{"g1"}})

	out, err := execute(t, "today")
	if err != nil {
		t.Fatalf("today: %v\n%s", err, out)
	}
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		switch {
		case strings.HasPrefix(line, "both"):
			if len(fields) < 4 || fields[2] != "session" || fields[3] != "claude+pi" {
				t.Errorf("both row = %q, want SOURCE session, TOOL claude+pi", line)
			}
		case strings.HasPrefix(line, "gitonly"):
			if len(fields) < 4 || fields[2] != "commit" || fields[3] != "-" {
				t.Errorf("gitonly row = %q, want TOOL -", line)
			}
		}
	}

	jsonOut, err := execute(t, "today", "--json")
	if err != nil {
		t.Fatalf("today --json: %v\n%s", err, jsonOut)
	}
	for _, want := range []string{`"tools": [`, `"claude",`, `"pi"`, `"models": [`, `"claude-opus-5-5"`, `"gpt-x"`} {
		if !strings.Contains(jsonOut, want) {
			t.Errorf("json missing %s:\n%s", want, jsonOut)
		}
	}
	if !strings.Contains(jsonOut, `"tools": []`) || !strings.Contains(jsonOut, `"models": []`) {
		t.Errorf("git-only project must encode empty arrays, not null:\n%s", jsonOut)
	}
	if strings.Contains(jsonOut, "null") {
		t.Errorf("json contains null:\n%s", jsonOut)
	}
}
