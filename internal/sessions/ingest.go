package sessions

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/hackastak/hackatrak/internal/config"
	"github.com/hackastak/hackatrak/internal/store"
)

const (
	// maxSubjectBytes caps the stored prompts of one session-day.
	maxSubjectBytes = 2048
	// maxBodyPaths caps the edited-path sample stored in body.
	maxBodyPaths = 10
)

// Store is what Ingest needs from the database.
type Store interface {
	SyncState(path string) (store.SyncState, error)
	SetSyncCursor(path, cursor string) (store.SyncState, error)
	ReplaceSessionEvents(transcript string, events []store.Event) error
}

// IngestResult counts one Ingest run. Read transcripts were parsed and
// stored; Unchanged ones matched their cursor and were not opened; Failed
// ones could not be read and were logged. Events is the number of session
// rows written.
type IngestResult struct {
	Read      int
	Unchanged int
	Failed    int
	Events    int
}

type parser func(io.Reader, *time.Location) (Parsed, error)

// Ingest stores the session-days of every changed transcript under the
// Claude Code and Pi directories in cfg. A missing or empty directory is
// skipped. loc is the day boundary; nil means time.Local.
//
// Each transcript's cursor in sync_state is "size|mtime". A transcript whose
// cursor matches is not opened. Any other transcript, whether it grew,
// shrank, or was rewritten, is re-read from byte 0 and its session rows are
// replaced as a set, so re-reading is idempotent and a session-day whose
// project changed leaves no stale row. Re-reading from 0 rather than
// resuming at the old size is deliberate: a session-day's row needs all of
// that day's prompts and edits, and Pi records its session id and cwd only
// in the first line.
//
// A transcript that cannot be read is logged and its cursor still advances,
// so it is not retried until it changes. A database error stops the run.
func Ingest(db Store, r *Resolver, cfg config.Sessions, loc *time.Location, logger *log.Logger) (IngestResult, error) {
	if loc == nil {
		loc = time.Local
	}
	var res IngestResult
	for _, src := range sources(cfg) {
		paths, err := transcripts(src, logger)
		if err != nil {
			return res, err
		}
		for _, path := range paths {
			if err := ingestFile(db, r, path, src.parse, loc, logger, &res); err != nil {
				return res, err
			}
		}
	}
	return res, nil
}

// source is one tool's transcript directory. quiet marks a default dir the
// user never configured, whose absence is expected and not logged.
type source struct {
	dir   string
	parse parser
	skip  string
	quiet bool
}

// sources lists the Claude Code and Pi transcript dirs in cfg.
func sources(cfg config.Sessions) []source {
	return []source{
		{dir: cfg.ClaudeDir, parse: ParseClaude, skip: "subagents", quiet: cfg.ClaudeDirDefault},
		{dir: cfg.PiDir, parse: ParsePi, quiet: cfg.PiDirDefault},
	}
}

// transcripts lists *.jsonl files under src.dir, skipping any directory
// named src.skip. A missing dir yields none and is logged unless src.quiet;
// an empty dir is silent.
func transcripts(src source, logger *log.Logger) ([]string, error) {
	dir, skip := src.dir, src.skip
	if strings.TrimSpace(dir) == "" {
		return nil, nil
	}
	var paths []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) && path == dir {
				if !src.quiet {
					logf(logger, "sessions: skip %s: not found", dir)
				}
				return fs.SkipAll
			}
			return err
		}
		if d.IsDir() {
			if skip != "" && d.Name() == skip {
				return fs.SkipDir
			}
			return nil
		}
		if d.Type().IsRegular() && strings.HasSuffix(d.Name(), ".jsonl") {
			paths = append(paths, path)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("list transcripts in %s: %w", dir, err)
	}
	return paths, nil
}

func ingestFile(db Store, r *Resolver, path string, parse parser, loc *time.Location, logger *log.Logger, res *IngestResult) error {
	info, err := os.Stat(path)
	if err != nil {
		logf(logger, "sessions: skip %s: %v", path, err)
		res.Failed++
		return nil
	}
	cursor := fmt.Sprintf("%d|%d", info.Size(), info.ModTime().UnixNano())
	state, err := db.SyncState(path)
	switch {
	case err == nil && state.Cursor == cursor:
		res.Unchanged++
		return nil
	case err != nil && !errors.Is(err, store.ErrNotFound):
		return fmt.Errorf("sessions: %w", err)
	}

	parsed, err := readTranscript(path, parse, loc)
	if err != nil {
		logf(logger, "sessions: skip %s: %v", path, err)
		res.Failed++
	} else {
		events := sessionEvents(r, parsed.Days, path, loc)
		if err := db.ReplaceSessionEvents(path, events); err != nil {
			return fmt.Errorf("sessions: %w", err)
		}
		res.Read++
		res.Events += len(events)
	}
	if _, err := db.SetSyncCursor(path, cursor); err != nil {
		return fmt.Errorf("sessions: %w", err)
	}
	return nil
}

func readTranscript(path string, parse parser, loc *time.Location) (Parsed, error) {
	f, err := os.Open(path)
	if err != nil {
		return Parsed{}, err
	}
	defer f.Close()
	return parse(f, loc)
}

// sessionEvents turns resolved session-days into store rows, one per
// (session-day, project). Days the resolver drops produce no rows.
func sessionEvents(r *Resolver, days []SessionDay, path string, loc *time.Location) []store.Event {
	var events []store.Event
	for _, day := range days {
		start, err := time.ParseInLocation(dayLayout, day.Day, loc)
		if err != nil {
			continue
		}
		id := sessionID(day, path)
		for _, a := range r.Resolve(day) {
			events = append(events, store.Event{
				Kind:        store.KindSession,
				Hash:        store.SessionHash(string(day.Tool), id, day.Day, a.Slug),
				RepoPath:    path,
				ProjectSlug: a.Slug,
				OccurredAt:  start,
				Branch:      day.Branch,
				Subject:     joinCapped(day.Prompts, "\n", maxSubjectBytes),
				Body:        strings.Join(firstN(a.Edited, maxBodyPaths), "\n"),
				FileCount:   len(a.Edited),
				Tool:        string(day.Tool),
				Models:      strings.Join(day.Models, ","),
				SessionID:   id,
				Bucket:      a.Bucket,
			})
		}
	}
	return events
}

// sessionID is the transcript's session id, or its file name without
// .jsonl when the transcript carried none.
func sessionID(day SessionDay, path string) string {
	if id := strings.TrimSpace(day.SessionID); id != "" {
		return id
	}
	return strings.TrimSuffix(filepath.Base(path), ".jsonl")
}

// joinCapped joins parts with sep and cuts the result to at most limit
// bytes without splitting a UTF-8 sequence.
func joinCapped(parts []string, sep string, limit int) string {
	s := strings.Join(parts, sep)
	if len(s) <= limit {
		return s
	}
	s = s[:limit]
	for len(s) > 0 && !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}

func firstN(items []string, n int) []string {
	if len(items) <= n {
		return items
	}
	return items[:n]
}

func logf(logger *log.Logger, format string, args ...any) {
	if logger != nil {
		logger.Printf(format, args...)
	}
}
