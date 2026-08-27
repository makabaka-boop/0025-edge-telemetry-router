// Package store provides SQLite persistence for frames, devices, events and
// route logs. All access goes through the Store type, which owns the *sql.DB.
package store

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

// Store is the SQLite-backed persistence layer.
type Store struct {
	db *sql.DB
}

// Open creates the database directory, opens the SQLite file, applies pragmas
// and runs migrations. It returns a ready-to-use Store.
func Open(path string) (*Store, error) {
	dir := filepath.Dir(path)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("create db dir: %w", err)
		}
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	if _, err := db.Exec("PRAGMA journal_mode=WAL; PRAGMA busy_timeout=5000; PRAGMA foreign_keys=on;"); err != nil {
		db.Close()
		return nil, fmt.Errorf("apply pragmas: %w", err)
	}
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// Close releases the underlying database handle.
func (s *Store) Close() error { return s.db.Close() }

// DB exposes the raw handle for tests needing direct inspection.
func (s *Store) DB() *sql.DB { return s.db }

// Ping verifies the underlying SQLite connection is alive. It backs the HTTP
// health check so operators can distinguish a serving-but-broken store from a
// fully healthy instance.
func (s *Store) Ping() error {
	if err := s.db.Ping(); err != nil {
		return fmt.Errorf("ping: %w", err)
	}
	return nil
}

func (s *Store) migrate() error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS devices (
			device_id TEXT PRIMARY KEY,
			device_type TEXT NOT NULL,
			device_name TEXT NOT NULL DEFAULT '',
			firmware_version TEXT NOT NULL DEFAULT '',
			state TEXT NOT NULL DEFAULT 'normal',
			last_seen_at_ms INTEGER NOT NULL DEFAULT 0,
			first_seen_at_ms INTEGER NOT NULL DEFAULT 0,
			created_at_ms INTEGER NOT NULL DEFAULT 0,
			updated_at_ms INTEGER NOT NULL DEFAULT 0,
			last_fields_json TEXT NOT NULL DEFAULT '{}'
		);`,
		`CREATE TABLE IF NOT EXISTS ingest_frames (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			device_id TEXT NOT NULL,
			seq_no INTEGER NOT NULL,
			timestamp_ms INTEGER NOT NULL,
			received_at_ms INTEGER NOT NULL,
			frame_format TEXT NOT NULL,
			payload_raw TEXT NOT NULL,
			parser_name TEXT NOT NULL DEFAULT '',
			crc_valid INTEGER NOT NULL DEFAULT 0,
			state TEXT NOT NULL,
			error_code TEXT NOT NULL DEFAULT '',
			error_message TEXT NOT NULL DEFAULT '',
			dedupe_key TEXT NOT NULL UNIQUE
		);`,
		`CREATE TABLE IF NOT EXISTS frame_field_changes (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			frame_id INTEGER NOT NULL,
			device_id TEXT NOT NULL,
			field_name TEXT NOT NULL,
			old_value TEXT NOT NULL DEFAULT '',
			new_value TEXT NOT NULL DEFAULT '',
			changed_at_ms INTEGER NOT NULL,
			source TEXT NOT NULL DEFAULT '',
			FOREIGN KEY (frame_id) REFERENCES ingest_frames(id)
		);`,
		`CREATE TABLE IF NOT EXISTS events (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			device_id TEXT NOT NULL,
			rule_name TEXT NOT NULL,
			rule_type TEXT NOT NULL,
			severity TEXT NOT NULL,
			hit_value TEXT NOT NULL DEFAULT '',
			occurred_at_ms INTEGER NOT NULL,
			created_at_ms INTEGER NOT NULL,
			status TEXT NOT NULL DEFAULT 'created',
			routed_stream TEXT NOT NULL DEFAULT ''
		);`,
		`CREATE TABLE IF NOT EXISTS event_route_logs (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			event_id INTEGER NOT NULL,
			stream_name TEXT NOT NULL,
			severity TEXT NOT NULL,
			routed_at_ms INTEGER NOT NULL,
			success INTEGER NOT NULL DEFAULT 0,
			error_message TEXT NOT NULL DEFAULT '',
			FOREIGN KEY (event_id) REFERENCES events(id)
		);`,
		`CREATE INDEX IF NOT EXISTS idx_events_device_time ON events(device_id, occurred_at_ms);`,
		`CREATE INDEX IF NOT EXISTS idx_events_severity_time ON events(severity, occurred_at_ms);`,
		`CREATE INDEX IF NOT EXISTS idx_events_rule_name ON events(rule_name);`,
		`CREATE INDEX IF NOT EXISTS idx_frames_device_seq ON ingest_frames(device_id, seq_no);`,
		`CREATE INDEX IF NOT EXISTS idx_changes_frame ON frame_field_changes(frame_id);`,
		`CREATE INDEX IF NOT EXISTS idx_route_logs_event ON event_route_logs(event_id);`,
	}
	for _, q := range stmts {
		if _, err := s.db.Exec(q); err != nil {
			return fmt.Errorf("migrate: %w", err)
		}
	}
	return nil
}

// NowMS returns the current epoch milliseconds.
func NowMS() int64 { return time.Now().UnixMilli() }
