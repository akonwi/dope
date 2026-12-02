// The dope dev loop with a frontend: bundler HMR keeps React state, an Ard
// change regenerates the client and reloads, and a broken build shows.
// Needs `dope dev examples/notes` (DOPE_URL); edits files and restores them.
import { chromium } from "playwright";
import fs from "node:fs";
const R = process.env.DOPE_URL ?? "http://127.0.0.1:8095";
const APP = new URL("..", import.meta.url).pathname.replace(/\/$/, "");
const files = ["web/src/App.tsx", "rpc/notes.ard", "pages.ard"];
const original = Object.fromEntries(files.map((f) => [f, fs.readFileSync(`${APP}/${f}`, "utf8")]));
const edit = (f, from, to) => fs.writeFileSync(`${APP}/${f}`, original[f].replace(from, to));
const restore = () => files.forEach((f) => fs.writeFileSync(`${APP}/${f}`, original[f]));
const check = (label, ok) => { console.log((ok ? "PASS " : "FAIL ") + label); if (!ok) process.exitCode = 1; };

const browser = await chromium.launch();
const page = await browser.newPage();
let loads = 0;
page.on("load", () => loads++);
try {
  await page.goto(R + "/");
  await page.waitForSelector("form input");
  await page.fill("form input", "unsaved draft");
  loads = 0;

  let t = Date.now();
  edit("web/src/App.tsx", "<h1>notes</h1>", "<h1>notes (edited)</h1>");
  await page.waitForFunction(() => document.querySelector("h1").textContent === "notes (edited)", null, { timeout: 15000 });
  check(`frontend edit -> hot update (${Date.now() - t}ms)`, loads === 0);
  check("component state kept", (await page.inputValue("form input")) === "unsaved draft");
  await new Promise((r) => setTimeout(r, 300)); // let the watcher settle
  edit("web/src/App.tsx", "", "");
  await page.waitForFunction(() => document.querySelector("h1").textContent === "notes");

  // An rpc change regenerates web/src/gen and reloads the page.
  t = Date.now();
  let reloaded = page.waitForEvent("load", { timeout: 30000 });
  edit("rpc/notes.ard", "a note needs some text", "write something first");
  await reloaded;
  await page.waitForSelector("form input");
  await page.click("form button");
  await page.waitForFunction(() => document.querySelector("#error").textContent !== "");
  check(`rpc edit -> rebuild + reload (${Date.now() - t}ms)`, (await page.textContent("#error")) === "write something first");
  const gen = fs.readFileSync(`${APP}/web/src/gen/rpc.d.ts`, "utf8");
  check("client regenerated into web/src/gen", gen.includes("watch_stats"));

  reloaded = page.waitForEvent("load", { timeout: 30000 });
  edit("pages.ard", "fn page() h::Html {", 'fn page() h::Html {\n  let broken: Int = "nope"');
  await reloaded;
  const body = await page.textContent("body");
  check("Ard type error shown in browser", body.includes("build failed") && body.includes("pages.ard"));

  reloaded = page.waitForEvent("load", { timeout: 30000 });
  restore();
  await reloaded;
  await page.waitForSelector("form input", { timeout: 30000 });
  check("fix -> frontend back", (await page.textContent("h1")) === "notes");
} finally {
  restore();
  await browser.close();
}
