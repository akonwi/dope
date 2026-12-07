# CLI

```text
dope new    <dir> [--name NAME] [--local DOPE-DIR] [--no-git]
dope gen    [app-dir]
dope build  [app-dir] [--out FILE] [-- ARD-BUILD-FLAGS...]
dope dev    [app-dir] [--port N] [--host HOST]
dope export [app-dir] [--out DIR] [--route PATH]...
dope version   # also: dope --version
```

`app-dir` defaults to the current directory. It must hold an `ard.toml`
with a `name`, and the app's entry point is `main.ard`.

- [Install](#install)
- [dope new](#dope-new)
- [dope dev](#dope-dev)
- [dope build](#dope-build)
- [dope export](#dope-export)
- [dope gen](#dope-gen)
- [dope version](#dope-version)
- [Environment variables](#environment-variables)
- [Versions and compatibility](#versions-and-compatibility)
- [Adding dope to an existing app](#adding-dope-to-an-existing-app)

## Install

The CLI is built from source with Go (the version in
[cmd/dope/go.mod](../cmd/dope/go.mod) or newer). Build it from the release
you want: the CLI and the dope library share one version.

```sh
git clone --branch vX.Y.Z https://github.com/akonwi/dope.git   # a release tag
cd dope/cmd/dope
go build -o ~/.local/bin/dope .                                  # any directory on your PATH
```

You also need [Ard](https://ard.run), at the version `dope version` reports,
or newer.

## dope new

```sh
dope new myapp
dope new ./sites/my-blog --name blog --no-git
```

Creates an app in `<dir>`, which must be missing or empty:

- `main.ard`: registers the routes, the generated RPC layer and `public/`,
  then calls `dope::listen(app, 3000)`;
- `pages.ard`: a Datastar page kept live with `live::stream`;
- `rpc/counter.ard`: `current`, `increment`, and a `live::Watch`
  subscription;
- `public/app.js` (the typed client, with `// @ts-check`) and
  `public/style.css`;
- `ard.toml` and `ard.lock` with dope and Dram;
- `.gitignore` (`gen/`, `ard-out/`, `.dope-entry.ard`, the binary, `dist/`),
  `tsconfig.json` (maps `/_dope/rpc.js` to the generated types), and a
  README;
- `gen/`, by running `dope gen`.

Options:

- `--name NAME`: the Ard package name. By default it's the directory's name
  with `-` as `_`. It must be lowercase letters, digits, and `_`, start with
  a letter, not be an Ard keyword, and not be `dope`, `dram`, or `ard`.
- `--local DOPE-DIR`: depend on a dope checkout by path instead of the
  release tag, to work on dope itself or try an untagged version. The
  checkout's version must match the CLI's, and its Dram pin and Ard
  requirement apply.
- `--no-git`: don't run `git init`. It's also skipped inside an existing
  work tree and when `git` isn't installed. The repository has no commits.

Dependencies are added with `ard add`: dope at `v<CLI version>`, and Dram at
the Git source and commit that dope release pins, so the two can't drift. This
needs network access to both repositories.

The app is assembled in a temporary directory next to `<dir>` and moved into
place only when every step has succeeded, so a failure leaves `<dir>` as it
was.

## dope dev

```sh
dope dev                    # http://localhost:3000
dope dev --port 8080
dope dev --host 0.0.0.0     # reachable from other machines
```

Builds the app, runs it, and serves it through a proxy on `--port` (default
3000) that rebuilds and reloads on change.

- **Ard changes** (`.ard`, `ard.toml`, Go FFI files, and files under paths
  named in `embed::` calls) regenerate the RPC layer, rebuild, and swap the
  process. The old process serves during the build, and requests are held
  during the swap, so the browser never sees a refused connection. Path
  dependencies in `ard.toml` are watched too. Each build finds `rpc/*.ard`
  again, so a module added, renamed, or removed while `dope dev` runs is
  in the generated server and client after the next build.
- **`public/` changes** only reload the browser: under `dope dev`,
  `dope::mount_static` reads files from disk.
- **Reloads.** An injected script reloads full pages after each build.
  Datastar patches are left alone.
- **Errors.** Build failures, including unsupported RPC signatures, are shown
  in the browser until the next good build.
- **Frontends.** With a `web/package.json`, `dope dev` also runs Vite's dev
  server on a private loopback port. Requests the app doesn't match go to it,
  and edits under `web/` are its hot updates. See
  [frontends](frontend.md#development).

The app and Vite stop with `dope dev`, even when it is killed with SIGKILL
or crashes. On macOS a second `dope` process, a watchdog, stops them in
that case; it exits with `dope dev`.

The proxy listens on `--host`, `127.0.0.1` by default. Build-error pages show
source, so pass `--host 0.0.0.0` (or an interface's address) only on a
network you trust. The app behind the proxy always listens on `127.0.0.1`, on
a free port. Compression is off under `dope dev`.

The reload script is an inline `<script>`. A page whose
`Content-Security-Policy` blocks inline scripts doesn't reload by itself.

## dope build

```sh
dope build                       # ./<package name>
dope build --out bin/server
dope build -- --platform linux/amd64   # flags after -- go to `ard build`
```

Regenerates the RPC layer and compiles `main.ard` into one binary with
`ard build`. With a `web/package.json`, it first installs `web/`'s packages
if needed, type-checks `web/` when it has a `tsconfig.json`, and bundles it
into `web/dist`; see [frontends](frontend.md#building). See
[production](production.md) for running it.

## dope export

```sh
dope export                       # into ./dist
dope export --out site --route /drafts/preview --route /hidden
```

Builds and runs the app (bundling `web/`, as `dope build` does), crawls it,
and writes static files into `--out`
(default `dist`), which is deleted first. Fails on broken links, on two URLs
with different content for one file, and on URLs with `%2F`, and lists
pages that need the server, HTML written as a folder because its path has
another extension, and redirects to other hosts. See
[static export](static-export.md).

## dope gen

```sh
dope gen
```

Writes `gen/rpc.ard`, `gen/client/rpc.js`, and `gen/client/rpc.d.ts` from
`rpc/*.ard`, and prints how many procedures it found. With a
`web/package.json`, it also writes the client to `web/src/gen/` and a
placeholder page to `web/dist/` until the frontend is bundled. `dev`, `build`, and
`export` run it, so it's needed on its own only to refresh the generated types
for an editor or `tsc`. Files whose content hasn't changed aren't rewritten.
An app without `rpc/` modules gets an empty RPC layer: `register(app)`
serves a client with no procedures, so `main.ard` compiles before the first
module is added. It fails when the modules don't type-check, or when a
signature can't cross the wire. See [RPC](rpc.md).

## dope version

```sh
$ dope version
dope <version> (needs Ard >= <minimum>)
```

Prints the CLI's version and the oldest Ard it accepts, from dope's
`ard.toml`.

## Environment variables

| Variable | Used by | |
|---|---|---|
| `DOPE_ARD` | CLI | the `ard` binary to run (default: `ard` on `PATH`) |
| `PORT`, `HOST` | the app | where `dope::listen` listens; `dev` and `export` set them |
| `DOPE_LOG` | the app | `text`, `json`, or `off`; see [logging](production.md#logging) |
| `DOPE_COMPRESS` | the app | `off` disables gzip |
| `DOPE_DEV_ROOT` | the app | set by `dope dev`: the app directory, for reading `public/` from disk |
| `DOPE_EXPORT` | the app | set by `dope export`; `dope::exporting()` reads it |

## Versions and compatibility

- **dope.** The CLI and the dope library are released together under one
  version (`dope/version::current`). `gen`, `build`, `dev`, and `export`
  refuse an app whose dope library, direct or transitive, has another
  version.
- **Ard.** dope declares the oldest Ard it supports in its `ard.toml`
  (`ard = ">= ..."`), and `dope version` prints it. `new`, `build`, `dev`, and `export` refuse an older
  `ard`; newer versions are fine. The CLI also links a pinned version of the
  Ard compiler to read the app's types.
- **Dram.** Each dope release pins a Dram commit. Apps must use that same
  source and commit; see below.

## Adding dope to an existing app

Add dope at a release tag, then Dram at the source and commit that release's
`ard.toml` pins:

```sh
ard add github.com/akonwi/dope@vX.Y.Z
ard add https://github.com/akonwi/dram.git@<commit>   # from dope's ard.toml at vX.Y.Z
```

Use exactly the Dram source and commit dope pins. Generated code does
`use dram`, and a second Dram source (another URL, or a path checkout) is a
separate package whose `dram::App` doesn't match dope's. Ard resolves one
commit per Git source, so moving your Dram to another commit moves dope's
too, to a commit that release wasn't tested with.

Then create `main.ard` as in the [README](../README.md#an-app), add
`gen/`, `ard-out/`, and `.dope-entry.ard` to `.gitignore`, and run
`dope dev`.
