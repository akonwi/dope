# 0002: Build Apps as One Binary on Dram

## Status

Accepted. Amended by [0017](./0017-bundle-frontends-with-vite-managed-by-dope.md), which adds bundled frontends in `web/`.

## Context

dope is a full-stack web framework for Ard. Before anything was built, three questions shaped it: what serves HTTP, what the browser runs, and how the two are shipped.

- [Dram](https://github.com/akonwi/dram) already provides routing, middleware, server-sent events, and a standard `http.Handler` for Ard.
- Ard compiles to one native binary, and `embed::fs` (Ard ADR 0071) compiles files into it.
- Browser-side, the options were server-rendered HTML, static HTML, and a single-page app built with Vite (React, Solid, or similar) and embedded in the binary. Rendering React or Solid on the server would need a JavaScript runtime next to the Ard process.
- [Datastar](https://data-star.dev) makes server-rendered HTML interactive by patching elements and signals from server responses and event streams. It needs no JavaScript build step, and Dram's SSE support is what it needs on the server.
- Some interfaces are better written as browser code. They need a typed way to call the server.

## Decision

A dope app is an Ard package that builds into one binary on Dram.

- **Server.** The app creates a `dram::App` and registers its own routes; dope adds functions on top (`dope::listen`, `dope::mount_static`, the generated `rpc::register`). dope doesn't wrap or hide Dram's API.
- **Hypermedia first.** Pages are Ard functions that return HTML (`dope/html`), made interactive with Datastar (`dope/datastar`). The Datastar client is bundled in dope and served from the binary at `/_dope/datastar.js`, not loaded from a CDN.
- **Typed RPC for browser code.** Public functions in `rpc/*.ard` are also callable from the browser through a generated, typed JavaScript client ([0003](./0003-define-rpc-procedures-by-convention-and-type-the-client-from-the-compiler.md)). Pages call the same functions directly, so both styles share one implementation.
- **Embedded.** `public/`, the generated client, and Datastar are compiled in with `embed::fs`. There is no frontend build step; browser code is plain ES modules, type-checked against generated `.d.ts` files when the app wants it.
- **One artifact.** `dope build` produces the binary. Sites that need no server can be exported to static files from the same app ([0008](./0008-export-static-sites-by-crawling-the-app.md)).

## Alternatives Considered

- **An embedded Vite SPA as the default frontend.** Deferred. It adds a JavaScript toolchain to every app. Integration with Vite remains possible later; the typed client already serves browser code without it.
- **Server-rendering React or Solid.** Rejected as unnecessary scope: it needs a JavaScript runtime beside the Ard binary.
- **Static HTML only.** Covered instead by `dope export` over the same app.

## Consequences

- Deploying an app is copying one file and running it.
- Apps write Ard for the server and the markup, and only as much JavaScript as they choose.
- dope depends on Dram's API and type identity, so apps must use the same Dram as dope ([0010](./0010-pin-dram-by-commit-and-share-one-dram-source.md)).
- A bundled Datastar version changes only with a dope release.
- Embedding means a change to `public/` needs a rebuild in production. `dope dev` reads `public/` from disk instead.

## Related

- [README.md](../../README.md)
- [docs/html-datastar.md](../html-datastar.md)
- [docs/rpc.md](../rpc.md)
- [Ard ADR 0071: Add Compile-Time Embedded Filesystems](https://github.com/akonwi/ard/blob/main/docs/adrs/0071-add-compile-time-embedded-filesystems.md)
