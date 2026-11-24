// Strict RPC argument decoding: exact status codes and messages over HTTP,
// and how the generated client surfaces them (RpcError.path, subscriptions).
import net from "node:net";
import { chromium } from "playwright";
const R = process.env.DOPE_URL ?? "http://127.0.0.1:8091";
const check = (label, ok, detail = "") => {
  console.log((ok ? "PASS " : "FAIL ") + label + (ok || !detail ? "" : `\n     ${detail}`));
  if (!ok) process.exitCode = 1;
};

const post = async (route, body) => {
  const response = await fetch(`${R}/_rpc/${route}`, { method: "POST", headers: { "content-type": "application/json" }, body });
  return { status: response.status, body: await response.json() };
};
const get = async (route, args) => {
  const query = args === undefined ? "" : "?args=" + encodeURIComponent(args);
  const response = await fetch(`${R}/_rpc/${route}${query}`);
  if (response.headers.get("content-type")?.startsWith("text/event-stream")) {
    await response.body?.cancel();
    return { status: response.status, body: "stream" };
  }
  return { status: response.status, body: await response.json() };
};
// Ids depend on what the server has seen before; compare without them.
const withoutIds = (body) =>
  body?.ok === undefined ? body : { ok: JSON.parse(JSON.stringify(body.ok, (key, value) => (key === "id" ? undefined : value))) };
const expect = (label, got, status, body) => {
  const want = JSON.stringify(withoutIds(body));
  const actual = JSON.stringify(withoutIds(got.body));
  check(`${label} -> ${status}`, got.status === status && actual === want, `got ${got.status} ${actual}, want ${status} ${want}`);
};
const rejected = (error, path) => (path === undefined ? { error } : { error, path });

// Start from an empty store.
for (const todo of (await post("todos.list", "")).body.ok) await post("todos.remove", JSON.stringify({ id: todo.id }));

