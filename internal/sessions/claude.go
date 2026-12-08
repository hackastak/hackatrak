package sessions

import (
	"encoding/json"
	"fmt"
	"io"
	"time"
)

// claudeEditTools are the Claude Code tools that change a file. Read-only
// tools do not count as edits.
var claudeEditTools = map[string]struct{}{
	"Edit": {}, "Write": {}, "MultiEdit": {}, "NotebookEdit": {},
}

type claudeRecord struct {
	Type        string          `json:"type"`
	SessionID   string          `json:"sessionId"`
	Timestamp   string          `json:"timestamp"`
	CWD         string          `json:"cwd"`
	GitBranch   string          `json:"gitBranch"`
	IsMeta      bool            `json:"isMeta"`
	IsSidechain bool            `json:"isSidechain"`
	Message     json.RawMessage `json:"message"`
}

type claudeMessage struct {
	Model   string          `json:"model"`
	Content json.RawMessage `json:"content"`
}

type claudeBlock struct {
	Type  string `json:"type"`
	Text  string `json:"text"`
	Name  string `json:"name"`
	Input struct {
		FilePath     string `json:"file_path"`
		NotebookPath string `json:"notebook_path"`
	} `json:"input"`
}

// ParseClaude reads one Claude Code transcript (JSONL) and returns its
// session-days in loc. A nil loc means time.Local.
//
// Meta records (command caveats, skill bodies) and sidechain records
// (subagents) are skipped. Claude Code writes subagent transcripts to a
// separate subagents/ directory; callers should not pass those files here.
func ParseClaude(r io.Reader, loc *time.Location) (Parsed, error) {
	c := newCollector(ToolClaude, loc)
	var skipped []LineError
	err := eachLine(r, func(n int, line []byte) {
		var rec claudeRecord
		if err := json.Unmarshal(line, &rec); err != nil {
			skipped = append(skipped, LineError{Line: n, Err: fmt.Errorf("claude transcript: %w", err)})
			return
		}
		c.addClaude(rec)
	})
	if err != nil {
		return Parsed{}, fmt.Errorf("parse claude transcript: %w", err)
	}
	return c.result(skipped), nil
}

func (c *collector) addClaude(rec claudeRecord) {
	if rec.IsSidechain || (rec.Type != "user" && rec.Type != "assistant") {
		return
	}
	at, ok := parseTime(rec.Timestamp)
	if !ok || len(rec.Message) == 0 {
		return
	}
	if c.session == "" {
		c.session = rec.SessionID
	}
	var msg claudeMessage
	if json.Unmarshal(rec.Message, &msg) != nil {
		return
	}
	c.context(at, rec.CWD, rec.GitBranch)
	if rec.Type == "user" {
		if !rec.IsMeta {
			c.addClaudePrompts(at, msg.Content)
		}
		return
	}
	c.addClaudeAssistant(at, rec.CWD, msg)
}

func (c *collector) addClaudePrompts(at time.Time, content json.RawMessage) {
	var text string
	if json.Unmarshal(content, &text) == nil {
		if p, ok := cleanClaudePrompt(text); ok {
			c.prompt(at, p)
		}
		return
	}
	var blocks []claudeBlock
	if json.Unmarshal(content, &blocks) != nil {
		return
	}
	for _, b := range blocks {
		if b.Type != "text" {
			continue
		}
		if p, ok := cleanClaudePrompt(b.Text); ok {
			c.prompt(at, p)
		}
	}
}

func (c *collector) addClaudeAssistant(at time.Time, cwd string, msg claudeMessage) {
	model := msg.Model
	if model == "<synthetic>" {
		// Placeholder written by the harness, not a model reply.
		return
	}
	c.model(at, model)
	var blocks []claudeBlock
	if json.Unmarshal(msg.Content, &blocks) != nil {
		return
	}
	for _, b := range blocks {
		if b.Type != "tool_use" {
			continue
		}
		if _, ok := claudeEditTools[b.Name]; !ok {
			continue
		}
		path := b.Input.FilePath
		if path == "" {
			path = b.Input.NotebookPath
		}
		c.edit(at, absPath(cwd, path))
	}
}
