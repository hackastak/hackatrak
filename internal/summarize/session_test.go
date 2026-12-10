package summarize

import (
	"reflect"
	"strings"
	"testing"
)

func sessionWith(prompts ...string) Session {
	return Session{Tool: "claude-code", Prompts: prompts}
}

func TestMechanicalSessionLines(t *testing.T) {
	tests := []struct {
		name string
		day  Day
		want string
	}{
		{
			name: "first meaningful prompt, filler stripped, cut at the first sentence",
			day:  Day{Sessions: []Session{sessionWith("", "Can you please add the session resolver. Then wire it up")}},
			want: "add the session resolver",
		},
		{
			name: "I want to is filler too, and a question mark is a sentence break",
			day:  Day{Sessions: []Session{sessionWith("I want to explore tracking work through sessions? maybe")}},
			want: "explore tracking work through sessions",
		},
		{
			name: "a newline is a sentence break",
			day:  Day{Sessions: []Session{sessionWith("Fix the flaky sync test\nIt fails on macOS")}},
			want: "fix the flaky sync test",
		},
		{
			name: "an acronym keeps its case",
			day:  Day{Sessions: []Session{sessionWith("API docs for the store")}},
			want: "API docs for the store",
		},
		{
			name: "a mixed-case proper noun keeps its case",
			day:  Day{Sessions: []Session{sessionWith("GitHub Actions is failing on main")}},
			want: "GitHub Actions is failing on main",
		},
		{
			name: "the pronoun I keeps its case",
			day:  Day{Sessions: []Session{sessionWith("I broke the build")}},
			want: "I broke the build",
		},
		{
			name: "a curly apostrophe filler is stripped",
			day:  Day{Sessions: []Session{sessionWith("Let’s wire the resolver")}},
			want: "wire the resolver",
		},
		{
			name: "a long prompt that fits the cap is kept whole",
			day: Day{Sessions: []Session{sessionWith(
				"refactor the transcript ingest loop so that every cursor write happens inside the same transaction as the rows",
			)}},
			want: "refactor the transcript ingest loop so that every cursor write happens inside the same transaction as the rows",
		},
		{
			name: "a runaway prompt is capped near 160 runes on a word boundary",
			day:  Day{Sessions: []Session{sessionWith(strings.Repeat("word ", 60))}},
			want: strings.TrimSpace(strings.Repeat("word ", 32)) + "…",
		},
		{
			name: "replies like okay and perfect are skipped",
			day:  Day{Sessions: []Session{sessionWith("Perfect", "okay, go ahead", "yes", "Add the resolver for session slugs")}},
			want: "add the resolver for session slugs",
		},
		{
			name: "a reply opener is stripped but the rest is kept",
			day:  Day{Sessions: []Session{sessionWith("Okay, now add the spool details")}},
			want: "now add the spool details",
		},
		{
			name: "a long go-ahead still counts as a purpose",
			day:  Day{Sessions: []Session{sessionWith("go ahead and rewrite the splice so details nest under the project line")}},
			want: "go ahead and rewrite the splice so details nest under the project line",
		},
		{
			name: "a vague first sentence borrows the next",
			day: Day{Sessions: []Session{sessionWith(
				"Something I want to take a look at with this. I see collapsed lines in the weekly note. Why?",
			)}},
			want: "something I want to take a look at with this. I see collapsed lines in the weekly note",
		},
		{
			name: "a session of only replies is skipped",
			day:  Day{Sessions: []Session{sessionWith("perfect", "thanks"), sessionWith("Tidy the parser")}},
			want: "tidy the parser",
		},
		{
			name: "sessions join with semicolons",
			day: Day{Sessions: []Session{
				sessionWith("Add the resolver"),
				sessionWith("Store session events"),
			}},
			want: "add the resolver; store session events",
		},
		{
			name: "every session is kept",
			day: Day{Sessions: []Session{
				sessionWith("one"), sessionWith("two"), sessionWith("three"),
				sessionWith("four"), sessionWith("five"),
			}},
			want: "one; two; three; four; five",
		},
		{
			name: "repeated lines are counted once",
			day: Day{Sessions: []Session{
				sessionWith("Fix the build"), sessionWith("fix the build."), sessionWith("Ship it"),
			}},
			want: "fix the build; ship it",
		},
		{
			name: "slash command with args uses the command and its args",
			day:  Day{Sessions: []Session{sessionWith("/blog-draft seo tips for indie devs", "make it shorter")}},
			want: "/blog-draft seo tips for indie devs",
		},
		{
			name: "slash command with no args uses the next prompt",
			day:  Day{Sessions: []Session{sessionWith("/clear", "Start issue five")}},
			want: "start issue five",
		},
		{
			name: "slash command with no args and nothing after uses the command",
			day:  Day{Sessions: []Session{sessionWith("/review")}},
			want: "/review",
		},
		{
			name: "a session with no usable prompt is skipped",
			day: Day{Sessions: []Session{
				sessionWith("", "  "),
				sessionWith("Tidy the parser"),
			}},
			want: "tidy the parser",
		},
		{
			name: "a session with no edits adds its prompt after the commits",
			day: Day{
				Sessions: []Session{sessionWith("Plan the tracker")},
				Commits:  []Commit{{Subject: "feat: add tracker"}},
			},
			want: "add tracker; plan the tracker",
		},
		{
			name: "no usable session prompt falls back to commits",
			day: Day{
				Sessions: []Session{sessionWith("")},
				Commits:  []Commit{{Subject: "feat: add tracker"}},
			},
			want: "add tracker",
		},
		{
			name: "then to files",
			day:  Day{Sessions: []Session{sessionWith("")}, FileCount: 1, FileSample: "plan.go"},
			want: "touched 1 file (plan.go)",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := MechanicalSummarizer{}.Summarize(tt.day)
			if err != nil {
				t.Fatal(err)
			}
			if got.Flat() != tt.want {
				t.Errorf("Flat = %q, want %q", got.Flat(), tt.want)
			}
		})
	}
}

