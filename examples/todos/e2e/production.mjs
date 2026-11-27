// Production behaviour of a built binary (`dope build`), run directly with no
// dev proxy: content-hash ETags and 304s, gzip, HEAD, health, bind address,
// request logs, and graceful shutdown with open live streams.
//
//   dope build examples/todos --out /tmp/todos
//   DOPE_BIN=/tmp/todos DOPE_PORT=8184 bun examples/todos/e2e/production.mjs
import { spawn } from "node:child_process";
import http from "node:http";
import os from "node:os";
import { gunzipSync } from "node:zlib";

const BIN = process.env.DOPE_BIN;
const PORT = Number(process.env.DOPE_PORT ?? 8184);
if (!BIN) throw new Error("set DOPE_BIN to a binary built with `dope build`");
const R = `http://127.0.0.1:${PORT}`;
const check = (label, ok, detail = "") => {
  console.log((ok ? "PASS " : "FAIL ") + label + (ok || !detail ? "" : `  (${detail})`));
  if (!ok) process.exitCode = 1;
};
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

// Raw requests: no automatic decompression, full control of headers.
const request = (path, { method = "GET", headers = {}, base = R } = {}) =>
  new Promise((resolve, reject) => {
    const req = http.request(base + path, { method, headers }, (res) => {
      const chunks = [];
      res.on("data", (c) => chunks.push(c));
      res.on("end", () => resolve({ status: res.statusCode, headers: res.headers, body: Buffer.concat(chunks) }));
    });
    req.on("error", reject);
    req.end();
  });

function start(env = {}) {
  const child = spawn(BIN, [], { env: { ...process.env, PORT: String(PORT), ...env }, stdio: ["ignore", "pipe", "pipe"] });
  const app = { child, output: "", exited: null };
  child.stdout.on("data", (d) => (app.output += d));
  child.stderr.on("data", (d) => (app.output += d));
  app.exit = new Promise((resolve) => child.on("exit", (code, signal) => resolve((app.exited = { code, signal }))));
  return app;
}
async function ready(app) {
  for (let i = 0; i < 100; i++) {
    try { if ((await request("/_dope/health")).status === 200) return true; } catch {}
    if (app.exited) break;
    await sleep(50);
  }
  throw new Error("app did not start:\n" + app.output);
}
async function stop(app) {
  app.child.kill("SIGTERM");
  return Promise.race([app.exit, sleep(5000).then(() => null)]);
}

// --- default configuration ---------------------------------------------------
let app = start({ HOST: "" });
await ready(app);

check("listens on 0.0.0.0 by default", app.output.includes(`dope: listening on http://0.0.0.0:${PORT}`), app.output);
const external = Object.values(os.networkInterfaces()).flat().find((i) => i && i.family === "IPv4" && !i.internal);
if (external) {
  const res = await request("/_dope/health", { base: `http://${external.address}:${PORT}` }).catch((e) => ({ status: String(e) }));
  check("reachable on a non-loopback interface", res.status === 200, res.status);
}

const health = await request("/_dope/health");
check("health: 200 ok, no-store", health.status === 200 && health.body.toString() === "ok" && health.headers["cache-control"] === "no-store");

// Embedded asset: ETag, no-cache, 304, HEAD.
const page = await request("/");
const version = /\/_dope\/datastar\.js\?v=([0-9a-f]+)/.exec(page.body.toString())?.[1];
check("page links a versioned datastar.js", Boolean(version));

const plain = await request("/_dope/datastar.js");
const etag = plain.headers.etag;
check("datastar.js has a strong ETag", /^"[0-9a-f]{20}"$/.test(etag ?? ""), etag);
check("unversioned datastar.js revalidates", plain.headers["cache-control"] === "no-cache");
check("identity response when gzip not accepted", !plain.headers["content-encoding"] && Number(plain.headers["content-length"]) === plain.body.length);
check("Vary: Accept-Encoding on assets", /accept-encoding/i.test(plain.headers.vary ?? ""));
check("ETag is the content version", etag === `"${version}"`);

const versioned = await request(`/_dope/datastar.js?v=${version}`);
check("versioned datastar.js is immutable", versioned.headers["cache-control"] === "public, max-age=31536000, immutable", versioned.headers["cache-control"]);

