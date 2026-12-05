package db

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestInsertArticlesSkipsDuplicates(t *testing.T) {
	ctx := context.Background()
	conn := openTestDB(t)
	sourceID, err := CreateSource(ctx, conn, Source{
		Name: "S", WebsiteURL: "https://s.test", FeedURL: "https://s.test/rss", CategoryID: 1, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	when := time.Date(2026, 1, 2, 3, 4, 5, 0, time.FixedZone("EAT", 3*3600))
	batch := []Article{
		{SourceID: sourceID, Title: "One", URL: "https://s.test/1", PublishedAt: when},
		{SourceID: sourceID, Title: "Two", URL: "https://s.test/2", PublishedAt: when},
		{SourceID: sourceID, Title: "One again", URL: "https://s.test/1", PublishedAt: when}, // dup within batch
	}

	n, err := InsertArticles(ctx, conn, batch)
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("first insert: inserted = %d, want 2", n)
	}

	n, err = InsertArticles(ctx, conn, batch)
	if err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("second insert: inserted = %d, want 0", n)
	}

	if total, _ := CountArticles(ctx, conn); total != 2 {
		t.Fatalf("total articles = %d, want 2", total)
	}

	var stored string
	if err := conn.QueryRowContext(ctx, `SELECT published_at FROM articles WHERE url = 'https://s.test/1'`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != "2026-01-02T00:04:05Z" {
		t.Fatalf("published_at = %q, want UTC RFC3339", stored)
	}
}

func TestInsertArticlesEmpty(t *testing.T) {
	n, err := InsertArticles(context.Background(), openTestDB(t), nil)
	if err != nil || n != 0 {
		t.Fatalf("got %d, %v", n, err)
	}
}

func TestRecordFetchAndListEnabled(t *testing.T) {
	ctx := context.Background()
	conn := openTestDB(t)

	on, _ := CreateSource(ctx, conn, Source{Name: "On", WebsiteURL: "https://on.test", FeedURL: "https://on.test/rss", CategoryID: 1, Enabled: true})
	CreateSource(ctx, conn, Source{Name: "Off", WebsiteURL: "https://off.test", FeedURL: "https://off.test/rss", CategoryID: 1, Enabled: false})

	enabled, err := ListEnabledSources(ctx, conn)
	if err != nil || len(enabled) != 1 || enabled[0].ID != on {
		t.Fatalf("ListEnabledSources = %+v, %v", enabled, err)
	}

	when := time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC)
	if err := RecordFetch(ctx, conn, on, when, "boom"); err != nil {
		t.Fatal(err)
	}
	s, _ := GetSource(ctx, conn, on)
	if s.LastFetchedAt != "2026-05-06T07:08:09Z" || s.LastFetchError != "boom" {
		t.Fatalf("after failed fetch: %+v", s)
	}

	if err := RecordFetch(ctx, conn, on, when.Add(time.Hour), ""); err != nil {
		t.Fatal(err)
	}
	s, _ = GetSource(ctx, conn, on)
	if s.LastFetchError != "" || s.LastFetchedAt != "2026-05-06T08:08:09Z" {
		t.Fatalf("successful fetch should clear error: %+v", s)
	}
}

func TestDeletingSourceRemovesArticles(t *testing.T) {
	ctx := context.Background()
	conn := openTestDB(t)
	id, _ := CreateSource(ctx, conn, Source{Name: "S", WebsiteURL: "https://s.test", FeedURL: "https://s.test/rss", CategoryID: 1})
	if _, err := InsertArticles(ctx, conn, []Article{{SourceID: id, Title: "A", URL: "https://s.test/a", PublishedAt: time.Now()}}); err != nil {
		t.Fatal(err)
	}
	if err := DeleteSource(ctx, conn, id); err != nil {
		t.Fatal(err)
	}
	if n, _ := CountArticles(ctx, conn); n != 0 {
		t.Fatalf("articles after source delete = %d, want 0", n)
	}
}

func TestListLatestArticlesOrderAndPaging(t *testing.T) {
	ctx := context.Background()
	conn := openTestDB(t)
	sourceID, err := CreateSource(ctx, conn, Source{
		Name: "Daily Test", WebsiteURL: "https://d.test", FeedURL: "https://d.test/rss", CategoryID: 1, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	base := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	// Inserted out of order; "Tie A" and "Tie B" share a timestamp.
	_, err = InsertArticles(ctx, conn, []Article{
		{SourceID: sourceID, Title: "Oldest", URL: "https://d.test/1", PublishedAt: base},
		{SourceID: sourceID, Title: "Newest", URL: "https://d.test/2", PublishedAt: base.Add(3 * time.Hour), ImageURL: "https://d.test/i.jpg"},
		{SourceID: sourceID, Title: "Tie A", URL: "https://d.test/3", PublishedAt: base.Add(time.Hour)},
		{SourceID: sourceID, Title: "Tie B", URL: "https://d.test/4", PublishedAt: base.Add(time.Hour)},
	})
	if err != nil {
		t.Fatal(err)
	}

	all, err := ListLatestArticles(ctx, conn, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	var titles []string
	for _, a := range all {
		titles = append(titles, a.Title)
	}
	if got, want := strings.Join(titles, ","), "Newest,Tie B,Tie A,Oldest"; got != want {
		t.Fatalf("order = %s, want %s", got, want)
	}
	first := all[0]
	if first.SourceName != "Daily Test" || first.ImageURL != "https://d.test/i.jpg" ||
		first.URL != "https://d.test/2" || !first.PublishedAt.Equal(base.Add(3*time.Hour)) {
		t.Fatalf("first article = %+v", first)
	}

	page2, err := ListLatestArticles(ctx, conn, 2, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(page2) != 2 || page2[0].Title != "Tie A" || page2[1].Title != "Oldest" {
		t.Fatalf("page 2 = %+v", page2)
	}

	past, err := ListLatestArticles(ctx, conn, 2, 10)
	if err != nil || len(past) != 0 {
		t.Fatalf("past the end = %+v, %v", past, err)
	}
}
