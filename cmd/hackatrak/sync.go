package main

import (
	"fmt"
	"io"
	"log"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/hackastak/hackatrak/internal/config"
	"github.com/hackastak/hackatrak/internal/scan"
	"github.com/hackastak/hackatrak/internal/sessions"
	"github.com/hackastak/hackatrak/internal/store"
)

func newSyncCmd() *cobra.Command {
	var dryRun bool
	var verbose bool
	var date string
	cmd := &cobra.Command{
		Use:   "sync",
		Short: "Scan configured roots and record work",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runSync(cmd, dryRun, verbose, date)
		},
	}
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "print detected commits and file presence without recording them")
	cmd.Flags().BoolVarP(&verbose, "verbose", "v", false, "log the day, mode, and scan counts to stderr")
	cmd.Flags().StringVar(&date, "date", "", "limit a dry-run to one local day, or rewrite a past day's note bullets from stored events (YYYY-MM-DD)")
	return cmd
}

// runSync collects git commits and file-mtime presence. A repo with a commit
// today is not also recorded as a file-touch. The writer role then splices
// today's own bullets and any current-week spool days into the note. A
// spooler writes only its spool file. --dry-run stops at printing.
func runSync(cmd *cobra.Command, dryRun, verbose bool, date string) error {
	state, err := appFrom(cmd)
	if err != nil {
		return err
	}
	when, err := resolveSyncWhen(date, dryRun)
	if err != nil {
		return err
	}
	logSync(cmd, verbose, "day %s", when.now.Format("2006-01-02"))
	if dryRun {
		logSync(cmd, verbose, "mode dry-run")
	} else {
		logSync(cmd, verbose, "mode write")
	}
	if when.replay {
		return runReplay(cmd, state, when)
	}
	collected, err := collectSync(state.cfg, state.db, when, dryRun, cmd.ErrOrStderr())
	if err != nil {
		return err
	}
	logSync(cmd, verbose, "detected %d commits, %d file touches", len(collected.git.Commits), len(collected.files.Touches))
	if dryRun {
		return printCollect(cmd.OutOrStdout(), collected, true, 0)
	}
	wrote, err := publishSync(state.cfg, state.db, when.now, cmd.ErrOrStderr())
	if err != nil {
		return err
	}
	return printCollect(cmd.OutOrStdout(), collected, false, wrote)
}

// runReplay rewrites one past day's note bullets from events already in the
// store. It does not scan git or files and does not ingest transcripts, so
// no cursor moves; a day that was never synced has nothing to rewrite.
func runReplay(cmd *cobra.Command, state appState, when syncWhen) error {
	wrote, err := publishSync(state.cfg, state.db, when.now, cmd.ErrOrStderr())
	if err != nil {
		return err
	}
	day := when.now.Format("2006-01-02")
	if wrote == 0 {
		_, err = fmt.Fprintf(cmd.OutOrStdout(), "sync: nothing to rewrite for %s\n", day)
		return err
	}
	noun := "bullets"
	if wrote == 1 {
		noun = "bullet"
	}
	_, err = fmt.Fprintf(cmd.OutOrStdout(), "sync: wrote %d %s for %s\n", wrote, noun, day)
	return err
}

type syncWhen struct {
	now   time.Time
	until time.Time
	// replay means a past day written without scanning: the note is
	// rewritten from events already stored, and no cursor moves.
	replay bool
}

