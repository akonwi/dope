# Contributing to dope

- [Layout](#layout)
- [Building the CLI](#building-the-cli)
- [Running the examples](#running-the-examples)
- [Tests](#tests)
- [Browser tests](#browser-tests)
- [Type-checking the frontend](#type-checking-the-frontend)
- [Formatting](#formatting)
- [Versions and dependencies](#versions-and-dependencies)
- [Commits](#commits)
- [Decisions](#decisions)

[docs/internals.md](docs/internals.md) explains how the pieces work.

## Layout

```text
*.ard                  the Ard library (dope, dope/html, dope/datastar, dope/live)
ffi/rpcargs/           Go: RPC argument checking
cmd/dope/              the CLI, a separate Go module; templates/app is the `dope new` template
assets/                the bundled Datastar client
examples/todos/        Datastar and typed-RPC frontends over one rpc module
examples/notes/        a bundled React frontend in web/, beside a Datastar page
examples/site/         a blog, exported to static files; renders Markdown with goldmark from its own go.mod
examples/geometry/     a dependency package, for RPC types from dependencies
docs/                  guides, internals, and ADRs
```

## Building the CLI

You need Ard (the minimum in [ard.toml](ard.toml)), Go (the minimum in
[cmd/dope/go.mod](cmd/dope/go.mod)), and Git. From the repository root:

```sh
(cd cmd/dope && go build -o ../../bin/dope .)
./bin/dope version
```

`bin/` is ignored by Git.

## Running the examples

The examples depend on dope by path (`../..`), so they always use your
checkout, and on Dram from Git at the commit dope pins.

```sh
./bin/dope dev examples/todos --port 8091     # http://localhost:8091
./bin/dope dev examples/site --port 8093
./bin/dope dev examples/notes --port 8095     # installs web/ with bun the first time
./bin/dope build examples/todos --out bin/todos
./bin/dope export examples/site --out dist
./bin/dope gen examples/todos                 # regenerate only
```

The todos example serves the Datastar version at `/` and the typed-RPC
version at `/spa/`. `dope dev` also watches path dependencies, so editing
dope's own `.ard` files rebuilds the example.

Under `dope dev`, an Ard edit shows in the reloaded page after about 0.9 s on
the todos example, and a CSS edit after about 0.3 s.

## Tests

Run the Ard test files one by one (`ard test` on the whole repository also
picks up the `dope new` template, which only builds inside an app):

```sh
ard test html_test.ard              # dope/html and dope/datastar
ard test live_test.ard              # live::Hub
ard test production_test.ard        # ETags and 304s, static files, shutdown of live streams
(cd cmd/dope && go test ./...)      # generator, dev server, dope new, versions
go test ./ffi/...                   # argument checking
```

`go test` in `cmd/dope` skips the end-to-end test of `dope new`, which needs
network access. Run it with:

```sh
(cd cmd/dope && DOPE_NEW_E2E=local go test -run TestScaffoldE2E ./...)   # the app uses this checkout (--local)
(cd cmd/dope && DOPE_NEW_E2E=git go test -run TestScaffoldE2E ./...)     # dope v<version> from Git; the tag must exist
```

It scaffolds an app, builds it, serves it on loopback, and requests it.

Benchmark the HTML builder with a storefront-sized page:

```sh
./bench/html.sh -count=5
```

The benchmark includes view construction and serialization, but no HTTP,
compression, or database work. It reports time, allocated bytes, and
allocations per render. Extra arguments are passed to `go test`.

## Browser tests

The browser tests use [Playwright](https://playwright.dev) with Chromium,
run with [Bun](https://bun.sh). `playwright` must resolve from the working
directory, for example one where `bun add playwright` has run. Each script
prints `PASS`/`FAIL` lines and exits non-zero on a failure. The URL defaults
to the ports above and can be changed with `DOPE_URL`.

With `dope dev examples/todos --port 8091` running:

```sh
DOPE=$(pwd)                     # the dope checkout
cd /path/with/playwright
bun $DOPE/examples/todos/e2e/browser.mjs    # app behavior, both frontends
bun $DOPE/examples/todos/e2e/live.mjs       # live updates across Datastar tabs and the SPA
bun $DOPE/examples/todos/e2e/decoding.mjs   # argument checking and error messages
bun $DOPE/examples/todos/e2e/types.mjs      # generic structs and dependency types
bun $DOPE/examples/todos/e2e/escaping.mjs   # hostile action URLs stay inert (needs `ard` on PATH)
bun $DOPE/examples/todos/e2e/dev.mjs        # the dope dev loop
```

`dev.mjs` needs `dope dev` itself, not a built binary: it edits
`examples/todos/pages.ard` and `public/style.css`, waits for the reload, and
restores them.

With `dope dev examples/notes --port 8095` running:

```sh
bun $DOPE/examples/notes/e2e/app.mjs        # the React frontend, client routes, live updates
bun $DOPE/examples/notes/e2e/dev.mjs        # hot updates, rebuilds, and build errors
```

`app.mjs` also passes against the built binary (`DOPE_URL`). Its production
test starts the binary itself:

```sh
./bin/dope build examples/notes --out /tmp/notes
DOPE_BIN=/tmp/notes DOPE_PORT=8195 bun examples/notes/e2e/production.mjs
```

The todos production test starts a built binary itself and needs no Playwright:

```sh
./bin/dope build examples/todos --out /tmp/todos
DOPE_BIN=/tmp/todos DOPE_PORT=8184 bun examples/todos/e2e/production.mjs
```

The CORS test starts the binary too, with `TODOS_CORS_ORIGIN` set, and
serves two pages on other origins at the next two ports. It uses Playwright:

```sh
(cd /path/with/playwright && DOPE_BIN=/tmp/todos DOPE_PORT=8185 bun $DOPE/examples/todos/e2e/cors.mjs)
```

The site test passes against both the binary and the exported files:

```sh
./bin/dope dev examples/site --port 8093           # or the built binary with PORT=8093
(cd /path/with/playwright && bun $DOPE/examples/site/e2e/static.mjs)

./bin/dope export examples/site --out /tmp/site
python3 -m http.server -d /tmp/site 8094
(cd /path/with/playwright && DOPE_URL=http://127.0.0.1:8094 bun $DOPE/examples/site/e2e/static.mjs)
```

## Type-checking the frontend

`examples/todos/tsconfig.json` maps `/_dope/rpc.js` to the generated
`gen/client/rpc.d.ts`, so the SPA and `e2e/*.check.ts` are checked against the
Ard types:

```sh
./bin/dope gen examples/todos
(cd examples/todos && tsc -p .)
```

`dope build examples/notes` type-checks the notes frontend (`web/`) itself.
The Go test of that check (`TestTypeCheckFollowsProjectReferences`) needs a
`typescript` package: it uses `examples/notes/web/node_modules/typescript`
once the notes example is installed, or `$DOPE_TEST_TYPESCRIPT`, and skips
otherwise. `TestTypeCheckCompositeOutFile` runs only with a TypeScript 5.x
package, since later versions removed `outFile`.

## Formatting

Ard sources are formatted with Ard's formatter. To check every file:

```sh
ard format --check .
```

Use `//` comments: Ard has no doc comments, and `ard format` rewrites `///`.
Go code is formatted with `gofmt`.

## Versions and dependencies

- The dope version is `current` in [version.ard](version.ard). The library and
  CLI share it, and `dope new` installs the library from the tag
  `v<version>`. See
  [ADR 0009](docs/adrs/0009-release-the-cli-and-library-under-one-version.md).
- Dram is pinned by commit in [ard.toml](ard.toml). Moving it means updating
  the root and every example to the same commit, with `ard add` so `ard.lock`
  follows. See
  [ADR 0010](docs/adrs/0010-pin-dram-by-commit-and-share-one-dram-source.md).
- The Ard compiler the CLI links is pinned in
  [cmd/dope/go.mod](cmd/dope/go.mod).

## Commits

Commit messages follow [Conventional Commits](https://www.conventionalcommits.org)
(`feat:`, `fix:`, `docs:`, `refactor!:` with a `BREAKING CHANGE:` footer, ...).

## Decisions

A change that establishes or revises architecture, public API, the wire
format, generated code, CLI behavior, or a long-lived convention gets an
Architecture Decision Record in [docs/adrs](docs/adrs/), following
[ADR 0001](docs/adrs/0001-record-architecture-decisions.md). Don't rewrite an
accepted ADR. Write a new one that amends or supersedes it, and link the two.
Update the guides in [docs/](docs/) and the ADR list in
[docs/internals.md](docs/internals.md#decision-records) in the same change.
