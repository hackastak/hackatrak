// Package sessions reads AI coding-session transcripts and turns each one
// into per-day records of what was worked on.
//
// Two harnesses are supported: Claude Code (~/.claude/projects/**.jsonl) and
// Pi (~/.pi/agent/sessions/**.jsonl). Both formats are internal to their tools
// and undocumented, so the parsers are lenient: unknown record types and
// fields are ignored, and a line that is not valid JSON is reported in
// Parsed.Skipped and parsing continues. Only a read error from the
// underlying reader is returned as an error.
//
// This package only parses. Deciding which project a session-day belongs to,
// storing it, and summarizing it happen elsewhere.
package sessions

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"time"
)

// Tool names the harness a session came from.
type Tool string

const (
	// ToolClaude is Claude Code.
	ToolClaude Tool = "claude-code"
	// ToolPi is the Pi coding agent.
	ToolPi Tool = "pi"
)

const dayLayout = "2006-01-02"

// SessionDay is one session's activity on one local calendar day.
//
// A session that runs past midnight yields one SessionDay per day it touched;
// each prompt, edit, and model is assigned to the day of its own record.
// CWD is the first working directory seen that day and Branch the last
// non-empty git branch (Pi records none, so it is empty for Pi). Models,
// Prompts, and Edited keep first-seen order and are never nil. Edited holds
// absolute paths when the session's cwd is known; Models and Edited are
// de-duplicated, Prompts are not.
type SessionDay struct {
	Tool      Tool
	SessionID string
	Day       string
	CWD       string
	Branch    string
	Models    []string
	Prompts   []string
	Edited    []string
}

// LineError is a transcript line that was skipped. Line is 1-based.
type LineError struct {
	Line int
	Err  error
}

// Parsed is a parser's result: session-days oldest first, plus skipped lines.
type Parsed struct {
	Days    []SessionDay
	Skipped []LineError
}

// eachLine calls fn for every non-blank line of r with its 1-based number.
// It reads whole lines of any length; a final line without a newline is
// still delivered.
func eachLine(r io.Reader, fn func(n int, line []byte)) error {
	br := bufio.NewReader(r)
	for n := 1; ; n++ {
		line, err := br.ReadBytes('\n')
		if trimmed := bytes.TrimSpace(line); len(trimmed) > 0 {
			fn(n, trimmed)
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("read transcript line %d: %w", n, err)
		}
	}
}

// parseTime reads an RFC 3339 timestamp. It reports false for a missing or
// malformed value, so the record is ignored rather than misdated.
func parseTime(s string) (time.Time, bool) {
	if s == "" {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}, false
	}
	return t, true
}

// absPath joins a relative edited path onto cwd. Without a cwd the path is
// returned cleaned but still relative.
func absPath(cwd, path string) string {
	if path == "" {
		return ""
	}
	if filepath.IsAbs(path) || cwd == "" {
		return filepath.Clean(path)
	}
	return filepath.Join(cwd, path)
}

// collector accumulates activity into per-day buckets for one transcript.
type collector struct {
	tool    Tool
	loc     *time.Location
	session string
	days    map[string]*dayAcc
}

type dayAcc struct {
	day     SessionDay
	worked  bool
	seenMod map[string]struct{}
	seenEd  map[string]struct{}
}

func newCollector(tool Tool, loc *time.Location) *collector {
	if loc == nil {
		loc = time.Local
	}
	return &collector{tool: tool, loc: loc, days: map[string]*dayAcc{}}
}

func (c *collector) at(t time.Time) *dayAcc {
	key := t.In(c.loc).Format(dayLayout)
	acc, ok := c.days[key]
	if !ok {
		acc = &dayAcc{
			day: SessionDay{
				Tool:    c.tool,
				Day:     key,
				Models:  []string{},
				Prompts: []string{},
				Edited:  []string{},
			},
			seenMod: map[string]struct{}{},
			seenEd:  map[string]struct{}{},
		}
		c.days[key] = acc
	}
	return acc
}

// context records the cwd and branch a record carried. It does not by itself
// mark the day as worked.
func (c *collector) context(t time.Time, cwd, branch string) {
	acc := c.at(t)
	if acc.day.CWD == "" && cwd != "" {
		acc.day.CWD = cwd
	}
	if branch != "" {
		acc.day.Branch = branch
	}
}

func (c *collector) prompt(t time.Time, text string) {
	acc := c.at(t)
	acc.day.Prompts = append(acc.day.Prompts, text)
	acc.worked = true
}

func (c *collector) model(t time.Time, model string) {
	acc := c.at(t)
	acc.worked = true
	if model == "" {
		return
	}
	if _, dup := acc.seenMod[model]; !dup {
		acc.seenMod[model] = struct{}{}
		acc.day.Models = append(acc.day.Models, model)
	}
}

func (c *collector) edit(t time.Time, path string) {
	if path == "" {
		return
	}
	acc := c.at(t)
	acc.worked = true
	if _, dup := acc.seenEd[path]; !dup {
		acc.seenEd[path] = struct{}{}
		acc.day.Edited = append(acc.day.Edited, path)
	}
}

// result returns the worked days oldest first. A day that only carried
// context or filtered noise is dropped.
func (c *collector) result(skipped []LineError) Parsed {
	days := make([]SessionDay, 0, len(c.days))
	for _, acc := range c.days {
		if !acc.worked {
			continue
		}
		acc.day.SessionID = c.session
		days = append(days, acc.day)
	}
	sort.Slice(days, func(i, j int) bool { return days[i].Day < days[j].Day })
	return Parsed{Days: days, Skipped: skipped}
}
