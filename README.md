# NewsWire

NewsWire is a self-hosted news aggregator written in Go. It collects articles
from RSS and Atom feeds you choose, stores them in SQLite and shows them as a
single news feed with categories and full-text search.

It runs as one binary with no external services: templates, CSS and
JavaScript are embedded, and SQLite is compiled in (pure Go, no C compiler
needed).

NewsWire deliberately stays small: no user accounts, comments or
recommendations, and no scraping of websites without a feed.

## Screenshots

The screenshots use fictional demo sources and headlines.

**News feed** — latest articles with thumbnails, the category bar and the
sidebar of popular categories and sources:

![NewsWire homepage showing the latest articles, the category bar and a sidebar listing categories and news sources with article counts](docs/screenshots/home.png)

**Search** — ranked full-text results:

![NewsWire search results page showing two articles matching the word "city"](docs/screenshots/search.png)

**Mobile** — a category page on a narrow screen, with the scrolling
category bar and single-column articles:

![NewsWire Science category page on a phone-sized screen with a full-width search box and stacked article cards](docs/screenshots/mobile-category.png)

**Admin** — managing RSS sources, with each feed's status and last fetch:

![NewsWire admin page listing RSS sources with their category, feed URL, status, last fetch time and Edit, Fetch, Disable and Delete actions](docs/screenshots/admin-sources.png)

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

The seven categories are created on first start. Upgrading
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

`NEWSWIRE_ADDR` is checked at start-up (`host:port`, port 1–65535). The
default `:8080` listens on every network interface; behind a reverse proxy
use `127.0.0.1:8080` so only the proxy can reach NewsWire.

The admin area uses HTTP basic authentication. NewsWire logs a warning at
start-up if the admin password is shorter than 12 characters. Outside local
use, run NewsWire behind HTTPS so the password is not sent in clear text.

## Deploying on a VPS

These steps assume a Linux server (Debian/Ubuntu shown) with a domain name
pointing at it. NewsWire runs as an unprivileged service on `127.0.0.1`,
and [Caddy](https://caddyserver.com/) in front of it provides HTTPS with
automatic certificates.

1. **Build** on your machine (cross-compiling works because no C compiler
   is needed) and copy the binary to the server:

   ```sh
   GOOS=linux GOARCH=amd64 go build -o newswire ./cmd/newswire
   scp newswire you@server:/tmp/
   ```

2. **Create a user and folders** on the server:

   ```sh
   sudo useradd --system --home /var/lib/newswire --shell /usr/sbin/nologin newswire
   sudo install -d -o newswire -g newswire -m 750 /var/lib/newswire
   sudo install -m 755 /tmp/newswire /usr/local/bin/newswire
   ```

3. **Store the settings** in `/etc/newswire.env`, readable only by root
   (systemd reads it before dropping privileges):

   ```sh
   NEWSWIRE_ADDR=127.0.0.1:8080
   NEWSWIRE_DB_PATH=/var/lib/newswire/newswire.db
   NEWSWIRE_ADMIN_USER=admin
   NEWSWIRE_ADMIN_PASSWORD=a-long-random-password
   NEWSWIRE_FETCH_INTERVAL=15m
   ```

   ```sh
   sudo chmod 600 /etc/newswire.env
   ```

4. **Run it with systemd** — create `/etc/systemd/system/newswire.service`:

   ```ini
   [Unit]
   Description=NewsWire news aggregator
   After=network-online.target
   Wants=network-online.target

   [Service]
   User=newswire
   Group=newswire
   EnvironmentFile=/etc/newswire.env
   ExecStart=/usr/local/bin/newswire
   Restart=on-failure
   # systemd sends SIGTERM on stop; NewsWire shuts down gracefully.
   TimeoutStopSec=20
   NoNewPrivileges=true
   ProtectSystem=strict
   ProtectHome=true
   PrivateTmp=true
   ReadWritePaths=/var/lib/newswire

   [Install]
   WantedBy=multi-user.target
   ```

   ```sh
   sudo systemctl daemon-reload
   sudo systemctl enable --now newswire
   journalctl -u newswire -f     # follow the logs
   ```

5. **Add HTTPS with Caddy** — install Caddy
   (`sudo apt install caddy`), then put this in `/etc/caddy/Caddyfile`,
   replacing the domain:

   ```text
   news.example.com {
       reverse_proxy 127.0.0.1:8080
   }
   ```

   ```sh
   sudo systemctl reload caddy
   ```

   Caddy obtains and renews the certificate itself. Allow only SSH, HTTP
   and HTTPS through the firewall, for example
   `sudo ufw allow OpenSSH && sudo ufw allow 80,443/tcp && sudo ufw enable`.
   nginx works just as well; proxy to `127.0.0.1:8080` and keep the `Host`
   header.

6. **Open** `https://news.example.com/admin` and add your sources.

**Upgrading:** copy the new binary over `/usr/local/bin/newswire` and run
`sudo systemctl restart newswire`; migrations run automatically.

**Backups:** the database is the only state. Copy it while NewsWire is
stopped (`newswire.db` plus any `-wal` file), or take a live, consistent
copy with the `sqlite3` tool:

```sh
sqlite3 /var/lib/newswire/newswire.db ".backup '/var/backups/newswire.db'"
```

## Security and reliability notes

- **Feed fetching can't reach internal services.** Every connection —
  including redirects and DNS answers that change later — is checked after
  name resolution, and private, loopback, link-local and other non-public
  addresses are refused. Requests have a 15-second timeout, a 5 MB size
  limit and at most 5 redirects, and system proxy settings are ignored.
- **Feed content is untrusted.** It is parsed defensively (malformed XML,
  odd encodings and bad dates are tolerated, a crash in one feed is
  contained), stored as plain text, and always escaped by Go's HTML
  templates. Only `http(s)` links are kept. A strict Content-Security-Policy
  means injected scripts would not run even if escaping failed.
- **Admin forms are protected against cross-site request forgery** with
  Go's built-in cross-origin protection, and credentials are compared in
  constant time. There is no lockout after failed logins, so use a long
  password and HTTPS.
- **Duplicate articles can't be stored:** article links are normalized
  (lowercase host, no fragment or tracking parameters) and the database
  has a unique constraint on them.
- **Background work stops cleanly:** shutdown cancels collection, manual
  fetches and in-flight feed requests, and the database is closed last.
- **Logs** go to standard error: one line per request, one per fetched
  source and a summary per collection run. Passwords are never logged.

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
requests to real feeds. The feed parser also has a fuzz test; `go test` runs
its seed inputs, and you can explore further with:

```sh
go test -run '^$' -fuzz=FuzzParse -fuzztime=1m ./internal/feeds
```

`go test -race` needs cgo and therefore a C compiler; run it on a machine
that has one (for example in CI on Linux).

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
