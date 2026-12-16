package sessions

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/hackastak/hackatrak/internal/config"
	"github.com/hackastak/hackatrak/internal/scan"
)

// Assignment is one project a session-day is credited to.
//
// Fallback marks the configured fallback project (sessions.fallback_project):
// its bullet is labeled "- IDEA: …" rather than linked. Edited lists the
// session's edits credited to this project in first-seen order; it is empty
// when the project came from the cwd or the fallback.
type Assignment struct {
	Slug     string
	Bucket   string
	Fallback bool
	Rule     string
	Edited   []string
}

// The Rule values say which resolver step credited a project. Sync
// --dry-run prints them.
const (
	RuleEdit     = "edit"
	RuleRepo     = "repo"
	RuleContext  = "context"
	RuleFallback = "fallback"
)

// Resolver maps session-days to projects. Build one with NewResolver.
type Resolver struct {
	roots           []config.Root
	contexts        []context
	ignoredDirs     []string
	ignoreGlobs     []string
	tempDirs        []string
	rootDirs        []string
	fallbackProject string
	fallbackBucket  string
}

type context struct {
	path    string // canonical
	project string
	bucket  string
}

// DefaultTempDirs are the temp roots whose sessions never count on their own:
// $TMPDIR when set, /tmp, and /private/tmp.
func DefaultTempDirs() []string {
	dirs := []string{"/tmp", "/private/tmp"}
	if tmp := strings.TrimSpace(os.Getenv("TMPDIR")); tmp != "" {
		dirs = append(dirs, tmp)
	}
	return dirs
}

// NewResolver builds a resolver from a loaded config, using the current
// user's home for ~/.claude and ~/.pi and DefaultTempDirs.
func NewResolver(cfg config.Config) (*Resolver, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("session resolver: %w", err)
	}
	return newResolver(cfg, home, DefaultTempDirs()), nil
}

func newResolver(cfg config.Config, home string, temps []string) *Resolver {
	r := &Resolver{
		roots:           cfg.Roots,
		fallbackProject: cfg.Sessions.FallbackProject,
		fallbackBucket:  strings.TrimSpace(cfg.Sessions.FallbackBucket),
	}
	if r.fallbackProject == "" {
		r.fallbackProject = config.DefaultFallbackProject
	}
	for _, c := range cfg.Contexts {
		if canon, err := scan.CanonicalPath(c.Path); err == nil {
			r.contexts = append(r.contexts, context{path: canon, project: c.Project, bucket: c.Bucket})
		}
	}
	r.tempDirs = canonicalAll(temps)
	rootPaths := make([]string, 0, len(cfg.Roots))
	for _, root := range cfg.Roots {
		rootPaths = append(rootPaths, root.Path)
	}
	r.rootDirs = canonicalAll(rootPaths)
	ignored := []string{filepath.Join(home, ".claude"), filepath.Join(home, ".pi")}
	weeklyDir, weeklyGlob := weeklyIgnore(cfg.VaultPath, cfg.WeeklyGlob)
	if weeklyDir != "" {
		ignored = append(ignored, weeklyDir)
	}
	r.ignoredDirs = canonicalAll(ignored)
	r.ignoreGlobs = append([]string{}, cfg.Sessions.IgnoreGlobs...)
	if weeklyGlob != "" {
		r.ignoreGlobs = append(r.ignoreGlobs, weeklyGlob)
	}
	return r
}

var placeholderRe = regexp.MustCompile(`\{[^}]*\}`)

// weeklyIgnore returns the weekly-notes directory: the vault joined with the
// weekly_glob folders before the first placeholder. When the very first
// folder is a placeholder there is no safe directory to ignore, so it
// returns a glob matching the weekly note files instead.
func weeklyIgnore(vault, weeklyGlob string) (dir, glob string) {
	vault = strings.TrimSpace(vault)
	if vault == "" {
		return "", ""
	}
	if weeklyGlob == "" {
		weeklyGlob = config.DefaultWeeklyGlob
	}
	parts := strings.Split(filepath.ToSlash(weeklyGlob), "/")
	var static []string
	for _, part := range parts[:len(parts)-1] {
		if strings.Contains(part, "{") {
			break
		}
		static = append(static, part)
	}
	if len(static) > 0 {
		return filepath.Join(append([]string{vault}, static...)...), ""
	}
	return "", filepath.Join(vault, placeholderRe.ReplaceAllString(weeklyGlob, "*"))
}

func canonicalAll(paths []string) []string {
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		if canon, err := scan.CanonicalPath(p); err == nil {
			out = append(out, canon)
		}
	}
	return out
}

// Resolve returns the projects a session-day is credited to. The rules run
// in order and the first that produces a project wins:
//
//  1. Edited files: every project that got at least one non-ignored edit.
//  2. and 3. The cwd, resolved the same way as an edit.
//  4. The fallback project.
//
// A path resolves to its nearest git repo, or to the longest [[contexts]]
// prefix. When both match, the more specific one wins, so a context inside
// a repo (such as a notes folder in a vault that is itself a repo) beats
// the repo. A git repo's bucket comes from roots.
//
// A session-day whose cwd is under a temp directory and whose edits resolve
// to no project returns nil: headless runs are not idea work. A configured
// root beats the temp rule, so a root placed under a temp directory still
// counts.
func (r *Resolver) Resolve(day SessionDay) []Assignment {
	if assigned := r.fromEdits(day.Edited); len(assigned) > 0 {
		return assigned
	}
	cwd := strings.TrimSpace(day.CWD)
	if cwd != "" && filepath.IsAbs(cwd) {
		if r.underTemp(cwd) {
			return nil
		}
		if a, ok := r.resolvePath(cwd, true); ok {
			return []Assignment{a}
		}
	}
	return []Assignment{{
		Slug:     r.fallbackProject,
		Bucket:   r.bucketOr(cwd),
		Fallback: true,
		Rule:     RuleFallback,
		Edited:   []string{},
	}}
}

