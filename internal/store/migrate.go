package store

import (
	"database/sql"
	"fmt"
)

// schemaVersionLatest is the newest schema this binary knows. Open migrates
// older databases up to it, one step at a time.
const schemaVersionLatest = 2

const schemaV1SQL = `
CREATE TABLE projects (
    id INTEGER PRIMARY KEY,
    slug TEXT NOT NULL UNIQUE,
    name TEXT NOT NULL,
    root_path TEXT NOT NULL,
    bucket TEXT NOT NULL DEFAULT ''
);

CREATE TABLE events (
    id INTEGER PRIMARY KEY,
    kind TEXT NOT NULL,
    hash TEXT,
    repo_path TEXT NOT NULL,
    project_slug TEXT NOT NULL DEFAULT '',
    occurred_at TEXT NOT NULL,
    branch TEXT NOT NULL DEFAULT '',
    subject TEXT NOT NULL DEFAULT '',
    body TEXT NOT NULL DEFAULT '',
    file_count INTEGER NOT NULL DEFAULT 0,
    file_sample TEXT NOT NULL DEFAULT ''
);

CREATE UNIQUE INDEX events_hash ON events(hash) WHERE hash IS NOT NULL;
CREATE INDEX events_repo_time ON events(repo_path, occurred_at);

CREATE TABLE day_presence (
    id INTEGER PRIMARY KEY,
    project_slug TEXT NOT NULL,
    day TEXT NOT NULL,
    worked INTEGER NOT NULL,
    source TEXT NOT NULL,
    branch TEXT NOT NULL DEFAULT '',
    ticket TEXT NOT NULL DEFAULT '',
    commit_hashes TEXT NOT NULL DEFAULT '',
    file_count INTEGER NOT NULL DEFAULT 0,
    file_sample TEXT NOT NULL DEFAULT '',
    UNIQUE(project_slug, day)
);

CREATE TABLE sync_state (
    repo_path TEXT PRIMARY KEY,
    cursor TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
`

// schemaV2SQL adds session events to the shared events stream. Existing rows
// get empty strings, which mean "not a session" (git or file events).
const schemaV2SQL = `
ALTER TABLE events ADD COLUMN tool TEXT NOT NULL DEFAULT '';
ALTER TABLE events ADD COLUMN models TEXT NOT NULL DEFAULT '';
ALTER TABLE events ADD COLUMN session_id TEXT NOT NULL DEFAULT '';
ALTER TABLE events ADD COLUMN bucket TEXT NOT NULL DEFAULT '';
`

// migrations[i] takes a database from version i to i+1.
var migrations = []string{schemaV1SQL, schemaV2SQL}

func migrate(sqlDB *sql.DB) error {
	version, err := schemaVersion(sqlDB)
	if err != nil {
		return err
	}
	if version > schemaVersionLatest {
		return fmt.Errorf("schema v%d is newer than this binary (v%d)", version, schemaVersionLatest)
	}
	for ; version < schemaVersionLatest; version++ {
		if err := applyMigration(sqlDB, version+1, migrations[version]); err != nil {
			return err
		}
	}
	return nil
}

// applyMigration runs one step and records its version in one transaction,
// so a failed step leaves the database at the previous version.
func applyMigration(sqlDB *sql.DB, to int, stmts string) error {
	tx, err := sqlDB.Begin()
	if err != nil {
		return fmt.Errorf("begin migration v%d: %w", to, err)
	}
	if _, err := tx.Exec(stmts); err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("apply schema v%d: %w", to, err)
	}
	if _, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", to)); err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("set schema version v%d: %w", to, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit migration v%d: %w", to, err)
	}
	return nil
}

func schemaVersion(sqlDB *sql.DB) (int, error) {
	var version int
	if err := sqlDB.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return 0, fmt.Errorf("read schema version: %w", err)
	}
	return version, nil
}
