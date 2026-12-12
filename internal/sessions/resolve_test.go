package sessions

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/hackastak/hackatrak/internal/config"
)

// resolveFixture lays out a home with two repos, a vault that is itself a
// git repo, a notes area, and a temp dir outside the home.
type resolveFixture struct {
	home, dev, repoA, repoB, vault, blog, projects, tmp, outside string
}

func newResolveFixture(t *testing.T) resolveFixture {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := resolveFixture{
		home:    filepath.Join(base, "home"),
		tmp:     filepath.Join(base, "tmp"),
		outside: filepath.Join(base, "elsewhere"),
	}
	f.dev = filepath.Join(f.home, "Developer")
	f.repoA = filepath.Join(f.dev, "repo-a")
	f.repoB = filepath.Join(f.dev, "repo-b")
	f.vault = filepath.Join(f.dev, "Notes")
	f.blog = filepath.Join(f.vault, "2. Areas", "Blog")
	f.projects = filepath.Join(f.vault, "1. Projects")
	for _, dir := range []string{
		filepath.Join(f.repoA, ".git"),
		filepath.Join(f.repoB, ".git"),
		filepath.Join(f.vault, ".git"),
		filepath.Join(f.vault, "_Weekly", "2026"),
		f.blog,
		filepath.Join(f.projects, "Hackatrak"),
		filepath.Join(f.home, ".claude", "projects"),
		filepath.Join(f.home, "scratch"),
		f.tmp,
		filepath.Join(f.outside, "repo-x", ".git"),
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

func (f resolveFixture) config() config.Config {
	return config.Config{
		VaultPath:  f.vault,
		WeeklyGlob: config.DefaultWeeklyGlob,
		Roots:      []config.Root{{Path: f.dev, Bucket: "Hackastak"}},
		Sessions: config.Sessions{
			FallbackProject: "ideas",
			IgnoreGlobs:     []string{filepath.Join(f.home, "scratch")},
		},
		Contexts: []config.Context{
			{Path: f.blog, Project: "Blog", Bucket: "Writing"},
			{Path: f.projects, Project: "{name}", Bucket: "Hackastak"},
		},
	}
}

func (f resolveFixture) resolver(cfg config.Config) *Resolver {
	return newResolver(cfg, f.home, []string{f.tmp})
}

func TestResolve(t *testing.T) {
	f := newResolveFixture(t)
	r := f.resolver(f.config())
	idea := func(bucket string) []Assignment {
		return []Assignment{{Slug: "ideas", Bucket: bucket, Fallback: true, Rule: RuleFallback, Edited: []string{}}}
	}
	draft := filepath.Join(f.blog, "draft.md")
	weekly := filepath.Join(f.vault, "_Weekly", "2026", "2026-W49.md")
	tests := []struct {
		name string
		day  SessionDay
		want []Assignment
	}{
		{
			name: "blog draft from a session in home goes to the context",
			day:  SessionDay{CWD: f.home, Edited: []string{draft}},
			want: []Assignment{{Slug: "Blog", Bucket: "Writing", Rule: RuleEdit, Edited: []string{draft}}},
		},
		{
			name: "session inside a git repo goes to that repo",
			day:  SessionDay{CWD: filepath.Join(f.repoA, "internal")},
			want: []Assignment{{Slug: "repo-a", Bucket: "Hackastak", Rule: RuleRepo, Edited: []string{}}},
		},
		{
			name: "session editing two repos credits both",
			day: SessionDay{CWD: f.repoA, Edited: []string{
				filepath.Join(f.repoA, "a.go"),
				filepath.Join(f.repoB, "b.go"),
				filepath.Join(f.repoA, "c.go"),
			}},
			want: []Assignment{
				{Slug: "repo-a", Bucket: "Hackastak", Rule: RuleEdit, Edited: []string{filepath.Join(f.repoA, "a.go"), filepath.Join(f.repoA, "c.go")}},
				{Slug: "repo-b", Bucket: "Hackastak", Rule: RuleEdit, Edited: []string{filepath.Join(f.repoB, "b.go")}},
			},
		},
		{
			name: "an edit under the weekly-notes dir is ignored",
			day:  SessionDay{CWD: f.repoB, Edited: []string{weekly}},
			want: []Assignment{{Slug: "repo-b", Bucket: "Hackastak", Rule: RuleRepo, Edited: []string{}}},
		},
		{
			name: "edits under ~/.claude, temp, and ignore_globs are ignored",
			day: SessionDay{CWD: f.home, Edited: []string{
				filepath.Join(f.home, ".claude", "projects", "x.jsonl"),
				filepath.Join(f.tmp, "scratch.txt"),
				filepath.Join(f.home, "scratch", "deep", "n.md"),
			}},
			want: idea("Hackastak"),
		},
		{
			name: "no match goes to the fallback",
			day:  SessionDay{CWD: f.home, Prompts: []string{"what if we tracked sessions"}},
			want: idea("Hackastak"),
		},
		{
			name: "a context inside the vault repo beats the repo",
			day:  SessionDay{CWD: filepath.Join(f.projects, "Hackatrak")},
			want: []Assignment{{Slug: "Hackatrak", Bucket: "Hackastak", Rule: RuleContext, Edited: []string{}}},
		},
		{
			name: "elsewhere in the vault repo goes to the repo",
			day:  SessionDay{CWD: f.home, Edited: []string{filepath.Join(f.vault, "Inbox", "n.md")}},
			want: []Assignment{{Slug: "Notes", Bucket: "Hackastak", Rule: RuleEdit, Edited: []string{filepath.Join(f.vault, "Inbox", "n.md")}}},
		},
		{
			name: "{name} needs a folder, so a file directly under the context path falls through",
			day:  SessionDay{CWD: f.home, Edited: []string{filepath.Join(f.projects, "README.md")}},
			want: []Assignment{{Slug: "Notes", Bucket: "Hackastak", Rule: RuleEdit, Edited: []string{filepath.Join(f.projects, "README.md")}}},
		},
		{
			name: "temp-dir cwd with no project edits is dropped",
			day:  SessionDay{CWD: filepath.Join(f.tmp, "scratchpad"), Prompts: []string{"headless run"}},
			want: nil,
		},
		{
			name: "temp-dir cwd that edits a repo credits the repo",
			day:  SessionDay{CWD: f.tmp, Edited: []string{filepath.Join(f.repoB, "b.go")}},
			want: []Assignment{{Slug: "repo-b", Bucket: "Hackastak", Rule: RuleEdit, Edited: []string{filepath.Join(f.repoB, "b.go")}}},
		},
		{
			name: "a repo outside every root uses the fallback bucket rule",
			day:  SessionDay{CWD: filepath.Join(f.outside, "repo-x")},
			want: []Assignment{{Slug: "repo-x", Bucket: "Hackastak", Rule: RuleRepo, Edited: []string{}}},
		},
		{
			name: "relative edits and an empty cwd go to the fallback",
			day:  SessionDay{Edited: []string{"rel/path.go"}},
			want: idea("Hackastak"),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := r.Resolve(tt.day)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Resolve() =\n  %+v\nwant\n  %+v", got, tt.want)
			}
		})
	}
}