const revalidated = await request("/_dope/datastar.js", { headers: { "If-None-Match": etag } });
check("If-None-Match -> 304", revalidated.status === 304, revalidated.status);
check("304 has no body and echoes the ETag", revalidated.body.length === 0 && revalidated.headers.etag === etag);
const changed = await request("/_dope/datastar.js", { headers: { "If-None-Match": '"stale"' } });
check("stale ETag -> 200", changed.status === 200 && changed.body.length === plain.body.length);

const head = await request("/_dope/datastar.js", { method: "HEAD" });
check("HEAD: 200, same length and ETag, no body", head.status === 200 && head.body.length === 0 &&
  head.headers["content-length"] === plain.headers["content-length"] && head.headers.etag === etag);

// gzip
const gz = await request("/_dope/datastar.js", { headers: { "Accept-Encoding": "gzip, deflate, br" } });
check("gzip when accepted", gz.headers["content-encoding"] === "gzip");
check("gzip body round-trips", gunzipSync(gz.body).equals(plain.body));
check("gzip is smaller", gz.body.length < plain.body.length / 2, `${gz.body.length} vs ${plain.body.length}`);
check("gzip representation has its own ETag", gz.headers.etag === `"${version}-gzip"`, gz.headers.etag);
const gz304 = await request("/_dope/datastar.js", { headers: { "Accept-Encoding": "gzip", "If-None-Match": gz.headers.etag } });
check("gzip ETag revalidates -> 304", gz304.status === 304 && gz304.headers.etag === gz.headers.etag);
const crossed = await request("/_dope/datastar.js", { headers: { "If-None-Match": gz.headers.etag } });
check("gzip ETag does not validate the identity representation", crossed.status === 200 && !crossed.headers["content-encoding"]);
const upgraded = await request("/_dope/datastar.js", { headers: { "Accept-Encoding": "gzip", "If-None-Match": etag } });
check("identity ETag does not validate the gzip representation", upgraded.status === 200 && upgraded.headers["content-encoding"] === "gzip");
const refused = await request("/_dope/datastar.js", { headers: { "Accept-Encoding": "gzip;q=0, br" } });
check("gzip;q=0 is honoured", !refused.headers["content-encoding"]);

// The generated client and mount_static files.
for (const path of ["/_dope/rpc.js", "/spa/"]) {
  const first = await request(path);
  const again = await request(path, { headers: { "If-None-Match": first.headers.etag ?? "none" } });
  check(`${path}: ETag + no-cache, then 304`, first.status === 200 && first.headers["cache-control"] === "no-cache" && again.status === 304,
    `${first.status} ${first.headers["cache-control"]} ${again.status}`);
}
const missing = await request("/no/such/file.js", { headers: { "If-None-Match": "*" } });
check("missing static file is still 404", missing.status === 404);

// Dynamic pages are compressed; small replies and event streams are not.
const html = await request("/", { headers: { "Accept-Encoding": "gzip" } });
check("server-rendered page is gzipped", html.headers["content-encoding"] === "gzip" && gunzipSync(html.body).toString().includes("</html>"));
const small = await request("/_dope/health", { headers: { "Accept-Encoding": "gzip" } });
check("small replies are not gzipped", !small.headers["content-encoding"]);

// Security headers on by default, on pages, assets, 304s and 404s.
const secured = (res) => res.headers["x-content-type-options"] === "nosniff" && res.headers["x-frame-options"] === "SAMEORIGIN" &&
  res.headers["content-security-policy"] === "frame-ancestors 'self'" && res.headers["referrer-policy"] === "strict-origin-when-cross-origin" &&
  !res.headers["strict-transport-security"];
check("security headers on pages", secured(html), JSON.stringify(html.headers));
check("security headers on assets and 304s", secured(plain) && secured(revalidated));
check("security headers on 404s", secured(missing));

// Dram redirects the other trailing-slash form of a route with a 308 that
// keeps the method and the query.
const slashed = await request("/search/?query=milk");
check("/search/?query=milk -> 308 /search?query=milk", slashed.status === 308 && slashed.headers.location === "/search?query=milk" && secured(slashed),
  `${slashed.status} ${slashed.headers.location}`);
const slashedRpc = await request("/_rpc/todos.list/", { method: "POST", headers: { "Sec-Fetch-Site": "same-origin" } });
check("POST /_rpc/todos.list/ -> 308 /_rpc/todos.list", slashedRpc.status === 308 && slashedRpc.headers.location === "/_rpc/todos.list",
  `${slashedRpc.status} ${slashedRpc.headers.location}`);

