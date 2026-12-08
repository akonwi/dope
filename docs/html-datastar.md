# HTML and Datastar

Pages are Ard functions that return `h::Html`, built with `dope/html`.
`dope/datastar` makes them interactive with [Datastar](https://data-star.dev):
attributes in the page, and patches the server sends back. A full page and
every patch can render through the same functions. Start with Components
and Documents and layouts to build a page. Read Datastar to add an action,
and Escaping before passing data from outside the app to a component.

- [Components](#components)
- [Elements and attributes](#elements-and-attributes)
- [Conditionals and lists](#conditionals-and-lists)
- [Documents and layouts](#documents-and-layouts)
- [Escaping](#escaping)
- [Datastar](#datastar)
  - [The client](#the-client)
  - [Attributes and actions](#attributes-and-actions)
  - [Signals](#signals)
  - [Replies](#replies)
  - [Guarding routes that change state](#guarding-routes-that-change-state)
- [Ard notes](#ard-notes)

## Components

```ard
use dope
use dope/datastar as ds
use dope/html as h
use dram
use myapp/rpc/todos

fn todo_item(todo: todos::Todo) h::Html {
  h::li(id: "todo-{todo.id}", class: h::classes([("todo", true), ("done", todo.done)]), children: [
    h::input(type_: "checkbox", checked: todo.done, attrs: [
      ds::on("change", ds::post("/todos/{todo.id}/toggle")),
    ]),
    h::span(text: todo.title),
    h::button(text: "×", attrs: [ds::on("click", ds::delete("/todos/{todo.id}"))]),
  ])
}

fn register(app: &mut dram::App) {
  ds::mount(app)
  app.get("/", fn(request: dram::Request, response: &mut dram::Response) {
    dope::page(response, page(todos::list()))
  })
}
```

`dope::page(response, html)` replies 200 with an HTML document. To get the
markup of an `h::Html` as a string, call `html.to_str()`; string
interpolation (`"{html}"`) does the same.

## Elements and attributes

Element helpers take optional named arguments in any order. Void elements
(`input`, `img`, `link`, and `meta`) accept all the arguments below except
`children` and `text`. The `br` and `hr` helpers take no arguments.

| Argument | |
|---|---|
| `children: [Html]` | child nodes |
| `text: Str` | escaped text, rendered before `children` |
| `id`, `title`, `role`, `style` | the attributes of those names |
| `class: Str` | left out when empty |
| `hidden: Bool` | rendered only when true |
| `aria_label: Str` | `aria-label` |
| `attrs: [Attr]` | anything else: `data-*`, `aria-*`, Datastar |

Elements with attributes of their own take them by name:

- `a(href:, target:, rel:)`, `img(src:, alt:, width:, height:)`,
  `link(rel:, href:, type_:)`, `meta(name:, content:)`, `script(src:, type_:)`
- `form(action:, method:)`, `label(for_:)`, `fieldset(disabled:)`
- `input(type_:, name:, value:, placeholder:, checked:, disabled:, required:,
  readonly:, autofocus:, autocomplete:, min:, max:, step:, maxlength:, pattern:)`
- `button(type_:, name:, value:, disabled:, autofocus:)`,
  `select_(name:, disabled:, required:, autofocus:)`,
  `option(value:, selected:, disabled:)`,
  `textarea(name:, placeholder:, rows:, maxlength:, required:, readonly:,
  disabled:, autofocus:)`
- `th(scope:, colspan:, rowspan:)`, `td(colspan:, rowspan:)`,
  `details(open:)`, `blockquote(cite:)`, `time(datetime:)`

Boolean attributes (`checked`, `disabled`, ...) render only when true;
`rows`, `width`, and similar counts take `Int`. Input bounds (`min`, `max`,
and `step`) take `Str`. See the [element signatures](api.md#documents-and-elements).

There are functions for text (`p`, `span`, `em`, `strong`, `small`, `b`,
`i`, `h1`–`h6`), lists (`ul`, `ol`, `li`, `dl`, `dt`, `dd`), sectioning
(`header`, `footer`, `nav`, `main`, `section`, `article`, `aside`), tables
(`table`, `caption`, `thead`, `tbody`, `tfoot`, `tr`, `th`, `td`), `div`,
`pre`, `code`, `figure`, `figcaption`, `details`, `summary`, `legend`, `br`
and `hr`. `h::stylesheet(url)` links a stylesheet.

For any other element, `h::el(tag, ...)` takes the common arguments and
`h::void_el(tag, ...)` makes one without children or a closing tag. `tag`
must be an ASCII letter followed by letters, digits, and `-`:

```ard
h::el("progress", attrs: [h::attr("value", "70"), h::attr("max", "100")])
```

Attributes for `attrs`:

- `h::attr(name, value)`: `name="value"`, value escaped
- `h::flag(name)`: a boolean attribute such as `inert`
- `h::aria(name, value)`: `aria-name="value"`
- `h::none()`: nothing
- the Datastar helpers below

Attribute names must not be empty or contain whitespace, control
characters, `"`, `'`, `<`, `>`, `/`, or `=`. Names such as `data-x`,
`aria-busy`, and Datastar's `data-on:click__debounce.500ms` are fine.

## Conditionals and lists

```ard
h::li(class: h::classes([("todo", true), ("done", todo.done)]))   // class="todo done"
h::li(attrs: [h::attr_if(filterable, ds::show("$q !== ''"))])     // or no attribute
h::when(signed_in, logout_button())                               // or no markup
h::ul(children: [h::each(todos, todo_item)])                      // one item per element
```

`h::when` evaluates its content either way; it only decides whether to
render it.

## Documents and layouts

```ard
fn page(todos: [todos::Todo]) h::Html {
  h::document(
    "Todos",
    head: [h::stylesheet("/style.css"), ds::client()],
    body: [h::main(children: [h::h1(text: "Todos"), h::ul(id: "list", children: [h::each(todos, todo_item)])])],
  )
}
```

`h::document(title, head:, body:, lang:, body_class:, body_attrs:)` writes the
doctype, `<meta charset>`, the viewport tag, and `<title>`. `lang` defaults to
`en`.

A layout is a function taking the parts that vary. `h::fragment(nodes)` joins
nodes into one, so a layout can splice its caller's extra head tags:

```ard
fn layout(title: Str, head: [h::Html], content: [h::Html]) h::Html {
  h::document(title, head: [h::stylesheet("/style.css"), h::fragment(head)], body: [
    h::header(children: [h::a(href: "/", text: "Home")]),
    h::main(children: content),
  ])
}
```

[examples/site/pages.ard](../examples/site/pages.ard) is a full layout.

## Escaping

Text is HTML-escaped: `text:` arguments, `h::text(...)`, attribute values,
and the document title. Data can't inject markup or break out of an
attribute.

Names are checked, not escaped. A tag passed to `h::el` or `h::void_el`, or
an attribute name passed to `h::attr`, `h::flag`, `h::aria`, or a Datastar
helper, that isn't valid (see [elements and
attributes](#elements-and-attributes)) panics with a message naming it,
such as `dope/html: invalid attribute name "a b"`. Names come from code, so
an invalid one is a bug, found the first time the page renders. `h::none()`
still renders nothing.

Action URLs are made safe for their quotes. `ds::get`, `ds::post`, ... put
the URL inside a single-quoted JavaScript string, so they percent-encode the
characters that could end or break it: `'` (`%27`), `\` (`%5C`), control
characters such as a newline (`%0A`), and U+2028 and U+2029. The URL means
the same, and existing `%XX` escapes are kept. `query:` keys and values are
URL-encoded as before. A path segment from user data, as in
`ds::delete("/notes/{note.slug}")`, can't run script.

Escaping doesn't make every value safe in its context:

- `h::raw(markup)`, or building `h::Html{value: ...}` directly (the two are
  the same), inserts markup unescaped. Use either only for markup you
  produced or sanitized, such as Markdown rendered with raw HTML dropped
  (goldmark's default). To read markup, use `html.to_str()`.
- URLs are not checked: `href: "javascript:..."` is still a script.
  Validate user-supplied URLs (for example, allow only `https:` and paths).
  An action URL is still requested as given, so one taken whole from user
  data can point at any route or another origin.
- `style:` is CSS, and Datastar attributes hold expressions that run in the
  browser. The expressions passed to `ds::show`, `ds::on`, `ds::text`,
  `ds::effect`, ... are code and are not escaped.

Build URLs, styles, and Datastar expressions from code and trusted values,
not raw user input. Pass user data as text, as signals, or in `query:`.

## Datastar

```ard
use dope/datastar as ds
```

### The client

`ds::mount(app)` serves the bundled Datastar client (v1.0.5) at
`/_dope/datastar.js`, and `ds::client()` is its `<script>` tag. The tag's URL
includes the file's hash, so browsers cache it for a year; no CDN is
involved.

### Attributes and actions

Attribute helpers return an `h::Attr` for `attrs`. Expressions are Datastar
expressions, such as `$count + 1`:

| Helper | Attribute |
|---|---|
| `ds::on(event, expr)` | `data-on:event` |
| `ds::bind(signal)` | `data-bind:signal` |
| `ds::signals(initial)` | `data-signals` (see [signals](#signals)) |
| `ds::text(expr)` | `data-text` |
| `ds::show(expr)` | `data-show` |
| `ds::class(name, expr)` | `data-class:name` |
| `ds::attr(name, expr)` | `data-attr:name` |
| `ds::init(expr)` | `data-init` |
| `ds::effect(expr)` | `data-effect` |
| `ds::indicator(signal)` | `data-indicator:signal` |

Actions return the expression that sends a request: `ds::get`, `ds::post`,
`ds::put`, `ds::patch`, `ds::delete`. Each takes an optional `query` map,
URL-encoded and sorted by key:

```ard
ds::on("click", ds::post("/todos/{todo.id}/toggle"))     // data-on:click="@post('/todos/3/toggle')"
ds::get("/search", query: ["page": "2"])                 // @get('/search?page=2')
ds::on("input__debounce.200ms", ds::get("/search"))      // Datastar modifiers go in the event name
```

Datastar's default JSON actions send public signals. Underscore-prefixed
signals such as `_rev` stay in the browser unless you change the signal filter.

### Signals

`ds::signals(initial)` declares signals from any JSON-encodable value: a map,
or a struct for mixed types. Use `ds::decode_signals<Signals>(request)` to
read them back into a fresh struct. GET and DELETE read the `datastar` query
parameter (an empty object when absent); other methods read the body.

```ard
struct Signals {
  title: Str,
  query: Str?,
}

// In the page: h::main(attrs: [ds::signals(Signals{title: ""})], ...)
// In the handler: ds::decode_signals<Signals>(request)
```

A failed decode returns an error and no value. Top-level `null` is rejected;
missing fields start with their zero values, and a `T?` field is `none` when
missing or `null`. Decoding doesn't require every field to be present.
Reject malformed signals with 400 before changing state on a write route.

To keep caller-provided defaults for missing fields, use the in-place
variant, `ds::read_signals(request, &mut target)`. Discard the target on
error: decoding may have partially updated it.

### Replies

A handler answering a Datastar action replies once or opens an event stream.

**One-shot replies** suit a single change:

- `ds::respond(response, html, selector:, mode:)` sends elements to morph
  into the page, matched by their `id`, or patched at `selector` using
  `mode`.
- `ds::respond_signals(response, value)` merges signals into the page.
- `ds::respond_nothing(response)` changes nothing (204).

**Event streams** carry several patches, or keep sending them (see
[live updates](live.md)). Open one with Dram's `response.sse`:

- `ds::patch_elements(stream, html, selector:, mode:)`
- `ds::remove_elements(stream, selector)`
- `ds::patch_signals(stream, value)`

Each returns false once the client has gone away. `selector` and `mode` are
optional; `ds::Mode` is `outer` (the default), `inner`, `replace`,
`prepend`, `append`, `before`, `after`, or `remove`.

```ard
app.delete("/todos/:id", fn(request: dram::Request, response: &mut dram::Response) {
  if ds::require_datastar(request, response) {
    todos::remove(route_id(request))
    ds::respond(response, todo_list(todos::list()))       // one patch
  }
})

app.post("/todos", fn(request: dram::Request, response: &mut dram::Response) {
  if ds::require_datastar(request, response) {
    match ds::decode_signals<Signals>(request) {
      ok(signals) => {
        match todos::add(todos::NewTodo{title: signals.title, priority: todos::Priority::normal}) {
          ok(_) => response.sse(fn(stream) {
            ds::patch_elements(stream, h::fragment([todo_list(todos::list()), stats(todos::stats())]))
            ds::patch_signals(stream, ["title": ""])
          }),
          err(problem) => ds::respond_signals(response, ["error": problem.message]),
        }
      },
      err(_) => response.text(400, "Invalid signals"),
    }
  }
})
```

### Guarding routes that change state

Dram rejects cross-origin requests with unsafe methods on every route. As a
second guard, start every Datastar route that changes state (POST, PUT, PATCH,
DELETE) with `ds::require_datastar(request, response)`, as above. It replies
403 unless the request has the `Datastar-Request` header that Datastar's
actions send, which a cross-site form can't. `ds::is_datastar(request)` is the
check without the reply. Keep GET routes free of side effects. See
[security](security-auth.md#datastar-actions).

## Ard notes

- `select`, `type`, and `for` are keywords, even as argument labels, hence
  `h::select_`, `type_:`, and `for_:`.
- For conditional classes, attributes, and children, use `h::classes`,
  `h::attr_if`, and `h::when`.
- `if` can't initialize a `let`; use `match` on a `Bool`.
- Children are `[Html]`. Wrap a string with `h::text`, or pass it as
  `text:`.
