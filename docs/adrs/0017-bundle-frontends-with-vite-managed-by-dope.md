# 0017: Bundle Frontends with Vite, Managed by dope

## Status

Accepted. Amends [0002](./0002-build-apps-as-one-binary-on-dram.md).

## Context

[0002](./0002-build-apps-as-one-binary-on-dram.md) deferred bundled frontends: browser code was plain ES modules in `public/`, with no build step. Some apps want a component framework such as React or Solid, TypeScript compiled for the browser, npm packages, and hot module replacement while developing. Vite is the common tool for all of these, and it runs under Bun as well as Node.

Ways other frameworks combine a server with Vite:

- **The CLI runs Vite and embeds its output** (Wails, Tauri). In development the app's window or a proxy loads Vite's dev server; the build runs Vite, then embeds `dist`.
- **The server proxies to Vite** (vite_ruby), or loads entry points from Vite's port and reads its manifest in production (Laravel, Django-Vite). Pages stay server-rendered; Vite supplies assets.
- **Vite proxies to the server** (a common Go + Vite setup). The browser uses Vite's port, and Vite's `server.proxy` forwards API routes to the backend, a list kept by hand.
- **Generated clients live in the frontend's source** (Encore, Wails), imported like any module.
- **The server runs inside Vite** (Remix, SvelteKit, Next). It doesn't apply: dope's server is a compiled Ard binary.

Constraints from dope and Ard:

- `embed::fs` takes string literals, resolved against the package that contains the call (Ard ADR 0071). A library can't embed an app's files, and a path can't be chosen at run time. An embed of a directory with no files fails to compile.
- Dram has one `not_found` handler, which `dope::mount_static` already uses to serve files. A catch-all route can't overlap other routes.
- Same-origin requests keep Dram's cross-origin protection and dope's CSRF guards ([0013](./0013-layer-csrf-guards-on-drams-secure-defaults.md)) working without CORS ([0016](./0016-call-rpc-across-origins-with-drams-cors.md)), and cookies work as in production.
- Live updates are event streams, which a proxy must not buffer ([0006](./0006-push-live-updates-through-in-process-hubs.md)).

## Decision

An app with a `web/package.json` has a frontend. dope runs Vite on it with its own configuration, so the app has no Vite config, and `dope dev`, `dope build`, and `dope export` take care of it.

### Layout

- `web/` holds `package.json`, the HTML pages, and their sources. Every `index.html` under `web/` (outside `node_modules/` and `dist/`) is a page, served at its folder's path: `web/index.html` at `/`, `web/admin/index.html` at `/admin/`.
- The app's `public/` is the bundle's public directory: Vite serves it in development and copies it into the output.
- The app chooses its framework and the Vite version in `web/package.json`. Known plugins listed there are turned on: `@vitejs/plugin-react`, `@vitejs/plugin-react-swc`, `@preact/preset-vite`, `vite-plugin-solid`, `@vitejs/plugin-vue`, `@sveltejs/vite-plugin-svelte`, and `@tailwindcss/vite`.
- An optional `web/bundle.config.{ts,mts,js,mjs}` adds plugins and settings. It is loaded with Vite's config loader and merged under dope's settings, which win: root, base, app type, public directory, output directory, pages, and the dev server's address. A known plugin the file mentions is left to it.
- The package manager comes from `web/`'s lockfile (`bun.lock` or `bun.lockb`, `pnpm-lock.yaml`, `yarn.lock`, `package-lock.json`), else bun when installed, else npm. dope installs packages only when `web/node_modules` is missing.
- dope writes its Vite runner to `web/node_modules/.dope/run.mjs`, so `vite` and the plugins resolve from the app's own packages. It runs with bun for bun projects, otherwise node, or bun when node isn't installed.

### The client

`dope gen` also writes the generated client to `web/src/gen/rpc.js` and `rpc.d.ts` when `web/package.json` exists. Frontend code imports it by a relative path, with no alias, plugin, or `paths` mapping, and Vite and editors see each regeneration.

### `dope dev`

`dope dev` starts Vite's dev server on a free loopback port behind its proxy. The browser uses only dope's port:

