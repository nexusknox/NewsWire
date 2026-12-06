# NewsWire

NewsWire is a self-hosted news aggregator written in Go. It collects articles
from RSS and Atom feeds you choose, stores them in SQLite and shows them as a
single news feed with categories and full-text search.

It runs as one binary with no external services: templates, CSS and
JavaScript are embedded, and SQLite is compiled in (pure Go, no C compiler
needed).

NewsWire deliberately stays small: no user accounts, comments or
recommendations, and no scraping of websites without a feed.

## Features

- **News feed** — the latest articles from every source, newest first, 20 per
  page, each linking to the original publisher.
- **Categories** — Technology, Business, Politics, Science, Sports,
  Entertainment and World News. A source's category applies to all its
  articles.
- **Search** — ranked full-text search over article titles and descriptions.
- **Automatic collection** — every enabled feed is fetched in the background
  shortly after start-up and then every 15 minutes (configurable). Several
  feeds are fetched at once, a broken feed never stops the others, and the
  website stays responsive while fetching.
- **Sidebar** — the categories and news sources with the most articles,
  with article counts, beside the feed on wide screens.
- **Works on any screen** — a two-column layout on desktop; on phones the
  search box gets its own row, the category bar becomes one compact
  scrollable row and articles show in a single column with the image on
  top. Plain CSS only, with no frontend framework and no animations.
- **Accessible** — semantic landmarks, a "Skip to main content" link, a
  visible keyboard focus outline, high-contrast text and screen-reader
  labels for links that open in a new tab.
- **Admin area** — add, edit, enable/disable and delete feeds, and fetch new
  articles on demand for one source or all of them.
- **Safe fetching** — feed requests refuse private and internal network
  addresses, have a timeout and a size limit, and duplicate articles are
  skipped.

## Installing dependencies

- [Go](https://go.dev/dl/) 1.26 or newer. That's all: the only library,
  the pure-Go SQLite driver `modernc.org/sqlite`, is downloaded by Go
  automatically. To download it ahead of time (for example before going
  offline):

  ```sh
  go mod download
  ```

No C compiler, SQLite installation or other services are needed.

## Quick start

```sh
# Choose an admin password (the admin area is disabled without one)
export NEWSWIRE_ADMIN_PASSWORD='choose-a-strong-password'

go run ./cmd/newswire
```

On Windows PowerShell, set the variable with
`$env:NEWSWIRE_ADMIN_PASSWORD = 'choose-a-strong-password'`.

Open <http://localhost:8080>. The database is created in `data/newswire.db`
on first start.

Stop the server with Ctrl+C (or SIGTERM). It stops accepting requests,
cancels background collection and any manual fetch in progress, waits up to
10 seconds for open requests, and closes the database. Press Ctrl+C a
second time to exit immediately.

To build a standalone binary instead:

```sh
go build -o newswire ./cmd/newswire
./newswire
```

## Initializing the database

There is nothing to run by hand. On start-up NewsWire creates the database
file (and its folder) at `NEWSWIRE_DB_PATH` if needed, then applies any
schema migrations it hasn't applied yet, in order. The log shows the result:

```text
database ready at data/newswire.db (schema version 6)
```

The seven categories are created by the first migration run. Upgrading
NewsWire is the same: start the new binary and it migrates the existing
database. To start over, stop NewsWire and delete the database file together
with its `-wal` and `-shm` files.

## Using NewsWire

1. **Open the admin area** at <http://localhost:8080/admin> and sign in with
   username `admin` (or `NEWSWIRE_ADMIN_USER`) and your admin password.
2. **Add an RSS source:** choose *Add source*, enter a name, the publisher's
   website address, the feed URL (RSS 2.0, RSS 1.0 or Atom, e.g.
   `https://feeds.bbci.co.uk/news/technology/rss.xml`) and a category.
   Feed URLs must be public `http://` or `https://` addresses; addresses on
   your own machine or private network are refused. Many sites link their
   feed from the page footer or an RSS icon, or list it at `/feed` or
   `/rss`.
3. **Wait for articles:** new sources are picked up by the next background
   collection (the first one runs about 5 seconds after start-up, then every
   `NEWSWIRE_FETCH_INTERVAL`). To fetch right away, use *Fetch* next to a
   source or *Fetch all feeds*. The sources list shows when each one was
   last fetched and any error.
4. **Read the news:** go back to the homepage. Use the category bar to
   filter, the sidebar to jump to a popular category or visit a source's
   website, or the search box to find articles by words in their title or
   description.

Disabling a source stops future fetches; its existing articles stay in the
feed. A source is never fetched twice at the same time: if you press *Fetch*
while a background collection is fetching it, the results page marks it as
*Skipped*.

### Searching

- Every word must appear, and words match by their beginning, so `econ` finds
  "economy".
- Accents are ignored (`cafe` finds "café").
- Results are ranked by relevance, with matches in titles counting more.
- Quotes, `*`, `OR` and similar are treated as ordinary text.

## Layout

| Screen width     | Layout                                                                 |
|------------------|------------------------------------------------------------------------|
| over 900px       | Header with logo and search, category bar, news feed with sidebar on the right |
| 600–900px        | Same header; the sidebar moves below the feed                          |
| under 600px      | Logo on top, full-width search below it, scrollable category row, single-column cards |

Headlines use a serif typeface and are the largest text on each card;
summaries are cut to three lines so cards stay a consistent size. All styles
are in `internal/web/static/css/style.css`.

## Configuration

All settings are environment variables.

| Variable                  | Default            | Purpose                                          |
|---------------------------|--------------------|--------------------------------------------------|
| `NEWSWIRE_ADDR`           | `:8080`            | Listen address in `host:port` form               |
| `NEWSWIRE_DB_PATH`        | `data/newswire.db` | SQLite database file                             |
| `NEWSWIRE_ADMIN_USER`     | `admin`            | Admin username                                   |
| `NEWSWIRE_ADMIN_PASSWORD` | *(none)*           | Admin password; the admin area is off when unset |
| `NEWSWIRE_FETCH_INTERVAL` | `15m`              | Background collection interval, from `1m` to `24h` (e.g. `30m`, `1h`); `off` disables it |

The admin area uses HTTP basic authentication. Outside local use, run
NewsWire behind HTTPS so the password is not sent in clear text.

## Pages

| URL                  | Description                     |
|----------------------|---------------------------------|
| `/`                  | Latest articles (`?page=N`)     |
| `/category/{slug}`   | Articles in one category        |
| `/search?q=…`        | Search results                  |
| `/admin/sources`     | Manage feeds (admin only)       |

## Tests

```sh
go vet ./...
go test ./...
```

Tests use temporary databases and local test servers; they make no network
requests to real feeds.

## Project layout

```text
cmd/newswire/       program entry point: config, database, HTTP server
internal/config/    environment variable settings
internal/db/        SQLite schema, migrations and queries
internal/feeds/     feed fetching and RSS/Atom parsing
internal/collector/ fetches sources and stores new articles
internal/netguard/  blocks requests to private network addresses
internal/web/       HTTP handlers, templates and static files
```