const ENUM = "expected Priority (0, 1 or 2)";
const cases = [
  // unknown arguments and fields are dropped; field names are case-sensitive
  ["field names are case-sensitive", "todos.add", `{"todo":{"Title":"a","priority":1}}`, 400, rejected("todo.title: missing field", "todo.title")],
  // wrong types
  ["wrong type, top level", "todos.toggle", `{"id":"x"}`, 400, rejected("id: expected Int, got string", "id")],
  ["non-integer Int", "todos.toggle", `{"id":1.5}`, 400, rejected("id: expected Int, got 1.5", "id")],
  ["wrong type, optional argument", "todos.search", `{"query":5}`, 400, rejected("query: expected Str, got number", "query")],
  ["wrong type, nested", "todos.add", `{"todo":{"title":5,"priority":1}}`, 400, rejected("todo.title: expected Str, got number", "todo.title")],
  ["wrong type, nested optional", "todos.add", `{"todo":{"title":"a","priority":1,"note":3}}`, 400, rejected("todo.note: expected Str, got number", "todo.note")],
  ["struct expected", "todos.add", `{"todo":"x"}`, 400, rejected("todo: expected NewTodo, got string", "todo")],
  ["list expected", "todos.add_many", `{"todos":{}}`, 400, rejected("todos: expected [NewTodo], got object", "todos")],
  ["wrong type inside a list", "todos.add_many", `{"todos":[{"title":"a","priority":1},{"title":"b","priority":"high"}]}`, 400,
    rejected(`todos[1].priority: ${ENUM}, got string`, "todos[1].priority")],
  // enums
  ["enum as a string", "todos.add", `{"todo":{"title":"a","priority":"high"}}`, 400, rejected(`todo.priority: ${ENUM}, got string`, "todo.priority")],
  ["enum out of range", "todos.add", `{"todo":{"title":"a","priority":7}}`, 400, rejected(`todo.priority: ${ENUM}, got 7`, "todo.priority")],
  ["negative enum", "todos.add", `{"todo":{"title":"a","priority":-1}}`, 400, rejected(`todo.priority: ${ENUM}, got -1`, "todo.priority")],
  // missing, null, duplicate
  ["missing argument", "todos.toggle", `{}`, 400, rejected("missing argument: id", "id")],
  ["empty body", "todos.toggle", ``, 400, rejected("missing argument: id", "id")],
  ["null argument", "todos.add", `{"todo":null}`, 400, rejected("missing argument: todo", "todo")],
  ["missing nested field", "todos.add", `{"todo":{"title":"a"}}`, 400, rejected("todo.priority: missing field", "todo.priority")],
  ["null nested field", "todos.add", `{"todo":{"title":null,"priority":1}}`, 400, rejected("todo.title: expected Str, got null", "todo.title")],
  ["duplicate argument", "todos.toggle", `{"id":1,"id":2}`, 400, rejected("duplicate argument: id", "id")],
  // malformed bodies
  ["malformed JSON", "todos.toggle", `{bad`, 400, rejected("malformed JSON: invalid character 'b' looking for beginning of object key string")],
  ["trailing data", "todos.toggle", `{"id":1} x`, 400, rejected("malformed JSON: invalid character 'x' after top-level value")],
  ["not an object", "todos.toggle", `[1]`, 400, rejected("expected an object of named arguments, got array")],
  // still accepted
  ["optional fields may be omitted or null", "todos.add", `{"todo":{"title":"Milk","priority":2,"note":null}}`, 200,
    { ok: { done: false, priority: 2, title: "Milk" } }],
  ["unknown argument dropped", "todos.toggle", `{"id":999,"extra":{"any":[1]}}`, 200, { err: { id: 999 } }],
  ["an argument the server does not take yet is dropped", "todos.search", `{"query":"no such todo","limit":5}`, 200, { ok: [] }],
  ["unknown fields dropped, a differently-cased one too", "todos.add", `{"todo":{"title":"Bread","priority":1,"bogus":2,"Title":5,"TITLE":"x"}}`, 200,
    { ok: { done: false, priority: 1, title: "Bread" } }],
  ["domain errors stay typed", "todos.add", `{"todo":{"title":" ","priority":0}}`, 200, { err: { field: "title", message: "title is required" } }],
  ["domain errors stay typed (not found)", "todos.toggle", `{"id":999}`, 200, { err: { id: 999 } }],
  ["list arguments, unknown fields in items dropped", "todos.add_many", `{"todos":[{"title":"Eggs","priority":0,"x":0}]}`, 200,
    { ok: [{ done: false, priority: 0, title: "Eggs" }] }],
  ["no-argument procedures accept an empty body", "todos.stats", ``, 200, { ok: { by_priority: { high: 1, low: 1, normal: 1 }, open: 3, total: 3 } }],
  ["no-argument procedures drop arguments", "todos.list", `{"x":1}`, 200, { ok: [
    { done: false, priority: 2, title: "Milk" }, { done: false, priority: 1, title: "Bread" }, { done: false, priority: 0, title: "Eggs" }] }],
  ["malformed JSON to a procedure without parameters", "todos.list", `{x`, 400, rejected("malformed JSON: invalid character 'x' looking for beginning of object key string")],
];
for (const [label, route, body, status, want] of cases) expect(label, await post(route, body), status, want);