func TestRedactSecrets(t *testing.T) {
	tests := []struct {
		name, in, want string
	}{
		{"openai/anthropic style key", "use sk-ant-api03-AbCdEf0123456789xyz to call it", "use [redacted] to call it"},
		{"xai key", "export xai-9f8e7d6c5b4a3210ZZZZ now", "export [redacted] now"},
		{"github token", "push with ghp_ABCDEFGHIJKLMNOPQRSTuvwxyz0123", "push with [redacted]"},
		{"fine-grained github token", "github_pat_11ABCDEFG0123456789_abcdefghijklmnop", "[redacted]"},
		{"long hex", "hash 9e107d9d372bb6826bd81d3542a419d6 seen", "hash [redacted] seen"},
		{"key=value keeps the name", "set api_key=hunter2hunter2 and token: abc123", "set api_key=[redacted] and token: [redacted]"},
		{"long mixed base64", "auth YWxhZGRpbjpvcGVuc2VzYW1lMTIzNDU2Nzg5MA== ok", "auth [redacted] ok"},
		{"bearer token", "curl -H 'Authorization: Bearer abcdEFGH12345678ijkl' api", "curl -H 'Authorization: Bearer [redacted]' api"},
		{"prose bearer is kept", "the bearer of news", "the bearer of news"},
		{"aws access key id", "id AKIAIOSFODNN7EXAMPLE leaked", "id [redacted] leaked"},
		{"slack token", "post with xoxb-123456789012-abcdefghij", "post with [redacted]"},
		{"paths are not secrets", "edit /Users/me/Developer/Hackatrak/internal/sessions/resolve.go", "edit /Users/me/Developer/Hackatrak/internal/sessions/resolve.go"},
		{"ordinary prose is untouched", "add the session resolver for PROJ-12", "add the session resolver for PROJ-12"},
		{"short hex like a short sha is kept", "revert 4d71e4e", "revert 4d71e4e"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := redactSecrets(tt.in); got != tt.want {
				t.Errorf("redactSecrets(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestSessionLineIsRedacted(t *testing.T) {
	day := Day{Sessions: []Session{sessionWith("Rotate sk-live-0123456789abcdefghij today")}}
	got, err := MechanicalSummarizer{}.Summarize(day)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got.Line, "sk-live") || got.Line != "rotate [redacted] today" {
		t.Errorf("Line = %q, want the key redacted", got.Line)
	}
}

func TestTicketPrecedenceWithSessions(t *testing.T) {
	const pattern = `PROJ-\d+`
	commit := Commit{Subject: "feat: PROJ-3 subject", Body: "PROJ-4 body"}
	tests := []struct {
		name string
		day  Day
		want string
	}{
		{
			name: "branch beats prompts",
			day:  Day{Branch: "feat/PROJ-1", Sessions: []Session{sessionWith("work on PROJ-2")}, Commits: []Commit{commit}},
			want: "PROJ-1",
		},
		{
			name: "prompts beat commit messages",
			day:  Day{Branch: "main", Sessions: []Session{sessionWith("hi", "work on PROJ-2")}, Commits: []Commit{commit}},
			want: "PROJ-2",
		},
		{
			name: "commit messages are last",
			day:  Day{Branch: "main", Sessions: []Session{sessionWith("no ticket")}, Commits: []Commit{commit}},
			want: "PROJ-3",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := MechanicalSummarizer{TicketRegex: pattern}.Summarize(tt.day)
			if err != nil {
				t.Fatal(err)
			}
			if got.Ticket != tt.want {
				t.Errorf("Ticket = %q, want %q", got.Ticket, tt.want)
			}
		})
	}
}

func TestMechanicalSplitsHeadlineFromDetails(t *testing.T) {
	var s MechanicalSummarizer
	got, err := s.Summarize(Day{Sessions: []Session{
		sessionWith("Store session events"),
		sessionWith("Add the resolver"),
		sessionWith("Tidy the parser"),
		sessionWith("Wire the spool"),
	}})
	if err != nil {
		t.Fatal(err)
	}
	if got.Line != "store session events" {
		t.Errorf("Line = %q, want the first session", got.Line)
	}
	want := []string{"add the resolver", "tidy the parser", "wire the spool"}
	if !reflect.DeepEqual(got.Details, want) {
		t.Errorf("Details = %q, want %q", got.Details, want)
	}
	if strings.Contains(got.Flat(), "more)") {
		t.Errorf("Flat = %q, nothing may be collapsed", got.Flat())
	}
}

func TestMechanicalSingleItemHasNoDetails(t *testing.T) {
	var s MechanicalSummarizer
	got, err := s.Summarize(Day{Commits: []Commit{{Subject: "feat: add tracker"}}})
	if err != nil {
		t.Fatal(err)
	}
	if got.Line != "add tracker" || len(got.Details) != 0 {
		t.Errorf("got %+v, want Line only", got)
	}
}

func TestCommitBackedSessionsGiveWayToCommits(t *testing.T) {
	editing := Session{Tool: "claude-code", Prompts: []string{"Build the tracker"}, Edited: []string{"tracker.go"}}
	asking := sessionWith("Why is the weekly note collapsing lines")
	var s MechanicalSummarizer

	t.Run("an editing session is covered by the day's commits", func(t *testing.T) {
		got, err := s.Summarize(Day{
			Sessions: []Session{editing, asking},
			Commits:  []Commit{{Subject: "feat: add tracker"}, {Subject: "fix: tidy parser"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		if got.Line != "add tracker" {
			t.Errorf("Line = %q, want the first commit subject", got.Line)
		}
		want := []string{"tidy parser", "why is the weekly note collapsing lines"}
		if !reflect.DeepEqual(got.Details, want) {
			t.Errorf("Details = %q, want %q", got.Details, want)
		}
	})

	t.Run("an editing session with no commit is named by its prompt", func(t *testing.T) {
		got, err := s.Summarize(Day{Sessions: []Session{editing}})
		if err != nil {
			t.Fatal(err)
		}
		if got.Line != "build the tracker" || len(got.Details) != 0 {
			t.Errorf("got %+v, want the prompt alone", got)
		}
	})

	t.Run("a prompt that repeats a commit subject is not listed twice", func(t *testing.T) {
		got, err := s.Summarize(Day{
			Sessions: []Session{sessionWith("Add tracker")},
			Commits:  []Commit{{Subject: "feat: add tracker"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		if got.Line != "add tracker" || len(got.Details) != 0 {
			t.Errorf("got %+v, want one item", got)
		}
	})
}
