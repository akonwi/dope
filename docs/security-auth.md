# Security and authentication

Start with Defaults from Dram and the guard for the kind of route you serve.
Use CORS only when a browser client runs on another origin. For sign-in,
Authentication shows how a cookie session reaches a page or procedure.

- [Defaults from Dram](#defaults-from-dram)
- [Cross-origin clients (CORS)](#cross-origin-clients-cors)
- [RPC procedures](#rpc-procedures)
- [Datastar actions](#datastar-actions)
- [Subscriptions and GET routes](#subscriptions-and-get-routes)
- [Escaping](#escaping)
- [Development server](#development-server)
- [Request limits](#request-limits)
- [Authentication](#authentication)

## Defaults from Dram

Every Dram app, and so every dope app, has two protections on by default.
They apply to every response the app sends, under `dope dev` as in
production (the dev proxy's own error page and reload stream are not app
responses):

- **Security headers.** Every response gets `X-Content-Type-Options: nosniff`,
  `X-Frame-Options: SAMEORIGIN` and `Content-Security-Policy: frame-ancestors 'self'`
  (no framing by other sites), and
  `Referrer-Policy: strict-origin-when-cross-origin`. A header your handler
  sets is never replaced, so a page can send its own CSP. There is no HSTS or
  content CSP by default.
- **Cross-origin request protection.** Cross-origin browser requests with
  POST, PUT, PATCH, or DELETE are rejected with 403. A request passes when
  `Sec-Fetch-Site` says it came from the app's own pages, or its `Origin`
  matches the host. Requests from curl, servers, and webhooks carry neither
  header and pass.

Configure both on the app before `dope::listen`:

```ard
app.security_headers(csp: "default-src 'self'", hsts_max_age: 31_536_000)
app.cross_origin_protection(trusted_origins: ["https://accounts.example.com"])

let hooks = &mut app.group("/hooks")
hooks.allow_cross_origin()  // routes added to this group afterwards, e.g. payment callbacks
```

See [Dram's README](https://github.com/akonwi/dram#readme) and
[Dram ADR 0008](https://github.com/akonwi/dram/blob/main/docs/adrs/0008-secure-responses-and-requests-by-default.md)
for every option.

## Cross-origin clients (CORS)

Browsers don't let a page on another origin call your procedures or read
your subscriptions, for example a frontend on `https://app.example.com` and
the dope app on `https://api.example.com`, unless the app allows that origin
with CORS. CORS is off by default. Allow origins on the app before
`dope::listen`; `listen` has no option for it:

```ard
app.cors(origins: ["https://app.example.com"], credentials: true)
dope::listen(app, 3000)
```

The browser code then points the generated client at the app and sends
cookies with `configure` (see [calling from another origin](rpc.md#calling-from-another-origin)).

- **Every procedure.** A grant with `credentials: true` lets those origins
  call every procedure and read every subscription as the signed-in user.
  Without credentials they can read every subscription, but their calls get
  403 (next item). List only origins you trust, and check the user in
  procedures as for same-origin calls. CORS decides which pages may read
  responses; it doesn't authenticate anyone.
- **Cross-origin request protection.** Origins allowed with
  `credentials: true` are also trusted by Dram's cross-origin check, so
  their POSTs pass; they can already send credentialed requests, so this
  grants nothing more. Origins allowed without credentials are not trusted:
  a trusted origin's plain `<form>` POST would carry the user's cookies
  without a preflight. Their procedure calls (POSTs) get 403 unless the
  origin is also in `cross_origin_protection(trusted_origins:)`; their
  subscriptions (GETs) work. `"*"` is never trusted.
- **Cookies.** Cookies cross sites only with
  `same_site: dram::SameSite::none, secure: true`. Different ports of one host,
  such as `http://localhost:5173` and `http://localhost:3000`, are the same
  site, so the default `Lax` works in development. Browsers that block
  third-party cookies may still withhold cross-site cookies; serving both
  from subdomains of one site avoids that.
- **Rejections.** `app.cross_origin_denied(handler)` replaces the plain-text
  `403 Forbidden: cross-origin request`, for example with JSON for the client:

  ```ard
  app.cross_origin_denied(fn(request: dram::Request, response: &mut dram::Response) {
    response.json(403, ["error": "cross-origin request"])
  })
  ```

See [Dram's CORS section](https://github.com/akonwi/dram#cors) and
[Dram ADR 0010](https://github.com/akonwi/dram/blob/main/docs/adrs/0010-add-cors.md)
for every option.

## RPC procedures

Generated POST procedures accept only `Content-Type: application/json` and
answer anything else with 415, before decoding. This is a second guard
against cross-site request forgery, behind Dram's: a cross-site `<form>` can
post a JSON-shaped body only as `text/plain`, form-urlencoded, or multipart,
and a cross-origin `fetch` with a JSON content type needs a CORS preflight,
which only [origins the app allows](#cross-origin-clients-cors) pass.

## Datastar actions

Start every Datastar route that changes state (POST, PUT, PATCH, DELETE) with
`ds::require_datastar`:

```ard
app.post("/todos/:id/toggle", fn(request: dram::Request, response: &mut dram::Response) {
  if ds::require_datastar(request, response) {
    // Validate the input, perform the update, and send the patch.
  }
})
```

It replies `403 Forbidden: not a Datastar request` unless the request has the
`Datastar-Request` header that Datastar's actions send. A cross-site form
can't send it, and a cross-origin `fetch` can't without a CORS preflight.
`ds::is_datastar(request)` is the same check without the reply. This guard
is not automatic; routes without it rely on Dram's check alone.

## Subscriptions and GET routes

Dram's check doesn't cover GET, and neither does dope's:

- Keep GET routes free of side effects.
- RPC subscriptions (functions returning `live::Watch<T>`) are GETs, because
  `EventSource` can't send other methods or headers. Any page can open one,
  so a watch must not change state, and what it returns should be safe for
  the requester to see. Check the user in the watch function, or in
  middleware, as for any other route.
- A subscription's arguments are in its URL, which logs and proxies record,
  so they must not carry secrets.

## Escaping

`dope/html` HTML-escapes text and attribute values. Tags and attribute
names are checked: an invalid one panics. Datastar action URLs (`ds::get`,
`ds::post`, ...) have `'`, `\`, and control characters percent-encoded, so a
path segment from user data can't end the expression's string. `h::raw` (or
building `h::Html` directly, which is the same) bypasses escaping.

Rendered Markdown is inserted with `h::raw`, so it is as safe as the
renderer's settings. goldmark's defaults drop raw HTML; `html.WithUnsafe()`
keeps it, which is only for Markdown you wrote. See
[Markdown](static-export.md#markdown).

Escaping doesn't validate what a value means: URLs (`javascript:`, or an
action URL pointing at another route), `style:`, and Datastar expressions
(`ds::show`, `ds::on`, ...), which are code, must come from code or be
validated, not taken from raw user input. See
[escaping](html-datastar.md#escaping).

## Development server

`dope dev` listens on `127.0.0.1` by default, because its build-error pages
show source code. `--host 0.0.0.0` (or an interface's address) exposes it;
use that only on a network you trust. The app behind the dev proxy always
listens on `127.0.0.1`.

## Request limits

Dram caps request bodies at 1 MiB by default and answers larger ones with
413. Change the cap with `app.set_max_body_bytes(n)`. Dram's server timeouts
are listed in [production](production.md#timeouts).

## Authentication

dope has no authentication module. Sign-in is app code on Dram's cookie and
redirect helpers: `request.cookie`, `response.set_cookie`, `clear_cookie`,
`redirect`, and `dram::local_path`. Here is a cookie session in one file:

```ard
// auth.ard
use ard/unsafe

use dope
use dope/html as h
use dram
use dram/context
use go:crypto/rand
use go:net/url
use go:sync
use go:time

// How long a sign-in lasts, on the server and in the cookie.
let session_seconds = 86_400

struct User {
  id: Int,
  name: Str,
}

struct Session {
  user: User,
  expires: time::Time,
}

// Server-side sessions, token -> session. Copies share one store.
struct Sessions {
  state: &mut SessionState,
}

struct SessionState {
  lock: sync::Mutex,
  sessions: [Str: Session],
}

fn Sessions::new() Sessions {
  Sessions{state: &mut SessionState{lock: sync::Mutex{}, sessions: [:]}}
}

impl Sessions {
  fn start(user: User) Str {
    let token = rand::Text()  // 128 random bits
    let expires = time::Now().Add(time::Duration::from(session_seconds) * time::Second)
    let state = self.state
    state.lock.Lock()
    defer state.lock.Unlock()
    state.sessions.set(token, Session{user: user, expires: expires})
    token
  }

  // The session's user, unless it has expired.
  fn lookup(token: Str) User? {
    let state = self.state
    state.lock.Lock()
    defer state.lock.Unlock()
    match state.sessions.get(token) {
      session => {
        match time::Now().Before(session.expires) {
          true => Maybe::new(session.user),
          false => {
            state.sessions.delete(token)
            Maybe::new()
          },
        }
      },
      _ => Maybe::new(),
    }
  }

  fn end(token: Str) {
    let state = self.state
    state.lock.Lock()
    defer state.lock.Unlock()
    state.sessions.delete(token)
  }
}

private struct UserKey {
  marker: Int,
}

// The signed-in user, for handlers and RPC procedures.
fn current_user(request: dram::Request) User? {
  match context::value(request.context, UserKey{marker: 0}) {
    boxed => unsafe::cast<User>(boxed),
    _ => Maybe::new(),
  }
}

// Global middleware: resolve the cookie. Without a user, pages redirect to
// /login, and RPC calls and Datastar requests get 401.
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

fn register(app: &mut dram::App, sessions: Sessions, check_password: fn(Str, Str) User?) {
  app.get("/login", fn(request: dram::Request, response: &mut dram::Response) {
    let next = request.query("next").and_then(dram::local_path).or("/")
    dope::page(response, h::document("Sign in", body: [h::main(children: [
      h::h1(text: "Sign in"),
      h::form(action: "/login", method: "post", children: [
        h::label(for_: "name", text: "Name"),
        h::input(id: "name", name: "name", autocomplete: "username", required: true),
        h::label(for_: "password", text: "Password"),
        h::input(id: "password", name: "password", type_: "password", autocomplete: "current-password", required: true),
        h::input(type_: "hidden", name: "next", value: next),
        h::button(type_: "submit", text: "Sign in"),
      ]),
    ])]))
  })
  app.post("/login", fn(request: dram::Request, response: &mut dram::Response) {
    let form = url::ParseQuery(Str::from(request.body)).or([:])
    let name = form.get("name").or([]).at(0).or("")
    let password = form.get("password").or([]).at(0).or("")
    match check_password(name, password) {
      user => {
        response.set_cookie("session", sessions.start(user), max_age: session_seconds, secure: true)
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

Supply a `check_password` function from your app. It looks up the account,
verifies its password hash with a password-hashing library, and only returns
`User` on success. Rate-limit sign-in attempts before calling it. Register
the following inside `main`, with `auth` imported from your app package:

```ard
let sessions = auth::Sessions::new()
app.use(auth::middleware(sessions))
auth::register(app, sessions, check_password)
```

Any procedure can read the user set by middleware. For example, add
`rpc/me.ard` (replace `myapp` with your package name):

```ard
use dram
use myapp/auth

fn whoami(request: dram::Request) Str {
  match auth::current_user(request) {
    user => user.name,
    _ => "nobody",
  }
}
```

- **Cookies.** `set_cookie` defaults to `HttpOnly`, `SameSite=Lax`, and
  `Path=/`. Pass `secure: true` when the app is served over HTTPS, which
  includes any production deployment with TLS at a proxy. Chrome and Firefox
  keep `Secure` cookies on `http://localhost`, but Safari and plain-HTTP LAN
  addresses (`dope dev --host`) drop them, so make `secure` configurable if
  you test that way. Cookie values must be printable ASCII without spaces,
  `"`, `,`, `;`, or `\`; `rand::Text()` tokens are.
- **Redirects.** `redirect` defaults to 303, so reloading after signing in
  doesn't re-post the form. It refuses off-site targets unless passed
  `external: true`. Filter a `next` parameter through `dram::local_path`, so
  `/login?next=//evil.example` falls back to `/` instead of failing.
- **CSRF.** Dram rejects cross-origin POSTs to every route, so a form on
  another site can't sign a user in or out. RPC procedures and Datastar
  actions have their own guards too, and `SameSite=Lax` keeps the cookie off
  cross-site POSTs as a backstop. Watch procedures are GETs and must not
  change state.
- **Expiry.** `max_age` only tells the browser when to drop the cookie. The
  server enforces the same lifetime itself in `lookup`, so a copied token
  stops working too. Sessions that are never looked up again stay in the map
  until restart; prune them periodically in a long-running app.
- **Tokens in headers.** An API that authenticates by header instead, such
  as `Authorization: Bearer ...`, can have the generated client send it with
  `configure({ headers })` (see [request headers](rpc.md#request-headers))
  and check it in middleware the same way. Subscriptions can't send headers
  (`EventSource` has no way to), so they still need a cookie to know the
  user; don't put the token in a watch argument instead, since arguments
  are in the URL.
- **Storage.** These sessions live in memory: they end on restart and aren't
  shared between instances. Keep them in your database for either.
