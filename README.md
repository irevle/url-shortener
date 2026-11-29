# url-shortener

A URL shortener HTTP service written in Go, backed by SQLite.

> [!NOTE]
> 🚧 Work in progress. Shortening and redirects work. A TTL cache with link expiry is written and tested, but not connected to the server yet.

## Features

- `POST /shorten` turns a long URL into a random 7-character code
- `GET /{code}` redirects to the original URL
- Rejects invalid URLs, non-http(s) schemes, and missing hostnames
- Retries on the rare code collision
- SQLite storage via [`modernc.org/sqlite`](https://pkg.go.dev/modernc.org/sqlite) (pure Go, no cgo)
- Context passed through the storage layer, so cancelled requests stop their queries
- Graceful shutdown on `Ctrl+C` / `SIGTERM`
- Standard library HTTP routing (Go 1.22+ method and path patterns), no framework

## Run

Requires Go 1.27 or newer.

```sh
go run ./cmd/server
```

The server listens on `:8080` and creates `shortener.db` in the current directory.

## API

**Shorten a URL**

```sh
curl -X POST localhost:8080/shorten \
  -H "Content-Type: application/json" \
  -d '{"url": "https://go.dev/doc/"}'
```

```json
{"code":"aB3xK9q"}
```

**Follow a short link**

```sh
curl -i localhost:8080/aB3xK9q
```

Responds with `302 Found` and a `Location` header pointing to the original URL, or `404` if the code doesn't exist.

**Health check**

```sh
curl localhost:8080/health
```

## Tests

```sh
go test ./...
```

Covers the handlers, code generation, the SQLite store (duplicates, missing codes, cancelled contexts, concurrent writes) and the cache.

## Project layout

```text
cmd/server/
├── main.go       # HTTP handlers, server setup, graceful shutdown
├── sqlstore.go   # SQLite-backed Store
├── cache.go      # TTL cache with per-link expiry (not wired in yet)
└── *_test.go
```

## Roadmap

- [ ] Connect the cache in front of the SQLite store
- [ ] Link expiry exposed through the API
- [ ] Configurable port and database path
