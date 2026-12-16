package main

import (
	"sort"
	"strings"

	"github.com/hackastak/hackatrak/internal/query"
)

// toolName is the short name a review shows for a stored tool value.
func toolName(tool string) string {
	if tool == "claude-code" {
		return "claude"
	}
	return tool
}

// toolNames lists the distinct tools across sessions: claude first, then pi,
// then any other sorted. It is never nil, so JSON encodes [] not null.
func toolNames(sessions []query.Session) []string {
	seen := map[string]bool{}
	names := []string{}
	for _, s := range sessions {
		name := toolName(s.Tool)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		names = append(names, name)
	}
	sort.Slice(names, func(i, j int) bool {
		ri, rj := toolRank(names[i]), toolRank(names[j])
		if ri != rj {
			return ri < rj
		}
		return names[i] < names[j]
	})
	return names
}

func toolRank(name string) int {
	switch name {
	case "claude":
		return 0
	case "pi":
		return 1
	default:
		return 2
	}
}

// toolLabel is the TOOL column: claude, pi, claude+pi, or - for a day with
// no session.
func toolLabel(sessions []query.Session) string {
	names := toolNames(sessions)
	if len(names) == 0 {
		return "-"
	}
	return strings.Join(names, "+")
}

// modelNames lists the distinct models across sessions in first-seen order.
// It is never nil.
func modelNames(sessions []query.Session) []string {
	seen := map[string]bool{}
	models := []string{}
	for _, s := range sessions {
		for _, m := range s.Models {
			if m == "" || seen[m] {
				continue
			}
			seen[m] = true
			models = append(models, m)
		}
	}
	return models
}