func resolveSyncWhen(date string, dryRun bool) (syncWhen, error) {
	now := time.Now()
	date = strings.TrimSpace(date)
	if date == "" {
		return syncWhen{now: now}, nil
	}
	parsed, err := time.ParseInLocation("2006-01-02", date, time.Local)
	if err != nil {
		return syncWhen{}, usagef("sync: --date must be YYYY-MM-DD")
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	if parsed.After(today) {
		return syncWhen{}, usagef("sync: --date %s is in the future", date)
	}
	if parsed.Equal(today) {
		return syncWhen{now: now}, nil
	}
	return syncWhen{
		now:    parsed.Add(24*time.Hour - time.Second),
		until:  parsed.Add(24 * time.Hour),
		replay: !dryRun,
	}, nil
}

func logSync(cmd *cobra.Command, verbose bool, format string, args ...any) {
	if !verbose || cmd == nil {
		return
	}
	fmt.Fprintf(cmd.ErrOrStderr(), "sync: "+format+"\n", args...)
}

type syncCollect struct {
	git      scan.GitCollect
	files    scan.FileCollect
	sessions sessions.IngestResult
	// preview is the session-days a dry-run would credit; empty otherwise.
	preview []sessions.PreviewDay
}

func collectSync(cfg config.Config, db *store.DB, when syncWhen, dryRun bool, logw io.Writer) (syncCollect, error) {
	var gitCollected scan.GitCollect
	var err error
	if when.until.IsZero() {
		gitCollected, err = scan.CollectGit(db, rootPaths(cfg), cfg.Git.AuthorEmails, when.now, dryRun)
	} else {
		gitCollected, err = scan.CollectGitUntil(db, rootPaths(cfg), cfg.Git.AuthorEmails, when.now, when.until, dryRun)
	}
	if err != nil {
		return syncCollect{}, err
	}
	var filesCollected scan.FileCollect
	if when.until.IsZero() {
		filesCollected, err = scan.CollectFiles(db, rootPaths(cfg), cfg.ExcludeGlobs, when.now, dryRun, committedRepos(gitCollected))
	} else {
		filesCollected, err = scan.CollectFilesUntil(db, rootPaths(cfg), cfg.ExcludeGlobs, when.now, when.until, dryRun, committedRepos(gitCollected))
	}
	if err != nil {
		return syncCollect{}, err
	}
	ingested, err := ingestSessions(cfg, db, dryRun, logw)
	if err != nil {
		return syncCollect{}, err
	}
	preview, err := previewSessions(cfg, when, dryRun, logw)
	if err != nil {
		return syncCollect{}, err
	}
	return syncCollect{git: gitCollected, files: filesCollected, sessions: ingested, preview: preview}, nil
}

// previewSessions lists the target day's session-days and the rule that
// matched each, for --dry-run. It reads transcripts but writes nothing, and
// moves no cursor. Outside a dry-run, or with sessions disabled, it is empty.
func previewSessions(cfg config.Config, when syncWhen, dryRun bool, logw io.Writer) ([]sessions.PreviewDay, error) {
	if !dryRun || !cfg.Sessions.IsEnabled() {
		return nil, nil
	}
	resolver, err := sessions.NewResolver(cfg)
	if err != nil {
		return nil, fmt.Errorf("sync: %w", err)
	}
	if logw == nil {
		logw = io.Discard
	}
	start := time.Date(when.now.Year(), when.now.Month(), when.now.Day(), 0, 0, 0, 0, time.Local)
	days, err := sessions.Preview(resolver, cfg.Sessions, time.Local, start, start.AddDate(0, 0, 1), log.New(logw, "", 0))
	if err != nil {
		return nil, fmt.Errorf("sync: %w", err)
	}
	return days, nil
}

// ingestSessions stores changed AI-session transcripts. It is skipped when
// sessions are disabled and in dry-run, because ingesting writes rows and
// cursors. An unreadable transcript is logged to logw, not returned.
func ingestSessions(cfg config.Config, db *store.DB, dryRun bool, logw io.Writer) (sessions.IngestResult, error) {
	if dryRun || !cfg.Sessions.IsEnabled() {
		return sessions.IngestResult{}, nil
	}
	resolver, err := sessions.NewResolver(cfg)
	if err != nil {
		return sessions.IngestResult{}, fmt.Errorf("sync: %w", err)
	}
	if logw == nil {
		logw = io.Discard
	}
	result, err := sessions.Ingest(db, resolver, cfg.Sessions, time.Local, log.New(logw, "", 0))
	if err != nil {
		return sessions.IngestResult{}, fmt.Errorf("sync: %w", err)
	}
	return result, nil
}

func committedRepos(collected scan.GitCollect) []string {
	seen := make(map[string]struct{})
	repos := make([]string, 0, len(collected.Commits))
	for _, commit := range collected.Commits {
		if _, ok := seen[commit.RepoPath]; ok {
			continue
		}
		seen[commit.RepoPath] = struct{}{}
		repos = append(repos, commit.RepoPath)
	}
	return repos
}

func rootPaths(cfg config.Config) []string {
	roots := make([]string, len(cfg.Roots))
	for i, root := range cfg.Roots {
		roots[i] = root.Path
	}
	return roots
}

func printCollect(w io.Writer, collected syncCollect, dryRun bool, wrote int) error {
	if dryRun {
		return printDryRun(w, collected)
	}
	if _, err := fmt.Fprintf(w, "sync: recorded %d commits, %d file touches\n",
		collected.git.Inserted,
		collected.files.Inserted+collected.files.Updated,
	); err != nil {
		return err
	}
	if s := collected.sessions; s.Read > 0 {
		if _, err := fmt.Fprintf(w, "sync: recorded %d session rows from %d transcripts\n", s.Events, s.Read); err != nil {
			return err
		}
	}
	if wrote == 0 {
		return nil
	}
	noun := "bullets"
	if wrote == 1 {
		noun = "bullet"
	}
	_, err := fmt.Fprintf(w, "sync: wrote %d %s\n", wrote, noun)
	return err
}

func printDryRun(w io.Writer, collected syncCollect) error {
	if len(collected.git.Commits) == 0 {
		if _, err := fmt.Fprintln(w, "sync: no commits"); err != nil {
			return err
		}
	} else {
		for _, commit := range collected.git.Commits {
			_, err := fmt.Fprintf(w, "%s %s %s %s %s\n",
				commit.RepoPath,
				commit.Hash,
				commit.Time.Format(time.RFC3339),
				commit.Branch,
				commit.Subject,
			)
			if err != nil {
				return err
			}
		}
	}
	for _, touch := range collected.files.Touches {
		_, err := fmt.Fprintf(w, "%s file-touch %d %s\n", touch.Root, touch.Count, touch.Sample)
		if err != nil {
			return err
		}
	}
	for _, day := range collected.preview {
		_, err := fmt.Fprintf(w, "%s session %s %s %s\n", day.Slug, toolName(string(day.Tool)), day.Day, day.Rule)
		if err != nil {
			return err
		}
	}
	return nil
}
