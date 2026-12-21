// Package store owns the two SQLite databases (core.db, runtime.db).
package store

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite"
)

// Store wraps both database handles.
type Store struct {
	Core    *sql.DB
	Runtime *sql.DB
	DataDir string
}

func openDB(path string) (*sql.DB, error) {
	dsn := "file:" + path + "?_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=busy_timeout(10000)&_pragma=foreign_keys(1)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	for _, pragma := range []string{
		"pragma journal_mode = wal",
		"pragma synchronous = normal",
		"pragma busy_timeout = 10000",
		"pragma foreign_keys = on",
	} {
		if _, err := db.Exec(pragma); err != nil {
			return nil, fmt.Errorf("%s: %w", pragma, err)
		}
	}
	return db, nil
}

// Open opens (and migrates) both databases inside dataDir.
func Open(dataDir string) (*Store, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{DataDir: dataDir}
	var err error
	if s.Core, err = openDB(filepath.Join(dataDir, "core.db")); err != nil {
		return nil, fmt.Errorf("core.db: %w", err)
	}
	if s.Runtime, err = openDB(filepath.Join(dataDir, "runtime.db")); err != nil {
		return nil, fmt.Errorf("runtime.db: %w", err)
	}
	if err := migrate(s.Core, coreMigrations); err != nil {
		return nil, fmt.Errorf("core.db migrate: %w", err)
	}
	if err := migrate(s.Runtime, runtimeMigrations); err != nil {
		return nil, fmt.Errorf("runtime.db migrate: %w", err)
	}
	return s, nil
}

// Close checkpoints (TRUNCATE) and closes both databases on clean stop.
func (s *Store) Close() error {
	for _, db := range []*sql.DB{s.Core, s.Runtime} {
		if db == nil {
			continue
		}
		_, _ = db.Exec("pragma wal_checkpoint(TRUNCATE)")
		_ = db.Close()
	}
	return nil
}

// SchemaVersion returns the applied schema version of a database.
func SchemaVersion(db *sql.DB) int {
	var v int
	_ = db.QueryRow("select coalesce(max(version), 0) from schema_version").Scan(&v)
	return v
}

func migrate(db *sql.DB, steps [][]string) error {
	if _, err := db.Exec(`create table if not exists schema_version (version integer primary key, applied_at integer not null)`); err != nil {
		return err
	}
	var current int
	if err := db.QueryRow("select coalesce(max(version), 0) from schema_version").Scan(&current); err != nil {
		return err
	}
	for i, statements := range steps {
		version := i + 1
		if version <= current {
			continue
		}
		tx, err := db.Begin()
		if err != nil {
			return err
		}
		for _, stmt := range statements {
			if _, err := tx.Exec(stmt); err != nil {
				tx.Rollback()
				return fmt.Errorf("v%d: %q: %w", version, firstLine(stmt), err)
			}
		}
		if _, err := tx.Exec("insert into schema_version(version, applied_at) values (?, strftime('%s','now'))", version); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

func firstLine(s string) string {
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			return s[:i]
		}
	}
	return s
}

func hasColumn(db *sql.DB, table, column string) bool {
	var n int
	if err := db.QueryRow("select count(*) from pragma_table_info(?) where name = ?", table, column).Scan(&n); err != nil {
		return false
	}
	return n > 0
}
