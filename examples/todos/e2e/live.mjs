// Live updates across tabs: changes from any tab (Datastar or the typed-RPC
// SPA) reach every open Datastar page, respecting each page's own search.
import { chromium } from "playwright";
const R = process.env.STILL_URL ?? "http://127.0.0.1:8091";
const rpc = (route, args = {}) =>
  fetch(`${R}/_rpc/${route}`, { method: "POST", body: JSON.stringify(args) }).then((r) => r.json());
const check = (label, ok) => { console.log((ok ? "PASS " : "FAIL ") + label); if (!ok) process.exitCode = 1; };
const titles = (page) => page.locator("#list li span").allTextContents();
const until = async (fn, label, ms = 5000) => {
  const end = Date.now() + ms;
  while (Date.now() < end) { if (await fn()) return true; await new Promise((r) => setTimeout(r, 50)); }
  console.log("  timed out waiting for: " + label);
  return false;
};

for (const todo of (await rpc("todos.list")).ok) await rpc("todos.remove", { id: todo.id });

const browser = await chromium.launch();
const errors = [];
const open = async (path) => {
  const page = await (await browser.newContext()).newPage();
  page.on("pageerror", (e) => errors.push(String(e)));
  await page.goto(R + path);
  return page;
};
const a = await open("/");
const b = await open("/");
const filtered = await open("/");
await filtered.fill("#search", "milk");
check("three live streams open", await until(async () => (await rpc("todos.watchers")).ok === 3, "3 watchers"));

await a.fill("#add input", "Buy milk");
await a.click("#add button");
check("tab B sees tab A's add", await until(async () => (await titles(b)).join() === "Buy milk", "B list"));
check("tab B stats pushed", await until(async () => (await b.textContent("#stats")) === "1 open of 1", "B stats"));

await b.fill("#add input", "Walk dog");
await b.press("#add input", "Enter");
check("tab A sees tab B's add", await until(async () => (await titles(a)).join("|") === "Buy milk|Walk dog", "A list"));
check("filtered tab keeps its search", await until(async () => (await titles(filtered)).join() === "Buy milk", "filtered list"));
check("filtered tab stats still global", await until(async () => (await filtered.textContent("#stats")) === "2 open of 2", "filtered stats"));

await b.locator("#list li", { hasText: "Buy milk" }).locator("input[type=checkbox]").check();
check("toggle in B reaches A", await until(async () => (await a.locator("#list li.done").count()) === 1, "A done"));

const spa = await open("/spa/");
await spa.fill("form input", "From the SPA");
await spa.click("form button");
check("SPA (typed RPC) change reaches Datastar tabs", await until(async () => (await titles(a)).includes("From the SPA"), "A gets SPA todo"));

await filtered.context().close();
check("closing a tab unsubscribes", await until(async () => (await rpc("todos.watchers")).ok === 2, "2 watchers"));

check("no page errors" + (errors.length ? ": " + errors.join("; ") : ""), errors.length === 0);
await browser.close();
check("all streams closed", await until(async () => (await rpc("todos.watchers")).ok === 0, "0 watchers"));
