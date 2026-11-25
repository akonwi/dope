# dope

A spike of a full-stack web framework for [Ard](https://ard.run): an Ard
backend on [Dram](https://github.com/akonwi/dram), server-rendered HTML made interactive with
[Datastar](https://data-star.dev), a generated, fully typed RPC client for
richer browser code, and the whole site embedded into one binary.

The same Ard functions serve both styles: pages call `rpc/` functions
directly, and the browser calls them through the generated client. Sites that
don't need a server can be exported to plain static files.

## How it works

```
rpc/*.ard ──► dope gen ──► gen/rpc.ard          (Ard: decode, dispatch, serve client)
                       └──► gen/client/rpc.js    (browser ES module, no build step)
                            gen/client/rpc.d.ts  (TypeScript types)
public/  ──► embed::fs ──┐
gen/     ──► embed::fs ──┴► ard build ──► one binary
```

- Every public top-level function in `rpc/<module>.ard` becomes
  `POST /_rpc/<module>.<function>`, which takes only
  `Content-Type: application/json` (see [Bad input](#bad-input)).
- `dope gen` loads the app with the Ard compiler (`checker` + `air`), so the
  client's types come from the real checked signatures, not annotations.
- `dope::mount_static` serves an embedded `public/` for every unmatched GET.
- `gen/rpc.ard` serves the client at `/_dope/rpc.js` (and `.d.ts`).

## An app

```ard
// main.ard
use ard/embed
use dram
use dope
use todos/gen/rpc
use todos/pages

let public = embed::fs(["public"])

fn main() {
  let app = &mut dram::App::new()
  pages::register(app)                   // your routes
  rpc::register(app)                     // generated from rpc/*.ard
  dope::mount_static(app, public)       // public/ for unmatched GETs
  dope::listen(app, 8091)               // $PORT if set, else 8091
}
```

- `dope::listen(app, port: Int?)` listens on `$PORT` when set (`dope dev`
  and `dope export` set it), otherwise on `port`, and on `$HOST` (default
  `0.0.0.0`). It logs requests, gzips text, sends security headers, and
  shuts down gracefully on SIGTERM; see [Running in production](#running-in-production). With no
  port, or when the server can't start, it panics.
- `dope::mount_static(app, files, not_found: Handler?)` serves the embed for
  every unmatched GET/HEAD; `/` and directories resolve to `index.html`. An
  embed holding one directory (`embed::fs(["public"])`) is served from that
  directory, so there's no `.sub()` or path to repeat. `not_found` renders
  404s (see `examples/site`).
- `dope::page(response, html)` replies with a full HTML page;
  `dope::exporting()` is true under `dope export`.

## Using dope in an app

Build the `dope` CLI from the release you want (it must be the same version
as the library):

```sh
git clone --branch v0.1.0 https://github.com/akonwi/dope.git
(cd dope/cmd/dope && go build -o ../../bin/dope .)
```

Then create an app and run it:

```sh
dope new myapp      # package name from the directory ('-' becomes '_'), or --name
cd myapp
dope dev            # http://localhost:3000
dope build          # ./myapp, one binary
```

`dope new <dir>` needs Ard >= 0.49.0, Git access to dope and Dram, and an
empty or missing `<dir>`. It writes:

- `main.ard` (routes, generated RPC, `public/`, `dope::listen`),
  `pages.ard` (a Datastar page kept live with `live::stream`),
  `rpc/counter.ard` (`current`, `increment`, and a `live::Watch` subscription),
  `public/app.js` (the typed client, `// @ts-check`) and `public/style.css`;
- `ard.toml` + `ard.lock`, via `ard add github.com/akonwi/dope@v<CLI version>`
  and `ard add` of the Dram source and commit from dope's own
  [ard.toml](ard.toml), so the two can't drift;
- `.gitignore` (`gen/`, `ard-out/`, `.dope-entry.ard`, the binary, `dist/`),
  `tsconfig.json` (maps `/_dope/rpc.js` to the generated types), a README;
- `gen/`, by running `dope gen`, and a Git repository (`git init`, no
  commit; skipped inside an existing work tree or with `--no-git`).

It builds the app in a temporary sibling directory and moves it into place
only when every step succeeded, so a failure leaves `<dir>` as it was.
`--local DOPE-DIR` uses a dope checkout by path instead of the Git tag (for
working on dope itself, or a version that isn't tagged yet); Dram still
comes from Git at that checkout's pin, and its Ard requirement applies. The
template lives in [cmd/dope/templates/app](cmd/dope/templates/app) and is
embedded in the CLI; `DOPE_NEW_E2E=local` (or `git`) `go test ./...`
scaffolds, builds, serves and requests it.

### By hand

Add dope and Dram as Git dependencies:

```sh
ard add github.com/akonwi/dope@v0.1.0
ard add github.com/akonwi/dram@29bb2bc   # the Dram commit dope v0.1.0 pins
```

Use the same Dram source and commit as dope (see dope's
[ard.toml](ard.toml)): generated code does `use dram`, and a second Dram
source (another repo URL, or a path checkout) is a separate package whose
`dram::App` doesn't match dope's. Ard keeps one commit per Git source, so
moving your Dram to another commit moves dope's too.

The examples in this repo depend on dope by path (`../..`) and on Dram from
Git, at the same commit as dope.

## Hypermedia pages: `dope/html` + `dope/datastar`

Components are plain Ard functions returning `html::Html`. The full page and
every patch render through the same functions, and text is escaped, so
markup can't be injected by data.

Elements take only optional named arguments. Every element takes
`children`, `text` (escaped, before `children`), `id`, `class` (omitted when
empty), `title`, `role`, `style`, `hidden`, `aria_label`, and `attrs` for
anything else. Some take element-specific ones:

- `a(href:, target:, rel:)`, `img(src:, alt:, width:, height:)`,
  `link(rel:, href:, type_:)`, `meta(name:, content:)`, `script(src:, type_:)`
- `form(action:, method:)`, `label(for_:)`, `fieldset(disabled:)`
- `input(type_:, name:, value:, placeholder:, checked:, disabled:, required:,
  readonly:, autofocus:, autocomplete:, min:, max:, step:, maxlength:, pattern:)`
- `button(type_:, name:, value:, disabled:, autofocus:)`,
  `select_(name:, disabled:, required:, autofocus:)`,
  `option(value:, selected:, disabled:)`, `textarea(name:, placeholder:, rows:,
  maxlength:, required:, readonly:, disabled:, autofocus:)`
- `th(scope:, colspan:, rowspan:)`, `td(colspan:, rowspan:)`,
  `details(open:)`, `blockquote(cite:)`, `time(datetime:)`

Boolean attributes are rendered only when true. There are functions for the
common elements (text, headings, lists, `dl`, sectioning, `table` and its
parts, `pre`/`code`, `figure`, `details`/`summary`, forms). `h::el(tag, ...)`
and `h::void_el(tag, ...)` cover any other. `h::attr`, `h::flag`, `h::aria`
and the Datastar helpers build `attrs`.

Conditionals without a `match`:

```ard
h::li(class: h::classes([("todo", true), ("done", todo.done)]))  // "todo done"
h::li(attrs: [h::attr_if(filterable, ds::show("$q !== ''"))])    // or nothing
h::when(signed_in, logout_button())                              // or no markup
```

`h::document(title, head:, body:, lang:, body_class:, body_attrs:)` builds the
page (`lang` defaults to `en`). A layout can splice its caller's extra head
tags with `h::fragment(head)`; see `examples/site`.

```ard
use dope/datastar as ds
use dope/html as h

fn todo_item(todo: todos::Todo) h::Html {
  h::li(id: "todo-{todo.id}", class: "item", children: [
    h::input(type_: "checkbox", checked: todo.done, attrs: [
      ds::on("change", ds::post("/todos/{todo.id}/toggle")),
    ]),
    h::span(text: todo.title),
    h::button(text: "×", attrs: [ds::on("click", ds::delete("/todos/{todo.id}"))]),
  ])
}

app.delete("/todos/:id", fn(request, response) {
  if ds::require_datastar(request, response) {       // CSRF guard, see below
    todos::remove(route_id(request))
    ds::respond(response, todo_list(todos::list()))  // one patch: plain text/html
  }
})

app.post("/todos", fn(request, response) {
  if ds::require_datastar(request, response) {
    response.sse(fn(stream) {                        // several: an event stream
      ds::patch_elements(stream, h::fragment([todo_list(todos::list()), stats(todos::stats())]))
      ds::patch_signals(stream, ["title": ""])
    })
  }
})
```

- `ds::mount(app)` serves a bundled Datastar v1.0.5 at `/_dope/datastar.js`
  (no CDN; `ds::client()` is its script tag).
- Guard every route that changes state (POST, PUT, PATCH, DELETE) with
  `if ds::require_datastar(request, response) { ... }`. It replies 403
  unless the request has the `Datastar-Request` header, which Datastar's
  actions send and which a cross-site `<form>` can't (and a cross-origin
  `fetch` can't without a CORS preflight). Don't rely on cookie `SameSite`
  alone: `Lax` doesn't stop sibling subdomains, `None` stops nothing.
  `ds::is_datastar(request)` is the check without the reply. Keep GET
  routes free of side effects.
- `ds::read_signals(request, &mut target)` decodes the page's signals (query
  string for GET/DELETE, body otherwise).
- One-shot replies: `ds::respond(response, html, selector:, mode:)`,
  `respond_signals`, `respond_nothing`. On a Dram event stream:
  `ds::patch_elements(stream, html, selector:, mode:)`,
  `remove_elements(stream, selector)`, `patch_signals(stream, value)`.
  `selector` and `mode` (`ds::Mode`, default `outer`) are optional.
- `ds::signals(initial)` declares signals from any JSON-encodable value
  (a map, or a struct for mixed types).
- Attribute helpers: `on`, `bind`, `signals`, `text`, `show`, `class`, `attr`,
  `init`, `effect`, `indicator`; actions `get`, `post`, `put`, `patch`,
  `delete` (each returns the `@verb('url')` expression). Actions take an
  optional `query` map, URL-encoded and sorted by key:
  `ds::get("/search", query: ["page": "2"])` is `@get('/search?page=2')`.
- One struct can both declare a page's signals (`ds::signals(initial())`)
  and read them back (`mut s = initial()` then `ds::read_signals(request, &mut s)`),
  so fields missing from a request keep their initial values.

## Live updates: `dope/live`

A `live::Hub` is a broadcast point. `publish()` wakes every subscriber;
bursts coalesce into one wake-up per subscriber and a slow subscriber never
blocks the publisher. `live::stream` keeps a Datastar event stream open,
calls `render` now and after every publish, sends keepalives, and
unsubscribes as soon as the request context ends (tab closed).

```ard
// rpc/todos.ard: the domain publishes, whoever changed it
let changes = live::Hub::new()
fn remove(id: Int) { ...; changes.publish() }

// pages.ard
app.get("/todos/live", fn(request, response) {
  live::stream(request, response, todos::changes, fn(events) {
    ds::patch_elements(events, stats(todos::stats())) and
      ds::patch_signals(events, ["_rev": todos::changes.revision()])
  })
})
```

```ard
// the page opens the stream, and re-fetches its own filtered list per revision
h::main(attrs: [
  ds::init(ds::get("/todos/live")),
  ds::effect("$_rev && @get('/search')"),
], children: [...])
```

### Typed subscriptions for client code

An rpc function returning `live::Watch<T>` becomes a subscription in the
generated client instead of a one-shot call:

```ard
// rpc/todos.ard
fn watch_search(query: Str?) live::Watch<[Todo]> {
  live::watch(changes, fn() { search(query) })
}
```

```ts
// generated rpc.d.ts
watch_search(args: { query?: string | null }, onValue: (value: Todo[]) => void,
             options?: WatchOptions): Unsubscribe;

// app.js
const stop = todos.watch_search({ query: "milk" }, renderList);
```

The server sends the current value on (re)connect and a fresh one after every
publish on the hub, as JSON `value` events over `GET /_rpc/<module>.<fn>?args=…`
(EventSource, so network drops reconnect automatically). The generator
recognizes `live::Watch<T>` by its AIR type (a generic instance of dope's
`Watch`), not by name. The SPA in `examples/todos` is fully live this way.

A watch procedure must not change state. EventSource can't set headers, so
subscriptions are plain GETs without the `application/json` check that
guards POST procedures against CSRF; any page can open one.

### Shared vs per-tab views

Two patterns in one: shared views (stats) are pushed as HTML; per-tab views
(a search-filtered list) are refreshed by a revision signal so each tab keeps
its own state. Because the hub lives in the domain module, changes made
through the typed RPC client (the SPA) update Datastar tabs too.
`examples/todos/e2e/live.mjs` checks this across Datastar tabs and the SPA
(21 checks), including that closing a tab or re-subscribing closes streams.

## Static sites: `dope export` + `dope/markdown`

`dope export` builds the app, runs it, and crawls it from `/` (plus every
file in `public/` and any `--route`), writing what a static host serves:

```
/                 -> index.html
/posts/hello      -> posts/hello/index.html
/feed.xml         -> feed.xml
(HTML 404 page)   -> 404.html
```

Pages are the same Ard functions the binary serves, so parameterized routes
(`/posts/:slug`, `/tags/:tag`) are exported by following links. The export
fails on broken links and lists pages that need the server (Datastar backend
actions, RPC client); client-only Datastar (signals, `data-show`,
`data-bind`) works on a static host. Apps can check `dope::exporting()`.

`dope/markdown` parses frontmatter (`markdown::parse`) and renders CommonMark
via [goldmark](https://github.com/yuin/goldmark) (`markdown::render` →
`html::Html`). Raw HTML in Markdown is dropped. This uses a third-party Go
module from Ard through dope's `go.mod`; apps need no Go setup.

`examples/site` is a small blog: embedded Markdown posts, tag pages, RSS, a
custom 404 (`mount_static(app, public, not_found: pages::not_found)`), and a
client-side filter. `examples/site/e2e/static.mjs` passes against both the
binary and the exported folder served by `python3 -m http.server`.

## Ard → wire → TypeScript

| Ard | JSON | TypeScript |
|---|---|---|
| `Int`, `Float64` | number | `number` |
| `Str`, `Bool` | string, boolean | `string`, `boolean` |
| `[T]`, `[Str: V]` | array, object | `T[]`, `Record<string, V>` |
| `T?` | value or `null` | `T \| null` |
| `#json(omit: none)` field | absent when none | `field?: T` |
| struct | object (honors `#json`) | `interface` |
| generic struct `Page<Todo>` | object | `interface Page<T>`, used as `Page<Todo>` |
| enum | integer discriminant | `0 \| 1 \| 2` + a `const` name map |
| union | not supported: use a struct with a kind field | |
| fn returning `T!E` | `{"ok": T}` or `{"err": E}` | `{ ok: T } \| { err: E }` (narrowable) |
| fn returning `T` / `Void` | `{"ok": T}` / `{"ok": null}` | `Promise<T>` / `Promise<void>` |

Arguments are sent by name: `todos.toggle({ id: 3 })`. Parameters typed
`dram::Request` or `&mut dram::Response` are injected, not sent. Domain errors
are values in `err`.

Types may come from dependency packages, as parameters too: gen/rpc.ard
imports them by the name `ard.toml` gives the package (`use geometry/units`).
A type from a package the app doesn't depend on directly (e.g. reached
through a dependency's type alias) can still be returned, but not taken.

Unions can't cross the wire, as parameters or results. That's deliberate:
a struct with a kind field (an enum) and the fields every kind needs says
the same thing with less machinery and a plainer client API.
`examples/todos/rpc/shapes.ard` shows the alternative, a generic `Page<T>`,
and dependency types, checked by `e2e/types.mjs` and `e2e/types.check.ts`.

### Bad input

Arguments are checked against the procedure's Ard types before decoding.
Anything the Ard value can't faithfully hold is a 400 naming the value and
what was expected, and the client throws `RpcError` with `status` and `path`:

```
{"id":"x"}                                   id: expected Int, got string
{"todo":{"title":"a","priority":7}}          todo.priority: expected Priority (0, 1 or 2), got 7
{"todo":{"title":"a"}}                       todo.priority: missing field
{"todo":{"title":null,"priority":1}}         todo.title: expected Str, got null
{"todos":[{…},{"title":"b","priority":"x"}]} todos[1].priority: expected Priority (0, 1 or 2), got string
{"shapes":{"items":[{…,"size":"2"}]}}         shapes.items[0].size: expected Float64, got string
{}                                           missing argument: todo
{bad                                         malformed JSON: invalid character 'b' …
```

The body is `{"error": message, "path": "todo.priority"}`, without `path`
when the body as a whole is wrong. Fields typed `T?` may be omitted or `null`,
and duplicate keys are rejected. Subscriptions get the same 400 for bad
`args`, delivered to `onError`.

Unknown arguments and struct fields are dropped, so a client and server can
change an API gradually: a client may send an argument the server doesn't
take yet (or any more). Field names are case-sensitive: `"Title"` is an
unknown field, not `title` (encoding/json alone would match it).

`dope gen` writes each procedure's parameter types (from AIR) into
gen/rpc.ard as a schema; `dope::decode_args` checks the body against it in
Go (`ffi/rpcargs`) and then decodes it with `encoding/json` as before.
`examples/todos/e2e/decoding.mjs` checks the messages above end to end.

POST procedures take only `Content-Type: application/json` (any case, with
parameters such as `; charset=utf-8`). Anything else, no Content-Type, or
more than one, is a 415 `{"error": "RPC calls must have Content-Type: application/json"}`
before any decoding. This is the CSRF guard: a cross-site `<form>` can
post a JSON-shaped body, but only as `text/plain`, form-urlencoded or
multipart, and a cross-origin `fetch` with a JSON content type needs a CORS
preflight, which dope doesn't grant (if your app adds CORS, allow only
origins you trust). The generated client sends
`application/json`; other callers (curl, tests) must too.

## Authentication

dope has no auth module. Sign-in is app code on Dram's cookie and redirect
helpers (`request.cookie`, `response.set_cookie`, `clear_cookie`,
`redirect`; see Dram's README). A cookie session in one file:

```ard
// auth.ard
use ard/unsafe
use dram
use dram/context
use go:crypto/rand
use go:net/url
use go:sync

struct User {
  id: Int,
  name: Str,
}

/// Server-side sessions, token -> user. Copies share one store.
struct Sessions {
  state: &mut SessionState,
}

struct SessionState {
  lock: sync::Mutex,
  users: [Str: User],
}

fn Sessions::new() Sessions {
  Sessions{state: &mut SessionState{lock: sync::Mutex{}, users: [:]}}
}

impl Sessions {
  fn start(user: User) Str {
    let token = rand::Text()  // 128 random bits
    let state = self.state
    state.lock.Lock()
    defer state.lock.Unlock()
    state.users.set(token, user)
    token
  }

  fn lookup(token: Str) User? { /* same, users.get(token) */ }
  fn end(token: Str) { /* same, users.delete(token) */ }
}

private struct UserKey {
  marker: Int,
}

/// The signed-in user, for handlers and RPC procedures.
fn current_user(request: dram::Request) User? {
  match context::value(request.context, UserKey{marker: 0}) {
    boxed => unsafe::cast<User>(boxed),
    _ => Maybe::new(),
  }
}

/// Global middleware: resolve the cookie; without a user, protected pages
/// redirect to /login and RPC calls and streams get 401.
fn middleware(sessions: Sessions) dram::Middleware {
  fn(request: dram::Request, response: &mut dram::Response, next: dram::Next) {
    match request.cookie("session").and_then(fn(token) { sessions.lookup(token) }) {
      user => next.run(request.with_context(context::with_value(request.context, UserKey{marker: 0}, user)), response),
      _ => {
        if request.path == "/login" or request.path.starts_with("/_dope/") {
          next.run(request, response)
        } else if request.path.starts_with("/_rpc/") or request.headers.get("Datastar-Request").is_some() {
          response.json(401, ["error": "sign in first"])
        } else {
          response.redirect("/login?next={url::QueryEscape(request.path)}")
        }
      },
    }
  }
}

fn register(app: &mut dram::App, sessions: Sessions) {
  app.post("/login", fn(request: dram::Request, response: &mut dram::Response) {
    let form = url::ParseQuery(Str::from(request.body)).or([:])
    match check_password(form) {  // yours: bcrypt/argon2, compared in constant time
      user => {
        response.set_cookie("session", sessions.start(user), max_age: 86_400, secure: true)
        let next = form.get("next").or([]).at(0).and_then(dram::local_path)
        response.redirect(next.or("/"))  // 303 See Other
      },
      _ => response.text(401, "wrong name or password"),
    }
  })
  app.post("/logout", fn(request: dram::Request, response: &mut dram::Response) {
    match request.cookie("session") {
      token => sessions.end(token),
      _ => (),
    }
    response.clear_cookie("session")
    response.redirect("/login")
  })
}
```

```ard
// main.ard
let sessions = auth::Sessions::new()
app.use(auth::middleware(sessions))
auth::register(app, sessions)

// rpc/me.ard: `request` is injected by the generated handler, not sent
fn whoami(request: dram::Request) Str {
  match auth::current_user(request) {
    user => user.name,
    _ => "nobody",
  }
}
```

- **Cookies.** `set_cookie` defaults to `HttpOnly`, `SameSite=Lax` and
  `Path=/`. Pass `secure: true` when the app is served over HTTPS (any
  production deploy, TLS at a proxy included). Chrome and Firefox keep
  `Secure` cookies on `http://localhost`, but Safari and plain-http LAN
  addresses (`dope dev --host`) drop them, so make it configurable if you
  test that way. Cookie values must be printable ASCII without spaces,
  `"`, `,`, `;` or `\`, which `rand::Text()` tokens are.
- **Redirects.** `redirect` defaults to 303, so a reload after signing in
  doesn't re-post the form. It refuses off-site targets unless passed
  `external: true`. Filter a `next` parameter through `dram::local_path` so
  `/login?next=//evil.example` falls back to `/` instead of failing.
- **CSRF.** `SameSite=Lax` keeps the cookie off cross-site POSTs, but it is
  a backstop, not the guard: sibling subdomains count as same-site. RPC
  POSTs require `application/json` and Datastar routes use
  `ds::require_datastar` (see above), so procedures and actions stay
  protected. The plain-form `/login` and `/logout` above are not; a forged
  form could at worst sign a user out, or into another account. Watch
  procedures are GETs and must not change state.
- **Security headers.** `listen` registers its headers last, inside your
  middleware, so responses your middleware completes without calling `next`
  (the redirect and 401 above) don't get them. To cover those too, pass
  `security_headers: false` to `listen` and register
  `dram::security_headers()` before the auth middleware.
- Sessions here live in memory, so they end on restart and aren't shared
  between instances. Keep them in your database for either.

## Running in production

`dope build` produces one binary; run it with `PORT` (and optionally `HOST`)
set. `dope::listen` takes optional named arguments for what follows:
`host:`, `log:`, `compress:`, `shutdown_timeout_ms:`, `security_headers:`.

- **Address.** `$HOST`, else `host:`, else `0.0.0.0`, so the app is reachable
  in a container. Set `HOST=127.0.0.1` behind a local reverse proxy. `dope
  dev` and `dope export` always run the app on 127.0.0.1.
- **Graceful shutdown.** On SIGTERM or SIGINT the server stops accepting,
  ends live streams (`live::stream`, `live::Watch`) so their clients
  reconnect, and gives in-flight requests up to `shutdown_timeout_ms`
  (default 10s), then exits 0. Requests still running at the deadline are cut
  off and the process exits 1; a second signal stops at once. This comes
  from Dram's `Server` lifecycle (`app.bind`, `serve`, `shutdown`).
- **Request log** on stderr, one line per request; live streams are logged
  when they end:

  ```
  2025-01-02T15:04:05Z GET /todos 200 1.3ms 2048B
  ```

  `DOPE_LOG=json` (or `log: dope::Log::json`) writes one JSON object per
  line instead (`time`, `level`, `msg`, `method`, `path`, `status`, `bytes`,
  `duration_ms`), including the lifecycle lines. `DOPE_LOG=off` or
  `log: dope::Log::off` turns it off; to log your own way, pass
  `log: dope::Log::off` and call `app.on_complete(...)` before `listen`.
  `$DOPE_LOG` wins over `log:`.
- **Panics** become a generic 500 (or a closed stream). The message and stack
  are logged in the same format, never sent to the client.
- **Compression.** `listen` turns on Dram's `app.compress()`: gzip for text
  responses (HTML, CSS, JS, JSON, SVG, ...) of 1 KiB or more when the client
  accepts it, applied after all middleware. Event streams are never
  compressed. Compressed embedded files are cached. Off with
  `compress: false` or `DOPE_COMPRESS=off` (e.g. when a proxy compresses),
  and always off under `dope dev` and `dope export`.
- **Security headers.** `listen` adds Dram's `dram::security_headers()` to
  every response, in `dope dev` too: `X-Content-Type-Options: nosniff`,
  `X-Frame-Options: SAMEORIGIN` and `Content-Security-Policy: frame-ancestors
  'self'` (no framing by other sites), and `Referrer-Policy:
  strict-origin-when-cross-origin`. A header your handler sets is never
  replaced, so a page can send its own CSP. There is no HSTS or other CSP by
  default. For your own policy, pass `security_headers: false` and register
  it yourself:

  ```ard
  app.use(dram::security_headers(csp: "default-src 'self'", hsts_max_age: 31_536_000))
  dope::listen(app, 3000, security_headers: false)
  ```

  Without `false`, dope's default runs inside your middleware and decides
  first, so your global policy would be ignored. A policy on a route group
  (`group.use(...)`) wins either way. `dope export` writes plain files, so a
  static host sets its own headers.
- **Caching.** `mount_static` files, `/_dope/rpc.js` and `serve_file` get a
  content-hash `ETag` and `Cache-Control: no-cache`, so browsers revalidate
  with a cheap 304 and see a deploy at once. Dram answers the 304s, matching
  `If-None-Match` against the representation it would send, identity or gzip. `ds::client()` links
  `/_dope/datastar.js?v=<hash>`, which is cached for a year (`immutable`).
  `HEAD` works for every GET route. `dope::send_asset(request, response,
  dope::Asset::new(bytes, content_type), cache_control:)` does the same for
  your own files.
- **Health.** `GET /_dope/health` answers `200 ok`, or `503 draining` once
  shutdown has begun.
- **Timeouts** are Dram's: 5s to read headers, 30s to read a request, 30s to
  write a response, 120s idle. Event streams lift the write timeout and bound
  each event write instead, and `live::stream` sends a keepalive every 15s,
  so live pages stay connected indefinitely.

`examples/todos/e2e/production.mjs` checks all of this against a built
binary:

```sh
./bin/dope build examples/todos --out /tmp/todos
DOPE_BIN=/tmp/todos DOPE_PORT=8184 bun examples/todos/e2e/production.mjs
```

## Commands

```sh
(cd cmd/dope && go build -o ../../bin/dope .)

./bin/dope new /tmp/myapp                     # scaffold an app (see above)
./bin/dope dev examples/todos --port 8091     # develop: http://localhost:8091
./bin/dope dev examples/todos --host 0.0.0.0  # ...reachable from other machines
./bin/dope build examples/todos --out bin/todos   # ship: one binary
./bin/dope export examples/site --out dist    # static files for any host
./bin/dope gen examples/todos                 # just regenerate the RPC layer
./bin/dope version                            # dope 0.1.0 (needs Ard >= 0.49.0)
ard test html_test.ard                         # html/datastar unit tests (also live_test.ard, production_test.ard)
```

The app's entry point is `main.ard`; it should start with
`dope::listen(app, port)`, which honors the `$PORT` that `dope` sets.

`dope dev` runs a proxy on `--port` (default 3000) in front of the app. It
listens on `--host`, default `127.0.0.1`: build-error pages show source, so
pass `--host 0.0.0.0` (or an interface's address) only on a network you
trust. The app behind it always listens on 127.0.0.1.

- `.ard`, `ard.toml`, Go FFI, or embedded-file changes (paths found in
  `embed::` calls) regenerate, rebuild, and swap the process. The old process
  serves during the build and requests are held during the swap, so the
  browser never sees a refused connection. Path dependencies in `ard.toml`
  (e.g. dope itself, in the examples) are watched too.
- `public/` changes only reload the browser: under `dope dev` the app reads
  `mount_static`'s directory from disk (`DOPE_DEV_ROOT`).
- An injected script reloads full pages after each build (Datastar patches
  are left alone). Build failures, including rpc type errors, are shown in
  the browser until fixed.

Measured on the example: Ard edit → reloaded page ~0.9s; CSS edit ~0.3s.

The example serves the Datastar version at `/` and the typed-RPC version at
`/spa/`.

Browser tests (Playwright + Chromium), with the app on :8091:

```sh
# needs playwright resolvable, e.g. from a dir where `bun add playwright` ran
bun --cwd /path/with/playwright ~/code/dope/examples/todos/e2e/browser.mjs  # app behavior
bun --cwd /path/with/playwright ~/code/dope/examples/todos/e2e/live.mjs     # live updates across tabs
bun --cwd /path/with/playwright ~/code/dope/examples/todos/e2e/dev.mjs      # dope dev loop
bun --cwd /path/with/playwright ~/code/dope/examples/todos/e2e/decoding.mjs # argument checking
bun --cwd /path/with/playwright ~/code/dope/examples/todos/e2e/types.mjs    # generics, dependency types
```

`dev.mjs` edits `pages.ard` and `public/style.css` (restoring them) and
expects `dope dev` to be running.

Type-check the frontend and `e2e/*.check.ts` against the generated types
(`examples/todos/tsconfig.json` maps `/_dope/rpc.js` to `gen/client/rpc.d.ts`):

```sh
cd examples/todos && tsc -p .
```

## Versions

The dope library and the `dope` CLI share one version, `current` in
[version.ard](version.ard) (also readable from Ard as `dope/version::current`).
The CLI embeds that file and the library's [ard.toml](ard.toml), so neither
value is repeated in Go:

- `gen`, `build`, `dev` and `export` resolve the app's dependencies and
  refuse a dope library (direct or transitive, path or Git) with another
  version, or none.
- `build`, `dev` and `export` run the installed `ard` (or `$DOPE_ARD`) and
  refuse one that doesn't satisfy dope's `ard = ">= 0.49.0"`; newer Ard is
  fine. `dev` checks before it starts serving.
- The generator links the Ard compiler as a library, pinned in
  `cmd/dope/go.mod` (`github.com/akonwi/ard/compiler v0.49.0`).
- `dope version` prints both.

## Spike findings

- **Compiler as a library works.** `checker` + `air.LowerModulesWithOptions`
  gives exact signatures, ordered struct fields, normalized `#json` metadata,
  enum discriminants, and union members. The generator uses a synthetic entry
  program importing every rpc module, so it runs before `main.ard` (which
  imports the generated code) can check.
- AIR lists closures as module functions (`anon_func_*`); the checker's public
  symbol table filters them out.
- The compiler's Go module is `github.com/akonwi/ard/compiler` from v0.49.0
  (tags `compiler/vX.Y.Z`), which is also the first release with
  `ProjectInfo.ImportPath`. The CLI's embedded compiler and the installed
  `ard` are separate, hence the version check. Ard manifests have no version
  field and path dependencies lock none, so dope keeps its own in
  `version.ard`; a Go file at the package root (embedding it) doesn't bother
  Ard.
- Dependency modules lower under `_pkg_<hash>/<name>`;
  `checker.ProjectInfo.ImportPath` maps them back to the path the app
  imports them by (`geometry/units`). Transitive dependencies have none.
- AIR gives each generic struct instance (`Page<Circle>`) concrete fields,
  with `Generic` pointing at the definition, whose fields use type
  parameters (good for `interface Page<T>`). Struct fields come in name
  order, not declaration order.
- `air.Module.Types` is incomplete (root module, enums); select types by
  `TypeInfo.ModulePath` instead. Draft issue: `/tmp/ardsig/issue-draft.md`.
- Ard unions and `Result` values encode but don't decode. Enums encode as
  integers. A union encodes as its active member alone, untagged, so a
  client can't tell members apart; tagging them would need a dope-side
  encoder (or a `#json(tag: …)` in Ard), one reason unions are left out.
- `Str` has no ordering operators; use `strings::Compare`.
- Ard's channels and `select` (incl. `time::After` and a Go context's
  `Done()`) are enough for a pub/sub hub with no Go glue.
- Third-party Go modules work from a dependency package's own `go.mod`
  (goldmark from dope), with no FFI glue.
- `if` can't initialize a `let` (it works as a function's tail); use `match`. Bytes to text is
  `Str::from([Byte])`. A bare `match` can't be a list element (wrap it in
  parentheses, which `ard format` then rejects), hence `h::attr_if` and
  `h::classes`.
- No default parameters or variadics; `type Node = Str | Html` unions work as
  parameter types, but lists aren't covariant (`[Html]` isn't a `[Node]`).
- Nullable parameters make good optional named arguments: callers can omit
  any of them, pass them in any order, and pass plain values (auto-wrapped).
  `select`, `type` and `for` are keywords even as argument labels, hence
  `h::select_`, `type_:` and `for_:`; `main` is not.
- Argument structs give every field a `?` type, so generated code needs no zero
  values; required arguments are checked before decoding.
- `encoding/json` alone can't decode RPC input strictly: Ard's
  `Maybe.UnmarshalJSON` decodes its payload with a fresh `json.Unmarshal`, so
  `Decoder.DisallowUnknownFields` stops at every `T?` (all top-level
  arguments), and json/v2 is still behind `GOEXPERIMENT=jsonv2`. It also
  zero-fills missing and `null` fields and accepts any integer for an enum,
  which Ard's exhaustive `match` then misreads. Hence the schema check.
- A package's own Go code under `ffi/` is importable from its dependents
  (`use go:github.com/akonwi/dope/ffi/rpcargs`), resolved through the
  generated `go.mod`'s `replace`.

## Not built yet

- Multi-instance hubs (Postgres LISTEN/NOTIFY or Redis behind `live::Hub`).
- Vite/SPA integration.
- Unions (left out on purpose, see above) and enums by name (they stay
  integers).

(Static export and streaming procedures are built: see `dope export` and
`live::Watch` above.)
