package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadAppliesSessionDefaults(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	path := writeConfig(t, t.TempDir(), `
vault_path = "~"
account = "hackastak"
role = "writer"

[[roots]]
path = "~"
bucket = "Hackastak"
`)
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	s := cfg.Sessions
	if !s.IsEnabled() {
		t.Error("IsEnabled() = false, want true by default")
	}
	if want := filepath.Join(home, ".claude", "projects"); s.ClaudeDir != want {
		t.Errorf("ClaudeDir = %q, want %q", s.ClaudeDir, want)
	}
	if want := filepath.Join(home, ".pi", "agent", "sessions"); s.PiDir != want {
		t.Errorf("PiDir = %q, want %q", s.PiDir, want)
	}
	if !s.ClaudeDirDefault || !s.PiDirDefault {
		t.Errorf("ClaudeDirDefault = %v, PiDirDefault = %v, want both true when unset", s.ClaudeDirDefault, s.PiDirDefault)
	}
	if s.FallbackProject != DefaultFallbackProject || DefaultFallbackProject != "ideas" {
		t.Errorf("FallbackProject = %q, want ideas", s.FallbackProject)
	}
	if s.FallbackBucket != "" {
		t.Errorf("FallbackBucket = %q, want empty (resolved later from roots)", s.FallbackBucket)
	}
	if len(s.IgnoreGlobs) != 0 || len(cfg.Contexts) != 0 {
		t.Errorf("IgnoreGlobs = %v, Contexts = %v, want none", s.IgnoreGlobs, cfg.Contexts)
	}
}

