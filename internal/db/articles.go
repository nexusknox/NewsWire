package db

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// Article is a news item collected from a source's feed. Its category is
// the category of its source.
type Article struct {
	SourceID    int64
	Title       string
	Description string
	URL         string // normalized; unique across all articles
	ImageURL    string
	PublishedAt time.Time
}

// InsertArticles stores articles for one source, skipping any whose URL is
// already stored, and returns how many were newly inserted.
//
// Duplicates are rejected by the UNIQUE constraint on articles.url, so this
// stays correct even if two fetches of the same feed overlap.
func InsertArticles(ctx context.Context, conn *sql.DB, articles []Article) (int, error) {
	if len(articles) == 0 {
		return 0, nil
	}

	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("db: begin insert articles: %w", err)
	}
	defer tx.Rollback() // no-op after Commit

	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO articles (source_id, title, description, url, image_url, published_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(url) DO NOTHING`)
	if err != nil {
		return 0, fmt.Errorf("db: prepare insert article: %w", err)
	}
	defer stmt.Close()

	inserted := 0
	for _, a := range articles {
		res, err := stmt.ExecContext(ctx, a.SourceID, a.Title, a.Description, a.URL, a.ImageURL,
			a.PublishedAt.UTC().Format(time.RFC3339))
		if err != nil {
			return 0, fmt.Errorf("db: insert article %q: %w", a.URL, err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return 0, err
		}
		inserted += int(n)
	}

	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("db: commit articles: %w", err)
	}
	return inserted, nil
}

// CountArticles returns the number of stored articles.
func CountArticles(ctx context.Context, conn *sql.DB) (int, error) {
	var n int
	err := conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM articles`).Scan(&n)
	return n, err
}

// FeedArticle is an article as shown in the public news feed, together with
// the name of the source it came from.
type FeedArticle struct {
	ID          int64
	Title       string
	Description string
	URL         string
	ImageURL    string
	PublishedAt time.Time
	SourceName  string
}

// feedColumns are the columns scanned by scanFeedArticles, in order.
const feedColumns = `a.id, a.title, a.description, a.url, a.image_url, a.published_at, s.name`

// ListLatestArticles returns up to limit articles, newest publication date
// first, skipping the first offset. Articles published at the same moment
// are ordered newest-inserted first so pages are stable.
func ListLatestArticles(ctx context.Context, conn *sql.DB, limit, offset int) ([]FeedArticle, error) {
	rows, err := conn.QueryContext(ctx, `
		SELECT `+feedColumns+`
		FROM articles a
		JOIN sources s ON s.id = a.source_id
		ORDER BY a.published_at DESC, a.id DESC
		LIMIT ? OFFSET ?`, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("db: list articles: %w", err)
	}
	return scanFeedArticles(rows)
}

// scanFeedArticles reads every row of a query selecting feedColumns and
// closes rows.
func scanFeedArticles(rows *sql.Rows) ([]FeedArticle, error) {
	defer rows.Close()

	var articles []FeedArticle
	for rows.Next() {
		var a FeedArticle
		var published string
		if err := rows.Scan(&a.ID, &a.Title, &a.Description, &a.URL, &a.ImageURL, &published, &a.SourceName); err != nil {
			return nil, fmt.Errorf("db: scan article: %w", err)
		}
		// Stored by InsertArticles as UTC RFC 3339; a bad value only
		// loses the date, it doesn't hide the article.
		a.PublishedAt, _ = time.Parse(time.RFC3339, published)
		articles = append(articles, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("db: read articles: %w", err)
	}
	return articles, nil
}
