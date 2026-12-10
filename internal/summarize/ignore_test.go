package summarize

import (
	"reflect"
	"testing"

	"github.com/hackastak/hackatrak/internal/config"
)

func configWithIgnore(prefixes ...string) config.Config {
	return config.Config{Git: config.Git{IgnoreSubjects: prefixes}}
}

func TestIgnoreSubjectsDropsMatchingCommits(t *testing.T) {
	commits := []Commit{
		{Subject: "vault backup: 2026-12-08 00:19"},
		{Subject: "feat: add tracker"},
		{Subject: "Vault Backup: 2026-12-08 02:35:31"},
		{Subject: "fix: tidy parser"},
	}
	s := MechanicalSummarizer{IgnoreSubjects: []string{"vault backup"}}
	got, err := s.Summarize(Day{Commits: commits})
	if err != nil {
		t.Fatal(err)
	}
	if got.Line != "add tracker" || !reflect.DeepEqual(got.Details, []string{"tidy parser"}) {
		t.Errorf("got %+v, want only the non-backup commits", got)
	}
}

func TestIgnoreSubjectsMatchesPrefixesOnly(t *testing.T) {
	s := MechanicalSummarizer{IgnoreSubjects: []string{"vault backup"}}
	got, err := s.Summarize(Day{Commits: []Commit{{Subject: "docs: explain the vault backup job"}}})
	if err != nil {
		t.Fatal(err)
	}
	if got.Line != "explain the vault backup job" {
		t.Errorf("Line = %q, want a mid-subject match kept", got.Line)
	}
}

func TestIgnoreSubjectsBlankEntryIgnoresNothing(t *testing.T) {
	s := MechanicalSummarizer{IgnoreSubjects: []string{"", "  "}}
	got, err := s.Summarize(Day{Commits: []Commit{{Subject: "feat: add tracker"}}})
	if err != nil {
		t.Fatal(err)
	}
	if got.Line != "add tracker" {
		t.Errorf("Line = %q, a blank prefix must not match every commit", got.Line)
	}
}

func TestIgnoredCommitsLeaveSessionPromptsVisible(t *testing.T) {
	editing := Session{Tool: "claude-code", Prompts: []string{"Write chapter eleven of the story"}, Edited: []string{"ch11.md"}}
	s := MechanicalSummarizer{IgnoreSubjects: []string{"vault backup"}}
	got, err := s.Summarize(Day{
		Sessions: []Session{editing},
		Commits:  []Commit{{Subject: "vault backup: 2026-12-09 07:36:04"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Line != "write chapter eleven of the story" {
		t.Errorf("Line = %q, want the session prompt once its commits are ignored", got.Line)
	}
}

func TestFromConfigPassesIgnoreSubjects(t *testing.T) {
	cfg := configWithIgnore("vault backup")
	sum, err := FromConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	got, err := sum.Summarize(Day{Commits: []Commit{{Subject: "vault backup: now"}, {Subject: "feat: x thing"}}})
	if err != nil {
		t.Fatal(err)
	}
	if got.Line != "x thing" {
		t.Errorf("Line = %q", got.Line)
	}
}
