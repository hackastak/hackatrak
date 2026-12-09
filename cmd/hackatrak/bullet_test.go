package main

import (
	"strings"
	"testing"
	"time"

	"github.com/hackastak/hackatrak/internal/config"
	"github.com/hackastak/hackatrak/internal/query"
	"github.com/hackastak/hackatrak/internal/summarize"
	"github.com/hackastak/hackatrak/internal/vault"
)

func TestFormatBulletLinksMappedNote(t *testing.T) {
	links := map[string]string{"Iso-ARPG": "Godot_Iso_ARPG_Plan", "ideas": "Ideas_Note"}
	tests := []struct {
		name    string
		slug    string
		summary summarize.Summary
		want    string
	}{
		{"unmapped slug links the folder name", "staksmith", summarize.Summary{Line: "x"}, "- [[staksmith]]: x"},
		{"mapped slug links the note with the folder as alias", "Iso-ARPG", summarize.Summary{Line: "x"}, "- [[Godot_Iso_ARPG_Plan|Iso-ARPG]]: x"},
		{"mapped slug keeps the ticket", "Iso-ARPG", summarize.Summary{Line: "x", Ticket: "T-1"}, "- [[Godot_Iso_ARPG_Plan|Iso-ARPG]] (T-1): x"},
		{"fallback slug is labeled IDEA, not linked", "ideas", summarize.Summary{Line: "x"}, "- IDEA: x"},
		{"fallback slug keeps a ticket", "ideas", summarize.Summary{Line: "x", Ticket: "T-1"}, "- IDEA (T-1): x"},
		{"empty line writes nothing", "Iso-ARPG", summarize.Summary{Line: " "}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := formatBullet(tt.slug, bulletStyle{Links: links, Idea: "ideas"}, tt.summary); got != tt.want {
				t.Errorf("formatBullet() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestFormatBulletNilLinks(t *testing.T) {
	got := formatBullet("demo", bulletStyle{}, summarize.Summary{Line: "x"})
	if got != "- [[demo]]: x" {
		t.Errorf("formatBullet() = %q", got)
	}
}

func TestFormatBulletNoIdeaSlugLinksEverything(t *testing.T) {
	if got := formatBullet("ideas", bulletStyle{}, summarize.Summary{Line: "x"}); got != "- [[ideas]]: x" {
		t.Errorf("formatBullet() = %q", got)
	}
}

func TestIdeaBulletRerunReplacesLine(t *testing.T) {
	style := bulletStyleFor(config.Config{Sessions: config.Sessions{FallbackProject: "ideas"}})
	monday := time.Date(2026, 12, 7, 9, 0, 0, 0, time.Local)
	note := "# Hackastak\n\n#### Daily Journal\nMonday\n- hand-written line\n"
	for _, line := range []string{"first idea", "explore tracking work through AI sessions"} {
		var err error
		bullet := vault.Bullet{Slug: "ideas", Text: formatBullet("ideas", style, summarize.Summary{Line: line})}
		if note, err = vault.Splice(note, "Hackastak", monday, bullet, vault.SpliceOptions{}); err != nil {
			t.Fatalf("Splice() error = %v", err)
		}
	}
	want := "- IDEA: explore tracking work through AI sessions <!-- ht:ideas -->"
	if !strings.Contains(note, want) || strings.Count(note, "<!-- ht:ideas -->") != 1 {
		t.Errorf("note =\n%s\nwant one line %q", note, want)
	}
}

func TestLabelIdeas(t *testing.T) {
	days := []query.ProjectDay{{Slug: "ideas", Name: "ideas"}, {Slug: "repo", Name: "repo"}}
	got := labelIdeas(days, "ideas")
	if got[0].Slug != ideaLabel || got[0].Name != ideaLabel || got[1].Slug != "repo" {
		t.Errorf("labelIdeas() = %+v", got)
	}
	if days[0].Slug != "ideas" {
		t.Error("labelIdeas modified its input")
	}
	if same := labelIdeas(days, ""); same[0].Slug != "ideas" {
		t.Errorf("labelIdeas with no slug = %+v", same)
	}
}
