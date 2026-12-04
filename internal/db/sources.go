package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

var (
	// ErrNotFound is returned when a requested row does not exist.
	ErrNotFound = errors.New("not found")
	// ErrDuplicateFeed is returned when a feed URL is already registered.
	ErrDuplicateFeed = errors.New("a source with this feed URL already exists")
)

// Category groups sources (and, later, their articles).
type Category struct {
	ID   int64
	Name string
	Slug string
}

// Source is an RSS feed registered by an administrator.
type Source struct {
	ID           int64
	Name         string
	WebsiteURL   string
	FeedURL      string
	CategoryID   int64
	CategoryName string // populated by reads only
	Enabled      bool
	CreatedAt    string // populated by reads only

	// Outcome of the most recent fetch; empty if never fetched or no error.
	LastFetchedAt  string // populated by reads only
	LastFetchError string // populated by reads only
}

// ListCategories returns all categories ordered by name.
func ListCategories(ctx context.Context, conn *sql.DB) ([]Category, error) {
	rows, err := conn.QueryContext(ctx, `SELECT id, name, slug FROM categories ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("db: list categories: %w", err)
	}
	defer rows.Close()

	var cats []Category
	for rows.Next() {
		var c Category
		if err := rows.Scan(&c.ID, &c.Name, &c.Slug); err != nil {
			return nil, fmt.Errorf("db: scan category: %w", err)
		}
		cats = append(cats, c)
	}
	return cats, rows.Err()
}

const selectSource = `
	SELECT s.id, s.name, s.website_url, s.feed_url,
	       COALESCE(s.category_id, 0), COALESCE(c.name, ''), s.enabled, s.created_at,
	       COALESCE(s.last_fetched_at, ''), COALESCE(s.last_fetch_error, '')
	FROM sources s
	LEFT JOIN categories c ON c.id = s.category_id`

func scanSource(row interface{ Scan(...any) error }) (Source, error) {
	var s Source
	err := row.Scan(&s.ID, &s.Name, &s.WebsiteURL, &s.FeedURL,
		&s.CategoryID, &s.CategoryName, &s.Enabled, &s.CreatedAt,
		&s.LastFetchedAt, &s.LastFetchError)
	return s, err
}

// ListSources returns all sources ordered by name.
func ListSources(ctx context.Context, conn *sql.DB) ([]Source, error) {
	return querySources(ctx, conn, selectSource+` ORDER BY s.name COLLATE NOCASE, s.id`)
}

// ListEnabledSources returns the sources that should be fetched.
func ListEnabledSources(ctx context.Context, conn *sql.DB) ([]Source, error) {
	return querySources(ctx, conn, selectSource+` WHERE s.enabled = 1 ORDER BY s.name COLLATE NOCASE, s.id`)
}

// RecordFetch stores when a source was last fetched and the error, if any.
// An empty errMsg clears the previous error.
func RecordFetch(ctx context.Context, conn *sql.DB, id int64, fetchedAt time.Time, errMsg string) error {
	_, err := conn.ExecContext(ctx,
		`UPDATE sources SET last_fetched_at = ?, last_fetch_error = NULLIF(?, '') WHERE id = ?`,
		fetchedAt.UTC().Format(time.RFC3339), errMsg, id)
	if err != nil {
		return fmt.Errorf("db: record fetch for source %d: %w", id, err)
	}
	return nil
}

func querySources(ctx context.Context, conn *sql.DB, query string) ([]Source, error) {
	rows, err := conn.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("db: list sources: %w", err)
	}
	defer rows.Close()

	var sources []Source
	for rows.Next() {
		s, err := scanSource(rows)
		if err != nil {
			return nil, fmt.Errorf("db: scan source: %w", err)
		}
		sources = append(sources, s)
	}
	return sources, rows.Err()
}

// GetSource returns the source with the given ID, or ErrNotFound.
func GetSource(ctx context.Context, conn *sql.DB, id int64) (Source, error) {
	s, err := scanSource(conn.QueryRowContext(ctx, selectSource+` WHERE s.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Source{}, ErrNotFound
	}
	if err != nil {
		return Source{}, fmt.Errorf("db: get source %d: %w", id, err)
	}
	return s, nil
}

// CreateSource inserts a new source and returns its ID.
// It returns ErrDuplicateFeed if the feed URL is already registered.
func CreateSource(ctx context.Context, conn *sql.DB, s Source) (int64, error) {
	res, err := conn.ExecContext(ctx,
		`INSERT INTO sources (name, website_url, feed_url, category_id, enabled) VALUES (?, ?, ?, ?, ?)`,
		s.Name, s.WebsiteURL, s.FeedURL, s.CategoryID, s.Enabled)
	if isUniqueViolation(err) {
		return 0, ErrDuplicateFeed
	}
	if err != nil {
		return 0, fmt.Errorf("db: create source: %w", err)
	}
	return res.LastInsertId()
}

// UpdateSource saves all editable fields of an existing source.
// It returns ErrNotFound or ErrDuplicateFeed where appropriate.
func UpdateSource(ctx context.Context, conn *sql.DB, s Source) error {
	res, err := conn.ExecContext(ctx,
		`UPDATE sources SET name = ?, website_url = ?, feed_url = ?, category_id = ?, enabled = ? WHERE id = ?`,
		s.Name, s.WebsiteURL, s.FeedURL, s.CategoryID, s.Enabled, s.ID)
	if isUniqueViolation(err) {
		return ErrDuplicateFeed
	}
	if err != nil {
		return fmt.Errorf("db: update source %d: %w", s.ID, err)
	}
	return requireOneRow(res)
}

// SetSourceEnabled turns fetching on or off for a source.
func SetSourceEnabled(ctx context.Context, conn *sql.DB, id int64, enabled bool) error {
	res, err := conn.ExecContext(ctx, `UPDATE sources SET enabled = ? WHERE id = ?`, enabled, id)
	if err != nil {
		return fmt.Errorf("db: set source %d enabled: %w", id, err)
	}
	return requireOneRow(res)
}

// DeleteSource removes a source. Its articles are removed by ON DELETE CASCADE.
func DeleteSource(ctx context.Context, conn *sql.DB, id int64) error {
	res, err := conn.ExecContext(ctx, `DELETE FROM sources WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("db: delete source %d: %w", id, err)
	}
	return requireOneRow(res)
}

func requireOneRow(res sql.Result) error {
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func isUniqueViolation(err error) bool {
	var se *sqlite.Error
	return errors.As(err, &se) && se.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE
}
