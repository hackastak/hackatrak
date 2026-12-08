package config

import "testing"

func TestLoadReadsNoteLinks(t *testing.T) {
	dir := t.TempDir()
	path := writeConfig(t, dir, `
vault_path = "`+dir+`"
account = "hackastak"
role = "writer"

[[roots]]
path = "`+dir+`"
bucket = "Hackastak"

[note_links]
"Iso-ARPG" = "Godot_Iso_ARPG_Plan"
`)
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if got := cfg.NoteLinks["Iso-ARPG"]; got != "Godot_Iso_ARPG_Plan" {
		t.Errorf("NoteLinks[Iso-ARPG] = %q", got)
	}
}

func TestValidateRejectsBadNoteLinks(t *testing.T) {
	for _, note := range []string{"", "  ", "a|b", "a]]b", "a[[b", "a\nb", "a#b", "a^b"} {
		dir := t.TempDir()
		err := Validate(Config{
			VaultPath: dir,
			Account:   "hackastak",
			Role:      RoleWriter,
			Roots:     []Root{{Path: dir, Bucket: "Hackastak"}},
			NoteLinks: map[string]string{"Iso-ARPG": note},
		})
		if !hasField(err, "note_links.Iso-ARPG") {
			t.Errorf("note %q: error = %v, want note_links.Iso-ARPG", note, err)
		}
	}
}

func TestValidateAcceptsNoteLinkPaths(t *testing.T) {
	dir := t.TempDir()
	err := Validate(Config{
		VaultPath: dir,
		Account:   "hackastak",
		Role:      RoleWriter,
		Roots:     []Root{{Path: dir, Bucket: "Hackastak"}},
		NoteLinks: map[string]string{"Iso-ARPG": "1. Projects/Godot_Iso_ARPG/Godot_Iso_ARPG_Plan"},
	})
	if err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
}
