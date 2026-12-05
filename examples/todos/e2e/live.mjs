// Live updates across tabs: changes from any tab reach every open page, both
// Datastar pages (live::stream) and the SPA (typed live::Watch subscriptions),
// and each page keeps its own search.
import { chromium } from "playwright";
const R = process.env.DOPE_URL ?? "http://127.0.0.1:8091";
const rpc = (route, args = {}) =>
  fetch(`${R}/_rpc/${route}`, { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify(args) }).then((r) => r.json());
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
check("SPA list arrives by subscription", await until(async () => (await titles(spa)).join("|") === "Buy milk|Walk dog", "SPA list"));
check("SPA stats by subscription", await until(async () => (await spa.textContent("#stats")) === "1 open of 2", "SPA stats"));
check("SPA holds two streams (stats + search)", await until(async () => (await rpc("todos.watchers")).ok === 5, "5 watchers"));

await a.fill("#add input", "Water plants");
await a.click("#add button");
check("Datastar change reaches the SPA", await until(async () => (await titles(spa)).includes("Water plants"), "SPA gets A's todo"));
check("SPA stats pushed", await until(async () => (await spa.textContent("#stats")) === "2 open of 3", "SPA stats 2/3"));

await spa.fill("#search", "wa");
check("SPA live search", await until(async () => (await titles(spa)).join("|") === "Walk dog|Water plants", "SPA filtered"));
check("re-subscribing closes the old stream", await until(async () => (await rpc("todos.watchers")).ok === 5, "still 5 watchers"));
await b.fill("#add input", "Wash car");
await b.click("#add button");
check("SPA filtered list updates live", await until(async () => (await titles(spa)).join("|") === "Walk dog|Water plants|Wash car", "SPA filtered live"));
check("non-matching tabs unaffected by SPA search", (await titles(filtered)).join() === "Buy milk");

await spa.fill("#add input", "From the SPA");
await spa.click("#add button");
check("SPA change reaches Datastar tabs", await until(async () => (await titles(a)).includes("From the SPA"), "A gets SPA todo"));

await filtered.context().close();
check("closing a tab unsubscribes", await until(async () => (await rpc("todos.watchers")).ok === 4, "4 watchers"));
await spa.context().close();
check("closing the SPA closes both its streams", await until(async () => (await rpc("todos.watchers")).ok === 2, "2 watchers"));

// A publish that leaves a watched value as it was sends nothing: removing a
// todo that doesn't exist publishes, but the stats stay the same.
await a.evaluate(async () => {
  const { todos } = await import("/_dope/rpc.js");
  window.statsSeen = [];
  window.stopStats = todos.watch_stats(undefined, (value) => window.statsSeen.push(value.total));
});
check("a subscription gets the current value", await until(async () => (await a.evaluate(() => window.statsSeen.length)) === 1, "first value"));
await rpc("todos.remove", { id: 987654 });
await rpc("todos.remove", { id: 987655 });
await new Promise((r) => setTimeout(r, 300));
check("publishes without a change send no value", (await a.evaluate(() => window.statsSeen.length)) === 1);
await a.fill("#add input", "Changed");
await a.click("#add button");
check("a change sends one value", await until(async () => (await a.evaluate(() => window.statsSeen.join())) === "5,6", "values 5,6"));
await a.evaluate(() => window.stopStats());
check("the subscription closed", await until(async () => (await rpc("todos.watchers")).ok === 2, "2 watchers"));

check("no page errors" + (errors.length ? ": " + errors.join("; ") : ""), errors.length === 0);
await browser.close();
check("all streams closed", await until(async () => (await rpc("todos.watchers")).ok === 0, "0 watchers"));
