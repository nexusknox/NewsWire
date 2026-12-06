package db

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"
)

// addSourceWithArticles creates a source in the category with the given
// slug and stores one article per title, published an hour apart.
func addSourceWithArticles(t *testing.T, conn *sql.DB, slug string, titles ...string) {
	t.Helper()
	ctx := context.Background()
	cat, err := GetCategoryBySlug(ctx, conn, slug)
	if err != nil {
		t.Fatal(err)
	}
	sourceID, err := CreateSource(ctx, conn, Source{
		Name: slug + " source", WebsiteURL: "https://" + slug + ".test",
		FeedURL: "https://" + slug + ".test/rss", CategoryID: cat.ID, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	var batch []Article
	for i, title := range titles {
		batch = append(batch, Article{
			SourceID: sourceID, Title: title, Description: "About " + title,
			URL: "https://" + slug + ".test/" + title, PublishedAt: base.Add(time.Duration(i) * time.Hour),
		})
	}
	if _, err := InsertArticles(ctx, conn, batch); err != nil {
		t.Fatal(err)
	}
}

func TestGetCategoryBySlug(t *testing.T) {
	ctx := context.Background()
	conn := openTestDB(t)

	c, err := GetCategoryBySlug(ctx, conn, "world-news")
	if err != nil || c.Name != "World News" {
		t.Fatalf("world-news = %+v, %v", c, err)
	}
	if _, err := GetCategoryBySlug(ctx, conn, "cooking"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown slug: err = %v, want ErrNotFound", err)
	}
}

func TestListArticlesInCategory(t *testing.T) {
	ctx := context.Background()
	conn := openTestDB(t)
	addSourceWithArticles(t, conn, "sports", "Match", "Final", "Transfer")
	addSourceWithArticles(t, conn, "science", "Comet")

	sports, _ := GetCategoryBySlug(ctx, conn, "sports")
	n, err := CountArticlesInCategory(ctx, conn, sports.ID)
	if err != nil || n != 3 {
		t.Fatalf("count = %d, %v; want 3", n, err)
	}

	got, err := ListArticlesInCategory(ctx, conn, sports.ID, 2, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Title != "Transfer" || got[1].Title != "Final" {
		t.Fatalf("page 1 = %+v", got)
	}
	got, err = ListArticlesInCategory(ctx, conn, sports.ID, 2, 2)
	if err != nil || len(got) != 1 || got[0].Title != "Match" {
		t.Fatalf("page 2 = %+v, %v", got, err)
	}

	tech, _ := GetCategoryBySlug(ctx, conn, "technology")
	if n, err := CountArticlesInCategory(ctx, conn, tech.ID); err != nil || n != 0 {
		t.Fatalf("empty category count = %d, %v", n, err)
	}
}

// TestCategoryQueriesUseSourceDateIndex guards against category pages
// falling back to reading and sorting every article in the category.
func TestCategoryQueriesUseSourceDateIndex(t *testing.T) {
	conn := openTestDB(t)

	rows, err := conn.QueryContext(context.Background(), `EXPLAIN QUERY PLAN
		SELECT a.id, a.title FROM articles a JOIN sources s ON s.id = a.source_id
		WHERE s.category_id = 1 ORDER BY a.published_at DESC, a.id DESC LIMIT 20`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var plan strings.Builder
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		plan.WriteString(detail + "\n")
	}
	if !strings.Contains(plan.String(), "idx_articles_source_published") {
		t.Fatalf("category query does not use idx_articles_source_published:\n%s", plan.String())
	}
}
