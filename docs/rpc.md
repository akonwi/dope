# RPC

Every public top-level function in `rpc/<module>.ard` is a procedure that
browser code can call through a generated, typed client. Pages call the
same functions directly, as ordinary Ard functions. Start with Procedures
and Calling from the browser. Use Types on the wire to design a signature,
and Bad input to interpret a rejected call.

- [Procedures](#procedures)
- [Calling from the browser](#calling-from-the-browser)
- [Request headers](#request-headers)
- [Calling from another origin](#calling-from-another-origin)
- [Calling from Ard](#calling-from-ard)
- [Injected parameters](#injected-parameters)
- [Types on the wire](#types-on-the-wire)
- [Results and errors](#results-and-errors)
- [Generics and dependency types](#generics-and-dependency-types)
- [Unions](#unions)
- [Bad input](#bad-input)
- [Content type](#content-type)
- [TypeScript](#typescript)
  - [TypeScript names](#typescript-names)
- [Ard notes](#ard-notes)

## Procedures

```ard
// rpc/notes.ard
use go:sync

enum Priority {
  low,
  normal,
  high,
}

struct Note {
  id: Int,
  title: Str,
  priority: Priority,
}

struct NewNote {
  title: Str,
  priority: Priority,
}

struct Invalid {
  field: Str,
  message: Str,
}

let lock = &mut sync::Mutex{}
let store: &mut [Int: Note] = &mut [:]
mut next_id = 1

// POST /_rpc/notes.add
fn add(note: NewNote) Note!Invalid {
  if note.title == "" {
    Result::err(Invalid{field: "title", message: "title is required"})
  } else {
    lock.Lock()
    defer lock.Unlock()
    let created = Note{id: next_id, title: note.title, priority: note.priority}
    next_id =+ 1
    store.set(created.id, created)
    Result::ok(created)
  }
}

// POST /_rpc/notes.count
fn count() Int {
  lock.Lock()
  defer lock.Unlock()
  store.size()
}

// Not a procedure: private.
private fn find(id: Int) Note? {
  store.get(id)
}
```

- The route is `POST /_rpc/<module>.<function>`, where `<module>` is the
  file's name. Files ending in `_test.ard` are skipped. Dram redirects
  `POST /_rpc/notes.add/` to it with a 308
  ([trailing slashes](production.md#trailing-slashes)).
- Private functions, methods, tests, and `main` are not procedures. Keep
  helpers `private` or in another module: every public function in `rpc/` can
  be called over HTTP.
- Module-level state is shared by every request, which run concurrently.
  Guard it, as above with a `sync::Mutex`.
- A function returning `live::Watch<T>` is a subscription instead; see
  [live updates](live.md#typed-subscriptions).

`dope gen` writes the generated code into `gen/`. `dope dev`, `dope build`
and `dope export` run it for you. `main.ard` registers the procedures and the
client with the generated `rpc::register(app)`:

```text
gen/rpc.ard           argument structs, an argument schema, and register(app)
gen/client/rpc.js     the browser client, served at /_dope/rpc.js
gen/client/rpc.d.ts   its TypeScript types, served at /_dope/rpc.d.ts
```

With a [frontend](frontend.md) in `web/`, the client and its types are also
written to `web/src/gen/`, to import as `./gen/rpc`.

An app without `rpc/` modules, such as one that starts with a bundled
frontend or Datastar pages only, gets the same files with no procedures, so
`rpc::register(app)` in `main.ard` compiles before the first module exists.

A signature that can't cross the wire fails generation with a message that
names the procedure and parameter, for example
`myapp/rpc/shapes::area: parameter shape: union Shape cannot cross the wire; use a struct with a kind field (an enum) instead`.

## Calling from the browser

The client is a plain ES module with one object per rpc module, holding its
procedures, and one namespace per module for its types and enums (see
[TypeScript names](#typescript-names)). No build step is needed:

```js
import { notes, Notes, RpcError } from "/_dope/rpc.js";

const result = await notes.add({ note: { title: "Milk", priority: Notes.Priority.normal } });
if (result.err !== undefined) {
  showError(result.err.field, result.err.message);
} else {
  render(result.ok);
}

const total = await notes.count();
```

- Arguments are one object, keyed by parameter name. A procedure whose
  parameters are all optional, or that has none, can be called without it:
  `notes.count()`, or `todos.search()` for `search(query: Str?)`.
- Each call takes optional `{ signal, headers }` as a second argument: an
  `AbortSignal` to cancel it, and extra request headers.
- `configure({ baseUrl, fetch, credentials, headers })` changes where
  procedures are served (default `/_rpc`), the `fetch` used, for tests,
  whether calls send cookies (see
  [calling from another origin](#calling-from-another-origin)), and the
  headers every call sends (see [request headers](#request-headers)).
  Options left out keep their current values.
- A call throws `RpcError` when it fails outside the procedure's own result:
  rejected arguments (400), a wrong content type (415), a server error (500),
  or a network failure (`status` 0). `error.status` is the HTTP status and
  `error.path`, for 400s, locates the bad argument.

## Request headers

`configure({ headers })` adds headers to every call, such as a token for an
API that authenticates by header rather than by cookie. Give an object, or a
function the client calls before each call, which may be async, so it can
return a fresh token:

```js
import { configure } from "/_dope/rpc.js";

configure({ headers: { "X-Client-Version": "4" } });
configure({ headers: async () => ({ Authorization: `Bearer ${await session.token()}` }) });
```

- A call's own `headers` win over configured ones, and configured ones over
  the client's `Content-Type: application/json`. Names are compared without
  case, so `{ "x-client-version": "5" }` on a call replaces the header above.
- Each `configure({ headers })` replaces the previous headers;
  `configure({ headers: undefined })` removes them.
- If the function throws or rejects, the call throws `RpcError` with status
  0, without sending the request.
- Procedures read headers through an injected
  [`dram::Request`](#injected-parameters): `request.headers.get("Authorization")`.
- **Not subscriptions.** [Subscriptions](live.md#typed-subscriptions) use
  `EventSource`, which can't send headers, so neither configured nor
  per-call headers reach them. Authenticate subscriptions with cookies, which
  `EventSource` sends; see [authentication](security-auth.md#authentication).
- From another origin, a call with headers the browser doesn't consider
  safe, such as `Authorization`, needs them allowed by the preflight. Dram's
  `app.cors(...)` allows any requested header unless its `headers` option
  lists them.

## Calling from another origin

A frontend served from another origin, such as a Vite dev server or
`https://app.example.com` in front of `https://api.example.com`, needs CORS
on the dope app and the client pointed at it. On the server, before
`dope::listen` (which has no CORS option of its own):

```ard
app.cors(origins: ["https://app.example.com"], credentials: true)
```

In the browser, once before the first call:

```js
import { configure, notes } from "https://api.example.com/_dope/rpc.js";

configure({ baseUrl: "https://api.example.com/_rpc", credentials: "include" });
const total = await notes.count();
```

A [bundled frontend](frontend.md) in `web/` is served from the app's own
origin and needs neither: it imports the client from `web/src/gen/`.

The client module can be imported from the app, as here, since the CORS
grant covers it too, or copied from `gen/client/rpc.js` into the frontend's
own build. `baseUrl` is needed either way.

- `credentials` is passed to every `fetch` the client makes, including a
  custom `fetch`. `"include"` sends cookies to the other origin, and opens
  [subscriptions](live.md#typed-subscriptions) with
  `withCredentials`. Unset, the browser default (`"same-origin"`) applies.
- Every call is a JSON POST, so the browser sends a preflight first. Dram
  answers it (204, or 403 for an origin it doesn't allow) before routing and
  middleware, so routes need no `OPTIONS` handlers.
- A call the browser blocks throws `RpcError` with status 0.
- Cookies, which origins Dram's cross-origin check trusts, and what a grant
  exposes are covered in [security](security-auth.md#cross-origin-clients-cors).

## Calling from Ard

Procedures are ordinary functions, so a page imports the module and calls
them with no HTTP involved:

```ard
use dope/html as h
use myapp/rpc/notes

fn heading() h::Html {
  h::h1(text: "{notes::count()} notes")
}
```

## Injected parameters

A parameter typed `dram::Request` or `&mut dram::Response` is passed in by the
generated handler. The client doesn't send it, and it doesn't appear in the
TypeScript signature.

```ard
use dram

fn whoami(request: dram::Request) Str {
  request.headers.get("User-Agent").or("unknown")
}
```

`request` gives a procedure the caller's cookies, headers, and context, for
example the signed-in user set by middleware (see
[authentication](security-auth.md#authentication)).

## Types on the wire

| Ard | JSON | TypeScript |
|---|---|---|
| `Int`, `Float64` | number | `number` |
| `Int8`, `Int16`, `Int32`, `Int64`, `Uint`, `Uint8`, `Uint16`, `Uint32`, `Uint64`, `Float32` | number | `number` |
| `Str`, `Bool` | string, boolean | `string`, `boolean` |
| `[T]` | array | `T[]` |
| `[Str: V]`, `[Int: V]` | object | `Record<string, V>` |
| `[Byte]`, `[Uint8]` | base64 string | `string` |
| `Any` | any JSON value | `unknown` |
| `T?` | value or `null` | `T \| null` |
| `#json(omit: none)` field | absent when none | `field?: T` |
| struct `notes::Note` | object, honoring `#json` | `interface Notes.Note` |
| generic struct `Page<Note>` | object | `interface Notes.Page<T>`, used as `Notes.Page<Notes.Note>` |
| enum | integer discriminant | `0 \| 1 \| 2`, plus a `const` object of names |
| union | not supported | |

- **Optional arguments.** A parameter typed `T?` may be left out by the
  client: `search(query: Str?)` is
  `search(args?: { query?: string | null })`. The arguments object is
  optional when every parameter is.
- **Enums** are integers on the wire. The client exports a frozen object
  per enum, so code reads `Notes.Priority.high` rather than `2`. Enum values are
  positional: reordering or inserting variants changes them.
- **`#json`** field attributes rename fields (`#json(name: "displayName")`),
  leave out absent optional fields (`#json(omit: none)`), or skip them
  (`#json(skip: true)`), and the client's types follow.
- **Fixed-width numbers**, which Ard has for Go interop (a file's `Int64`
  size from `os.FileInfo`, say), are JSON numbers like `Int`. As arguments
  they're checked against their width: `Int8` takes -128 to 127, `Uint`
  takes no negatives, and integer types take no fractions. `Uintptr` can't
  cross the wire.
- **Large integers.** A JavaScript `number` holds integers exactly only through
  `Number.MAX_SAFE_INTEGER` (2^53 − 1, or 9007199254740991). `Int`, `Int64`,
  `Uint` and `Uint64` values beyond that, such as random 64-bit IDs, lose
  precision in the browser and come back changed. Send such values as `Str`.
- Map keys must be `Str` or `Int`. Private structs and enums, functions, and
  other types that can't round-trip through JSON are rejected by `dope gen`.

## Results and errors

| Ard return type | Response body | Client |
|---|---|---|
| `T` | `{"ok": value}` | `Promise<T>` |
| `Void` | `{"ok": null}` | `Promise<void>` |
| `T!E` | `{"ok": value}` or `{"err": error}` | `Promise<{ ok: T; err?: never } \| { err: E; ok?: never }>` |

Domain errors are values, returned with status 200: use `T!E` for failures
the caller should handle, such as validation. TypeScript narrows the result
with `result.err !== undefined` (or `if (result.err)` when the error type is
an object). A procedure that panics returns a generic 500, and the
panic is logged on the server; see [production](production.md#logging).

## Generics and dependency types

Generic structs work with concrete type arguments, as parameters and results.
The client declares each generic struct once:

```ard
struct Page {
  items: [$T],
  next: Int?,
}

fn notes_page(after: Int?, limit: Int) Page<Note> {
  Page{items: [], next: Maybe::new()}
}
```

```ts
export declare namespace Notes {
  export interface Page<T> { items: T[]; next: number | null; }
}
notes_page(args: { after?: number | null; limit: number }, options?: CallOptions): Promise<Notes.Page<Notes.Note>>;
```

Types from dependency packages work too. `gen/rpc.ard` imports them by the
name the app's `ard.toml` gives the package (`use geometry/units`), and the
client names them by that path (`GeometryUnits.Unit`). A type from a package
the app doesn't depend on directly, reached through a dependency, can be
returned but not taken as a parameter; add that package to `ard.toml` to
take it.

## Unions

Unions can't cross the wire, as parameters or results. Ard encodes a union as
its active member alone, untagged, so a client can't tell the members apart.
Use a struct with a kind field (an enum) and the fields every kind needs:

```ard
enum Kind {
  circle,
  square,
}

struct Shape {
  kind: Kind,
  // The radius of a circle, the side of a square.
  size: Float64,
}
```

[examples/todos/rpc/shapes.ard](../examples/todos/rpc/shapes.ard) shows this,
with a generic `Page<T>` and types from a dependency package.

## Bad input

Arguments are checked against the procedure's Ard types before your function
runs. Anything the Ard value can't faithfully hold is a 400 naming the value
and what was expected:

```text
{"id":"x"}                                    id: expected Int, got string
{"todo":{"title":"a","priority":7}}           todo.priority: expected Priority (0, 1 or 2), got 7
{"todo":{"title":"a"}}                        todo.priority: missing field
{"todo":{"title":null,"priority":1}}          todo.title: expected Str, got null
{"todos":[{…},{"title":"b","priority":"x"}]}  todos[1].priority: expected Priority (0, 1 or 2), got string
{}                                            missing argument: todo
{bad                                          malformed JSON: invalid character 'b' …
```

The body is `{"error": message, "path": "todo.priority"}`, without `path`
when the body as a whole is wrong. Only the first problem is reported.

- `T?` values may be omitted or `null`. An empty body means no arguments.
- Duplicate arguments, fields, and map keys are rejected, as are enum
  values that aren't a variant.
- Unknown arguments and struct fields are dropped, so a client and server
  can change an API gradually: a client may send an argument the server
  doesn't take yet, or any more.
- Field names are case-sensitive. `"Title"` is an unknown field, not
  `title`.

## Content type

POST procedures accept only `Content-Type: application/json`, in any case and
with parameters such as `; charset=utf-8`. Anything else, no content type, or
more than one, is a 415 with
`{"error": "RPC calls must have Content-Type: application/json"}` before any
decoding. The generated client sends it. Other callers, such as curl or
tests, must too:

```sh
curl -X POST localhost:3000/_rpc/notes.count -H 'Content-Type: application/json' -d '{}'
```

This guards procedures against cross-site request forgery; see
[security](security-auth.md#rpc-procedures).

## TypeScript

The client is JavaScript with types in `gen/client/rpc.d.ts`. Map the URL it's
served from to the generated file in `tsconfig.json`, and browser code
(TypeScript, or JavaScript with `// @ts-check`) is checked against your Ard
types:

```json
{
  "compilerOptions": {
    "target": "es2022",
    "module": "es2022",
    "moduleResolution": "bundler",
    "lib": ["es2022", "dom"],
    "allowJs": true,
    "checkJs": true,
    "noEmit": true,
    "strict": true,
    "paths": { "/_dope/rpc.js": ["./gen/client/rpc"] }
  },
  "include": ["public/**/*.js"]
}
```

`dope new` writes this file. Run `tsc -p .` after `dope gen` to check.

### TypeScript names

Every struct and enum is declared in its module's namespace, named after the
module's path within the app without a leading `rpc/`, in PascalCase:

| Ard type | TypeScript |
|---|---|
| `Note` in `rpc/notes.ard` | `Notes.Note` |
| `Card` in `models/views.ard` | `ModelsViews.Card` |
| `Point` in the `geometry` dependency | `Geometry.Point` |
| `Unit` in its `geometry/units` module | `GeometryUnits.Unit` |

```ts
import { notes, Notes } from "./gen/rpc";

type Note = Notes.Note;                     // an alias, if it's used often
const urgent: Notes.Priority = Notes.Priority.high;
```

- A name depends only on the type's module and Ard name, never on the order
  of procedures.
- `notes` holds the procedures and `Notes` the types.
- A namespace with enums is also an object holding them. One with only
  types has no value, so with `verbatimModuleSyntax` (Vite's TypeScript
  templates) use a type-only import, such as `import type { ModelsViews } from "./gen/rpc"`.
- `rpc/notes.ard` and `notes.ard` share `Notes`. If both define a type of the
  same name, `dope gen` fails and names them; rename one. It also fails when
  a namespace would take one of the client's own names, such as `RpcError`
  from `rpc_error.ard`.

A [bundled frontend](frontend.md) imports the copy in `web/src/gen/` by a
relative path and needs no mapping; `dope build` type-checks it.

## Ard notes

- Nullable parameters are optional named arguments in Ard too: callers can
  leave out any `T?` argument and pass plain values, which are wrapped.
- `if` can't initialize a `let` (it works as a function's last expression);
  use `match` on a `Bool` instead.
- `Str` has no ordering operators. Sort strings with `strings::Compare` from
  `go:strings` and sort a mutable list:

  ```ard
  use go:strings

  fn sort_notes(notes: &mut [Note]) {
    notes.sort(fn(a: Note, b: Note) Bool {
      strings::Compare(a.title, b.title) < 0
    })
  }
  ```