// Cross-origin protection (Dram, on by default) runs before dope's own guards.
const crossOrigin = (res) => res.status === 403 && res.body.toString() === "Forbidden: cross-origin request";
const forgedRpc = await request("/_rpc/todos.add", { method: "POST", headers: { "Sec-Fetch-Site": "cross-site", "Origin": "https://evil.example", "Content-Type": "application/json" } });
check("cross-site RPC POST -> 403", crossOrigin(forgedRpc), `${forgedRpc.status} ${forgedRpc.body}`);
const forgedAction = await request("/todos", { method: "POST", headers: { "Sec-Fetch-Site": "same-site", "Datastar-Request": "true" } });
check("same-site Datastar POST -> 403", crossOrigin(forgedAction), `${forgedAction.status} ${forgedAction.body}`);
const oldBrowser = await request("/todos", { method: "POST", headers: { "Origin": "https://evil.example" } });
check("foreign Origin without Sec-Fetch-Site -> 403", crossOrigin(oldBrowser), `${oldBrowser.status}`);
check("rejection carries security headers", secured(forgedRpc));
const sameOriginRpc = await request("/_rpc/todos.add", { method: "POST", headers: { "Sec-Fetch-Site": "same-origin" } });
check("same-origin RPC passes to require_json (415)", sameOriginRpc.status === 415, `${sameOriginRpc.status}`);
const sameOriginAction = await request("/todos", { method: "POST", headers: { "Origin": `http://127.0.0.1:${PORT}` } });
check("matching Origin passes to require_datastar (403 not a Datastar request)", sameOriginAction.status === 403 && /not a Datastar request/.test(sameOriginAction.body.toString()), `${sameOriginAction.status} ${sameOriginAction.body}`);

// Event stream: never compressed, ends cleanly on SIGTERM.
const stream = await new Promise((resolve, reject) => {
  const req = http.get(R + "/todos/live", { headers: { "Accept-Encoding": "gzip" } }, (res) => {
    const s = { res, data: "", ended: false };
    res.on("data", (c) => (s.data += c));
    res.on("end", () => (s.ended = true));
    res.on("error", () => (s.ended = "error"));
    resolve(s);
  });
  req.on("error", reject);
});
check("live stream is an uncompressed event stream", stream.res.headers["content-type"] === "text/event-stream" && !stream.res.headers["content-encoding"]);
check("security headers on event streams", secured(stream.res));
for (let i = 0; i < 40 && !stream.data.includes("datastar-patch-elements"); i++) await sleep(50);
check("live stream delivers events", stream.data.includes("datastar-patch-elements"));

check("request log line", /^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ GET \/_dope\/health 200 \S+ 2B$/m.test(app.output), app.output.slice(-400));

const started = Date.now();
const exited = await stop(app);
const took = Date.now() - started;
check("SIGTERM exits 0", exited?.code === 0, JSON.stringify(exited));
check("shutdown is prompt with a live stream open", took < 2000, `${took}ms`);
check("live stream ended cleanly", stream.ended === true, String(stream.ended));
check("shutdown is logged", app.output.includes("dope: shutting down") && app.output.includes("dope: stopped"), app.output.slice(-300));
check("live stream logged when it ended", /GET \/todos\/live 200 \S+ \d+B/.test(app.output));

// --- structured logs, compression off ---------------------------------------
app = start({ HOST: "127.0.0.1", DOPE_LOG: "json", DOPE_COMPRESS: "off" });
await ready(app);
const off = await request("/_dope/datastar.js", { headers: { "Accept-Encoding": "gzip" } });
check("DOPE_COMPRESS=off disables gzip", off.status === 200 && !off.headers["content-encoding"]);
const external2 = external && (await request("/_dope/health", { base: `http://${external.address}:${PORT}` }).then(() => true, () => false));
check("HOST=127.0.0.1 is loopback only", !external2);
await stop(app);
const lines = app.output.trim().split("\n").map((l) => { try { return JSON.parse(l); } catch { return null; } });
check("every log line is JSON", lines.every(Boolean), app.output.slice(0, 400));
const entry = lines.find((l) => l?.msg === "request" && l.path === "/_dope/datastar.js");
check("JSON request entry fields", entry && entry.level === "INFO" && entry.method === "GET" && entry.status === 200 &&
  entry.bytes === off.body.length && typeof entry.duration_ms === "number" && !Number.isNaN(Date.parse(entry.time)), JSON.stringify(entry));
check("JSON lifecycle entries", lines.some((l) => l?.msg?.startsWith("dope: listening on http://127.0.0.1:")) && lines.some((l) => l?.msg === "dope: stopped"));
