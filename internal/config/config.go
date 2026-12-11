// Package config loads and validates ~/.config/hackatrak/config.toml.
package config

// DefaultWeeklyGlob is the weekly-note path relative to the vault.
// Placeholders are filled when the week file is resolved, not during load.
const DefaultWeeklyGlob = "_Weekly/{YYYY}/{YYYY}-W{ww}.md"

// DefaultSpoolDir is the vault-relative directory for cross-account spool files.
// Load joins it to vault_path. The directory does not need to exist yet.
const DefaultSpoolDir = "_Weekly/.hackatrak"

// DefaultHandoffBucket is the weekly-note heading a writer splices
// spooled work-account days into when handoff_bucket is not set.
const DefaultHandoffBucket = "Work"

// Role is which account this binary is running as.
type Role string

const (
	RoleWriter  Role = "writer"
	RoleSpooler Role = "spooler"
)

// Summarizer selects how a day's "what was done" line is built.
type Summarizer string

const (
	SummarizerMechanical Summarizer = "mechanical"
	SummarizerOllama     Summarizer = "ollama"
)

// Root maps a filesystem prefix to a weekly-note life bucket.
type Root struct {
	Path   string `toml:"path"`
	Bucket string `toml:"bucket"`
}

// Git holds the author filter used when scanning commits and the subject
// prefixes the summarizer ignores.
type Git struct {
	AuthorEmails   []string `toml:"author_emails"`
	IgnoreSubjects []string `toml:"ignore_subjects"`
}

// Config is the on-disk configuration. The zero value is empty.
// Load applies defaults and ~ expansion, resolves spool_dir under the vault,
// then Validate checks the result.
//
// Account and Role are the cross-account handoff identity. Bucket is
// roots[].bucket: one account may map several roots to different headings.
// A writer splices the weekly note. A spooler writes only its spool.
type Config struct {
	VaultPath  string `toml:"vault_path"`
	WeeklyGlob string `toml:"weekly_glob"`
	Roots      []Root `toml:"roots"`
	Account    string `toml:"account"`
	Role       Role   `toml:"role"`
	SpoolDir   string `toml:"spool_dir"`
	// HandoffBucket is the weekly-note heading for spooled work-account days.
	// A writer splices only spool days whose bucket matches it, and a
	// spooler's roots[].bucket should use the same name.
	HandoffBucket string     `toml:"handoff_bucket"`
	Git           Git        `toml:"git"`
	TicketRegex   string     `toml:"ticket_regex"`
	ExcludeGlobs  []string   `toml:"exclude_globs"`
	Summarizer    Summarizer `toml:"summarizer"`
	// Sessions configures AI-session transcripts as a work source.
	Sessions Sessions `toml:"sessions"`
	// Contexts map non-repo path prefixes (e.g. notes folders) to projects.
	Contexts []Context `toml:"contexts"`
	// NoteLinks maps a project folder name (the wikilink slug) to the vault
	// note its bullets link to. An unmapped slug links to itself.
	NoteLinks map[string]string `toml:"note_links"`
}
