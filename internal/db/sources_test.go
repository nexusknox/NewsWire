package db

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
)

func openTestDB(t *testing.T) *sql.DB {
	t.Helper()
	conn, err := Open(context.Background(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { conn.Close() })
	return conn
}

func TestDefaultCategoriesSeeded(t *testing.T) {
	cats, err := ListCategories(context.Background(), openTestDB(t))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"Technology": true, "Business": true, "Politics": true,
		"Science": true, "Sports": true, "Entertainment": true, "World News": true}
	if len(cats) != len(want) {
		t.Fatalf("got %d categories, want %d", len(cats), len(want))
	}
	for _, c := range cats {
		if !want[c.Name] {
			t.Errorf("unexpected category %q", c.Name)
		}
	}
}

func TestSourceCRUD(t *testing.T) {
	ctx := context.Background()
	conn := openTestDB(t)

	cats, _ := ListCategories(ctx, conn)
	src := Source{
		Name: "Example", WebsiteURL: "https://example.com", FeedURL: "https://example.com/rss",
		CategoryID: cats[0].ID, Enabled: true,
	}

	id, err := CreateSource(ctx, conn, src)
	if err != nil {
		t.Fatalf("CreateSource: %v", err)
	}

	got, err := GetSource(ctx, conn, id)
	if err != nil {
		t.Fatalf("GetSource: %v", err)
	}
	if got.Name != "Example" || got.CategoryName != cats[0].Name || !got.Enabled || got.CreatedAt == "" {
		t.Fatalf("unexpected source: %+v", got)
	}

	got.Name = "Renamed"
	got.CategoryID = cats[1].ID
	if err := UpdateSource(ctx, conn, got); err != nil {
		t.Fatalf("UpdateSource: %v", err)
	}
	if err := SetSourceEnabled(ctx, conn, id, false); err != nil {
		t.Fatalf("SetSourceEnabled: %v", err)
	}

	list, err := ListSources(ctx, conn)
	if err != nil || len(list) != 1 {
		t.Fatalf("ListSources = %v, %v", list, err)
	}
	if list[0].Name != "Renamed" || list[0].CategoryID != cats[1].ID || list[0].Enabled {
		t.Fatalf("update not persisted: %+v", list[0])
	}

	if err := DeleteSource(ctx, conn, id); err != nil {
		t.Fatalf("DeleteSource: %v", err)
	}
	if _, err := GetSource(ctx, conn, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetSource after delete: err = %v, want ErrNotFound", err)
	}
}

func TestDuplicateFeedURLRejected(t *testing.T) {
	ctx := context.Background()
	conn := openTestDB(t)

	src := Source{Name: "A", WebsiteURL: "https://a.test", FeedURL: "https://a.test/rss", CategoryID: 1}
	if _, err := CreateSource(ctx, conn, src); err != nil {
		t.Fatal(err)
	}
	src.Name = "B"
	if _, err := CreateSource(ctx, conn, src); !errors.Is(err, ErrDuplicateFeed) {
		t.Fatalf("err = %v, want ErrDuplicateFeed", err)
	}

	// Updating a different source to the same feed URL is also rejected.
	id, err := CreateSource(ctx, conn, Source{Name: "C", WebsiteURL: "https://c.test", FeedURL: "https://c.test/rss", CategoryID: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err := UpdateSource(ctx, conn, Source{ID: id, Name: "C", WebsiteURL: "https://c.test", FeedURL: "https://a.test/rss", CategoryID: 1}); !errors.Is(err, ErrDuplicateFeed) {
		t.Fatalf("update err = %v, want ErrDuplicateFeed", err)
	}
}

func TestMissingSourceReturnsNotFound(t *testing.T) {
	ctx := context.Background()
	conn := openTestDB(t)

	if err := UpdateSource(ctx, conn, Source{ID: 42, Name: "x", WebsiteURL: "https://x.test", FeedURL: "https://x.test/rss", CategoryID: 1}); !errors.Is(err, ErrNotFound) {
		t.Errorf("UpdateSource err = %v", err)
	}
	if err := SetSourceEnabled(ctx, conn, 42, true); !errors.Is(err, ErrNotFound) {
		t.Errorf("SetSourceEnabled err = %v", err)
	}
	if err := DeleteSource(ctx, conn, 42); !errors.Is(err, ErrNotFound) {
		t.Errorf("DeleteSource err = %v", err)
	}
}
