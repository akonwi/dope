import { chromium } from "playwright";
const R = process.env.DOPE_URL ?? "http://127.0.0.1:8091";
const browser = await chromium.launch();
const page = await browser.newPage();
const errors = [];
page.on("console", (m) => m.type() === "error" && errors.push(m.text()));
page.on("pageerror", (e) => errors.push(String(e)));
const items = () => page.locator("#list li span").allTextContents();
const check = (label, ok) => { console.log((ok ? "PASS " : "FAIL ") + label); if (!ok) process.exitCode = 1; };

// Start from an empty store, via the RPC API.
const rpc = (route, args = {}) =>
  fetch(`${R}/_rpc/${route}`, { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify(args) }).then((r) => r.json());
for (const todo of (await rpc("todos.list")).ok) await rpc("todos.remove", { id: todo.id });
const row = (title) => page.locator("#list li", { hasText: title });

// --- Datastar page ---
await page.goto(R + "/");
await page.fill("#add input", "Write <the> ADR");
await page.selectOption("#add select", "high");
await page.click("#add button");
await page.waitForFunction(() => document.querySelectorAll("#list li").length === 1);
check("add patches list", (await items()).join() === "Write <the> ADR");
check("add resets title signal", (await page.inputValue("#add input")) === "");
check("stats patched", (await page.textContent("#stats")) === "1 open of 1");
check("page url unchanged (no form navigation)", page.url() === R + "/");

await page.fill("#add input", "Ship the spike");
await page.press("#add input", "Enter");
await page.waitForFunction(() => document.querySelectorAll("#list li").length === 2);
check("enter submits", (await items()).join("|") === "Write <the> ADR|Ship the spike");

await page.fill("#add input", "   ");
await page.click("#add button");
await page.waitForFunction(() => document.querySelector("#error").textContent !== "");
check("validation error shown", (await page.textContent("#error")) === "title: title is required");

await row("Write <the> ADR").locator("input[type=checkbox]").check();
await page.waitForFunction(() => document.querySelector("#list li.done") !== null);
check("toggle marks done", (await page.textContent("#stats")) === "1 open of 2");
check("toggle clears stale error", (await page.textContent("#error")) === "");

await page.fill("#search", "ship");
await page.waitForFunction(() => document.querySelectorAll("#list li").length === 1);
check("debounced search filters", (await items()).join() === "Ship the spike");
await page.fill("#search", "");
await page.waitForFunction(() => document.querySelectorAll("#list li").length === 2);

await row("Ship the spike").locator("button").click();
await page.waitForFunction(() => document.querySelectorAll("#list li").length === 1);
check("delete removes", (await items()).join() === "Write <the> ADR");
await page.screenshot({ path: "e2e/datastar.png" });

// --- server state shared with the typed-RPC SPA ---
await page.goto(R + "/spa/");
await page.waitForFunction(() => document.querySelectorAll("#list li").length === 1);
check("spa sees same data", (await items()).join() === "Write <the> ADR");
await page.fill("form input", "From the SPA");
await page.click("form button");
await page.waitForFunction(() => document.querySelectorAll("#list li").length === 2);
check("spa add via rpc", (await items()).join("|") === "Write <the> ADR|From the SPA");
await page.screenshot({ path: "e2e/spa.png" });

await page.goto(R + "/");
check("datastar page server-renders spa's todo", (await items()).join("|") === "Write <the> ADR|From the SPA");

check("no console errors" + (errors.length ? ": " + errors.join("; ") : ""), errors.length === 0);
await browser.close();