// CSRF guard: POST procedures take only JSON. A cross-site <form> can send a
// JSON-shaped body, but only as text/plain, form-urlencoded or multipart.
const NOT_JSON = rejected("RPC calls must have Content-Type: application/json");
const postAs = async (contentType, body = `{"id":999}`) => {
  const headers = contentType === undefined ? {} : { "content-type": contentType };
  // A Blob without a type keeps fetch from adding text/plain.
  const response = await fetch(`${R}/_rpc/todos.toggle`, { method: "POST", headers, body: new Blob([body]) });
  return { status: response.status, body: await response.json() };
};
for (const type of ["text/plain", "text/plain;charset=UTF-8", "application/x-www-form-urlencoded", "multipart/form-data; boundary=x", "application/json-patch+json", "application/jsonx"]) {
  expect(`Content-Type ${type} refused`, await postAs(type), 415, NOT_JSON);
}
expect("missing Content-Type refused", await postAs(undefined), 415, NOT_JSON);
expect("refused before decoding", await postAs("text/plain", "{bad"), 415, NOT_JSON);
// Two Content-Type headers (fetch would merge them): refused even when one is JSON.
const twoTypes = await new Promise((resolve, reject) => {
  const { hostname, port } = new URL(R);
  const socket = net.connect(Number(port || 80), hostname, () => {
    // write, not end: a half-closed connection cancels the request under dope dev.
    socket.write("POST /_rpc/todos.toggle HTTP/1.1\r\nHost: x\r\nConnection: close\r\n" +
      "Content-Type: application/json\r\nContent-Type: text/plain\r\nContent-Length: 10\r\n\r\n{\"id\":999}");
  });
  let raw = "";
  socket.on("data", (chunk) => (raw += chunk)).on("end", () => resolve(raw)).on("error", reject);
});
check("two Content-Type headers refused -> 415", twoTypes.startsWith("HTTP/1.1 415"), twoTypes.split("\r\n")[0]);
for (const type of ["application/json", "application/json; charset=utf-8", "Application/JSON;Charset=UTF-8"]) {
  expect(`Content-Type ${type} accepted`, await postAs(type), 200, { err: { id: 999 } });
}
// Datastar actions that change state require its request header.
for (const [method, path] of [["POST", "/todos"], ["POST", "/todos/999/toggle"], ["DELETE", "/todos/999"]]) {
  const response = await fetch(R + path, { method, headers: { "content-type": "application/json" }, body: "{}" });
  check(`${method} ${path} without Datastar-Request -> 403`, response.status === 403, `got ${response.status}`);
}

// Subscriptions read their arguments from the `args` query parameter.
expect("subscription: wrong type", await get("todos.watch_search", `{"query":5}`), 400, rejected("query: expected Str, got number", "query"));
expect("subscription: unknown argument dropped", await get("todos.watch_search", `{"q":"x"}`), 200, "stream");
expect("subscription: malformed args", await get("todos.watch_search", `{`), 400, rejected("malformed JSON: unexpected end of JSON input"));
expect("subscription: no args", await get("todos.watch_search"), 200, "stream");

// The generated client: RpcError carries status and path, including for
// subscriptions, whose 400 EventSource hides.
const browser = await chromium.launch();
try {
  const page = await browser.newPage();
  await page.goto(R + "/spa/");
  const result = await page.evaluate(async () => {
    const { todos, RpcError } = await import("/_dope/rpc.js");
    const caught = async (promise) => {
      try {
        await promise;
        return "resolved";
      } catch (e) {
        return { rpc: e instanceof RpcError, status: e.status, message: e.message, path: e.path ?? null };
      }
    };
    const watchError = (args) =>
      new Promise((resolve) => {
        const stop = todos.watch_search(args, () => {}, {
          onError: (e) => {
            stop();
            resolve({ rpc: e instanceof RpcError, status: e.status, message: e.message, path: e.path ?? null });
          },
        });
      });
    // Stopping a refused subscription before its refusal is known silences it.
    const silenced = await new Promise((resolve) => {
      let called = false;
      const stop = todos.watch_search({ query: 5 }, () => {}, { onError: () => (called = true) });
      setTimeout(stop, 0);
      setTimeout(() => resolve(!called), 1500);
    });
    return {
      call: await caught(todos.add({ todo: { title: "x", priority: 7 } })),
      watch: await watchError({ query: 5 }),
      silenced,
    };
  });
  const same = (a, b) => JSON.stringify(a) === JSON.stringify(b);
  const call = { rpc: true, status: 400, message: `todo.priority: ${ENUM}, got 7`, path: "todo.priority" };
  check("client: RpcError with status and path", same(result.call, call), JSON.stringify(result.call));
  const watch = { rpc: true, status: 400, message: "query: expected Str, got number", path: "query" };
  check("client: subscription onError gets the 400 message and path", same(result.watch, watch), JSON.stringify(result.watch));
  check("client: no onError after unsubscribing", result.silenced);
} finally {
  await browser.close();
}
