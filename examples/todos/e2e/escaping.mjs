// Datastar action URLs built from hostile path segments stay inside their
// JavaScript string: clicking requests the URL they name and runs no script.
// The markup comes from e2e/escaping.ard; the dope app at DOPE_URL serves the
// page and the Datastar client.
import { chromium } from "playwright";
import { execFileSync } from "node:child_process";
const R = process.env.DOPE_URL ?? "http://127.0.0.1:8091";
const APP = new URL("..", import.meta.url).pathname.replace(/\/$/, "");
const check = (label, ok) => { console.log((ok ? "PASS " : "FAIL ") + label); if (!ok) process.exitCode = 1; };

const markup = execFileSync("ard", ["run", "e2e/escaping.ard"], { cwd: APP, encoding: "utf8" });
// Segment as passed to ds::get, and the path it should mean. `%25` is an
// existing escape and stays one.
const cases = [
  ["x');window.pwned=1;('", "x');window.pwned=1;('"],
  ["a\\');window.pwned=2;//", "a\\');window.pwned=2;//"],
  ["line\nbreak", "line\nbreak"],
  ["sep\u2028arator", "sep\u2028arator"],
  ["it's 100%25 'ok'", "it's 100% 'ok'"],
];

const browser = await chromium.launch();
const page = await browser.newPage();
const errors = [];
page.on("pageerror", (e) => errors.push(String(e)));
await page.route("**/escaping/**", (route) => route.fulfill({ status: 204 }));
try {
  await page.goto(R + "/");
  await page.evaluate((html) => {
    window.pwned = 0;
    const box = document.createElement("div");
    box.id = "escaping";
    box.innerHTML = html;
    document.body.append(box);
  }, markup);
  for (const [index, [segment, path]] of cases.entries()) {
    const [request] = await Promise.all([
      page.waitForRequest((r) => r.url().includes("/escaping/"), { timeout: 3000 }).catch(() => null),
      page.click(`#b${index}`, { timeout: 5000 }),
    ]);
    const url = request ? new URL(request.url()) : null;
    const label = JSON.stringify(segment);
    check(`${label} requests its own path`, url !== null && decodeURIComponent(url.pathname) === "/escaping/" + path);
    check(`${label} keeps its query`, url !== null && url.searchParams.get("q") === segment);
  }
  check("no script ran", (await page.evaluate(() => window.pwned)) === 0);
  check("no page errors", errors.length === 0 || (console.log(errors), false));
} finally {
  await browser.close();
}
