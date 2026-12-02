// The notes app in a browser: the React frontend, its client-side routes,
// live updates shared with the Datastar page, and the second page.
// Works against `dope dev` and the built binary (DOPE_URL).
import { chromium } from "playwright";
const R = process.env.DOPE_URL ?? "http://127.0.0.1:8095";
const check = (label, ok) => { console.log((ok ? "PASS " : "FAIL ") + label); if (!ok) process.exitCode = 1; };
const rpc = (route, args = {}) =>
  fetch(`${R}/_rpc/${route}`, { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify(args) }).then((r) => r.json());
for (const note of (await rpc("notes.list")).ok) await rpc("notes.remove", { id: note.id });

const browser = await chromium.launch();
const errors = [];
const watch = (page) => {
  page.on("console", (m) => m.type() === "error" && !m.text().includes("404") && errors.push(m.text()));
  page.on("pageerror", (e) => errors.push(String(e)));
  return page;
};
const page = watch(await browser.newPage());
const items = () => page.locator("#list li a").allTextContents();
try {
  await page.goto(R + "/");
  await page.waitForSelector("form input");
  check("React app renders at /", (await page.textContent("h1")) === "notes");
  check("public/ style applies", (await page.$eval("main", (el) => getComputedStyle(el).maxWidth)) === "576px");

  await page.click("form button");
  await page.waitForFunction(() => document.querySelector("#error").textContent !== "");
  check("domain error from the procedure", (await page.textContent("#error")) === "a note needs some text");

  await page.fill("form input", "Buy <milk>");
  await page.click("form button");
  await page.waitForFunction(() => document.querySelectorAll("#list li").length === 1);
  check("add shows through the live subscription", (await items()).join() === "Buy <milk>");
  await page.fill("form input", "Call mom");
  await page.press("form input", "Enter");
  await page.waitForFunction(() => document.querySelectorAll("#list li").length === 2);
  await page.waitForFunction(() => document.querySelector("form input").value === "");
  check("input cleared", (await page.locator("#error").textContent()) === "");

  // The Datastar page in another tab sees the same notes, live.
  const server = watch(await browser.newPage());
  await server.goto(R + "/server/");
  check("Ard route beside the bundle", (await server.textContent("h1")) === "notes, rendered in Ard");
  check("server page lists notes", (await server.locator("#server-list li").count()) === 2);
  await page.locator("#list li", { hasText: "Call mom" }).locator("button").click();
  await server.waitForFunction(() => document.querySelector("#server-list li.pinned") !== null);
  check("pin in React reaches the Datastar page", (await server.textContent("#server-list li.pinned")) === "Call mom");
  await rpc("notes.add", { text: "From elsewhere" });
  await page.waitForFunction(() => document.querySelectorAll("#list li").length === 3);
  check("a change from another client reaches React", (await items()).includes("From elsewhere"));
  await server.close();

  // Client-side routing: no page load, and deep links load the app.
  let loads = 0;
  page.on("load", () => loads++);
  const id = (await rpc("notes.list")).ok.find((n) => n.text === "Buy <milk>").id;
  await page.click("text=Buy <milk>");
  await page.waitForSelector("#detail h2");
  check("client-side navigation", new URL(page.url()).pathname === `/notes/${id}` && loads === 0);
  check("detail escapes text", (await page.textContent("#detail h2")) === "Buy <milk>");
  await page.goBack();
  await page.waitForSelector("form input");
  check("back button", new URL(page.url()).pathname === "/");

  const deep = await page.goto(`${R}/notes/${id}`);
  await page.waitForSelector("#detail h2");
  check("deep link serves the page", deep.status() === 200 && (await page.textContent("#detail h2")) === "Buy <milk>");
  await page.click("#detail button");
  await page.waitForSelector("form input");
  check("delete and navigate home", (await items()).length === 2 && new URL(page.url()).pathname === "/");

  // A second page, at its folder's path.
  await page.goto(R + "/stats/");
  await page.waitForFunction(() => document.querySelector("#stats").textContent !== "…");
  check("second page with the client", (await page.textContent("#stats")) === "2 notes, 1 pinned");

  // Not pages: a missing file is the app's 404, not the frontend.
  const missing = await fetch(R + "/assets/missing.js");
  check("missing file is 404", missing.status === 404 && (await missing.text()).includes("Not found"));
  check("no console errors", errors.length === 0 || (console.log(errors), false));
} finally {
  await browser.close();
}
