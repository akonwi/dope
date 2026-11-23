import { chromium } from "playwright";
import fs from "node:fs";
const R = process.env.STILL_URL ?? "http://127.0.0.1:8091";
const APP = new URL("..", import.meta.url).pathname.replace(/\/$/, "");
const pages = fs.readFileSync(APP + "/pages.ard", "utf8");
const css = fs.readFileSync(APP + "/public/style.css", "utf8");
const check = (label, ok) => { console.log((ok ? "PASS " : "FAIL ") + label); if (!ok) process.exitCode = 1; };
const browser = await chromium.launch();
const page = await browser.newPage();
const reloaded = () => page.waitForEvent("load", { timeout: 20000 });
try {
  await page.goto(R + "/");
  check("initial heading", (await page.textContent("h1")) === "todos");

  let t = Date.now(); let wait = reloaded();
  fs.writeFileSync(APP + "/pages.ard", pages.replace('h::h1(text: "todos")', 'h::h1(text: "todos (edited)")'));
  await wait;
  check(`ard edit -> rebuild + reload (${Date.now() - t}ms)`, (await page.textContent("h1")) === "todos (edited)");

  wait = reloaded();
  fs.writeFileSync(APP + "/pages.ard", pages.replace("fn page() h::Html {", "fn page() h::Html {\n  let broken: Int = \"nope\""));
  await wait;
  const body = await page.textContent("body");
  check("type error shown in browser", body.includes("build failed") && body.includes("pages.ard"));

  wait = reloaded();
  fs.writeFileSync(APP + "/pages.ard", pages);
  await wait;
  check("fix -> app back", (await page.textContent("h1")) === "todos");

  t = Date.now(); wait = reloaded();
  fs.writeFileSync(APP + "/public/style.css", css + "\nh1 { color: rgb(1, 2, 3); }\n");
  await wait;
  const color = await page.$eval("h1", (el) => getComputedStyle(el).color);
  check(`public edit -> reload without rebuild (${Date.now() - t}ms)`, color === "rgb(1, 2, 3)");
} finally {
  fs.writeFileSync(APP + "/pages.ard", pages);
  fs.writeFileSync(APP + "/public/style.css", css);
  await browser.close();
}
