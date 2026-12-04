// Cross-origin RPC through Dram's CORS: a built binary started with
// TODOS_CORS_ORIGIN allows one other origin, with credentials. A page there
// uses the generated client with configure({ baseUrl, credentials:
// "include" }) to call procedures (preflight, then the call) and subscribe,
// sending cookies, and with configure({ headers }) to send headers with
// calls. A page on an origin that isn't allowed fails.
//
// The pages are served by this script on two more ports of 127.0.0.1, so
// they are cross-origin but same-site, and a SameSite=Lax cookie is sent.
//
//   dope build examples/todos --out /tmp/todos
//   cd /path/with/playwright
//   DOPE_BIN=/tmp/todos DOPE_PORT=8185 bun $DOPE/examples/todos/e2e/cors.mjs
//
// The page origins use the next two ports (8186 and 8187 by default).
import { spawn } from "node:child_process";
import http from "node:http";
import { chromium } from "playwright";

const BIN = process.env.DOPE_BIN;
const PORT = Number(process.env.DOPE_PORT ?? 8185);
if (!BIN) throw new Error("set DOPE_BIN to a binary built with `dope build`");
const API = `http://127.0.0.1:${PORT}`;
const ALLOWED = `http://127.0.0.1:${PORT + 1}`;
const OTHER = `http://127.0.0.1:${PORT + 2}`;
const check = (label, ok, detail = "") => {
  console.log((ok ? "PASS " : "FAIL ") + label + (ok || !detail ? "" : `  (${detail})`));
  if (!ok) process.exitCode = 1;
};
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

const request = (path, { method = "GET", headers = {}, body } = {}) =>
  new Promise((resolve, reject) => {
    const req = http.request(API + path, { method, headers }, (res) => {
      const chunks = [];
      res.on("data", (c) => chunks.push(c));
      res.on("end", () => resolve({ status: res.statusCode, headers: res.headers, body: Buffer.concat(chunks).toString() }));
    });
    req.on("error", reject);
    req.end(body);
  });

const app = spawn(BIN, [], {
  env: { ...process.env, HOST: "127.0.0.1", PORT: String(PORT), DOPE_LOG: "json", TODOS_CORS_ORIGIN: ALLOWED },
  stdio: ["ignore", "pipe", "pipe"],
});
let output = "";
app.stdout.on("data", (d) => (output += d));
app.stderr.on("data", (d) => (output += d));
// What the server answered, from its request log: [{ method, path, status }].
const served = (since = 0) =>
  output
    .slice(since)
    .split("\n")
    .flatMap((line) => {
      try {
        const entry = JSON.parse(line);
        return entry.method ? [{ method: entry.method, path: entry.path, status: entry.status }] : [];
      } catch {
        return [];
      }
    });
// Waits until the log since `since` satisfies ok, then returns it.
async function servedUntil(since, ok) {
  for (let i = 0; i < 100 && !ok(served(since)); i++) await sleep(50);
  return served(since);
}
let exited = false;
app.on("exit", () => (exited = true));

