# 0012: Make `dope::listen` Production-Ready by Default

## Status

Accepted

## Context

A dope app is one binary ([0002](./0002-build-apps-as-one-binary-on-dram.md)) that is usually run by a container platform or process supervisor. Running it there well needs more than serving on a port:

- Platforms set `PORT`, and a server inside a container must listen on every interface to be reachable.
- Deploys stop the old process with SIGTERM; in-flight requests and open event streams should end cleanly, not be cut off.
- Operators need a request log, panic reports, and a health check.
- Embedded assets should be cacheable without serving stale files after a deploy, and text responses should be compressed.

Dram provides the pieces: a server lifecycle with draining and observers (Dram ADR 0005), and gzip and conditional GET negotiated at delivery, after all middleware (Dram ADR 0006). An early version handled compression and ETags in dope, where application middleware running outside dope's could change a response after it was compressed. Dram ADR 0006 moved both into Dram's delivery step.

## Decision

`dope::listen(app, port?, host?, log?, compress?, shutdown_timeout_ms?)` configures and runs the server with production defaults. Each default can be changed by an argument or an environment variable.

- **Address.** `$PORT` if set, else `port`; `$HOST` if set, else `host`, else `0.0.0.0`. No port at all, or a server that can't start, is a panic.
- **Shutdown.** On SIGINT or SIGTERM: stop accepting, end live streams so clients reconnect elsewhere, and let in-flight requests finish for up to `shutdown_timeout_ms` (10 seconds), then exit 0. Requests still running at the deadline are cut off and the process exits 1. A second signal stops at once.
- **Logging.** One line per request and per panic (with its stack) on stderr, as text or JSON lines; `log:` or `$DOPE_LOG` (`text`, `json`, `off`) chooses, and the variable wins. Request paths are quoted when they could forge log lines. Panic details never reach clients.
- **Compression.** Dram's gzip, on unless `compress: false` or `DOPE_COMPRESS=off`, and always off under `dope dev` and `dope export`.
- **Caching.** Files from `dope::mount_static`, `dope::serve_file` (the RPC client), and `dope::send_asset` get a content-hash `ETag` and `Cache-Control: no-cache`, so browsers revalidate with a cheap 304 and see a deploy at once. Dram answers the 304s. `ds::client()` links Datastar with a `?v=<hash>` query and that URL is cached for a year as `immutable`.
- **Health.** `GET /_dope/health` answers `200 ok`, or `503 draining` when served while the server drains. Shutdown also stops accepting connections at once.
- **Security headers and cross-origin protection** come from Dram, not from `listen` ([0013](./0013-layer-csrf-guards-on-drams-secure-defaults.md)).

Apps that need a different lifecycle use Dram's `bind`, `serve`, and `shutdown` directly.

## Consequences

- An app built with `dope build` can be deployed behind a platform's health checks and rolling restarts without extra code.
- The default address is every interface. Apps behind a local reverse proxy set `HOST=127.0.0.1`.
- `listen` registers `/_dope/health` and observers on the app; apps that want their own logging turn dope's off and register `on_complete` themselves.
- Embedded assets are revalidated on every use; long-lived caching needs versioned URLs, as Datastar's has.

## Related

- [docs/production.md](../production.md)
- [Dram ADR 0005: Add a Server Lifecycle and Observers](https://github.com/akonwi/dram/blob/main/docs/adrs/0005-add-server-lifecycle-and-observers.md)
- [Dram ADR 0006: Negotiate Representations at Delivery](https://github.com/akonwi/dram/blob/main/docs/adrs/0006-negotiate-representations-at-delivery.md)