func (r *Resolver) fromEdits(edited []string) []Assignment {
	var out []Assignment
	index := map[string]int{}
	for _, path := range edited {
		if !filepath.IsAbs(path) || r.ignored(path) {
			continue
		}
		a, ok := r.resolvePath(path, false)
		if !ok {
			continue
		}
		a.Rule = RuleEdit
		key := a.Slug + "\x00" + a.Bucket
		i, seen := index[key]
		if !seen {
			i = len(out)
			index[key] = i
			out = append(out, a)
		}
		out[i].Edited = append(out[i].Edited, path)
	}
	return out
}

// resolvePath applies the git and context rules to one path. isDir says the
// path is a directory (the cwd) rather than an edited file, which matters
// for {name}: a file directly under a context path has no folder name.
func (r *Resolver) resolvePath(path string, isDir bool) (Assignment, bool) {
	canon, err := scan.CanonicalPath(path)
	if err != nil {
		return Assignment{}, false
	}
	git, gitErr := scan.ResolveGitProject(canon)
	ctx, ctxOK := r.context(canon, isDir)
	contextInRepo := ctxOK && gitErr == nil && scan.PathWithin(git.Root, ctx.path)
	if gitErr == nil && !contextInRepo {
		bucket, err := scan.ResolveBucket(git.Root, r.roots)
		if err != nil {
			bucket = r.bucketOr(canon)
		}
		return Assignment{Slug: git.Slug, Bucket: bucket, Rule: RuleRepo, Edited: []string{}}, true
	}
	if ctxOK {
		return Assignment{Slug: ctx.project, Bucket: ctx.bucket, Rule: RuleContext, Edited: []string{}}, true
	}
	return Assignment{}, false
}

// context returns the longest context containing path that yields a
// project, with {name} replaced.
func (r *Resolver) context(path string, isDir bool) (context, bool) {
	var best context
	found := false
	for _, c := range r.contexts {
		if !scan.PathWithin(c.path, path) || (found && len(c.path) <= len(best.path)) {
			continue
		}
		project, ok := expandName(c, path, isDir)
		if !ok {
			continue
		}
		best = context{path: c.path, project: project, bucket: c.bucket}
		found = true
	}
	return best, found
}

func expandName(c context, path string, isDir bool) (string, bool) {
	if !strings.Contains(c.project, config.NamePlaceholder) {
		return c.project, true
	}
	rel, err := filepath.Rel(c.path, path)
	if err != nil || rel == "." {
		return "", false
	}
	segs := strings.Split(rel, string(filepath.Separator))
	if len(segs) == 1 && !isDir {
		return "", false
	}
	return strings.ReplaceAll(c.project, config.NamePlaceholder, segs[0]), true
}

// bucketOr returns sessions.fallback_bucket, else the bucket of the root
// containing path, else the first root's bucket.
func (r *Resolver) bucketOr(path string) string {
	if r.fallbackBucket != "" {
		return r.fallbackBucket
	}
	if path != "" {
		if bucket, err := scan.ResolveBucket(path, r.roots); err == nil {
			return bucket
		}
	}
	if len(r.roots) > 0 {
		return r.roots[0].Bucket
	}
	return ""
}

// ignored reports whether an edited path never counts as session work.
func (r *Resolver) ignored(path string) bool {
	if r.underAny(path, r.ignoredDirs) || r.underTemp(path) {
		return true
	}
	canon, err := scan.CanonicalPath(path)
	if err != nil {
		canon = filepath.Clean(path)
	}
	for _, p := range []string{filepath.Clean(path), canon} {
		if matchesSelfOrAncestor(r.ignoreGlobs, p) {
			return true
		}
	}
	return false
}

// underTemp reports whether path is under a temp directory and not under
// a configured root.
func (r *Resolver) underTemp(path string) bool {
	return r.underAny(path, r.tempDirs) && !r.underAny(path, r.rootDirs)
}

// underAny checks the path both as written and canonicalized, so /var/x and
// /private/var/x match the same entry.
func (r *Resolver) underAny(path string, dirs []string) bool {
	canon, err := scan.CanonicalPath(path)
	if err != nil {
		canon = filepath.Clean(path)
	}
	for _, dir := range dirs {
		if scan.PathWithin(dir, canon) || scan.PathWithin(dir, filepath.Clean(path)) {
			return true
		}
	}
	return false
}

// matchesSelfOrAncestor reports whether any glob matches path or one of its
// parent directories, so a glob naming a folder ignores everything in it.
func matchesSelfOrAncestor(globs []string, path string) bool {
	for _, glob := range globs {
		for p := path; ; p = filepath.Dir(p) {
			if ok, _ := filepath.Match(glob, p); ok {
				return true
			}
			if parent := filepath.Dir(p); parent == p {
				break
			}
		}
	}
	return false
}
