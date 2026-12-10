package store

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
)

// SessionHash is the stable identity of one session's work on one project
// on one day: sha256(tool | session_id | day | project_slug), hex-encoded.
func SessionHash(tool, sessionID, day, projectSlug string) string {
	sum := sha256.Sum256([]byte(tool + "|" + sessionID + "|" + day + "|" + projectSlug))
	return hex.EncodeToString(sum[:])
}

// ReplaceSessionEvents makes events the complete set of session rows for one
// transcript, in one transaction. Session rows previously stored for the
// transcript but missing from events are deleted, so a session-day whose
// project changed (say from the fallback to a repo) leaves no stale row.
// Each event is upserted on its hash: a row with the same hash from another
// transcript is replaced, never duplicated.
//
// Every event must be a valid session event whose RepoPath is transcript.
// On any error nothing changes. Commit and file-touch rows are untouched.
func (db *DB) ReplaceSessionEvents(transcript string, events []Event) error {
	if transcript == "" {
		return fmt.Errorf("replace session events: transcript path is required")
	}
	for i, e := range events {
		if e.Kind != KindSession || e.RepoPath != transcript {
			return fmt.Errorf("replace session events %s: event %d is not a session event for this transcript", transcript, i)
		}
		if err := validateEvent(e); err != nil {
			return fmt.Errorf("replace session events %s: event %d: %w", transcript, i, err)
		}
	}
	tx, err := db.sql.Begin()
	if err != nil {
		return fmt.Errorf("replace session events %s: %w", transcript, err)
	}
	if _, err := tx.Exec(`DELETE FROM events WHERE kind = ? AND repo_path = ?`, string(KindSession), transcript); err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("replace session events %s: %w", transcript, err)
	}
	for _, e := range events {
		if _, err := tx.Exec(upsertSessionSQL,
			string(KindSession), e.Hash, e.RepoPath, e.ProjectSlug, formatTime(e.OccurredAt),
			e.Branch, e.Subject, e.Body, e.FileCount, e.FileSample,
			e.Tool, e.Models, e.SessionID, e.Bucket,
		); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("replace session events %s: %w", transcript, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("replace session events %s: %w", transcript, err)
	}
	return nil
}

// SessionPrompts returns a session event's prompts. Ingest stores them
// joined with newlines in Subject; a prompt with its own newlines splits
// into several lines, which keeps order. Empty lines are dropped.
func (e Event) SessionPrompts() []string { return splitNonEmpty(e.Subject, "\n") }

// SessionEdited returns a session event's edited-path sample from Body.
func (e Event) SessionEdited() []string { return splitNonEmpty(e.Body, "\n") }

// SessionModels returns a session event's models from the comma-joined Models.
func (e Event) SessionModels() []string { return splitNonEmpty(e.Models, ",") }

func splitNonEmpty(s, sep string) []string {
	out := []string{}
	for _, part := range strings.Split(s, sep) {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

// SessionEventsBySlug returns one project's session events, oldest first.
func (db *DB) SessionEventsBySlug(slug string) ([]Event, error) {
	if slug == "" {
		return nil, fmt.Errorf("session events: project slug is required")
	}
	rows, err := db.sql.Query(eventSelect+` WHERE kind = ? AND project_slug = ? ORDER BY occurred_at, id`, string(KindSession), slug)
	if err != nil {
		return nil, fmt.Errorf("session events %s: %w", slug, err)
	}
	defer rows.Close()
	var events []Event
	for rows.Next() {
		event, err := scanEvent(rows)
		if err != nil {
			return nil, fmt.Errorf("session events %s: %w", slug, err)
		}
		events = append(events, event)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("session events %s: %w", slug, err)
	}
	return events, nil
}

// EventsByKind returns every event of one kind, oldest first.
func (db *DB) EventsByKind(kind Kind) ([]Event, error) {
	rows, err := db.sql.Query(eventSelect+` WHERE kind = ? ORDER BY occurred_at, id`, string(kind))
	if err != nil {
		return nil, fmt.Errorf("events by kind %s: %w", kind, err)
	}
	defer rows.Close()
	var events []Event
	for rows.Next() {
		event, err := scanEvent(rows)
		if err != nil {
			return nil, fmt.Errorf("events by kind %s: %w", kind, err)
		}
		events = append(events, event)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("events by kind %s: %w", kind, err)
	}
	return events, nil
}

const upsertSessionSQL = `
	INSERT INTO events (
		kind, hash, repo_path, project_slug, occurred_at,
		branch, subject, body, file_count, file_sample,
		tool, models, session_id, bucket
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(hash) WHERE hash IS NOT NULL DO UPDATE SET
		repo_path = excluded.repo_path,
		project_slug = excluded.project_slug,
		occurred_at = excluded.occurred_at,
		branch = excluded.branch,
		subject = excluded.subject,
		body = excluded.body,
		file_count = excluded.file_count,
		file_sample = excluded.file_sample,
		tool = excluded.tool,
		models = excluded.models,
		session_id = excluded.session_id,
		bucket = excluded.bucket`
