import { chromium } from "playwright";
const R = process.env.STILL_URL ?? "http://127.0.0.1:8091";
const browser = await chromium.launch();
const page = await browser.newPage();
const errors = [];
page.on("console", (m) => m.type() === "error" && errors.push(m.text()));
page.on("pageerror", (e) => errors.push(String(e)));
const items = () => page.locator("#list li span").allTextContents();
const check = (label, ok) => { console.log((ok ? "PASS " : "FAIL ") + label); if (!ok) process.exitCode = 1; };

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

await page.check("#todo-1 input[type=checkbox]");
await page.waitForFunction(() => document.querySelector("#todo-1").classList.contains("done"));
check("toggle marks done", (await page.textContent("#stats")) === "1 open of 2");
check("toggle clears stale error", (await page.textContent("#error")) === "");

await page.fill("#search", "ship");
await page.waitForFunction(() => document.querySelectorAll("#list li").length === 1);
check("debounced search filters", (await items()).join() === "Ship the spike");
await page.fill("#search", "");
await page.waitForFunction(() => document.querySelectorAll("#list li").length === 2);

await page.click("#todo-2 button");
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
