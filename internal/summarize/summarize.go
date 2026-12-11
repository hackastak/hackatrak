// Package summarize builds the one-line "what was done" text.
//
// The line is the summary clause only. The vault writer adds the wikilink,
// the optional ticket parentheses, and the marker. Query stays data; this
// package is where that data becomes a sentence.
package summarize

import "strings"

// Commit is one commit that can contribute to the line.
// Subject is the raw git subject. Body and Branch are available to later
// summarizers; mechanical condensation reads Subject only.
type Commit struct {
	Subject string
	Body    string
	Branch  string
}

// Session is one AI coding session's work on the project-day.
// Prompts are cleaned user prompts, in order; they may contain secrets, so
// a summarizer must redact anything it copies into a line. Edited is a
// sample of edited paths.
type Session struct {
	Tool    string // claude-code | pi
	Models  []string
	Prompts []string
	Edited  []string
}

// Day is one project-day's raw signals.
//
// Sessions and Commits are in the order the caller recorded them, usually
// earliest first. Branch is the day's branch, not a formatted prefix.
// FileCount and FileSample are the presence fallback; a summarizer reads
// them when neither sessions nor commits yield a line.
type Day struct {
	Branch     string
	Sessions   []Session
	Commits    []Commit
	FileCount  int
	FileSample string
}

// Summary is the "what was done" clause, not a weekly-note bullet.
//
// Line has no project wikilink and no ticket parentheses. Ticket is the raw
// id when a summarizer extracted one, and empty when it did not. Callers
// omit the parentheses for an empty Ticket.
type Summary struct {
	Line string
	// Details are the rest of the day's items, one per nested bullet under
	// Line. Nothing is dropped or counted as "+N more".
	Details []string
	Ticket  string
}

// Flat joins Line and Details with "; " for single-line output.
func (s Summary) Flat() string {
	return strings.Join(append([]string{s.Line}, s.Details...), "; ")
}

// Summarizer turns one project-day into Summary.
// MechanicalSummarizer and OllamaSummarizer share this method. The Ollama
// implementation is a stub in v1. A summarizer must not modify Day.
type Summarizer interface {
	Summarize(Day) (Summary, error)
}
