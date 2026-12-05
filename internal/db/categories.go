package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// GetCategoryBySlug returns the category with the given URL slug, or
// ErrNotFound.
func GetCategoryBySlug(ctx context.Context, conn *sql.DB, slug string) (Category, error) {
	var c Category
	err := conn.QueryRowContext(ctx, `SELECT id, name, slug FROM categories WHERE slug = ?`, slug).
		Scan(&c.ID, &c.Name, &c.Slug)
	if errors.Is(err, sql.ErrNoRows) {
		return Category{}, ErrNotFound
	}
	if err != nil {
		return Category{}, fmt.Errorf("db: get category %q: %w", slug, err)
	}
	return c, nil
}

// CountArticlesInCategory returns how many articles belong to the category.
// An article belongs to the category of the source it came from.
func CountArticlesInCategory(ctx context.Context, conn *sql.DB, categoryID int64) (int, error) {
	var n int
	err := conn.QueryRowContext(ctx, `
		SELECT COUNT(*)
		FROM articles a
		JOIN sources s ON s.id = a.source_id
		WHERE s.category_id = ?`, categoryID).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("db: count category articles: %w", err)
	}
	return n, nil
}

// ListArticlesInCategory returns a page of the category's articles, newest
// first, in the same order as ListLatestArticles.
func ListArticlesInCategory(ctx context.Context, conn *sql.DB, categoryID int64, limit, offset int) ([]FeedArticle, error) {
	rows, err := conn.QueryContext(ctx, `
		SELECT `+feedColumns+`
		FROM articles a
		JOIN sources s ON s.id = a.source_id
		WHERE s.category_id = ?
		ORDER BY a.published_at DESC, a.id DESC
		LIMIT ? OFFSET ?`, categoryID, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("db: list category articles: %w", err)
	}
	return scanFeedArticles(rows)
}
