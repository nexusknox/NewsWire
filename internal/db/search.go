package db

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"unicode"
)

// MaxSearchTerms is how many words of a search are used; the rest are
// ignored so a pasted paragraph can't produce a huge query.
const MaxSearchTerms = 10

// SearchTerms splits user input into the words to search for: runs of
// letters and digits, lowercased. Punctuation and FTS5 syntax characters
// (quotes, *, -, parentheses, ^, :) are treated as separators, so input is
// never interpreted as query syntax. It returns nil if there are no words.
func SearchTerms(input string) []string {
	words := strings.FieldsFunc(strings.ToLower(input), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	if len(words) > MaxSearchTerms {
		words = words[:MaxSearchTerms]
	}
	return words
}

// matchQuery builds an FTS5 MATCH expression that finds articles containing
// every term, each as a word or word prefix ("econ" matches "economy").
// Terms contain only letters and digits, and each is quoted, so the result
// is always valid FTS5 syntax.
func matchQuery(terms []string) string {
	parts := make([]string, len(terms))
	for i, t := range terms {
		parts[i] = `"` + t + `"*`
	}
	return strings.Join(parts, " ")
}

// CountSearchResults returns how many articles match all terms.
func CountSearchResults(ctx context.Context, conn *sql.DB, terms []string) (int, error) {
	if len(terms) == 0 {
		return 0, nil
	}
	var n int
	err := conn.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM articles_fts WHERE articles_fts MATCH ?`, matchQuery(terms)).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("db: count search results: %w", err)
	}
	return n, nil
}

// SearchArticles returns a page of articles whose title or description
// contains all terms, most relevant first. Relevance is FTS5's BM25 score
// with title matches weighted ten times description matches; equally
// relevant articles are shown newest first.
func SearchArticles(ctx context.Context, conn *sql.DB, terms []string, limit, offset int) ([]FeedArticle, error) {
	if len(terms) == 0 {
		return nil, nil
	}
	rows, err := conn.QueryContext(ctx, `
		SELECT `+feedColumns+`
		FROM articles_fts f
		JOIN articles a ON a.id = f.rowid
		JOIN sources s ON s.id = a.source_id
		WHERE articles_fts MATCH ?
		ORDER BY bm25(articles_fts, 10.0, 1.0), a.published_at DESC, a.id DESC
		LIMIT ? OFFSET ?`, matchQuery(terms), limit, offset)
	if err != nil {
		return nil, fmt.Errorf("db: search articles: %w", err)
	}
	return scanFeedArticles(rows)
}
