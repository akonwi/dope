# Getting started

Build an in-memory scorekeeper. You will call an Ard procedure from the
browser, render the score on the server, and keep two tabs in sync before
building a standalone binary. Read [Concepts](concepts.md) first if you
want to see how the two browser interfaces share one server.

## Before you begin

[Install the dope CLI](cli.md#install) and the Ard toolchain it requires.
You also need Git and access to GitHub so `dope new` can fetch dope and Dram.
The browser does not need a frontend bundler for this app.

## 1. Create the app

```sh
dope new scorecard
cd scorecard
dope dev
```

Open `http://localhost:3000`. The scaffold shows a counter with Datastar and
RPC controls. Leave `dope dev` running while you edit the app: it regenerates
the client, rebuilds the server, and reloads the browser. A failed build shows
its diagnostics in the browser until you fix the source.

Keep `main.ard` unchanged. It registers the page routes, the generated RPC
routes, and the files in `public/` before starting the server.

## 2. Define and call a procedure

Replace `rpc/counter.ard` with the score and two functions. Keep the file
name: it supplies the `counter` part of the [procedure name](rpc.md#procedures).

```ard
use go:sync

let lock = &mut sync::Mutex{}
mut score = 0

fn current() Int {
  lock.Lock()
  defer lock.Unlock()
  score
}

fn add(points: Int) Int {
  lock.Lock()
  defer lock.Unlock()
  score =+ points
  score
}
```

Requests can run concurrently, so hold the same lock while reading or
changing the score. `add` applies the change before it returns the new value.

Replace `pages.ard` with a read-only page for now. You are replacing both
files because the scaffold's old page calls procedures you just removed.
Delete `public/app.js`: the new page does not load it, and it still calls
the old procedures.

```ard
use dope
use dope/html as h
use dram
use scorecard/rpc/counter

fn register(app: &mut dram::App) {
  app.get("/", fn(request: dram::Request, response: &mut dram::Response) {
    dope::page(response, h::document("Scorecard", body: [h::h1(text: "Score: {counter::current()}")]))
  })
}
```

After the browser reloads and shows `Score: 0`, call `add` from another
terminal. The JSON field name matches the Ard parameter name:

```sh
curl -fsS http://localhost:3000/_rpc/counter.add \
  -H 'Content-Type: application/json' -d '{"points": 2}'
```

The response is `{"ok":2}`. Refresh the page and check that it shows `Score: 2`.

The [generated browser client](rpc.md#calling-from-the-browser) exposes the
same procedure. Run this in the browser console on the scorecard page:

```js
const { counter } = await import("/_dope/rpc.js");
console.log(await counter.add({ points: 3 }));
```

The console prints `5`. The client unwraps the `ok` response. If you write
this call in `public/` as a JavaScript module, the scaffold's `tsconfig.json`
maps the import URL to `gen/client/rpc.d.ts`: with `// @ts-check`, your editor
or `tsc -p .` checks that `points` is a number and the result is a
`Promise<number>`. Only retry an `add` call if you know it did not apply;
a lost response does not undo the change.

## 3. Patch the page with Datastar

Replace `pages.ard` again. The button sends a POST, and the route calls
`counter::add` directly. The route replies with a fragment whose `id` matches
the score already in the document.

```ard
use dope
use dope/datastar as ds
use dope/html as h
use dram
use scorecard/rpc/counter

fn register(app: &mut dram::App) {
  ds::mount(app)
  app.get("/", fn(request: dram::Request, response: &mut dram::Response) {
    dope::page(response, page())
  })
  app.post("/points", fn(request: dram::Request, response: &mut dram::Response) {
    if ds::require_datastar(request, response) {
      ds::respond(response, score(counter::add(1)))
    }
  })
}

fn page() h::Html {
  h::document(
    "Scorecard",
    head: [ds::client()],
    body: [h::main(children: [
      h::h1(text: "Scorecard"),
      score(counter::current()),
      h::button(type_: "button", text: "Add a point", attrs: [ds::on("click", ds::post("/points"))]),
    ])],
  )
}

fn score(value: Int) h::Html {
  h::p(id: "score", text: "Score: {value}")
}
```

`ds::mount` serves the script that `ds::client` loads. The route checks
[`ds::require_datastar`](api.md#requests-and-responses) before it changes the
score, so a form without the Datastar request header cannot trigger the write.

After the rebuild, the score starts at zero because the process was replaced.
Click **Add a point**. The score in this tab changes to `1` without a reload.

## 4. Keep two tabs in sync

Create a [hub](api.md#hubs-and-subscriptions) next to the score in
`rpc/counter.ard`. Add `use dope/live` to the imports, add `changes` at the
module level, and replace `add` with this version:

```ard
let changes = live::Hub::new()

fn add(points: Int) Int {
  lock.Lock()
  defer lock.Unlock()
  score =+ points
  changes.publish()
  score
}
```

Both the procedure and the Datastar route now notify the hub because both
call `add`. The hub announces that the score changed; it does not carry the
score itself.

In `pages.ard`, add `use dope/live`. Inside `register`, add the GET route
below and replace the POST route with the one shown. The POST no longer
sends a patch because the stream patches the score in every open tab.

```ard
  app.get("/live", fn(request: dram::Request, response: &mut dram::Response) {
    live::stream(request, response, counter::changes, fn(events) {
      ds::patch_elements(events, score(counter::current()))
    })
  })
  app.post("/points", fn(request: dram::Request, response: &mut dram::Response) {
    if ds::require_datastar(request, response) {
      let _ = counter::add(1)
      ds::respond_nothing(response)
    }
  })
```

In `page`, change `h::main(children: [` to
`h::main(attrs: [ds::init(ds::get("/live"))], children: [`. This opens the
stream when the page loads. The stream sends the current score on connect,
then reads it again whenever the hub wakes it.

Open the page in two tabs. Click **Add a point** in one tab. Both show
`Score: 1`. Repeat the `curl` call from step 2: both show `Score: 3`. For a
browser client that needs the value rather than HTML, see
[typed subscriptions](live.md#typed-subscriptions).

## 5. Build and run the binary

Stop `dope dev` with Ctrl+C. From the app directory, build and run the server
on loopback:

```sh
dope build
HOST=127.0.0.1 PORT=3000 ./scorecard
```

Refresh both tabs at `http://localhost:3000` and click **Add a point** again.
Both scores change to `1`. The binary serves the page and the Datastar script
without the dev server. Stop it with Ctrl+C. Starting it again resets the
score because the app stores it only in memory.
