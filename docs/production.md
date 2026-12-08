# Production

`dope build` produces one binary. The app embeds the assets it uses, such as
`public/`, the generated client, and the Datastar script. Start with Build and
run. Use the sections below to configure the server, check its health, or
serve it behind a reverse proxy.

- [Build and run](#build-and-run)
- [`dope::listen`](#dopelisten)
- [Graceful shutdown](#graceful-shutdown)
- [Logging](#logging)
- [Panics](#panics)
- [Compression](#compression)
- [Static files and caching](#static-files-and-caching)
- [Frontend bundles](#frontend-bundles)
- [Trailing slashes](#trailing-slashes)
- [Health checks](#health-checks)
- [Timeouts](#timeouts)
- [Security](#security)

## Build and run

```sh
dope build --out ./server          # default: ./<package name>
PORT=8080 ./server
```

`dope build [app-dir] [--out FILE] [-- ARD-BUILD-FLAGS...]` regenerates the
RPC layer and runs `ard build main.ard`; arguments after `--` go to
`ard build`. The app's files are inside the binary, so deploying it means
copying one file.

## `dope::listen`

```ard
dope::listen(app, 3000)
dope::listen(app, 3000, host: "127.0.0.1", log: dope::Log::json, compress: false, shutdown_timeout_ms: 30_000)
```

`dope::listen(app, port?, host?, log?, compress?, shutdown_timeout_ms?)`
serves the app until SIGINT or SIGTERM. Environment variables override the
arguments, so one binary can be configured per deployment:

| Setting | Argument | Environment | Default |
|---|---|---|---|
| Port | `port` | `PORT` (wins) | none: panics without one |
| Address | `host` | `HOST` (wins) | `0.0.0.0` |
| Request log | `log: dope::Log` | `DOPE_LOG=text\|json\|off` (wins) | `text` |
| Compression | `compress: Bool` | `DOPE_COMPRESS=off` turns it off | on |
| Shutdown grace | `shutdown_timeout_ms: Int` | | 10 000 |

- The default address is every interface, so the app is reachable inside a
  container. Behind a reverse proxy on the same machine, set
  `HOST=127.0.0.1`.
- `listen` panics when there is no port, `$PORT` isn't a number, or the
  server can't start (for example, the port is taken).
- It logs `dope: listening on http://0.0.0.0:8080` at start, and the shutdown
  steps as it stops.

Configure the app (routes, middleware, Dram's security options, observers)
before calling `listen`. For a different lifecycle, use Dram's `app.bind`,
`serve`, and `shutdown` directly; see [Dram's README](https://github.com/akonwi/dram#readme).

## Graceful shutdown

On SIGTERM or SIGINT the server:

1. stops accepting connections;
2. ends live streams (`live::stream`, `live::Watch` subscriptions), so their
   clients reconnect, to the new process during a rolling deploy;
3. waits up to `shutdown_timeout_ms` for in-flight requests, then exits 0.

Requests still running at the deadline are cut off, and the process exits 1.
A second signal stops at once. Set the platform's stop timeout longer than
`shutdown_timeout_ms`. The lifecycle is Dram's (`Server.shutdown`; see
[Dram ADR 0005](https://github.com/akonwi/dram/blob/main/docs/adrs/0005-add-server-lifecycle-and-observers.md)).

## Logging

One line per request on stderr. Event streams are logged when they end, with
their full duration and bytes:

```text
2025-01-02T15:04:05Z GET /todos 200 1.3ms 2048B
```

`DOPE_LOG=json` (or `log: dope::Log::json`) writes one JSON object per line
instead, with `time`, `level`, `msg`, `method`, `path`, `status`, `bytes`,
and `duration_ms`. The start and shutdown lines are JSON too.
`DOPE_LOG=off` or `log: dope::Log::off` turns the request log off.
`$DOPE_LOG` wins over `log:`.

Paths with spaces, quotes, or control characters are quoted, so a request
can't forge log lines.

To log your own way, pass `log: dope::Log::off` and register an observer
before `listen`:

```ard
app.on_complete(fn(done: dram::Completion) {
  // done.method, done.path, done.status, done.bytes, done.duration
})
```

## Panics

A panic in a handler or middleware becomes a generic 500 (or ends an event
stream that has started). The message and stack go to the log in the same
format, as a `PANIC` line or a JSON entry with `error` and `stack`, and are
never sent to the client. With `log: dope::Log::off`, Dram still writes
panics to stderr.

## Compression

`listen` enables Dram's gzip response compression by default: text responses (HTML,
CSS, JavaScript, JSON, SVG, ...) of 1 KiB or more are compressed after all
middleware has run. Event streams are never compressed. Choose the policy on
the app when the defaults are not enough:

```ard
app.compress(
  min_bytes: 512,
  types: ["text/*", "application/json"],
  encodings: [dram::ContentCoding::br, dram::ContentCoding::zstd, dram::ContentCoding::gzip],
)
dope::listen(app, compress: false) // leave compression to the app
```

`encodings` may contain `gzip`, `br`, or `zstd`; the client's
`Accept-Encoding` quality weights determine the best supported coding; list
order breaks ties. Dram skips existing `Content-Encoding` and
`Cache-Control: no-transform`. `compress: false` prevents `listen` from
overwriting the manual policy. `DOPE_COMPRESS=off`, `dope dev`, and
`dope export` only suppress the automatic gzip setup; an app that calls
`app.compress` directly owns that policy.

## Static files and caching

```ard
let public = embed::fs(["public"])
dope::mount_static(app, public)
```

`dope::mount_static(app, files, not_found:)` serves an embed for every GET or
HEAD that no route matched. `/` and directory paths resolve to `index.html`.
An embed holding one directory (`embed::fs(["public"])`) is served from that
directory, so `public/style.css` is `/style.css`. Under `dope dev` files are
read from disk instead, so edits show without a rebuild. `not_found:` renders
404s (see [not-found pages](static-export.md#not-found-pages)).
`mount_static` installs the app's not-found handler, so pass `not_found:`
rather than calling `app.not_found` yourself.

Content types come from the file's extension. Common web files have their
types built in, so they don't depend on the host: `.html`, `.css`, `.js`,
`.mjs`, `.json`, `.map`, `.webmanifest` (`application/manifest+json`),
`.txt`, `.xml`, `.svg`, `.png`, `.jpg`, `.gif`, `.webp`, `.avif`, `.ico`,
`.woff`, `.woff2` (`font/woff2`), and `.wasm`. Other extensions use Go's
table, which on Linux and macOS includes the host's `mime.types`, and
anything unknown is `application/octet-stream`. `dope::bundle` does the
same.

Files from `mount_static`, the generated client at `/_dope/rpc.js`, and
`dope::serve_file` get a content-hash `ETag` and `Cache-Control: no-cache`.
Browsers keep them but revalidate on every use with a cheap 304, so they see
a deploy at once. Dram answers the 304s, matching `If-None-Match` against the
representation it would send. `HEAD` works for every GET route.

The bundled Datastar is linked as `/_dope/datastar.js?v=<hash>` and that URL is
cached for a year (`immutable`).

For your own files:

```ard
// One embedded file at a fixed path, with an ETag and no-cache.
dope::serve_file(app, "/robots.txt", files, "assets/robots.txt", "text/plain; charset=utf-8")

// Any bytes, from a handler.
let logo = dope::Asset::new(bytes, "image/png")
app.get("/logo.png", fn(request: dram::Request, response: &mut dram::Response) {
  dope::send_asset(request, response, logo)
})

// A versioned URL can be cached for good.
app.get("/app.js", fn(request: dram::Request, response: &mut dram::Response) {
  dope::send_asset(request, response, script, cache_control: "public, max-age=31536000, immutable")
})
// link it as "/app.js?v={script.version()}"
```

`asset.version()` is the content hash, for cache-busting URLs.

### Public response caching

Dram only stores eligible responses from `cached_get` routes with explicit
`Cache-Control: public`. Configure a bounded cache and register routes:

```ard
app.public_cache(
  max_entries: 1024,
  max_bytes: 64 * 1024 * 1024,
  max_body_bytes: 1024 * 1024,
  ttl_seconds: 60,
)
app.cached_get("/catalog", fn(request, response) {
  response.headers.set("Cache-Control", "public, max-age=0, must-revalidate")
  dope::page(response, catalog_document())
})
```

`cached_get` is available on `App` and route groups. Only buffered `200` HTML
GET responses with the explicit public directive are cacheable; do not mark a
response public when it contains user-specific data. The cache is
process-local and bounded by the configured entry, byte, body-size, and TTL
limits. It is separate from browser and proxy caching.

## Frontend bundles

An app with a frontend in `web/` serves it with `dope::bundle` instead of
`mount_static` ([frontends](frontend.md#serving)):

```ard
let frontend = embed::fs(["web/dist"])
dope::bundle(app, frontend, not_found: pages::not_found)
```

- Files under `/assets/`, named by content hash, get
  `Cache-Control: public, max-age=31536000, immutable`. Other files,
  `index.html` included, get an ETag and `no-cache`, as above.
- For unmatched requests, see the [frontend routing rules](frontend.md#pages)
  to determine when the bundle serves a page and when it returns 404.

## Trailing slashes

Dram matches paths exactly, trailing slash included, and redirects the other
form of a route to the registered one with a 308 Permanent Redirect. The 308
keeps the method, body, and query. With a route at `/posts/`, `/posts?page=2`
redirects to `/posts/?page=2`. With a route at `/search`, `/search/`
redirects to `/search`. Register one form of each path and let Dram redirect
the other. Pages that [export](static-export.md#trailing-slashes) to
`x/index.html` read best as `/x/`.

- A path registered in both forms is served in both, without a redirect.
- A path with routes only for other methods still gets its 405. `HEAD` uses
  the `GET` route, as usual.
- `/` never redirects.
- The redirect comes before `mount_static`. If `/x` is a route, `/x/`
  redirects to `/x` even when `public/x/index.html` exists, and the
  `not_found:` page isn't rendered for it.
- RPC procedures are routes too: `POST /_rpc/notes.add/` gets a 308 to
  `/_rpc/notes.add`, not a 404.
- Browsers cache 308s. If you change a route's form during `dope dev`, from
  `/x` to `/x/` for example, the browser may keep following the old redirect,
  even into a loop, until you clear its cache for the site.

Turn the redirects off on the app to match paths exactly. The other form then
gets a 404, or a file from `mount_static`:

```ard
let app = &mut dram::App::new()
app.redirect_trailing_slash(enabled: false)
```

See
[Dram ADR 0009](https://github.com/akonwi/dram/blob/main/docs/adrs/0009-redirect-trailing-slashes.md).

## Health checks

`GET /_dope/health` answers `200 ok` with `Cache-Control: no-store`. Point
the platform's health or readiness check at it. A health request already in
flight when shutdown begins gets `503 draining`; new connections are refused
from then on, which checks also treat as unhealthy.

## Timeouts

Dram's server timeouts apply: 5 seconds to read headers, 30 to read a
request, 30 to write a response, and 120 idle. Event streams lift the write
timeout and bound each event's write instead, and `live::stream` sends a
keepalive every 15 seconds, so live pages stay connected indefinitely.

## Security

Security headers and cross-origin request protection are on by default, and
CORS is off. All three are configured on the app before `listen`, which has
no options for them. See [security](security-auth.md).
