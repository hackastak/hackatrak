package main

import (
	"testing"

	"github.com/hackastak/hackatrak/internal/summarize"
)

func TestFormatBulletLinksMappedNote(t *testing.T) {
	links := map[string]string{"Iso-ARPG": "Godot_Iso_ARPG_Plan"}
	tests := []struct {
		name    string
		slug    string
		summary summarize.Summary
		want    string
	}{
		{"unmapped slug links the folder name", "staksmith", summarize.Summary{Line: "x"}, "- [[staksmith]]: x"},
		{"mapped slug links the note with the folder as alias", "Iso-ARPG", summarize.Summary{Line: "x"}, "- [[Godot_Iso_ARPG_Plan|Iso-ARPG]]: x"},
		{"mapped slug keeps the ticket", "Iso-ARPG", summarize.Summary{Line: "x", Ticket: "T-1"}, "- [[Godot_Iso_ARPG_Plan|Iso-ARPG]] (T-1): x"},
		{"empty line writes nothing", "Iso-ARPG", summarize.Summary{Line: " "}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := formatBullet(tt.slug, links, tt.summary); got != tt.want {
				t.Errorf("formatBullet() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestFormatBulletNilLinks(t *testing.T) {
	got := formatBullet("demo", nil, summarize.Summary{Line: "x"})
	if got != "- [[demo]]: x" {
		t.Errorf("formatBullet() = %q", got)
	}
}
