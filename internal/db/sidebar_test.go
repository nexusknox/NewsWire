package db

import (
	"context"
	"testing"
)

func TestPopularCategoriesAndTopSources(t *testing.T) {
	ctx := context.Background()
	conn := openTestDB(t)

	cats, err := PopularCategories(ctx, conn, 5)
	if err != nil || len(cats) != 0 {
		t.Fatalf("empty database: got %+v, %v", cats, err)
	}

	addSourceWithArticles(t, conn, "sports", "Match", "Final", "Transfer")
	addSourceWithArticles(t, conn, "science", "Comet")
	addSourceWithArticles(t, conn, "business", "Rates")

	cats, err = PopularCategories(ctx, conn, 2)
	if err != nil {
		t.Fatal(err)
	}
	// Sports has the most articles; Business and Science tie on 1, so the
	// tie is broken by name and the limit keeps only Business.
	if len(cats) != 2 || cats[0].Slug != "sports" || cats[0].Articles != 3 || cats[1].Slug != "business" {
		t.Fatalf("popular categories = %+v", cats)
	}

	srcs, err := TopSources(ctx, conn, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(srcs) != 3 || srcs[0].Name != "sports source" || srcs[0].Articles != 3 ||
		srcs[0].WebsiteURL != "https://sports.test" || srcs[1].Name != "business source" {
		t.Fatalf("top sources = %+v", srcs)
	}
}
