// The built binary serves the bundle: cache policies, page fallback for
// client-side routes, and 404s. Starts the binary itself; no browser.
//   dope build examples/notes --out /tmp/notes
//   DOPE_BIN=/tmp/notes DOPE_PORT=8195 bun examples/notes/e2e/production.mjs
import { spawn } from "node:child_process";
const BIN = process.env.DOPE_BIN ?? "/tmp/notes";
const PORT = process.env.DOPE_PORT ?? "8195";
const R = `http://127.0.0.1:${PORT}`;
const check = (label, ok) => { console.log((ok ? "PASS " : "FAIL ") + label); if (!ok) process.exitCode = 1; };
const child = spawn(BIN, [], { env: { ...process.env, PORT, HOST: "127.0.0.1", DOPE_LOG: "off" }, stdio: "inherit" });
const navigate = { accept: "text/html", "sec-fetch-mode": "navigate" };
try {
  for (let i = 0; i < 100; i++) {
    try { await fetch(R + "/_dope/health"); break; } catch { await new Promise((r) => setTimeout(r, 50)); }
  }
  const index = await fetch(R + "/");
  const html = await index.text();
  check("/ is web/index.html", index.status === 200 && html.includes("<title>dope · notes</title>"));
  check("pages revalidate", index.headers.get("cache-control") === "no-cache" && index.headers.get("etag") !== null);
  check("index ETag 304", (await fetch(R + "/", { headers: { "if-none-match": index.headers.get("etag") } })).status === 304);

  const script = html.match(/src="(\/assets\/[^"]+\.js)"/)?.[1];
  const asset = await fetch(R + script, { headers: { "accept-encoding": "gzip" } });
  check("hashed asset", asset.status === 200 && asset.headers.get("content-type").startsWith("text/javascript"));
  check("hashed asset immutable", asset.headers.get("cache-control") === "public, max-age=31536000, immutable");
  check("hashed asset gzipped", asset.headers.get("content-encoding") === "gzip");

  const css = await fetch(R + "/style.css");
  check("public/ in the bundle", css.status === 200 && css.headers.get("cache-control") === "no-cache");
  const stats = await fetch(R + "/stats/");
  check("second page at its folder", (await stats.text()).includes("<title>dope · notes stats</title>"));

  const deep = await fetch(R + "/notes/42", { headers: navigate });
  check("client route serves the nearest page", deep.status === 200 && (await deep.text()).includes("<title>dope · notes</title>"));
  const deepStats = await fetch(R + "/stats/history", { headers: navigate });
  check("nearest page is per folder", (await deepStats.text()).includes("<title>dope · notes stats</title>"));
  const script404 = await fetch(R + "/assets/gone.js");
  check("missing asset is 404", script404.status === 404 && (await script404.text()).includes("Not found"));
  const action = await fetch(R + "/notes/42", { headers: { ...navigate, "datastar-request": "true" } });
  check("Datastar request is not a navigation", action.status === 404);
  const post = await fetch(R + "/notes/42", { method: "POST", headers: navigate });
  check("POST is not a navigation", post.status === 404 || post.status === 405);

  const server = await fetch(R + "/server/");
  check("Ard route wins", (await server.text()).includes("notes, rendered in Ard"));
  const call = await fetch(R + "/_rpc/notes.stats", { method: "POST", headers: { "content-type": "application/json" }, body: "{}" });
  check("RPC", (await call.json()).ok.total === 0);
} finally {
  child.kill("SIGTERM");
}