func TestResolveRootUnderTempBeatsTempRule(t *testing.T) {
	f := newResolveFixture(t)
	repo := filepath.Join(f.tmp, "work", "repo-t")
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := f.config()
	cfg.Roots = append(cfg.Roots, config.Root{Path: filepath.Join(f.tmp, "work"), Bucket: "Scratch"})
	r := f.resolver(cfg)

	edit := filepath.Join(repo, "x.go")
	got := r.Resolve(SessionDay{CWD: repo, Edited: []string{edit}})
	want := []Assignment{{Slug: "repo-t", Bucket: "Scratch", Rule: RuleEdit, Edited: []string{edit}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Resolve(root under temp) = %+v, want %+v", got, want)
	}
	if got := r.Resolve(SessionDay{CWD: filepath.Join(f.tmp, "elsewhere")}); got != nil {
		t.Errorf("Resolve(temp outside roots) = %+v, want nil", got)
	}
}

func TestResolveFallbackBucket(t *testing.T) {
	f := newResolveFixture(t)
	cfg := f.config()
	cfg.Sessions.FallbackBucket = "Ideas"
	cfg.Sessions.FallbackProject = ""
	got := f.resolver(cfg).Resolve(SessionDay{CWD: f.home})
	want := []Assignment{{Slug: config.DefaultFallbackProject, Bucket: "Ideas", Fallback: true, Rule: RuleFallback, Edited: []string{}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Resolve() = %+v, want %+v", got, want)
	}
}

func TestWeeklyIgnore(t *testing.T) {
	tests := []struct {
		name, vault, glob, wantDir, wantGlob string
	}{
		{"static folder", "/v", "_Weekly/{YYYY}/{YYYY}-W{ww}.md", "/v/_Weekly", ""},
		{"default glob", "/v", "", "/v/_Weekly", ""},
		{"placeholder first", "/v", "{YYYY}/W{ww}.md", "", "/v/*/W*.md"},
		{"no vault", "", "_Weekly/x.md", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir, glob := weeklyIgnore(tt.vault, tt.glob)
			if dir != tt.wantDir || glob != tt.wantGlob {
				t.Errorf("weeklyIgnore() = %q, %q; want %q, %q", dir, glob, tt.wantDir, tt.wantGlob)
			}
		})
	}
}

func TestNewResolverUsesHome(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if _, err := NewResolver(config.Config{}); err != nil {
		t.Fatalf("NewResolver() error = %v", err)
	}
}
