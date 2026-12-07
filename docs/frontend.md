# Frontends

An app can have a bundled frontend in `web/`: React, Solid, Vue, Svelte,
Preact, or plain TypeScript, with npm packages and hot updates while you
work. dope runs [Vite](https://vite.dev) for it with its own configuration,
so the app has no Vite config, and `dope dev`, `dope build`, and
`dope export` handle the rest. The frontend is compiled into the same
binary as the server. Start with Layout and Pages to set up `web/`. Read
Development for the edit loop, and Serving if the browser routes requests
that Dram does not match.

- [Layout](#layout)
- [Pages](#pages)
- [Calling the server](#calling-the-server)
- [Development](#development)
- [Building](#building)
- [Serving](#serving)
- [Server pages beside the frontend](#server-pages-beside-the-frontend)
- [Plugins and settings](#plugins-and-settings)
- [Packages](#packages)
- [Static export](#static-export)
- [Limitations](#limitations)

## Layout

```text
myapp/
  main.ard, pages.ard, rpc/      the server, as in any dope app
  public/                        static files, for the frontend and server pages
  web/
    package.json                 the framework, plugins, and Vite, chosen by the app
    tsconfig.json                optional; `dope build` type-checks with it
    index.html                   a page, served at /
    admin/index.html             a page, served at /admin/
    src/main.tsx
    src/gen/rpc.js, rpc.d.ts     the generated client, written by `dope gen`
    dist/                        the bundle, written by `dope build`
    bundle.config.ts             optional: more plugins and settings
```

A `web/package.json` is what makes `web/` a frontend. For React:

```json
{
  "private": true,
  "type": "module",
  "dependencies": { "react": "^19.0.0", "react-dom": "^19.0.0" },
  "devDependencies": {
    "@types/react": "^19.0.0",
    "@types/react-dom": "^19.0.0",
    "@vitejs/plugin-react": "^6.0.0",
    "typescript": "^5.0.0",
    "vite": "^8.0.0"
  }
}
```

`main.ard` serves the bundle with `dope::bundle` instead of
`dope::mount_static`:

```ard
use ard/embed

use dope
use dram
use myapp/gen/rpc

let frontend = embed::fs(["web/dist"])

fn main() {
  let app = &mut dram::App::new()
  rpc::register(app)
  dope::bundle(app, frontend)
  dope::listen(app, 3000)
}
```

Add the generated and installed files to `.gitignore`:

```text
/web/dist/
/web/src/gen/
node_modules/
```

[examples/notes](../examples/notes) is a complete app: a React page with
client-side routes, a second page in plain TypeScript, and a Datastar page
over the same rpc module.

## Pages

Every `index.html` under `web/` is a page, served at its folder's path:

| File | URL |
|---|---|
| `web/index.html` | `/` |
| `web/admin/index.html` | `/admin/` |
| `web/docs/guide/index.html` | `/docs/guide/` |

A page loads its code with a module script, as in any Vite app:

```html
<div id="root"></div>
<script type="module" src="/src/main.tsx"></script>
```

**Client-side routes.** A page navigation to a path that is neither a route
nor a file gets the nearest page above it. `/admin/users/7` is served
`web/admin/index.html`, so the page's router can show user 7; `/settings` is
served `web/index.html`. Scripts, images, and Datastar requests to missing
paths get a 404 instead. Without `Sec-Fetch-Mode`, `Accept: text/html`
counts as navigation for the fallback only when the last path segment has
no extension. Files and folder pages such as `/tags/node.js/index.html`
are served before the fallback, and explicit browser navigations can still
reach dotted client routes.

## Calling the server

`dope gen` writes the [generated client](rpc.md) to `web/src/gen/` as well
as `gen/client/`. Import it by a relative path:

```tsx
import { useEffect, useState } from "react";
import { notes, type Notes } from "./gen/rpc";

function useNotes() {
  const [all, setAll] = useState<Notes.Note[]>([]);
  useEffect(() => notes.watch({}, setAll), []); // a live::Watch subscription
  return all;
}

const result = await notes.add({ text: "Milk" });
if (result.err !== undefined) showError(result.err.message);
```

The frontend and the procedures share an origin, in development and in
production, so calls need no `configure`, no CORS, and send cookies.

## Development

```sh
dope dev            # http://localhost:3000
```

`dope dev` installs `web/`'s packages if `node_modules` is missing, starts
Vite's dev server on a private loopback port, and keeps serving everything on
`--port`:

- Requests go to the app first: routes, procedures, live streams, and
  Datastar pages. Whatever the app doesn't match goes to Vite: the pages in
  `web/`, their modules, and `public/`.
- **Frontend edits** (`web/`) are hot updates from Vite. React and Solid keep
  component state.
- **Ard edits** regenerate `web/src/gen/`, rebuild, swap the process, and
  reload the page, as in any dope app. Build errors are shown in the browser.
- **`public/` edits** reload the page.

Vite's messages appear in `dope dev`'s output, prefixed `[vite]`.

## Building

```sh
dope build          # ./myapp
```

`dope build` runs, in order:

1. `dope gen`;
2. the package install, when `web/node_modules` is missing;
3. `tsc` in `web/`, when `web/tsconfig.json` exists. Vite strips types
   without checking them, so this is what fails the build on a type error.
   `typescript` must be in `web/package.json`. A plain `tsconfig.json` is
   checked with `tsc --noEmit -p tsconfig.json`. One with `references`, like
   the solution-style `tsconfig.json` of Vite's templates (`"files": []` and
   references to `tsconfig.app.json` and `tsconfig.node.json`), is checked
   in build mode (`tsc -b`), which checks every referenced project. Either
   way the check writes nothing beside your sources: build mode's
   `.tsbuildinfo` files, and the declarations composite projects emit for
   the projects that reference them, go to `web/node_modules/.dope/tsc/`;
4. Vite's build, into `web/dist`, with `public/` copied in;
5. `ard build`, which embeds `web/dist`.

Before the first bundle, `dope gen` puts a placeholder page in `web/dist`, so
the embed compiles under `dope dev`. A binary built with `ard build` alone,
without `dope build`, serves that placeholder.

## Serving

`dope::bundle(app, files, not_found?)` serves the bundle for every GET or
HEAD that no route matched:

- **Files** in the bundle, with an ETag. Files under `/assets/`, which Vite
  names by content hash, are cached for a year as `immutable`. Everything
  else, `index.html` included, gets `no-cache`, so a deploy is seen at once.
  `/assets/` holds only the bundle's own files: `dope build` fails when
  `public/assets/` exists.
- **The nearest page** for page navigations, as above.
- **404s** for anything else, rendered by `not_found` when given:

```ard
dope::bundle(app, frontend, not_found: pages::not_found)
```

An app with `web/index.html` serves it for unmatched navigations
when there is no nearer page, so the frontend shows its own not-found view. `not_found` renders for
other requests, and for paths outside every page's folder.

`bundle` replaces `mount_static`: `public/` is part of the bundle. Like
`mount_static`, it installs the app's not-found handler, so pass `not_found:`
rather than calling `app.not_found`. See [production](production.md) for
compression, ETags, and the rest of what `dope::listen` does.

## Server pages beside the frontend

Ard routes are matched before the bundle, so Datastar pages and a frontend
share one app:

```ard
app.get("/server/", fn(request: dram::Request, response: &mut dram::Response) {
  dope::page(response, server_page())
})
dope::bundle(app, frontend)   // web/index.html at /, and everything else
```

Put the frontend in a folder, `web/app/index.html` at `/app/`, to keep `/`
and other unmatched paths for the server's pages and `not_found`. Server
pages link `public/` files as before: `h::stylesheet("/style.css")`.

## Plugins and settings

dope turns on these plugins when `web/package.json` lists them:
`@vitejs/plugin-react`, `@vitejs/plugin-react-swc`, `@preact/preset-vite`,
`vite-plugin-solid`, `@vitejs/plugin-vue`, `@sveltejs/vite-plugin-svelte`, and
`@tailwindcss/vite`.

For anything else, write `web/bundle.config.ts` (or `.mts`, `.js`, `.mjs`)
as a Vite config:

```ts
import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

export default defineConfig({
  plugins: [react({ babel: { plugins: ["babel-plugin-react-compiler"] } })],
  resolve: { alias: { "@": "/src" } },
});
```

- A known plugin the file imports, like `@vitejs/plugin-react` here, is left
  to it. Imports are `import` and `export ... from` statements, `import()`,
  and `require()`; a plugin named only in a comment or another string is
  still turned on by dope.
- dope's settings win over the file's: `root`, `base`, `appType`,
  `publicDir`, `build.outDir`, the pages (`build.rollupOptions.input`), and
  the dev server's host and port.

## Packages

dope installs `web/`'s packages with the package manager its lockfile names
(`bun.lock`, `pnpm-lock.yaml`, `yarn.lock`, `package-lock.json`). Without a
lockfile it uses bun when it is installed, otherwise npm. It installs only
when `web/node_modules` is missing; after changing `package.json`, run the
install yourself.

Vite runs with bun for bun projects and with node otherwise, or bun when node
isn't installed. One of them must be on `PATH`.

## Static export

`dope export` bundles the frontend and writes it with the rest of the site,
including every file in `web/dist`. Scripts that call procedures are listed
as needing the server.

A static host has no nearest-page fallback: a client-side route such as
`/admin/users/7` loaded directly gets the host's 404 page. Configure the host
to serve the page instead, for example a Netlify `_redirects` line
`/admin/*  /admin/index.html  200`, or link only to the pages' own URLs. See
[static export](static-export.md).

## Limitations

- Pages are `index.html` files. A page at `/about.html` is
  `web/about/index.html`, at `/about/`.
- The bundle is served from `/`. A different `base` isn't supported.
- Ard-rendered pages can't load the bundle's scripts (no manifest helper yet).
- dope doesn't add framework hooks for the client; wrap calls and `watch`
  subscriptions in your framework's own primitives, as above.
