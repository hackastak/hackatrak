package sessions

import (
	"encoding/json"
	"fmt"
	"io"
	"time"
)

// piEditTools are the Pi tools that change a file.
var piEditTools = map[string]struct{}{"write": {}, "edit": {}}

type piRecord struct {
	Type      string          `json:"type"`
	ID        string          `json:"id"`
	Timestamp string          `json:"timestamp"`
	CWD       string          `json:"cwd"`
	Message   json.RawMessage `json:"message"`
}

type piMessage struct {
	Role     string          `json:"role"`
	Provider string          `json:"provider"`
	Model    string          `json:"model"`
	Content  json.RawMessage `json:"content"`
}

type piBlock struct {
	Type      string `json:"type"`
	Text      string `json:"text"`
	Name      string `json:"name"`
	Arguments struct {
		Path string `json:"path"`
	} `json:"arguments"`
}

// ParsePi reads one Pi session transcript (JSONL) and returns its
// session-days in loc. A nil loc means time.Local.
//
// The session id and cwd come from the leading "session" record. Models are
// reported as "provider/model" from each assistant message, so the list
// reflects the models that actually replied; model_change records alone do
// not count as work. Pi records no git branch.
func ParsePi(r io.Reader, loc *time.Location) (Parsed, error) {
	c := newCollector(ToolPi, loc)
	var (
		skipped []LineError
		cwd     string
	)
	err := eachLine(r, func(n int, line []byte) {
		var rec piRecord
		if err := json.Unmarshal(line, &rec); err != nil {
			skipped = append(skipped, LineError{Line: n, Err: fmt.Errorf("pi transcript: %w", err)})
			return
		}
		if rec.Type == "session" {
			if c.session == "" {
				c.session = rec.ID
			}
			if cwd == "" {
				cwd = rec.CWD
			}
			return
		}
		if rec.Type == "message" {
			c.addPi(rec, cwd)
		}
	})
	if err != nil {
		return Parsed{}, fmt.Errorf("parse pi transcript: %w", err)
	}
	return c.result(skipped), nil
}

func (c *collector) addPi(rec piRecord, cwd string) {
	at, ok := parseTime(rec.Timestamp)
	if !ok || len(rec.Message) == 0 {
		return
	}
	var msg piMessage
	if json.Unmarshal(rec.Message, &msg) != nil {
		return
	}
	switch msg.Role {
	case "user":
		c.context(at, cwd, "")
		for _, text := range piTexts(msg.Content) {
			if p, ok := cleanPiPrompt(text); ok {
				c.prompt(at, p)
			}
		}
	case "assistant":
		c.context(at, cwd, "")
		c.model(at, piModel(msg))
		var blocks []piBlock
		if json.Unmarshal(msg.Content, &blocks) != nil {
			return
		}
		for _, b := range blocks {
			if _, edit := piEditTools[b.Name]; b.Type == "toolCall" && edit {
				c.edit(at, absPath(cwd, b.Arguments.Path))
			}
		}
	}
}

// piTexts returns a message's text, whether content is a plain string or an
// array of blocks.
func piTexts(content json.RawMessage) []string {
	var text string
	if json.Unmarshal(content, &text) == nil {
		return []string{text}
	}
	var blocks []piBlock
	if json.Unmarshal(content, &blocks) != nil {
		return nil
	}
	texts := make([]string, 0, len(blocks))
	for _, b := range blocks {
		if b.Type == "text" {
			texts = append(texts, b.Text)
		}
	}
	return texts
}

func piModel(msg piMessage) string {
	switch {
	case msg.Model == "":
		return ""
	case msg.Provider == "":
		return msg.Model
	default:
		return msg.Provider + "/" + msg.Model
	}
}
