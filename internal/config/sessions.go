package config

import (
	"fmt"
	"path/filepath"
	"strings"
)

const (
	// DefaultClaudeDir is where Claude Code keeps session transcripts.
	DefaultClaudeDir = "~/.claude/projects"
	// DefaultPiDir is where Pi keeps session transcripts.
	DefaultPiDir = "~/.pi/agent/sessions"
	// DefaultFallbackProject is the slug for session work that matches no
	// repo or context rule. Its bullets are labeled, not linked.
	DefaultFallbackProject = "ideas"
	// NamePlaceholder in contexts[].project is replaced by the first folder
	// under the context path.
	NamePlaceholder = "{name}"
)

// Sessions configures AI-session transcripts as a work source.
//
// Enabled is a pointer so an absent key means enabled; use IsEnabled.
// ClaudeDir and PiDir need not exist: a missing directory is skipped.
// ClaudeDirDefault and PiDirDefault report that the key was unset and the
// default path filled in, so a missing default dir is skipped quietly while
// a missing configured one is logged.
// FallbackBucket empty means "the bucket of the root containing the
// session's cwd, else the first root's bucket", decided at sync time.
type Sessions struct {
	Enabled          *bool    `toml:"enabled"`
	ClaudeDir        string   `toml:"claude_dir"`
	PiDir            string   `toml:"pi_dir"`
	ClaudeDirDefault bool     `toml:"-"`
	PiDirDefault     bool     `toml:"-"`
	FallbackProject  string   `toml:"fallback_project"`
	FallbackBucket   string   `toml:"fallback_bucket"`
	IgnoreGlobs      []string `toml:"ignore_globs"`
}

// IsEnabled reports whether session sources are read. Absent means true.
func (s Sessions) IsEnabled() bool {
	return s.Enabled == nil || *s.Enabled
}

// Context maps a path prefix that is not a git repo to a project and bucket.
// The longest matching prefix wins. Project may contain NamePlaceholder.
type Context struct {
	Path    string `toml:"path"`
	Project string `toml:"project"`
	Bucket  string `toml:"bucket"`
}

// prepareSessions applies defaults, trims, and expands ~. It returns a new
// value; s is not modified.
func prepareSessions(s Sessions) (Sessions, error) {
	out := Sessions{
		FallbackProject:  strings.TrimSpace(s.FallbackProject),
		FallbackBucket:   strings.TrimSpace(s.FallbackBucket),
		ClaudeDirDefault: strings.TrimSpace(s.ClaudeDir) == "",
		PiDirDefault:     strings.TrimSpace(s.PiDir) == "",
	}
	if s.Enabled != nil {
		enabled := *s.Enabled
		out.Enabled = &enabled
	}
	if out.FallbackProject == "" {
		out.FallbackProject = DefaultFallbackProject
	}
	var err error
	if out.ClaudeDir, err = expandOrDefault(s.ClaudeDir, DefaultClaudeDir); err != nil {
		return Sessions{}, fmt.Errorf("sessions.claude_dir: %w", err)
	}
	if out.PiDir, err = expandOrDefault(s.PiDir, DefaultPiDir); err != nil {
		return Sessions{}, fmt.Errorf("sessions.pi_dir: %w", err)
	}
	out.IgnoreGlobs = make([]string, len(s.IgnoreGlobs))
	for i, glob := range s.IgnoreGlobs {
		if out.IgnoreGlobs[i], err = expandHome(strings.TrimSpace(glob)); err != nil {
			return Sessions{}, fmt.Errorf("sessions.ignore_globs: %w", err)
		}
	}
	return out, nil
}

// prepareContexts trims and expands ~ in each context. It returns a new slice.
func prepareContexts(contexts []Context) ([]Context, error) {
	out := make([]Context, len(contexts))
	for i, c := range contexts {
		path, err := expandHome(strings.TrimSpace(c.Path))
		if err != nil {
			return nil, fmt.Errorf("contexts[%d].path: %w", i, err)
		}
		out[i] = Context{
			Path:    path,
			Project: strings.TrimSpace(c.Project),
			Bucket:  strings.TrimSpace(c.Bucket),
		}
	}
	return out, nil
}

func expandOrDefault(path, def string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		path = def
	}
	return expandHome(path)
}

// validateSessions checks [sessions] after preparation.
func validateSessions(s Sessions) []error {
	var errs []error
	for _, dir := range []struct{ field, path string }{
		{"sessions.claude_dir", s.ClaudeDir},
		{"sessions.pi_dir", s.PiDir},
	} {
		if dir.path != "" && !filepath.IsAbs(dir.path) {
			errs = append(errs, &FieldError{Field: dir.field, Msg: "must be an absolute path or start with ~/"})
		}
	}
	if fp := s.FallbackProject; fp != "" && (strings.Contains(fp, "..") || !accountRe.MatchString(fp)) {
		errs = append(errs, &FieldError{Field: "sessions.fallback_project", Msg: `must be one slug of letters, digits, ".", "_", or "-"`})
	}
	for i, glob := range s.IgnoreGlobs {
		if strings.TrimSpace(glob) == "" {
			errs = append(errs, &FieldError{Field: "sessions.ignore_globs", Msg: fmt.Sprintf("entry %d is empty", i)})
			continue
		}
		if _, err := filepath.Match(glob, ""); err != nil {
			errs = append(errs, &FieldError{Field: "sessions.ignore_globs", Msg: fmt.Sprintf("entry %d %q: %v", i, glob, err)})
		}
	}
	return errs
}

// validateContexts checks [[contexts]] after preparation: each path is an
// existing directory and unique, project is a single slug that may use
// {name}, and bucket is set.
func validateContexts(contexts []Context) []error {
	var errs []error
	seen := map[string]int{}
	for i, c := range contexts {
		field := func(key string) string { return fmt.Sprintf("contexts[%d].%s", i, key) }
		if pathErrs := validatePath(field("path"), c.Path); len(pathErrs) > 0 {
			errs = append(errs, pathErrs...)
		} else {
			clean := filepath.Clean(c.Path)
			if first, dup := seen[clean]; dup {
				errs = append(errs, &FieldError{Field: field("path"), Msg: fmt.Sprintf("duplicates contexts[%d].path", first)})
			} else {
				seen[clean] = i
			}
		}
		if msg := checkContextProject(strings.TrimSpace(c.Project)); msg != "" {
			errs = append(errs, &FieldError{Field: field("project"), Msg: msg})
		}
		if strings.TrimSpace(c.Bucket) == "" {
			errs = append(errs, &FieldError{Field: field("bucket"), Msg: "required"})
		}
	}
	return errs
}

func checkContextProject(project string) string {
	if project == "" {
		return "required"
	}
	rest := strings.ReplaceAll(project, NamePlaceholder, "")
	switch {
	case strings.ContainsAny(rest, "{}"):
		return `only the {name} placeholder is supported`
	case strings.ContainsAny(rest, `/\`), strings.Contains(rest, ".."):
		return "must be one folder-style name, not a path"
	}
	return ""
}