func TestLoadReadsSessionsAndContexts(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, dir := range []string{"notes/Projects", "notes/Areas/Blog"} {
		if err := os.MkdirAll(filepath.Join(home, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	path := writeConfig(t, t.TempDir(), `
vault_path = "~"
account = "hackastak"
role = "writer"

[[roots]]
path = "~"
bucket = "Hackastak"

[sessions]
enabled = false
claude_dir = "~/alt/claude"
pi_dir = "/opt/pi/sessions"
fallback_project = "brainstorm"
fallback_bucket = "  Personal  "
ignore_globs = ["~/scratch/*", "*.tmp"]

[[contexts]]
path = "~/notes/Projects"
project = "{name}"
bucket = "Personal"

[[contexts]]
path = "~/notes/Areas/Blog"
project = "  Blog  "
bucket = "Personal"
`)
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	s := cfg.Sessions
	if s.IsEnabled() {
		t.Error("IsEnabled() = true, want false")
	}
	if want := filepath.Join(home, "alt", "claude"); s.ClaudeDir != want {
		t.Errorf("ClaudeDir = %q, want %q", s.ClaudeDir, want)
	}
	if s.PiDir != "/opt/pi/sessions" {
		t.Errorf("PiDir = %q", s.PiDir)
	}
	if s.ClaudeDirDefault || s.PiDirDefault {
		t.Errorf("ClaudeDirDefault = %v, PiDirDefault = %v, want both false when set", s.ClaudeDirDefault, s.PiDirDefault)
	}
	if s.FallbackProject != "brainstorm" || s.FallbackBucket != "Personal" {
		t.Errorf("fallback = %q / %q, want brainstorm / Personal", s.FallbackProject, s.FallbackBucket)
	}
	if want := []string{filepath.Join(home, "scratch", "*"), "*.tmp"}; !equalStrings(s.IgnoreGlobs, want) {
		t.Errorf("IgnoreGlobs = %v, want %v", s.IgnoreGlobs, want)
	}
	want := []Context{
		{Path: filepath.Join(home, "notes", "Projects"), Project: "{name}", Bucket: "Personal"},
		{Path: filepath.Join(home, "notes", "Areas", "Blog"), Project: "Blog", Bucket: "Personal"},
	}
	if len(cfg.Contexts) != len(want) {
		t.Fatalf("Contexts = %#v, want %#v", cfg.Contexts, want)
	}
	for i := range want {
		if cfg.Contexts[i] != want[i] {
			t.Errorf("Contexts[%d] = %#v, want %#v", i, cfg.Contexts[i], want[i])
		}
	}
}

func TestValidateSessionsAndContexts(t *testing.T) {
	dir := t.TempDir()
	other := t.TempDir()
	base := func() Config {
		return Config{
			VaultPath: dir,
			Account:   "hackastak",
			Role:      RoleWriter,
			Roots:     []Root{{Path: dir, Bucket: "Hackastak"}},
			Sessions: Sessions{
				ClaudeDir:       filepath.Join(dir, "missing-is-fine"),
				PiDir:           filepath.Join(dir, "also-missing"),
				FallbackProject: "ideas",
			},
		}
	}
	tests := []struct {
		name  string
		edit  func(*Config)
		field string // "" means valid
	}{
		{"defaults are valid, session dirs need not exist", func(*Config) {}, ""},
		{"valid contexts", func(c *Config) {
			c.Contexts = []Context{{Path: dir, Project: "{name}", Bucket: "Personal"}, {Path: other, Project: "blog-{name}", Bucket: "Personal"}}
		}, ""},
		{"context path required", func(c *Config) { c.Contexts = []Context{{Project: "x", Bucket: "b"}} }, "contexts[0].path"},
		{"context path must exist", func(c *Config) {
			c.Contexts = []Context{{Path: filepath.Join(dir, "nope"), Project: "x", Bucket: "b"}}
		}, "contexts[0].path"},
		{"context project required", func(c *Config) { c.Contexts = []Context{{Path: dir, Project: "  ", Bucket: "b"}} }, "contexts[0].project"},
		{"only the name placeholder", func(c *Config) { c.Contexts = []Context{{Path: dir, Project: "{folder}", Bucket: "b"}} }, "contexts[0].project"},
		{"no path separators in project", func(c *Config) { c.Contexts = []Context{{Path: dir, Project: "a/b", Bucket: "b"}} }, "contexts[0].project"},
		{"context bucket required", func(c *Config) { c.Contexts = []Context{{Path: dir, Project: "x"}} }, "contexts[0].bucket"},
		{"duplicate context path", func(c *Config) {
			c.Contexts = []Context{{Path: dir, Project: "x", Bucket: "b"}, {Path: dir + string(filepath.Separator), Project: "y", Bucket: "b"}}
		}, "contexts[1].path"},
		{"fallback project must be a slug", func(c *Config) { c.Sessions.FallbackProject = "two words" }, "sessions.fallback_project"},
		{"bad ignore glob", func(c *Config) { c.Sessions.IgnoreGlobs = []string{"["} }, "sessions.ignore_globs"},
		{"empty ignore glob", func(c *Config) { c.Sessions.IgnoreGlobs = []string{" "} }, "sessions.ignore_globs"},
		{"relative claude dir", func(c *Config) { c.Sessions.ClaudeDir = "claude" }, "sessions.claude_dir"},
		{"relative pi dir", func(c *Config) { c.Sessions.PiDir = "pi" }, "sessions.pi_dir"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := base()
			tc.edit(&cfg)
			err := Validate(cfg)
			if tc.field == "" {
				if err != nil {
					t.Fatalf("Validate() error = %v, want nil", err)
				}
				return
			}
			if err == nil || !hasField(err, tc.field) {
				t.Fatalf("Validate() error = %v, want field %s", err, tc.field)
			}
		})
	}
}

func TestLoadReportsContextErrorLine(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	path := writeConfig(t, t.TempDir(), `vault_path = "~"
account = "hackastak"
role = "writer"

[[roots]]
path = "~"
bucket = "Hackastak"

[[contexts]]
path = "~"
project = ""
bucket = "Personal"
`)
	_, err := Load(path)
	if err == nil || !strings.Contains(err.Error(), "contexts[0].project at line 11") {
		t.Fatalf("Load() error = %v, want contexts[0].project at line 11", err)
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
