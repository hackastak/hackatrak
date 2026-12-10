package main

import (
	"github.com/hackastak/hackatrak/internal/query"
	"github.com/hackastak/hackatrak/internal/store"
	"github.com/hackastak/hackatrak/internal/summarize"
)

// summarizeSession is a stored session event as summarizer input.
func summarizeSession(event store.Event) summarize.Session {
	return summarizeQuerySession(query.NewSession(event))
}

func summarizeQuerySession(s query.Session) summarize.Session {
	return summarize.Session{Tool: s.Tool, Models: s.Models, Prompts: s.Prompts, Edited: s.Edited}
}

// summarizeQuerySessions is review's session data as summarizer input.
func summarizeQuerySessions(sessions []query.Session) []summarize.Session {
	if len(sessions) == 0 {
		return nil
	}
	out := make([]summarize.Session, len(sessions))
	for i, s := range sessions {
		out[i] = summarizeQuerySession(s)
	}
	return out
}
