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

## Documentation

Visit [dope.akonwi.io](https://dope.akonwi.io/) or start with the
[documentation index](docs/README.md). Follow
[Getting started](docs/getting-started.md) to build a scorekeeper and keep two
tabs in sync. The [examples](examples/) include todos (Datastar and typed
RPC), notes (a bundled React frontend), and a blog (static export).

See [CONTRIBUTING.md](CONTRIBUTING.md) if you are working on dope itself.

## License

[MIT](LICENSE)