let browser;
const pageServers = [];
try {
  for (let i = 0; ; i++) {
    try {
      if ((await request("/_dope/health")).status === 200) break;
    } catch {}
    if (exited || i === 100) throw new Error("app did not start:\n" + output);
    await sleep(50);
  }

  // Each page origin serves an empty page and a copy of the generated
  // client, as an app on another origin would bundle it.
  const client = (await request("/_dope/rpc.js")).body;
  for (const origin of [ALLOWED, OTHER]) {
    const server = http.createServer((req, res) => {
      if (req.url === "/rpc.js") {
        res.writeHead(200, { "content-type": "text/javascript" }).end(client);
      } else {
        res.writeHead(200, { "content-type": "text/html" }).end("<!doctype html><title>other origin</title>");
      }
    });
    pageServers.push(server);
    await new Promise((resolve, reject) => {
      server.once("error", reject);
      server.listen(Number(new URL(origin).port), "127.0.0.1", resolve);
    });
  }

  // --- raw requests ------------------------------------------------------------
  const preflight = (origin) =>
    request("/_rpc/todos.list", {
      method: "OPTIONS",
      headers: { Origin: origin, "Access-Control-Request-Method": "POST", "Access-Control-Request-Headers": "content-type" },
    });
  let res = await preflight(ALLOWED);
  check(
    "preflight from the allowed origin: 204 with credentials",
    res.status === 204 &&
      res.headers["access-control-allow-origin"] === ALLOWED &&
      res.headers["access-control-allow-credentials"] === "true" &&
      /content-type/i.test(res.headers["access-control-allow-headers"] ?? ""),
    JSON.stringify([res.status, res.headers]),
  );
  res = await preflight(OTHER);
  check("preflight from another origin: 403, no CORS headers", res.status === 403 && !res.headers["access-control-allow-origin"], res.status);

  // A credentialed CORS origin is trusted by Dram's cross-origin check;
  // others still get its 403.
  const post = (origin) =>
    request("/_rpc/todos.list", {
      method: "POST",
      headers: { Origin: origin, "Sec-Fetch-Site": "same-site", "Content-Type": "application/json" },
      body: "{}",
    });
  res = await post(ALLOWED);
  check("cross-origin POST from the allowed origin passes", res.status === 200 && res.headers["access-control-allow-origin"] === ALLOWED, res.status);
  res = await post(OTHER);
  check("cross-origin POST from another origin: 403", res.status === 403 && !res.headers["access-control-allow-origin"], res.status);
  res = await request("/_dope/health");
  check("responses vary on Origin", /origin/i.test(res.headers.vary ?? ""), res.headers.vary);

  // --- the generated client in Chromium --------------------------------------
  browser = await chromium.launch();
  const context = await browser.newContext();
  // Cookies ignore ports, so this one belongs to the API's host too.
  await context.addCookies([{ name: "session", value: "e2e", domain: "127.0.0.1", path: "/", sameSite: "Lax" }]);

  // The browser's own view of each request to the API, with the headers it
  // sent (including Cookie). Preflights aren't page requests; the server's
  // log shows them.
  const open = async (origin) => {
    const page = await context.newPage();
    const seen = [];
    page.on("request", (req) => {
      if (req.url().startsWith(API)) {
        seen.push({ method: req.method(), path: new URL(req.url()).pathname, headers: req.allHeaders().catch(() => ({})) });
      }
    });
    await page.goto(origin + "/");
    return { page, seen };
  };
  const sent = async (seen, method, path) =>
    Promise.all(seen.filter((r) => r.method === method && r.path === path).map(async (r) => (await r.headers).cookie ?? null));

  // Allowed origin: calls with and without credentials, then a subscription.
  const { page, seen } = await open(ALLOWED);
  const logStart = output.length;
  const calls = await page.evaluate(async (api) => {
    const { configure, todos } = await import("/rpc.js");
    configure({ baseUrl: api + "/_rpc" });
    const plain = await todos.list();
    configure({ credentials: "include" });
    const added = await todos.add({ todo: { title: "from another origin", priority: 1 } });
    return { plain: Array.isArray(plain), added: added.ok?.title };
  }, API);
  check("calls from the allowed origin succeed", calls.plain && calls.added === "from another origin", JSON.stringify(calls));
  const imported = await page.evaluate(async (api) => typeof (await import(api + "/_dope/rpc.js")).configure, API);
  check("the allowed origin can import the client from the app", imported === "function", imported);

  const expected = JSON.stringify([
    { method: "OPTIONS", path: "/_rpc/todos.list", status: 204 },
    { method: "POST", path: "/_rpc/todos.list", status: 200 },
    { method: "OPTIONS", path: "/_rpc/todos.add", status: 204 },
    { method: "POST", path: "/_rpc/todos.add", status: 200 },
  ]);
  const rpcLog = (log) => JSON.stringify(log.filter((r) => r.path.startsWith("/_rpc/")));
  let log = await servedUntil(logStart, (log) => rpcLog(log) === expected);
  check("each call is preflighted: OPTIONS 204, then POST 200", rpcLog(log) === expected, JSON.stringify(log));
  const listCookies = await sent(seen, "POST", "/_rpc/todos.list");
  const addCookies = await sent(seen, "POST", "/_rpc/todos.add");
  check("without credentials, no cookie is sent", listCookies.length === 1 && listCookies[0] === null, JSON.stringify(listCookies));
  check("with credentials: 'include', the cookie is sent", addCookies.length === 1 && addCookies[0] === "session=e2e", JSON.stringify(addCookies));

  const values = await page.evaluate(async (api) => {
    const { configure, todos } = await import("/rpc.js");
    configure({ baseUrl: api + "/_rpc", credentials: "include" });
    const values = [];
    let failure;
    const stop = todos.watch_stats({}, (value) => values.push(value.total), { onError: (e) => (failure = e.status) });
    const until = async (ok) => {
      for (let i = 0; i < 100 && !ok(); i++) await new Promise((r) => setTimeout(r, 50));
    };
    await until(() => values.length >= 1);
    await todos.add({ todo: { title: "another", priority: 0 } });
    await until(() => values.length >= 2);
    stop();
    return { values, failure };
  }, API);
  check(
    "watch() from the allowed origin gets the current value and updates",
    values.values.length >= 2 && values.values.at(-1) === values.values[0] + 1 && values.failure === undefined,
    JSON.stringify(values),
  );
  const streamCookies = await sent(seen, "GET", "/_rpc/todos.watch_stats");
  check("the subscription sent the cookie", streamCookies.length >= 1 && streamCookies.every((c) => c === "session=e2e"), JSON.stringify(streamCookies));
  log = served(logStart);
  check("the subscription was a GET without a preflight", !log.some((r) => r.method === "OPTIONS" && r.path === "/_rpc/todos.watch_stats"), JSON.stringify(log));

  // configure({ headers }) across origins: the preflight allows the
  // requested headers, a call's own headers win, and subscriptions get none.
  const headersStart = output.length;
  const headed = await page.evaluate(async (api) => {
    const { configure, todos } = await import("/rpc.js");
    let token = 0;
    configure({ baseUrl: api + "/_rpc", credentials: "include", headers: async () => ({ Authorization: `Bearer e2e-${++token}`, "X-Client": "configured" }) });
    const first = await todos.stats();
    const second = await todos.stats({}, { headers: { "x-client": "per-call" } });
    const value = await new Promise((resolve) => {
      const stop = todos.watch_stats({}, (value) => {
        stop();
        resolve(value.total);
      });
    });
    configure({ headers: undefined });
    return { first: first.total, second: second.total, value };
  }, API);
  check("calls with configured headers succeed across origins", typeof headed.first === "number" && typeof headed.second === "number", JSON.stringify(headed));
  const statsHeaders = await Promise.all(seen.filter((r) => r.method === "POST" && r.path === "/_rpc/todos.stats").map((r) => r.headers));
  check(
    "configured headers are sent, from the function each call, and a call's own win",
    statsHeaders.length === 2 &&
      statsHeaders[0].authorization === "Bearer e2e-1" && statsHeaders[0]["x-client"] === "configured" &&
      statsHeaders[1].authorization === "Bearer e2e-2" && statsHeaders[1]["x-client"] === "per-call",
    JSON.stringify(statsHeaders),
  );
  log = await servedUntil(headersStart, (log) => log.some((r) => r.method === "POST" && r.path === "/_rpc/todos.stats"));
  check("those calls were preflighted and allowed", log.some((r) => r.method === "OPTIONS" && r.path === "/_rpc/todos.stats" && r.status === 204), JSON.stringify(log));
  const streamHeaders = await Promise.all(seen.filter((r) => r.method === "GET" && r.path === "/_rpc/todos.watch_stats").map((r) => r.headers));
  check("subscriptions don't send configured headers", streamHeaders.length >= 2 && streamHeaders.every((h) => !h.authorization && !h["x-client"]), JSON.stringify(streamHeaders.map((h) => Object.keys(h))));
  await page.close();

  // Another origin: the preflight is refused, so calls and subscriptions fail.
  const other = await open(OTHER);
  const otherStart = output.length;
  const refused = await other.page.evaluate(async (api) => {
    const { configure, todos, RpcError } = await import("/rpc.js");
    configure({ baseUrl: api + "/_rpc", credentials: "include" });
    let call;
    try {
      await todos.list();
      call = "succeeded";
    } catch (e) {
      call = e instanceof RpcError ? e.status : String(e);
    }
    const watch = await new Promise((resolve) => {
      const stop = todos.watch_stats({}, () => resolve("value"), {
        onError: (e) => {
          stop();
          resolve(e.status);
        },
      });
      setTimeout(() => resolve("timeout"), 5000);
    });
    return { call, watch };
  }, API);
  const otherImport = await other.page.evaluate((api) => import(api + "/_dope/rpc.js").then(() => "imported", () => "blocked"), API);
  check("another origin can't import the client from the app", otherImport === "blocked", otherImport);
  check("a call from another origin fails (RpcError, status 0)", refused.call === 0, JSON.stringify(refused));
  check("a subscription from another origin fails (onError, status 0)", refused.watch === 0, JSON.stringify(refused));
  const refusedPreflight = (log) => log.some((r) => r.method === "OPTIONS" && r.path === "/_rpc/todos.list" && r.status === 403);
  log = await servedUntil(otherStart, refusedPreflight);
  check(
    "its preflight got 403 and the call never ran",
    refusedPreflight(log) && !log.some((r) => r.method === "POST"),
    JSON.stringify(log),
  );
} finally {
  await browser?.close();
  await Promise.all(pageServers.map((server) => new Promise((resolve) => server.close(resolve))));
  if (!exited) {
    const gone = new Promise((resolve) => app.once("exit", resolve));
    app.kill("SIGTERM");
    if (!(await Promise.race([gone.then(() => true), sleep(5000).then(() => false)]))) app.kill("SIGKILL");
  }
}
