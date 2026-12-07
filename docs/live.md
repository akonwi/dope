# Live updates

`dope/live` pushes changes to open pages and browser code. A `live::Hub` is
told when something changes; Datastar pages listen with `live::stream`, and
rpc functions returning `live::Watch<T>` become typed subscriptions in the
generated client. Start with Hubs, then choose Live Datastar pages for HTML
patches or Typed subscriptions for JSON values.

- [Hubs](#hubs)
- [Live Datastar pages](#live-datastar-pages)
- [Shared and per-tab views](#shared-and-per-tab-views)
- [Typed subscriptions](#typed-subscriptions)
- [Connections and shutdown](#connections-and-shutdown)
- [Limitations](#limitations)

## Hubs

```ard
use dope/live

let changes = live::Hub::new()
```

- `hub.publish()` wakes every subscriber and increments `hub.revision()`.
  Bursts of publishes coalesce into one wake-up per subscriber, and a slow
  subscriber never blocks the publisher.
- A hub carries no data. Subscribers re-read the state they show when woken.
- Copies of a hub share its subscribers, so it can be stored in a struct or
  passed around.
- `hub.size()` is the number of open subscriptions.

Keep the hub next to the state it describes, usually in an rpc module, and
publish after every change. Then every change reaches every view, whether it
came through a Datastar route or the RPC client:

```ard
// rpc/todos.ard
let changes = live::Hub::new()

fn remove(id: Int) {
  lock.Lock()
  defer lock.Unlock()
  store.delete(id)
  changes.publish()
}
```

## Live Datastar pages

`live::stream(request, response, hub, render)` keeps a Datastar event stream
open. It calls `render` on connect and on each wake-up, and sends a keepalive
every 15 seconds. `render` returns false when the client is gone, which the
`ds::patch_*` functions report:

```ard
// pages.ard
app.get("/todos/live", fn(request: dram::Request, response: &mut dram::Response) {
  live::stream(request, response, todos::changes, fn(events) {
    ds::patch_elements(events, stats(todos::stats()))
  })
})
```

The page opens the stream when it loads:

```ard
h::main(attrs: [ds::init(ds::get("/todos/live"))], children: [stats(todos::stats())])
```

The stream ends when the tab closes or the server shuts down, and Datastar
reconnects.

## Shared and per-tab views

What `render` sends goes to every open page. That suits views every tab shows
the same way, such as totals. A view that depends on the tab's own state,
such as a list filtered by the tab's search box, can't be rendered by the
stream: it doesn't know the tab's signals.

For those, send the hub's revision as a signal and let each tab re-fetch its
own view when it changes:

```ard
app.get("/todos/live", fn(request: dram::Request, response: &mut dram::Response) {
  live::stream(request, response, todos::changes, fn(events) {
    let sent = ds::patch_elements(events, stats(todos::stats()))
    sent and ds::patch_signals(events, ["_rev": todos::changes.revision()])
  })
})

// The page: shared stats from the stream, and its own filtered list,
// re-fetched with its signals whenever $_rev changes.
h::main(attrs: [
  ds::init(ds::get("/todos/live")),
  ds::effect("$_rev && {ds::get("/search")}"),
], children: [stats(todos::stats())])
```

## Typed subscriptions

An rpc function returning `live::Watch<T>` is a subscription in the
generated client instead of a one-shot call. `live::watch(hub, compute)` runs
`compute` on connect and when `hub` wakes the subscriber:

```ard
// rpc/todos.ard
fn watch_search(query: Str?) live::Watch<[Todo]> {
  live::watch(changes, fn() {
    search(query)
  })
}
```

```ts
// gen/client/rpc.d.ts
watch_search(args: { query?: string | null } | undefined, onValue: (value: Todos.Todo[]) => void,
             options?: WatchOptions): Unsubscribe;
```

```js
const stop = todos.watch_search({ query: "milk" }, renderList, {
  onError: (error) => console.error(error.status, error.message),
});
// later
stop();
```

- When every parameter is optional, or there are none, `args` may be
  `undefined`: `todos.watch_search(undefined, renderList)`. It can't be left
  out, since `onValue` follows it.
- The subscription is `GET /_rpc/<module>.<function>?args=<JSON>`, opened
  with `EventSource`, which reconnects after network drops. The server sends
  the current value on every (re)connect, and a fresh one after a publish
  that changed it. When `compute` returns what the stream last sent (compared
  as encoded JSON), nothing is sent, so a hub shared by unrelated changes
  can wake subscribers without sending duplicate values.
- **Arguments are in the URL**, where reverse proxies, CDNs, and access
  logs record them. Don't pass secrets such as tokens or passwords as watch
  arguments. (dope's own request log leaves the query string out.)
- **No headers.** `EventSource` can't send request headers, so
  `configure({ headers })` and per-call headers don't apply to
  subscriptions. It does send cookies: authenticate subscriptions with a
  cookie session, and read the user from the injected `dram::Request` (see
  [authentication](security-auth.md#authentication)). An app that
  authenticates only by header can't authorize subscriptions per user.
- Arguments are checked like any procedure's
  ([bad input](rpc.md#bad-input)). A rejected subscription calls `onError`
  with the server's 400 instead of retrying.
- If the value can't be encoded as JSON, `onError` is called with status 500.
- A watch must not change state. Subscriptions are plain GETs, without the
  JSON content-type guard that POST procedures have, so any page can open
  one.
- A page on another origin can read a subscription only if the app allows
  that origin with `app.cors(...)`. With `configure({ baseUrl, credentials:
  "include" })`, the client opens the `EventSource` with `withCredentials`, so
  it sends cookies; see [calling from another origin](rpc.md#calling-from-another-origin).

## Connections and shutdown

Each open stream or subscription holds one connection and one subscription
on the hub until the client leaves. When the server shuts down, streams end
so clients reconnect, to the new process during a rolling deploy; see
[production](production.md#graceful-shutdown).

Behind a reverse proxy, make sure it doesn't buffer `text/event-stream`
responses or close idle connections sooner than the 15-second keepalive.

## Limitations

- A hub broadcasts within one process. Several instances of an app behind a
  load balancer don't see each other's publishes.
- Subscribers recompute after a publish; values in between are skipped
  during a burst. A connected stream sends the latest computed value if it
  differs from the last value sent.