- Requests go to the app first. Under `dope dev`, `dope::bundle` answers GETs and HEADs that no route matched with a 404 marked `X-Dope-Unmatched`. The proxy then asks Vite, sending Vite its own `Host`.
- If Vite has nothing either, a page navigation gets the nearest page above the path, as `dope::bundle` serves it in production. Anything else gets the app's 404.
- WebSocket upgrades with a `vite-` protocol (Vite's HMR socket) go straight to Vite.
- Frontend edits are Vite's hot updates. dope's watcher skips `web/`. Ard edits rebuild and reload as before, and the reload script is injected into Vite's pages too.
- The app's request log leaves out the 404s it passed on to Vite. `dope::bundle` counts such requests per path while `listen` logs, and the log takes one off the count for each.

### `dope build`

`dope build` runs, in order: `dope gen`; the package install, when needed; `tsc --noEmit -p tsconfig.json` in `web/` when `web/tsconfig.json` exists, since Vite doesn't check types; `vite build` into `web/dist`; then `ard build`. A type error fails the build.

### Serving: `dope::bundle`

```ard
let frontend = embed::fs(["web/dist"])
dope::bundle(app, frontend, not_found: pages::not_found)
```

`dope::bundle(app, files, not_found?)` replaces `dope::mount_static` and serves, for GETs and HEADs that no route matched:

- **Files** in the bundle, with an ETag. Files under `assets/`, which Vite names by content hash, are sent with `Cache-Control: public, max-age=31536000, immutable`; the rest, `index.html` included, with `no-cache`. `public/assets/` would be copied there unhashed, so `dope build` refuses it.
- **The nearest page** to a navigation that isn't a file: `/admin/users/7` gets `admin/index.html`, then `index.html`. A navigation is a request with `Sec-Fetch-Mode: navigate`, or without that header and with `text/html` in `Accept`, and without `Datastar-Request`.
- **404s** otherwise, rendered by `not_found` when given.

The app writes the embed, because the path has to be a literal in the app's package. `dope gen` puts a placeholder page in `web/dist` until the first bundle, so the embed compiles. `bundle` serves the embed's single top-level directory, down to `dist`, so `embed::fs(["web/dist"])` is served from `web/dist`.

### `dope export`

`dope export` bundles the frontend and crawls as before. It also fetches every file in `web/dist`, since chunks loaded by scripts aren't links the crawler can see. A script that contains the client's default base URL (`"/_rpc"`) is listed as needing the server. Client-side routes on a static host need the host's own fallback to `index.html`.

## Alternatives Considered

- **Vite in front**, proxying dope's routes with `server.proxy`. Every route prefix, Datastar routes included, would be listed in the Vite config, `/` collides between the two, and dope's error page and reload would cover only proxied pages.
- **Two origins with CORS** ([0016](./0016-call-rpc-across-origins-with-drams-cors.md)) and documentation only. Cookies, CSRF guards, and links between Datastar and frontend pages all differ between development and production.
- **A Vite config in the app.** The app would carry dope's settings (pages, output, ports) and keep them in step with the CLI.
- **`dope::bundle(app)` embedding the files itself**, with an optional output path. Ard can't embed from a library or from a run-time path. Generating `gen/bundle.ard` with the embed would work, but hides where the files come from. Appending the files to the binary in `dope build` would make a plain `ard build` binary incomplete and break code signing.
- **Importing the client as a virtual module** (`dope:rpc`) through a Vite plugin, or by an alias. Either needs configuration in Vite and in `tsconfig.json`; a generated file needs neither.
- **Extending `mount_static`** with options for a fallback page and caching. The bundle's layout, caching, and dev handoff differ enough to make `bundle` its own function.

## Consequences

- An app gets React, Solid, or another Vite framework by adding `web/` and replacing `mount_static` with `bundle`. It still builds into one binary.
- Apps with a frontend need bun or node, and network access for the first install. Apps without `web/package.json` are unchanged.
- dope depends on Vite's JavaScript API (`createServer`, `build`, `loadConfigFromFile`, `mergeConfig`) and on its HMR socket protocols starting with `vite-`.
- A frontend and Datastar pages share one origin, one `public/`, and the app's routes. Ard routes win over pages in `web/`.
- `/` in the bundle is the fallback for every navigation the app doesn't route, so an app with `web/index.html` shows its own not-found view for unknown paths. `not_found` renders for paths outside every page's folder.
- `dope::bundle` adds the first response header dope uses only between the app and `dope dev` (`X-Dope-Unmatched`).
- Typed framework hooks (for example for `live::Watch`), `dope new` templates with a frontend, and loading bundled scripts from Ard-rendered pages are left for later.

## Related

- [docs/frontend.md](../frontend.md)
- [docs/cli.md](../cli.md)
- [docs/production.md](../production.md#frontend-bundles)
- [0002: Build Apps as One Binary on Dram](./0002-build-apps-as-one-binary-on-dram.md)
- [0003: Define RPC Procedures by Convention and Type the Client from the Compiler](./0003-define-rpc-procedures-by-convention-and-type-the-client-from-the-compiler.md)
- [0008: Export Static Sites by Crawling the App](./0008-export-static-sites-by-crawling-the-app.md)
- [0012: Make `dope::listen` Production-Ready by Default](./0012-make-dope-listen-production-ready-by-default.md)
- [Ard ADR 0071: Add Compile-Time Embedded Filesystems](https://github.com/akonwi/ard/blob/main/docs/adrs/0071-add-compile-time-embedded-filesystems.md)
- [Vite: JavaScript API](https://vite.dev/guide/api-javascript)
