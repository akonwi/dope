# dope

dope is a full-stack web framework for [Ard](https://ard.run). An app is an
Ard package with a [Dram](https://github.com/akonwi/dram) backend. Pages are
rendered on the server and made interactive with
[Datastar](https://data-star.dev), and browser code calls the server through
a generated, fully typed RPC client. The whole site compiles into one binary.

The same Ard functions serve both styles: pages call `rpc/` functions
directly, and the browser calls them through the generated client. A site
that doesn't need a server can be exported to plain static files.

## Install

You need [Ard](https://ard.run) (at least the version in dope's
[ard.toml](ard.toml); `dope version` prints it), Go (the version in
[cmd/dope/go.mod](cmd/dope/go.mod) or newer) to build the CLI, and Git. Ard
fetches dope and Dram from GitHub.

Build the `dope` CLI from the release you want to use. The CLI and the dope
library are released together and must be the same version:

```sh
git clone --branch vX.Y.Z https://github.com/akonwi/dope.git   # a release tag
cd dope/cmd/dope
go build -o ~/.local/bin/dope .                                  # any directory on your PATH
dope version
```

## Quick start

```sh
dope new myapp      # create ./myapp
cd myapp
dope dev            # http://localhost:3000, rebuilt and reloaded on every change
dope build          # ./myapp, one binary
```

`dope new` writes a small counter app with both styles: a Datastar page and a
browser script using the typed client, kept in sync across tabs. It adds the
dope library at the CLI's version and the Dram commit that release pins. See
[the CLI guide](docs/cli.md#dope-new) for options.

## An app

```text
myapp/
  ard.toml, ard.lock   dependencies: dope and Dram
  main.ard             entry point
  pages.ard            server-rendered pages
  rpc/counter.ard      every public function is an RPC procedure
  public/              static files, compiled into the binary
  gen/                 written by `dope gen`; not committed
  web/                 optional: a bundled frontend (React, Solid, ...)
```

```ard
// main.ard
use ard/embed

use dope
use dram
use myapp/gen/rpc
use myapp/pages

let public = embed::fs(["public"])

fn main() {
  let app = &mut dram::App::new()
  pages::register(app)              // your routes
  rpc::register(app)                // generated from rpc/*.ard
  dope::mount_static(app, public)   // public/ for unmatched GETs
  dope::listen(app, 3000)           // $PORT if set, else 3000
}
```

## Features

- **Typed RPC.** Every public function in `rpc/<module>.ard` is
  `POST /_rpc/<module>.<function>`. `dope gen` reads the checked program
  through the Ard compiler and writes the server glue, a browser ES module,
  and TypeScript types. Arguments are checked against their Ard types before
  your code runs. See [docs/rpc.md](docs/rpc.md).
- **HTML and Datastar.** `dope/html` builds escaped HTML from plain Ard
  functions, and `dope/datastar` adds Datastar attributes, actions, signals,
  and patch responses. See [docs/html-datastar.md](docs/html-datastar.md).
- **Frontends.** A `web/` folder with a `package.json` is a bundled
  frontend: React, Solid, Vue, Svelte, or plain TypeScript, built by Vite
  with dope's configuration, hot-updated under `dope dev`, and embedded in
  the binary. See [docs/frontend.md](docs/frontend.md).
- **Live updates.** `live::Hub` broadcasts changes. Datastar pages stay live
  over an event stream, and an rpc function returning `live::Watch<T>`
  becomes a typed subscription in the client. See [docs/live.md](docs/live.md).
- **Static export.** `dope export` crawls the app into files for any static
  host. Markdown is the app's choice of library, such as goldmark, called
  directly from Ard. See [docs/static-export.md](docs/static-export.md).
- **Security.** Dram's security headers and cross-origin protection are on
  by default. Generated RPC routes add their own CSRF guard, and
  `ds::require_datastar` adds one to Datastar routes. A frontend on another
  origin is allowed with Dram's `app.cors(...)` and
  `configure({ baseUrl, credentials })` in the client. The guide includes a
  cookie-session sign-in example. See
  [docs/security-auth.md](docs/security-auth.md).
- **Production.** `dope::listen` reads `$PORT` and `$HOST`, logs requests,
  compresses text, serves embedded files with ETags, answers health checks,
  and shuts down gracefully. See [docs/production.md](docs/production.md).
- **Tooling.** `dope dev` rebuilds and reloads on change and shows build
  errors in the browser. See [docs/cli.md](docs/cli.md).

## Limitations

- Ard unions can't be RPC parameters or results. Use a struct with a kind
  field (an enum) instead.
- Enums cross the wire as their integer discriminants, not by name.
- Numbers cross the wire as JSON numbers, so integers beyond 2^53 lose
  precision in the browser. Send 64-bit IDs as `Str`.
- `live::Hub` broadcasts within one process. Several instances of an app
  don't see each other's publishes.

## Documentation

Guides:

- [RPC](docs/rpc.md)
- [HTML and Datastar](docs/html-datastar.md)
- [Live updates](docs/live.md)
- [Frontends](docs/frontend.md)
- [Static export](docs/static-export.md)
- [Security and authentication](docs/security-auth.md)
- [Production](docs/production.md)
- [CLI](docs/cli.md)

For contributors:

- [Internals](docs/internals.md): how code generation, argument checking,
  and the tooling work.
- [Architecture decision records](docs/adrs/)
- [CONTRIBUTING.md](CONTRIBUTING.md)

The examples in [examples/](examples/) are a todo app with both a Datastar
and a typed-RPC frontend ([examples/todos](examples/todos)), a notes app with
a bundled React frontend ([examples/notes](examples/notes)), and a small blog
exported to static files ([examples/site](examples/site)).

## License

[MIT](LICENSE)
