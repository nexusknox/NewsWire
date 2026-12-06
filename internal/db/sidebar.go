package db

import (
	"context"
	"database/sql"
	"fmt"
)

// CategoryCount is a category with the number of articles in it.
type CategoryCount struct {
	Category
	Articles int
}

// SourceCount is a news source with the number of articles collected from it.
type SourceCount struct {
	ID         int64
	Name       string
	WebsiteURL string
	Articles   int
}

// PopularCategories returns categories that have at least one article,
// most articles first (ties by name), at most limit of them.
func PopularCategories(ctx context.Context, conn *sql.DB, limit int) ([]CategoryCount, error) {
	rows, err := conn.QueryContext(ctx, `
		SELECT c.id, c.name, c.slug, COUNT(a.id) AS n
		FROM categories c
		JOIN sources s ON s.category_id = c.id
		JOIN articles a ON a.source_id = s.id
		GROUP BY c.id
		ORDER BY n DESC, c.name
		LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("db: popular categories: %w", err)
	}
	defer rows.Close()

	var out []CategoryCount
	for rows.Next() {
		var c CategoryCount
		if err := rows.Scan(&c.ID, &c.Name, &c.Slug, &c.Articles); err != nil {
			return nil, fmt.Errorf("db: scan popular category: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// TopSources returns the sources with the most collected articles, most
// first (ties by name), at most limit of them. Sources with no articles are
// left out.
func TopSources(ctx context.Context, conn *sql.DB, limit int) ([]SourceCount, error) {
	rows, err := conn.QueryContext(ctx, `
		SELECT s.id, s.name, s.website_url, COUNT(a.id) AS n
		FROM sources s
		JOIN articles a ON a.source_id = s.id
		GROUP BY s.id
		ORDER BY n DESC, s.name
		LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("db: top sources: %w", err)
	}
	defer rows.Close()

	var out []SourceCount
	for rows.Next() {
		var s SourceCount
		if err := rows.Scan(&s.ID, &s.Name, &s.WebsiteURL, &s.Articles); err != nil {
			return nil, fmt.Errorf("db: scan top source: %w", err)
		}
		out = append(out, s)
	}
	return out, rows.Err()
}
