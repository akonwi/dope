# API reference

Use this page to look up the Ard library's declarations and behavior. For
command syntax, flags, and environment variables, see the [CLI reference](cli.md).
For the generated JavaScript and TypeScript client, see [RPC](rpc.md).

- [`dope`](#dope): serving, assets, and generated RPC support.
- [`dope/html`](#dopehtml): HTML nodes, attributes, and elements.
- [`dope/datastar`](#dopedatastar): script, actions, signals, and patches.
- [`dope/live`](#dopelive): hubs, streams, and watches.
- [`dope/version`](#dopeversion): the release version.

In a function signature, `T?` marks an optional argument. Pass it by name
when you need to skip earlier optional arguments. For example,
`dope::listen(app, log: dope::Log::json)` uses the port in `PORT`.

## `dope`

### Running the server

```ard
fn listen(
  app: &mut dram::App,
  port: Int?,
  host: Str?,
  log: Log?,
  compress: Bool?,
  shutdown_timeout_ms: Int?,
)
fn dev_root() Str?
fn exporting() Bool
```

`listen` runs the configured Dram app until SIGINT or SIGTERM. `PORT` takes
precedence over `port`; `HOST` takes precedence over `host`, which defaults
to `0.0.0.0`. A missing or invalid port or a bind failure panics. The shutdown
grace defaults to 10,000 ms. If requests remain at the deadline, the server
closes their connections and exits with status 1. See [Production](production.md#dopelisten)
for logging, compression, and health checks.

`Log` has variants `text`, `json`, and `off`. It defaults to `text` in a
normal run; `DOPE_LOG` overrides the argument. `dev_root()` returns the app's
source directory during `dope dev` (`DOPE_DEV_ROOT`), or none when unset.
`exporting()` reports whether `DOPE_EXPORT` is nonempty.

### Pages and assets

```ard
fn page(response: &mut dram::Response, document: html::Html)
fn mount_static(app: &mut dram::App, files: embed::FS, not_found: dram::Handler?)
fn bundle(app: &mut dram::App, files: embed::FS, not_found: dram::Handler?)
fn serve_file(app: &mut dram::App, route: Str, files: embed::FS, name: Str, content_type: Str)
fn Asset::new(body: [Byte], content_type: Str) Asset
fn send_asset(
  request: dram::Request,
  response: &mut dram::Response,
  asset: Asset,
  cache_control: Str?,
)
```

| Name | Behavior |
|---|---|
| `page` | Replies 200 with the document as UTF-8 HTML. |
| `mount_static` | Serves embedded files for unmatched GET and HEAD requests, using `index.html` for directory URLs. Under `dope dev` it serves the corresponding disk files instead of the embed. Installs the optional `not_found` handler for misses. |
| `bundle` | Serves the embedded Vite output in production. A navigation with no matching route or file falls back to the nearest index page. Under `dope dev`, unmatched requests are handed to Vite. Use it instead of `mount_static`; see [Serving](frontend.md#serving). |
| `serve_file` | Registers an embedded file at a fixed route, with the supplied content type, an ETag, and `Cache-Control: no-cache`. The route responds 404 if the file cannot be read. |
| `Asset::new` | Builds an `Asset` with `body: [Byte]`, `content_type: Str`, and a quoted content-hash `etag: Str`. `Asset.version() Str` returns the hash without quotes. |
| `send_asset` | Replies with the asset. `cache_control` defaults to `no-cache`. Dram chooses the plain or gzip representation and replies 304 for a matching `If-None-Match`. |

### Generated RPC support

These declarations support the generated handlers; app code normally calls
its own procedures or uses the generated client instead.

```ard
fn require_json(request: dram::Request, response: &mut dram::Response) Bool
fn decode_args(request: dram::Request, schema: Str, procedure: Str, target: Any) Void!BadInput
fn decode_query_args(request: dram::Request, schema: Str, procedure: Str, target: Any) Void!BadInput
fn bad_request(response: &mut dram::Response, message: Str)
fn reply_bad_input(response: &mut dram::Response, problem: BadInput)
fn reply_void(response: &mut dram::Response)
```

`BadInput` carries `message: Str` (JSON field `error`) and `path: Str?`
(omitted from JSON when absent). `require_json` returns false after sending
415 unless exactly one content type is supplied and it is `application/json`
(case insensitive, parameters allowed). `decode_args` checks the body against
the procedure's schema and populates `target`; `decode_query_args` checks
JSON in the `args` query parameter. Both treat empty input as no arguments,
return `BadInput` for invalid arguments, and panic on a schema or target
mismatch that indicates outdated glue.

`bad_request` and `reply_bad_input` send 400 and are reported by the client
as thrown `RpcError`s. `reply_void` sends 200 with `{"ok":null}`. See
[Bad input](rpc.md#bad-input) for the argument contract.

## `dope/html`

### Nodes and attributes

`Html` holds `value: Str`. Use `Html.to_str() Str` to read the markup.
Constructing `Html` directly bypasses escaping, as `raw` does. `Attr` holds
`name: Str` and `value: Str?`; a missing value renders a bare attribute.

```ard
fn text(content: Str) Html
fn raw(markup: Str) Html
fn fragment(children: [Html]) Html
fn empty() Html
fn when(condition: Bool, content: Html) Html
fn each(items: [$T], render: fn($T) Html) Html
fn classes(names: [(Str, Bool)]) Str
fn attr(name: Str, value: Str) Attr
fn none() Attr
fn attr_if(condition: Bool, attribute: Attr) Attr
fn flag(name: Str) Attr
fn aria(name: Str, value: Str) Attr
```

`text` escapes input; `raw` inserts trusted markup unchanged. `fragment`
joins nodes in order and `empty` renders nothing. `when` and `attr_if`
select whether their inputs render; arguments are evaluated before the call.
`each` renders one node per item, in order. `classes` joins enabled names
with spaces.

`attr` renders an attribute with an escaped value; `flag` renders a bare
attribute. `aria` adds the `aria-` prefix. `none` omits an attribute. Invalid
names panic; see [Escaping](html-datastar.md#escaping) for the accepted names
and for values that require validation beyond HTML escaping.

### Documents and elements

```ard
fn document(
  title: Str,
  head: [Html]?,
  body: [Html]?,
  lang: Str?,
  body_class: Str?,
  body_attrs: [Attr]?,
) Html
fn el(
  tag: Str,
  children: [Html]?,
  text: Str?,
  id: Str?,
  class: Str?,
  title: Str?,
  role: Str?,
  style: Str?,
  hidden: Bool?,
  aria_label: Str?,
  attrs: [Attr]?,
) Html
fn void_el(
  tag: Str,
  id: Str?,
  class: Str?,
  title: Str?,
  role: Str?,
  style: Str?,
  hidden: Bool?,
  aria_label: Str?,
  attrs: [Attr]?,
) Html
fn stylesheet(url: Str) Html
fn br() Html
fn hr() Html
```

`document` renders a document with a doctype, character encoding, viewport,
and escaped title. `lang` defaults to `en`. `el` and `void_el` accept tag
names that start with an ASCII letter followed by ASCII letters, digits, or
hyphens. Invalid names panic. `stylesheet` builds a stylesheet link.

All named element helpers return `Html`. `br` and `hr` take no arguments. Non-void elements share `el`'s
parameters except `tag`. Void elements share `void_el`'s parameters except
`tag`: they have no `children` or `text`. All these arguments are optional.
`text` appears before children. Empty `class` and false boolean attributes
are omitted. Extra `attrs` are appended; avoid specifying a named attribute
again there.

| Elements with only the shared arguments | Helpers |
|---|---|
| Text | `span`, `p`, `em`, `strong`, `small`, `b`, `i`, `h1`, `h2`, `h3`, `h4`, `h5`, `h6`, `pre`, `code` |
| Lists | `ul`, `ol`, `li`, `dl`, `dt`, `dd` |
| Layout | `div`, `header`, `footer`, `nav`, `section`, `article`, `aside`, `main`, `figure`, `figcaption` |
| Tables | `table`, `caption`, `thead`, `tbody`, `tfoot`, `tr` |
| Other non-void | `summary`, `legend` |

| Helper | Additional optional arguments |
|---|---|
| `a` | `href: Str?`, `target: Str?`, `rel: Str?` |
| `form` | `action: Str?`, `method: Str?` |
| `label` | `for_: Str?` |
| `button` | `type_: Str?`, `name: Str?`, `value: Str?`, `disabled: Bool?`, `autofocus: Bool?` |
| `select_` | `name: Str?`, `disabled: Bool?`, `required: Bool?`, `autofocus: Bool?` |
| `option` | `value: Str?`, `selected: Bool?`, `disabled: Bool?` |
| `textarea` | `name: Str?`, `placeholder: Str?`, `rows: Int?`, `maxlength: Int?`, `required: Bool?`, `readonly: Bool?`, `disabled: Bool?`, `autofocus: Bool?` |
| `fieldset` | `disabled: Bool?` |
| `details` | `open: Bool?` |
| `blockquote` | `cite: Str?` |
| `time` | `datetime: Str?` |
| `th` | `scope: Str?`, `colspan: Int?`, `rowspan: Int?` |
| `td` | `colspan: Int?`, `rowspan: Int?` |
| `script` | `src: Str?`, `type_: Str?` |
| `input` (void) | `type_: Str?`, `name: Str?`, `value: Str?`, `placeholder: Str?`, `checked: Bool?`, `disabled: Bool?`, `required: Bool?`, `readonly: Bool?`, `autofocus: Bool?`, `autocomplete: Str?`, `min: Str?`, `max: Str?`, `step: Str?`, `maxlength: Int?`, `pattern: Str?` |
| `img` (void) | `src: Str?`, `alt: Str?`, `width: Int?`, `height: Int?` |
| `link` (void) | `rel: Str?`, `href: Str?`, `type_: Str?` |
| `meta` (void) | `name: Str?`, `content: Str?` |

## `dope/datastar`

### Client and attributes

```ard
fn mount(app: &mut dram::App)
fn client() html::Html
fn on(event: Str, expression: Str) html::Attr
fn bind(signal: Str) html::Attr
fn signals(initial: Any) html::Attr
fn text(expression: Str) html::Attr
fn show(expression: Str) html::Attr
fn class(name: Str, expression: Str) html::Attr
fn attr(name: Str, expression: Str) html::Attr
fn init(expression: Str) html::Attr
fn effect(expression: Str) html::Attr
fn indicator(signal: Str) html::Attr
```

`mount` serves the embedded Datastar script at `/_dope/datastar.js`.
`client` renders its script tag with the current content hash in the URL.
The exposed values `assets: embed::FS` and `script: dope::Asset` are the
backing embed and asset; use `mount` and `client` to serve and load them.

The attribute helpers build attributes for Datastar. See [Attributes and
actions](html-datastar.md#attributes-and-actions) for the corresponding
browser behavior. `signals` panics if its initial value cannot encode as
JSON. Keep expression strings in application code; they execute in the browser.

### Actions

```ard
fn get(url: Str, query: [Str: Str]?) Str
fn post(url: Str, query: [Str: Str]?) Str
fn put(url: Str, query: [Str: Str]?) Str
fn patch(url: Str, query: [Str: Str]?) Str
fn delete(url: Str, query: [Str: Str]?) Str
```

Each function returns a Datastar action expression with its corresponding
HTTP method. The helpers URL-encode and sort the supplied query arguments
by key. They encode characters that could break the action's URL string.
They do not check whether a target URL is safe to request.

### Requests and responses

```ard
fn decode_signals(request: dram::Request) $T!Str
fn read_signals(request: dram::Request, target: Any) Void!Str
fn is_datastar(request: dram::Request) Bool
fn require_datastar(request: dram::Request, response: &mut dram::Response) Bool
fn respond(response: &mut dram::Response, content: html::Html, selector: Str?, mode: Mode?)
fn respond_signals(response: &mut dram::Response, signals: Any)
fn respond_nothing(response: &mut dram::Response)
fn patch_elements(stream: &mut dram::EventStream, content: html::Html, selector: Str?, mode: Mode?) Bool
fn remove_elements(stream: &mut dram::EventStream, selector: Str) Bool
fn patch_signals(stream: &mut dram::EventStream, signals: Any) Bool
```

`Mode` specifies an element patch: `outer` (the default), `inner`, `replace`,
`prepend`, `append`, `before`, `after`, or `remove`.

| Helper | Behavior |
|---|---|
| `decode_signals<T>` | Returns a fresh `T` only on success. Reads GET or DELETE signals from `datastar` in the query (defaults to an empty object); other methods use the body. Returns a `Str` error for invalid JSON, incompatible field values, or top-level `null`. |
| `read_signals` | In-place variant with the same request input. Missing fields keep their initial values. Discard the target on error, since decoding can partially update it. |
| `is_datastar` | Checks for the `Datastar-Request` header. |
| `require_datastar` | Checks the same header and writes a 403 when it is absent. Call before performing a write. |
| `respond` | Sends an HTML patch as a 200 response. Without a selector, Datastar matches elements by ID. |
| `respond_signals` | Sends 200 with a JSON value to merge into the browser's signals. |
| `respond_nothing` | Sends 204, without a patch. |
| `patch_elements` | Sends an HTML patch as a stream event. Without a selector, Datastar matches elements by ID. |
| `remove_elements` | Sends an element-removal event for the selector. |
| `patch_signals` | Sends a signal-merge event. Panics if the value cannot encode as JSON. |

The three stream helpers return false when the event cannot be sent or the
stream has ended. See [Replies](html-datastar.md#replies) for when to use a
one-shot reply or a stream.

## `dope/live`

### Hubs and subscriptions

```ard
fn Hub::new() Hub
```

`Hub` is an in-process broadcast point. Copies share its internal `state:
&mut HubState`. `HubState` holds `lock: sync::Mutex`, `subscribers:
[Int: Chan<Int>]`, `next_id: Int`, and `revision: Int`; use the hub methods
rather than modifying that state.

| Method | Behavior |
|---|---|
| `Hub.publish()` | Increments the revision and wakes subscribers. A pending wake-up covers later publishes, so a slow subscriber does not block the publisher. |
| `Hub.revision() Int` | Returns the current revision. |
| `Hub.subscribe() Subscription` | Adds a subscriber and returns its `wakeups: Chan<Int>`, `id: Int`, and `hub: Hub` in a subscription. Receive from `wakeups` to know when to reread state. Its revision can be older than `hub.revision()` if publishes coalesced. |
| `Hub.size() Int` | Returns the number of registered subscriptions. |
| `Subscription.close()` | Removes the subscription from the hub. Repeated calls are safe. It does not close `wakeups`; do not wait on that channel alone for shutdown. |

### Streams and watches

```ard
fn stream(
  request: dram::Request,
  response: &mut dram::Response,
  hub: Hub,
  render: fn(&mut dram::EventStream) Bool,
)
fn watch(hub: Hub, compute: fn() $T) Watch<$T>
fn serve(request: dram::Request, response: &mut dram::Response, watched: Watch<$T>)
```

`stream` subscribes before calling `render`, calls it once immediately,
then again for each pending wake-up. The stream sends keepalives while idle
and ends when `render` returns false, the client disconnects, or the server
drains. It releases its subscription when it ends.

`Watch<T>` holds `hub: Hub` and `compute: fn() T`. Return one from a
procedure to expose a read-only [typed subscription](live.md#typed-subscriptions).
`watch` constructs it; the generated handler calls `serve` to stream JSON
`value` events. Each connection receives the initial value. On later
wake-ups, it receives a value only if the encoded JSON differs from the
last one sent. If encoding fails, `serve` sends a `failure` event and ends
the stream.

## `dope/version`

`current: Str` is the library's release version, without a `v` prefix. The
CLI and library must match; see [Versions and compatibility](cli.md#versions-and-compatibility).
