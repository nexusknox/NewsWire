// Package db manages the SQLite connection and schema migrations.
package db

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite" // pure-Go SQLite driver, registers "sqlite"
)

// migrations are applied in order. Each entry's index+1 is its schema version.
// Never edit an existing migration once released; append a new one instead.
var migrations = []string{
	// 1: initial schema.
	`
	CREATE TABLE categories (
		id   INTEGER PRIMARY KEY,
		name TEXT NOT NULL UNIQUE,
		slug TEXT NOT NULL UNIQUE
	);

	CREATE TABLE sources (
		id          INTEGER PRIMARY KEY,
		name        TEXT    NOT NULL,
		website_url TEXT    NOT NULL,
		feed_url    TEXT    NOT NULL UNIQUE,
		category_id INTEGER REFERENCES categories(id) ON DELETE SET NULL,
		enabled     INTEGER NOT NULL DEFAULT 1,
		created_at  TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
	);

	CREATE TABLE articles (
		id           INTEGER PRIMARY KEY,
		source_id    INTEGER NOT NULL REFERENCES sources(id) ON DELETE CASCADE,
		title        TEXT    NOT NULL,
		description  TEXT    NOT NULL DEFAULT '',
		url          TEXT    NOT NULL UNIQUE, -- normalized original URL; prevents duplicates
		image_url    TEXT    NOT NULL DEFAULT '',
		published_at TEXT    NOT NULL,
		created_at   TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
	);

	CREATE INDEX idx_articles_published_at ON articles(published_at DESC);
	CREATE INDEX idx_articles_source_id    ON articles(source_id);
	CREATE INDEX idx_sources_category_id   ON sources(category_id);
	`,

	// 2: seed the default categories every source is assigned to.
	`
	INSERT OR IGNORE INTO categories (name, slug) VALUES
		('Technology',    'technology'),
		('Business',      'business'),
		('Politics',      'politics'),
		('Science',       'science'),
		('Sports',        'sports'),
		('Entertainment', 'entertainment'),
		('World News',    'world-news');
	`,

	// 3: record the outcome of the most recent fetch of each source.
	`
	ALTER TABLE sources ADD COLUMN last_fetched_at  TEXT;
	ALTER TABLE sources ADD COLUMN last_fetch_error TEXT;
	`,

	// 4: the homepage pages through articles by (published_at, id); index
	// both so each page is read straight from the index.
	`
	DROP INDEX idx_articles_published_at;
	CREATE INDEX idx_articles_published_id ON articles(published_at DESC, id DESC);
	`,

	// 5: full-text search over article titles and descriptions. The FTS5
	// table is an external-content index: it stores only the search index
	// and reads the text from articles, so nothing is duplicated. Triggers
	// keep it in sync; 'rebuild' indexes the articles that already exist.
	`
	CREATE VIRTUAL TABLE articles_fts USING fts5(
		title,
		description,
		content='articles',
		content_rowid='id',
		tokenize='unicode61 remove_diacritics 2'
	);

	CREATE TRIGGER articles_fts_after_insert AFTER INSERT ON articles BEGIN
		INSERT INTO articles_fts(rowid, title, description)
		VALUES (new.id, new.title, new.description);
	END;

	CREATE TRIGGER articles_fts_after_delete AFTER DELETE ON articles BEGIN
		INSERT INTO articles_fts(articles_fts, rowid, title, description)
		VALUES ('delete', old.id, old.title, old.description);
	END;

	CREATE TRIGGER articles_fts_after_update AFTER UPDATE OF title, description ON articles BEGIN
		INSERT INTO articles_fts(articles_fts, rowid, title, description)
		VALUES ('delete', old.id, old.title, old.description);
		INSERT INTO articles_fts(rowid, title, description)
		VALUES (new.id, new.title, new.description);
	END;

	INSERT INTO articles_fts(articles_fts) VALUES ('rebuild');
	`,

	// 6: category pages list the articles of a few sources newest first.
	// With an index on source_id alone SQLite had to read and sort every
	// article in the category for each page; ordering the index by date as
	// well lets it read only the newest rows of each source. The new index
	// still starts with source_id, so it also serves the cascade delete and
	// the per-source counts the old one did.
	`
	CREATE INDEX idx_articles_source_published ON articles(source_id, published_at DESC, id DESC);
	DROP INDEX idx_articles_source_id;
	`,
}

// Open opens (creating if needed) the SQLite database at path and brings
// its schema up to date.
func Open(ctx context.Context, path string) (*sql.DB, error) {
	if dir := filepath.Dir(path); dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("db: create directory %q: %w", dir, err)
		}
	}

	// _txlock=immediate makes every transaction take the write lock at
	// BEGIN. A deferred transaction that reads first and then writes can't
	// wait for the lock if another connection wrote in between; SQLite
	// fails it at once with SQLITE_BUSY. Taking the lock up front lets
	// busy_timeout queue concurrent writers (such as parallel feed fetches)
	// instead. Plain queries outside transactions are unaffected.
	dsn := "file:" + filepath.ToSlash(path) +
		"?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_txlock=immediate"
	conn, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("db: open %q: %w", path, err)
	}
	if err := conn.PingContext(ctx); err != nil {
		conn.Close()
		return nil, fmt.Errorf("db: connect %q: %w", path, err)
	}
	if err := migrate(ctx, conn); err != nil {
		conn.Close()
		return nil, err
	}
	return conn, nil
}

// SchemaVersion returns the currently applied schema version.
func SchemaVersion(ctx context.Context, conn *sql.DB) (int, error) {
	var v int
	err := conn.QueryRowContext(ctx, `SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&v)
	return v, err
}

func migrate(ctx context.Context, conn *sql.DB) error {
	if _, err := conn.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version    INTEGER PRIMARY KEY,
			applied_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
		)`); err != nil {
		return fmt.Errorf("db: create schema_migrations: %w", err)
	}

	current, err := SchemaVersion(ctx, conn)
	if err != nil {
		return fmt.Errorf("db: read schema version: %w", err)
	}

	for i := current; i < len(migrations); i++ {
		version := i + 1
		if err := applyMigration(ctx, conn, version, migrations[i]); err != nil {
			return err
		}
	}
	return nil
}

func applyMigration(ctx context.Context, conn *sql.DB, version int, stmt string) error {
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("db: begin migration %d: %w", version, err)
	}
	defer tx.Rollback() // no-op after Commit

	if _, err := tx.ExecContext(ctx, stmt); err != nil {
		return fmt.Errorf("db: apply migration %d: %w", version, err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations (version) VALUES (?)`, version); err != nil {
		return fmt.Errorf("db: record migration %d: %w", version, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("db: commit migration %d: %w", version, err)
	}
	return nil
}
