# Internals

Design notes for people working on dope: how the pieces fit, and the
constraints from Ard and Go that shaped them. The decisions behind them are
recorded in the [ADRs](#decision-records).

- [Layout](#layout)
- [Code generation](#code-generation)
- [Argument checking](#argument-checking)
- [Wire encoding](#wire-encoding)
- [Live hubs](#live-hubs)
- [The dev server](#the-dev-server)
- [Frontend bundles](#frontend-bundles)
- [The export crawler](#the-export-crawler)
- [Response caching and compression](#response-caching-and-compression)
- [Versions](#versions)
- [Go code and dependencies](#go-code-and-dependencies)
- [Decision records](#decision-records)

## Layout

```text
dope.ard, html.ard, datastar.ard,      the Ard library: dope, dope/html, dope/datastar,
live.ard, version.ard                  dope/live, dope/version
ffi/rpcargs/                           Go: argument checking, used by dope.ard and the CLI
assets/datastar.js                     the bundled Datastar client
version.go                             Go package `dope`: embeds version.ard and ard.toml
cmd/dope/                              the CLI (its own Go module)
cmd/dope/templates/app/                the `dope new` template, embedded in the CLI
cmd/dope/bundler/                       the Vite runner for web/ (run.mjs, imports.mjs), embedded in the CLI
testdata/                              bundles for production_test.ard
examples/                              todos (RPC + Datastar), notes (a React frontend),
                                       site (static export), geometry (a dependency)
```

## Code generation

`dope gen` turns `rpc/*.ard` into `gen/rpc.ard`, `gen/client/rpc.js`, and
`gen/client/rpc.d.ts`
([ADR 0003](adrs/0003-define-rpc-procedures-by-convention-and-type-the-client-from-the-compiler.md)).

### Loading

The app's `main.ard` imports `gen/rpc.ard`, so it can't be checked before
generation has run. The generator instead checks a synthetic entry program,
`.dope-entry.ard`, that only imports every rpc module (`use myapp/rpc/todos as
dope_rpc_0`). It is parsed in memory, never written; the name only gives
diagnostics a location.

The CLI links the Ard compiler (`github.com/akonwi/ard/compiler`) and runs the
same steps as `ard build` up to AIR: a module resolver for the project,
`checker.VerifyDependencies` against `ard.lock`, a Go package resolver for FFI
imports, the checker, then `air.LowerModulesWithOptions` with every rpc module
as a lowering root. Lowering a module as a root declares all of its public
functions, not only those the entry program happens to reach. Type errors are
rendered with the compiler's own diagnostics.

### Selecting procedures

AIR lists more than top-level declarations as module functions: methods,
static functions, and the closures and nested named functions lowering lifts
out of bodies are there too. `Function.Kind` tells declarations
(`FunctionDeclared`) from methods, closures, and nested functions. Static
functions (`fn Type::name`) are declarations as well, and AIR marks them only
by the `::` in their name, which a plain `fn` name can't contain. The generator
takes declared functions that are public, aren't tests, aren't `main`, and
aren't static (`isProcedure` in `model.go`).

For each procedure it reads the signature from AIR:

- **Injected parameters** are recognized by type: a struct named `Request`
  from Dram's module, or a reference to Dram's `Response`. Dram's module path
  is `dram`, or `_pkg_<hash>/dram` when lowered as a dependency.
- **Subscriptions** return a generic instance of the `Watch` struct from
  `dope/live` (again possibly under `_pkg_<hash>/`). The element type is its
  single type argument.
- **Wire types** are checked recursively (`checkWire`) for what can
  round-trip through JSON. Unions, private types, `Result` inside values,
  functions, and maps with other key types are rejected. Problems from every
  procedure are collected and reported together.

### Dependency types

Dependency modules lower under internal paths, `_pkg_<hash>/<module>`.
`checker.ProjectInfo.ImportPath` maps such a path back to the path the app
imports it by (`geometry/units`), which `gen/rpc.ard` needs to name the type
in an argument struct. Packages the app doesn't depend on directly have no
import path. Their types can still be results, because the generated code
never names them, but not parameters (`checkNameable`).

In TypeScript, every type is declared in its module's namespace
([ADR 0020](adrs/0020-name-wire-types-by-module-namespace.md)), `model.namespace`:
the module's path within the app without `rpc/`, or a dependency module's
import path, in PascalCase (`Todos`, `GeometryUnits`). Modules with the same
namespace share it; two types of one name in a namespace, or a namespace
that takes one of the client's own names, fail generation.

### Generic structs

AIR gives every generic struct instance (`Page<Todo>`) concrete fields, plus a
`Generic` link to the definition, whose fields use the type parameters. The
TypeScript generator declares the definition once (`interface Page<T>` in
`Shapes`) and spells each use as an instance (`Shapes.Page<Shapes.Shape>`). Struct fields come from AIR in
name order, not declaration order, so generated interfaces and schemas list
them alphabetically.

### `gen/rpc.ard`

An app without rpc modules skips loading and generates from an empty model:
`register(app)` serves a client with `configure` and `RpcError` but no
procedures. Then a file at one of the generated paths that lacks dope's
banner is the app's own and is left alone.

- One private argument struct per procedure, including procedures without
  parameters, so every call goes through the same decoding. **Every field is
  `T?`.** The generated code then never needs a zero value for an arbitrary
  type, and a missing argument is `none` rather than a zero value. The
  argument check rejects missing required arguments, so the handler unwraps
  them with `.expect("checked by decode_args")`.
- `schema()`: the parameter schema as a JSON raw string (see below).
- `register(app)`: serves the client files with `dope::serve_file` and adds
  one route per procedure. POST handlers call `dope::require_json`, then
  `dope::decode_args`, then the function, and reply with `{"ok"}` or
  `{"err"}`. Subscriptions are GET handlers that call
  `dope::decode_query_args` and `live::serve`.
- The output goes through Ard's formatter, so it reads like hand-formatted
  code and `ard format --check` passes. The `dope new` template is formatted
  the same way after the package name is filled in.

Generated files are written only when their content changed, so the dev
server's file watcher and Ard's build cache see no spurious change.

### The client

`gen/client/rpc.js` is a dependency-free ES module with a
`// @ts-self-types="./rpc.d.ts"` header. Calls are `fetch` POSTs.
Subscriptions are `EventSource`s on `?args=<JSON>`. `EventSource` doesn't
expose a refused response's status or body, so when a subscription closes for
good the client repeats the request with `fetch` to report the server's 400
to `onError`.

`configure({ credentials })` is added to the init of every `fetch`, the
refusal probe's too, and only when set, so a custom `fetch` keeps its own
default otherwise. `EventSource` has no `credentials`, only
`withCredentials`, which the client sets for `"include"`
([ADR 0016](adrs/0016-call-rpc-across-origins-with-drams-cors.md)).

A call's headers are merged in a `Headers` object, so names compare without
case: `Content-Type: application/json`, then `configure({ headers })` (an
object, or a function awaited before each call), then the call's own. The
init gets them back as a plain object. `EventSource` can't send headers, so
subscriptions and their refusal probe get none
([ADR 0019](adrs/0019-send-configured-headers-with-every-call.md)).

## Argument checking

Arguments are checked against their Ard types before they are decoded
([ADR 0005](adrs/0005-check-rpc-arguments-against-their-ard-types.md)).

`encoding/json` alone can't decode RPC input the way dope needs:

- It zero-fills missing and `null` fields.
- It accepts any integer for an enum, which Ard's exhaustive `match` then
  misreads.
- It keeps the last of duplicate keys, matches field names
  case-insensitively, and reports errors in Go terms.
- `Decoder.DisallowUnknownFields` rejects unknown fields. dope drops them
  instead, so a client and server can change an API gradually. Without the
  option, unknown fields are ignored, but a key that differs from a field
  only in case is not unknown to it.

So `dope gen` describes each procedure's parameters as an `rpcargs.Schema`:
primitive kinds, lists, maps, `maybe`, and references into a table of named
structs (fields by JSON name) and enums (their discriminants). Types are keyed
by module path and name, with generic arguments spelled out
(`todos/rpc/shapes::Page<todos/rpc/shapes::Shape>`). The CLI imports the same
Go package as the runtime, so the schema format is defined once.

At run time `ffi/rpcargs` parses the schema once per distinct string and
walks the request's JSON token stream against it. It stops at the first
problem, with a path such as `todos[1].priority`, and writes back everything
it doesn't drop. Unknown arguments and fields are dropped there, so the
`json.Unmarshal` that follows can't match them case-insensitively. Any
failure other than rejected input (a schema without the procedure, or a body
the argument struct can't hold after passing the check) means `gen/` is out
of date, and panics.

Enums from Go packages are marked open in the schema and accept any integer.
Ard's fixed-width numbers (AIR's scalar types, such as `Int64` and
`Uint8`) each have a schema kind, checked with `strconv` at the type's width
([ADR 0018](adrs/0018-send-fixed-width-numbers-as-json-numbers.md)); `Int`
and `Uint` are checked as 64-bit.

## Wire encoding

dope uses Ard's own JSON encoding for results
([ADR 0004](adrs/0004-encode-rpc-values-as-json-with-integer-enums-and-no-unions.md)).
Ard encodes enums as integers. A union value encodes as its active member
alone, untagged. Unions and `Result` values encode but don't decode. A tagged
encoding would need a dope-side encoder, or a tagging attribute in Ard, which
is one reason unions are left out.

## Live hubs

`live::Hub` is plain Ard: a mutex-guarded map from subscriber IDs to
one-slot channels ([ADR 0006](adrs/0006-push-live-updates-through-in-process-hubs.md)).
`publish` sends the new revision to each channel with a `select` that has a
default arm: if the slot is full, a wake-up is already pending and covers
this publish too. That is how bursts coalesce and why the publisher never
blocks.

`live::stream` subscribes, renders once, then loops on a `select` over the
subscription's channel, the stream's `done()` receiver (closed when the
client leaves or the server drains, Dram ADR 0005), and a 15-second
`time::After` for keepalives. The subscription is closed by `defer`. No Go
glue is involved: Ard's channels and `select` are enough.

`live::serve`, behind typed subscriptions, keeps the JSON it last sent on
the stream and skips a value that encodes the same. Each stream has its
own, so a reconnect always gets the current value.

## The dev server

`dope dev` is a reverse proxy in front of the app's latest build:

- **Watching.** It polls the app directory and its path dependencies every
  250 ms and waits 100 ms for a burst of saves to settle. `gen/`, `ard-out/`,
  `node_modules/`, `bin/`, dotfiles, and nested packages are skipped. A
  change under `public/` triggers a browser reload. A change to `.ard`,
  `ard.toml`, `.go`, `go.mod`, `go.sum`, or a file under a path named in an
  `embed::` call triggers a rebuild. Embedded paths are found by scanning
  `embed::text|bytes|fs(...)` calls for string literals.
- **Rediscovery.** Each rebuild reads `ard.toml` and globs `rpc/*.ard`
  again before generating, so modules added, renamed, or removed since the
  last build are in (or out of) the generated code. When the last module is
  removed, the generated files are those of an app without modules: they
  name no module, and `register(app)` stays for `main.ard`.
- **Swapping.** A rebuild writes a new binary while the old process keeps
  serving. Then incoming requests are held, the old process is stopped, and
  the new one is started on a free loopback port with `DOPE_DEV_ROOT` set.
  Held requests are released when it is ready, or after 30 seconds.
- **Errors.** A failed build is kept as an error page, served for every
  request until the next good build.
- **Children.** On a normal exit `dope dev` sends SIGTERM to the app and the
  frontend's runner, and SIGKILL after 2 seconds. If dope itself is killed
  or crashes, they get SIGTERM anyway (`startOwned`; `dope export`'s app and
  the `web/` install too). On Linux that's `Pdeathsig`, set from a thread
  locked for dope's lifetime, since it fires when the starting thread exits.
  Elsewhere on Unix it's a watchdog: dope started again with
  `DOPE_WATCHDOG=1`, which reads `+PID`/`-PID` lines from a pipe only dope
  holds, and when the pipe closes sends SIGTERM to the PIDs still listed,
  then SIGKILL after 2 seconds. bun runs Vite without sub-processes, so only
  the direct children are signalled.
- **Reloads.** Full HTML pages get an inline script that listens on
  `/_dope/dev/events`. Datastar requests, and compressed responses, are left
  alone.
- **Streaming.** The proxy runs each request in full duplex. Otherwise
  net/http closes the inbound request body once the response starts, which
  for an event stream is immediately; the transport's last read of the
  forwarded body then fails, and it drops the upstream connection mid-reply.
- `dope::mount_static` reads `DOPE_DEV_ROOT` and serves `public/` from disk.
  `dope::listen` turns compression off and keeps its start and stop lines
  quiet.

## Frontend bundles

An app with `web/package.json` has a frontend, bundled by Vite with dope's
configuration
([ADR 0017](adrs/0017-bundle-frontends-with-vite-managed-by-dope.md)).

- **The runner.** `cmd/dope/bundler/run.mjs` is embedded in the CLI and
  written to `web/node_modules/.dope/run.mjs` before each use, so `import
  ("vite")` and the plugins resolve from the app's packages. Its modes are
  `dev <app> <port>`, `build <app>`, and `check <app>`. It finds pages (every
  `index.html` under `web/` outside `node_modules/` and `dist/`), imports the
  known plugins the package lists (except those the config imports, found by
  `bundler/imports.mjs`, a scanner that skips comments, strings, template
  literals, and regular expressions; it is written beside `run.mjs`), loads
  `web/bundle.config.*` with
  `loadConfigFromFile`, refuses `public/assets/` when building (it would be
  cached as hashed output), and merges dope's settings over it with
  `mergeConfig`. `mergeConfig` concatenates arrays, so the pages are set
  again after the merge. `check` runs the `tsc` that `web/` resolves with
  the runner's own runtime (`process.execPath`), so no `node` is needed
  under bun. It reads `web/tsconfig.json` with `tsc --showConfig`; without
  `references` it runs `tsc --noEmit -p`, which on a solution-style config
  (`"files": []`) would check nothing. With them it writes a wrapper config
  for each project in the reference graph to `node_modules/.dope/tsc/` and
  runs `tsc -b` on the root's wrapper. A wrapper `extends` its project, lists
  the files `--showConfig` resolved for it (as absolute paths, since `include`
  would resolve from the wrapper's folder), points its references at the
  other wrappers, and moves the `.tsbuildinfo` into the scratch folder. A
  composite project emits declarations only, into the scratch folder (its
  `rootDir` pinned to its own folder, or its `outFile` moved there), because
  projects that reference it read them; any other project gets `noEmit`.
- **Runtime and installs.** `packageManager` reads `web/`'s lockfile, else
  picks bun when installed, else npm; the install runs only without
  `node_modules`. The runner runs under bun for bun projects and node
  otherwise, falling back to whichever is installed.
- **Generation.** `generate` writes the client to `web/src/gen/` and, when
  `web/dist` is missing or empty, a placeholder `index.html`, because an
  `embed::fs` pattern that matches no files is a compile error.
- **Dev handoff.** `dope dev` starts the runner on a free port before the
  first build and stops it on exit; dev rebuilds call `compile` without
  bundling. Under `DOPE_DEV_ROOT`, `dope::bundle` answers unmatched GETs and
  HEADs with a 404 carrying `X-Dope-Unmatched: 1` and, while `listen` logs
  requests, counts the request under its path; the request log skips a 404
  for a counted path and takes it off the count. The proxy's
  `ModifyResponse` holds such a 404 and returns a sentinel error, and its
  `ErrorHandler` forwards the request to Vite with Vite's own `Host` (Vite
  rejects unknown hosts). A Vite 404 for a navigation is retried at the
  nearest folder in `web/` with an `index.html`, the same rule
  `dope::bundle` applies to the embed. Anything else replays the held
  response. WebSocket upgrades whose `Sec-WebSocket-Protocol` starts with
  `vite-` go to Vite before the request waits for a swap. The reload script
  is injected into Vite's HTML too. The watcher skips `web/`, which Vite
  watches.
- **Serving.** `dope::bundle` descends through single-directory levels of
  the embed, stopping at `dist`. It shares `mount_static`'s asset cache
  and adds the `immutable` policy for `/assets/` and the nearest-page
  fallback for navigations.
- **Export.** The crawler queues every file in `web/dist`, and flags scripts
  that contain the client's default base URL, `"/_rpc"`, as needing the
  server.

## The export crawler

`dope export` builds the app, runs it with `DOPE_EXPORT=1` on a free loopback
port, and crawls it
([ADR 0008](adrs/0008-export-static-sites-by-crawling-the-app.md)). Links are
found with regular expressions, not a parser: `href`, `src`, and `srcset` in
HTML, `url()` and `@import` in CSS, and relative static and dynamic imports
in JavaScript. Pages are flagged as needing the server when their HTML
contains a Datastar action (`@get(`, `@post(`, ...) or references
`/_dope/rpc.js` or `/_rpc/`. The HTTP client follows redirects within the
app and stops at one to another host, which is reported. Paths stay escaped
from the link to the request, in one canonical form (`canonicalPath`: each
segment decoded, dot segments removed, and escaped again), and are decoded
only to name the output file; a `%2F` inside a segment (or `%5C` on
Windows) fails the export. A page's links resolve against the URL that
answered; a redirect that only toggles a trailing slash writes the page
under that URL, so `/x` and `/x/` give one file. HTML at a path with a non-HTML extension is written as
`<path>/index.html`. The crawler keeps a hash of each file it writes: another
URL for the same file is skipped when the content matches and fails the
export when it doesn't. The 404 page is found by requesting a path no app
defines. Under export, `dope::listen` logs nothing by default and
compression is off.

## Response caching and compression

Response caching and content-coding negotiation are Dram delivery concerns,
not dope middleware. Production defaults and the app-level configuration are
[in the production guide](production.md#compression) and the related Dram
API decisions are linked there; dope's helpers only set asset validators and
cache directives.

## Versions

The library and CLI share the version in `version.ard`
([ADR 0009](adrs/0009-release-the-cli-and-library-under-one-version.md)).
Ard manifests have no version field, and path dependencies lock no version,
so dope keeps its own.

The repository root is also a Go package, `github.com/akonwi/dope`
(`version.go`), which embeds `version.ard` and `ard.toml`. A Go file at the
root of an Ard package doesn't affect Ard. The CLI's `go.mod` replaces that
module with `../..`, so the CLI always reads the version and Ard constraint of
the checkout it is built from.

The compiler's `checker` and `air` packages are compiler internals with no
stability promise. The CLI pins the compiler module in
[`cmd/dope/go.mod`](../cmd/dope/go.mod) and checks the installed `ard` against
the minimum in [`ard.toml`](../ard.toml) separately.

## Go code and dependencies

- **Third-party Go modules** work from the `go.mod` next to a package's
  `ard.toml`, whether the package is the app or a dependency. Ard bases the
  build's generated `go.mod` on the app's and adds dependencies'
  requirements, the app's versions winning. dope's own `go.mod` requires
  nothing, so apps get no Go modules from dope. examples/site requires
  goldmark in its own `go.mod`
  ([ADR 0015](adrs/0015-leave-markdown-to-apps.md)).
- **A package's own Go code** under `ffi/` is importable from its dependents.
  The generated code and `dope.ard` use
  `use go:github.com/akonwi/dope/ffi/rpcargs`, which resolves through the
  `replace` in the `go.mod` that Ard generates for the build.
- **Dram** must be the same package for the app and dope, because a second
  source would be a distinct `dram::App`
  ([ADR 0010](adrs/0010-pin-dram-by-commit-and-share-one-dram-source.md)).

## Decision records

Lasting decisions are recorded in [docs/adrs](adrs/):

- [0001: Record Architecture Decisions](adrs/0001-record-architecture-decisions.md)
- [0002: Build Apps as One Binary on Dram](adrs/0002-build-apps-as-one-binary-on-dram.md)
- [0003: Define RPC Procedures by Convention and Type the Client from the Compiler](adrs/0003-define-rpc-procedures-by-convention-and-type-the-client-from-the-compiler.md)
- [0004: Encode RPC Values as JSON with Integer Enums and No Unions](adrs/0004-encode-rpc-values-as-json-with-integer-enums-and-no-unions.md)
- [0005: Check RPC Arguments Against Their Ard Types](adrs/0005-check-rpc-arguments-against-their-ard-types.md)
- [0006: Push Live Updates Through In-Process Hubs](adrs/0006-push-live-updates-through-in-process-hubs.md)
- [0007: Build HTML with Named-Argument Element Functions](adrs/0007-build-html-with-named-argument-element-functions.md)
- [0008: Export Static Sites by Crawling the App](adrs/0008-export-static-sites-by-crawling-the-app.md)
- [0009: Release the CLI and Library Under One Version](adrs/0009-release-the-cli-and-library-under-one-version.md)
- [0010: Pin Dram by Commit and Share One Dram Source](adrs/0010-pin-dram-by-commit-and-share-one-dram-source.md)
- [0011: Scaffold Apps with `dope new`](adrs/0011-scaffold-apps-with-dope-new.md)
- [0012: Make `dope::listen` Production-Ready by Default](adrs/0012-make-dope-listen-production-ready-by-default.md)
- [0013: Layer CSRF Guards on Dram's Secure Defaults](adrs/0013-layer-csrf-guards-on-drams-secure-defaults.md)
- [0014: Validate HTML Names and Encode Datastar Action URLs](adrs/0014-validate-html-names-and-encode-datastar-action-urls.md)
- [0015: Leave Markdown to Apps](adrs/0015-leave-markdown-to-apps.md)
- [0016: Call RPC Across Origins with Dram's CORS](adrs/0016-call-rpc-across-origins-with-drams-cors.md)
- [0017: Bundle Frontends with Vite, Managed by dope](adrs/0017-bundle-frontends-with-vite-managed-by-dope.md)
- [0018: Send Fixed-Width Numbers as JSON Numbers](adrs/0018-send-fixed-width-numbers-as-json-numbers.md)
- [0019: Send Configured Headers with Every Call](adrs/0019-send-configured-headers-with-every-call.md)
- [0020: Name Wire Types by Module Namespace](adrs/0020-name-wire-types-by-module-namespace.md)
- [0021: Scan Live HTML for Static Export Warnings](adrs/0021-scan-live-html-for-static-export-warnings.md)
- [0022: Decode Datastar Signals Into Fresh Values](adrs/0022-decode-datastar-signals-into-fresh-values.md)
- [0023: Use Dram for Public Response Caching and Coding Negotiation](adrs/0023-use-dram-for-public-response-caching-and-coding-negotiation.md)
