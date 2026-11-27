// Browser test for the site, served either by the Ard binary or by any
// static file server pointed at `dope export` output.
import { chromium } from "playwright";
const R = process.env.DOPE_URL ?? "http://127.0.0.1:8093";
const browser = await chromium.launch();
const page = await browser.newPage();
const errors = [];
page.on("pageerror", (e) => errors.push(String(e)));
page.on("console", (m) => m.type() === "error" && errors.push(m.text()));
const check = (label, ok) => { console.log((ok ? "PASS " : "FAIL ") + label); if (!ok) process.exitCode = 1; };
const visibleTitles = () => page.locator(".posts li:visible h2").allTextContents();

await page.goto(R + "/");
check("home lists posts newest first", (await visibleTitles()).join("|") ===
  "Datastar without a server|Hello, dope|One binary, many shapes");

await page.fill("input[type=search]", "SIGNALS");
await page.waitForFunction(() => [...document.querySelectorAll(".posts li")].filter((li) => li.offsetParent).length === 1);
check("client-side filter (Datastar signals, no server)", (await visibleTitles()).join() === "Datastar without a server");
await page.fill("input[type=search]", "");
await page.waitForFunction(() => [...document.querySelectorAll(".posts li")].filter((li) => li.offsetParent).length === 3);
check("clearing filter restores list", (await visibleTitles()).length === 3);

await page.click("text=One binary, many shapes");
await page.waitForURL(/\/posts\/one-binary\/$/);
check("post page renders markdown", (await page.locator("article blockquote").count()) === 1);
check("raw html in markdown dropped", (await page.locator("article em").count()) === 0);

await page.click(".tags a:has-text('#deploy')");
await page.waitForURL(/\/tags\/deploy\/$/);
check("tag page", (await page.locator(".posts h2").allTextContents()).join() === "One binary, many shapes");

await page.click("header a:has-text('About')");
check("about page from markdown", (await page.textContent("h1")) === "About");
check("about link is /about/", new URL(page.url()).pathname === "/about/");

// Exported files include about/index.html; the app has no such route.
const exported = (await fetch(R + "/about/index.html")).ok;

// Pages are registered as /x/. The app redirects /x with a 308 that keeps
// the query; a static host redirects the folder (any 3xx).
for (const path of ["/about", "/posts/one-binary", "/tags/deploy"]) {
  const res = await fetch(R + path + "?q=1", { redirect: "manual" });
  const location = res.headers.get("location") ?? "";
  const status = exported ? res.status >= 301 && res.status <= 308 : res.status === 308;
  check(`${path}?q=1 redirects to ${path}/?q=1 (${res.status} ${location})`,
    status && new URL(location, R).pathname === path + "/" && new URL(location, R).search === "?q=1");
}
await page.goto(R + "/posts/hello-dope?x=1");
check("browser follows /posts/hello-dope to /posts/hello-dope/", new URL(page.url()).pathname === "/posts/hello-dope/");

// One 404 page serves every missing URL on a static host, so it doesn't
// show the request path.
if (exported) {
  const res = await fetch(R + "/404.html");
  const body = await res.text();
  check("exported 404.html is the app's page", res.ok && body.includes("Not found"));
  check("exported 404.html omits the probe path", !body.includes("__dope_export_missing__"));
} else {
  for (const path of ["/no/such/page", "/posts/no-such-post/"]) {
    const res = await fetch(R + path);
    const body = await res.text();
    check(`${path} is a 404 without the path`,
      res.status === 404 && body.includes("Not found") && !body.includes(path));
  }
}

const feed = await (await fetch(R + "/feed.xml")).text();
check("rss feed", feed.includes("<rss") && (feed.match(/<item>/g) || []).length === 3);

check("no console errors" + (errors.length ? ": " + errors.join("; ") : ""), errors.length === 0);
await page.goto(R + "/");
await page.screenshot({ path: "/tmp/site-home.png", fullPage: true });
await browser.close();
