# Concepts

Use dope when Ard owns the server and you want to choose how each page runs:
render it on the server, write browser code against typed procedures, or use
both. This page follows a request from the browser to the app, then explains
what changes during development, at build time, and on a static host. For a
working example, follow [Getting started](getting-started.md).

## The app and the server

A dope app is an Ard package. Its `main.ard` creates a Dram app, registers
routes and assets, and calls `dope::listen`. Dram receives HTTP requests and
runs the matched handler. The handler decides which application functions to
call and whether to reply with HTML, JSON, an asset, or an event stream.

`dope build` compiles the app and its dependencies into a native binary.
Files included with `embed::fs`, such as assets in `public/`, travel with
the binary. The binary does not package your database or persist state for
you. See [Production](production.md) for runtime configuration.

## Procedures and the generated client

A **procedure** is a public top-level function in `rpc/<module>.ard` that
dope exposes over HTTP. Pages can call it directly as an Ard function.
Browser code calls it through the **generated client**, an ES module with
TypeScript declarations produced from the procedure's Ard signature.

When a browser adds points to a score, the generated client sends the named
arguments as JSON. The server validates them before calling the procedure.
A rejected argument produces an HTTP error; a domain failure returned as an
Ard `Result` is a value the caller handles. See [RPC](rpc.md) for wire types,
argument validation, and client errors.

## Server-rendered pages

A **page** is an HTTP route that replies with a document. Build it with
`dope/html`: ordinary Ard functions return HTML nodes, and the same functions
can render a whole page or a small fragment of it.

[Datastar](html-datastar.md#datastar) connects those fragments to browser
interactions. A button can send a request to a Dram route. The route calls an
Ard function, renders the changed fragment, and replies with a **patch**. When
an element in the patch has the same ID as an element on the page, Datastar
updates it without replacing the document. Datastar routes are separate from
generated RPC routes, even when both call the same procedure.

## Live updates

A **hub** notifies subscribers that state has changed. It does not carry the
state. A publisher writes the state first, then notifies the hub; subscribers
read the state again when they wake. If several changes occur together, a
subscriber can skip intermediate values. A hub only reaches subscribers
connected to the same process.

For example, when one tab adds points, the procedure updates the score and
notifies the hub. That hub can drive two kinds of browser subscription:

- A Datastar page opens a **stream** that sends HTML patches. Each tab receives
  the current score when it connects, then patches as the score changes.
- A procedure returning a **watch** (`live::Watch<T>`) gives the generated
  client a typed subscription. It sends JSON values rather than HTML.

See [Live updates](live.md) for connection lifetime, deduplication, and what
happens when a connection drops.

## Bundled frontends

Use `public/` for files the browser can load as-is. Add a `web/` directory
with a `package.json` when you want browser code bundled by Vite, for example
when it imports npm packages or uses JSX. The bundle can share a server with
Datastar pages and import the generated client from `web/src/gen/`.

In development, Vite handles frontend edits and dope rebuilds the Ard server
when its inputs change. In a production build, dope embeds Vite's output in
the same binary as the backend. See [Frontends](frontend.md) to set up the
bundle and choose its routes.

## Development, build, and export

| Goal | Command | What serves requests |
|---|---|---|
| Work on an app | [`dope dev`](cli.md#dope-dev) | A dev proxy in front of the latest app build. The proxy reloads pages on edits and shows build failures in the browser. |
| Run a server | [`dope build`](cli.md#dope-build) | The compiled app binary. |
| Publish pages without a server | [`dope export`](static-export.md) | A static host serving files dope wrote by crawling the app. |

Export runs the app at build time. The resulting pages can link to one
another and run browser-only behavior, but they cannot call an RPC procedure,
request a Datastar patch, or open a live stream without a running server.
