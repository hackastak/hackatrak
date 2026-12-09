package main

import "github.com/hackastak/hackatrak/internal/query"

// ideaLabel stands in for the session fallback project in weekly-note
// bullets and review output, so brainstorming reads apart from project work.
const ideaLabel = "IDEA"

// labelIdeas returns a copy of days where the fallback project is shown as
// IDEA. days is not modified. An empty idea slug changes nothing.
func labelIdeas(days []query.ProjectDay, idea string) []query.ProjectDay {
	if idea == "" || len(days) == 0 {
		return days
	}
	out := make([]query.ProjectDay, len(days))
	for i, day := range days {
		if day.Slug == idea || (day.Slug == "" && day.Name == idea) {
			day.Slug = ideaLabel
			day.Name = ideaLabel
		}
		out[i] = day
	}
	return out
}
