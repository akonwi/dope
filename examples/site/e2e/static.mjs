// Browser test for the site, served either by the Ard binary or by any
// static file server pointed at `still export` output.
import { chromium } from "playwright";
const R = process.env.STILL_URL ?? "http://127.0.0.1:8093";
const browser = await chromium.launch();
const page = await browser.newPage();
const errors = [];
page.on("pageerror", (e) => errors.push(String(e)));
page.on("console", (m) => m.type() === "error" && errors.push(m.text()));
const check = (label, ok) => { console.log((ok ? "PASS " : "FAIL ") + label); if (!ok) process.exitCode = 1; };
const visibleTitles = () => page.locator(".posts li:visible h2").allTextContents();

await page.goto(R + "/");
check("home lists posts newest first", (await visibleTitles()).join("|") ===
  "Datastar without a server|Hello, still|One binary, many shapes");

await page.fill("input[type=search]", "SIGNALS");
await page.waitForFunction(() => [...document.querySelectorAll(".posts li")].filter((li) => li.offsetParent).length === 1);
check("client-side filter (Datastar signals, no server)", (await visibleTitles()).join() === "Datastar without a server");
await page.fill("input[type=search]", "");
await page.waitForFunction(() => [...document.querySelectorAll(".posts li")].filter((li) => li.offsetParent).length === 3);
check("clearing filter restores list", (await visibleTitles()).length === 3);

await page.click("text=One binary, many shapes");
await page.waitForURL(/\/posts\/one-binary\/?$/);
check("post page renders markdown", (await page.locator("article blockquote").count()) === 1);
check("raw html in markdown dropped", (await page.locator("article em").count()) === 0);

await page.click(".tags a:has-text('#deploy')");
await page.waitForURL(/\/tags\/deploy\/?$/);
check("tag page", (await page.locator(".posts h2").allTextContents()).join() === "One binary, many shapes");

await page.click("header a:has-text('About')");
check("about page from markdown", (await page.textContent("h1")) === "About");

const feed = await (await fetch(R + "/feed.xml")).text();
check("rss feed", feed.includes("<rss") && (feed.match(/<item>/g) || []).length === 3);

check("no console errors" + (errors.length ? ": " + errors.join("; ") : ""), errors.length === 0);
await page.goto(R + "/");
await page.screenshot({ path: "/tmp/site-home.png", fullPage: true });
await browser.close();
