package db

import (
	"context"
	"database/sql"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestSearchTerms(t *testing.T) {
	cases := map[string][]string{
		"":                        nil,
		"   ":                     nil,
		`"*-()^:`:                 nil,
		"Climate  Change":         {"climate", "change"},
		`title:"bad" OR NOT x*`:   {"title", "bad", "or", "not", "x"},
		"Café résumé":             {"café", "résumé"},
		"covid-19":                {"covid", "19"},
		"a b c d e f g h i j k l": {"a", "b", "c", "d", "e", "f", "g", "h", "i", "j"},
	}
	for in, want := range cases {
		if got := SearchTerms(in); !slices.Equal(got, want) {
			t.Errorf("SearchTerms(%q) = %q, want %q", in, got, want)
		}
	}
}

func seedSearchArticles(t *testing.T, conn *sql.DB) {
	t.Helper()
	ctx := context.Background()
	sourceID, err := CreateSource(ctx, conn, Source{
		Name: "Wire", WebsiteURL: "https://w.test", FeedURL: "https://w.test/rss", CategoryID: 1, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	_, err = InsertArticles(ctx, conn, []Article{
		{SourceID: sourceID, Title: "Markets rally on economic data", Description: "Stocks rose.", URL: "https://w.test/1", PublishedAt: base},
		{SourceID: sourceID, Title: "Football final tonight", Description: "The economy of the club is strong.", URL: "https://w.test/2", PublishedAt: base.Add(time.Hour)},
		{SourceID: sourceID, Title: "New phone released", Description: "A café in Paris queued for it.", URL: "https://w.test/3", PublishedAt: base.Add(2 * time.Hour)},
	})
	if err != nil {
		t.Fatal(err)
	}
}

func searchTitles(t *testing.T, conn *sql.DB, input string) []string {
	t.Helper()
	terms := SearchTerms(input)
	got, err := SearchArticles(context.Background(), conn, terms, 20, 0)
	if err != nil {
		t.Fatalf("search %q: %v", input, err)
	}
	n, err := CountSearchResults(context.Background(), conn, terms)
	if err != nil || n != len(got) {
		t.Fatalf("count %q = %d, %v; want %d", input, n, err, len(got))
	}
	var titles []string
	for _, a := range got {
		titles = append(titles, a.Title)
	}
	return titles
}

func TestSearchArticles(t *testing.T) {
	conn := openTestDB(t)
	seedSearchArticles(t, conn)

	cases := []struct{ query, want string }{
		{"football", "Football final tonight"},
		{"FOOTBALL Tonight", "Football final tonight"},
		{"stocks", "Markets rally on economic data"},                      // description match
		{"econ", "Markets rally on economic data,Football final tonight"}, // prefix; title match ranks first
		{"cafe", "New phone released"},                                    // diacritics ignored
		{"football stocks", ""},                                           // all terms must match
		{"nothing-here", ""},
		{`" OR *`, ""}, // syntax characters only: no terms, no error
	}
	for _, c := range cases {
		if got := strings.Join(searchTitles(t, conn, c.query), ","); got != c.want {
			t.Errorf("search %q = %q, want %q", c.query, got, c.want)
		}
	}
}

func TestSearchIndexFollowsChanges(t *testing.T) {
	ctx := context.Background()
	conn := openTestDB(t)
	seedSearchArticles(t, conn)

	if _, err := conn.ExecContext(ctx, `UPDATE articles SET title = 'Tennis open' WHERE url = 'https://w.test/2'`); err != nil {
		t.Fatal(err)
	}
	if got := searchTitles(t, conn, "football"); len(got) != 0 {
		t.Errorf("old title still found: %q", got)
	}
	if got := searchTitles(t, conn, "tennis"); len(got) != 1 {
		t.Errorf("new title not found: %q", got)
	}

	if _, err := conn.ExecContext(ctx, `DELETE FROM sources`); err != nil {
		t.Fatal(err)
	}
	if got := searchTitles(t, conn, "markets"); len(got) != 0 {
		t.Errorf("deleted article still found: %q", got)
	}
}
