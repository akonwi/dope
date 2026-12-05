// RPC types beyond plain structs (rpc/shapes.ard): generic structs, types
// from a dependency package (geometry), and fixed-width numbers as
// parameters and results.
// Exact JSON over HTTP (struct fields come in name order), then the
// generated client.
import { chromium } from "playwright";
const R = process.env.DOPE_URL ?? "http://127.0.0.1:8091";
const check = (label, ok, detail = "") => {
  console.log((ok ? "PASS " : "FAIL ") + label + (ok || !detail ? "" : `\n     ${detail}`));
  if (!ok) process.exitCode = 1;
};
const post = async (route, body) => {
  const response = await fetch(`${R}/_rpc/${route}`, { method: "POST", headers: { "content-type": "application/json" }, body });
  return { status: response.status, body: await response.text() };
};
const expect = (label, got, status, body) =>
  check(`${label} -> ${status}`, got.status === status && got.body === body, `got ${got.status} ${got.body}\n     want ${status} ${body}`);

const shape0 = `{"at":{"x":0,"y":0},"kind":0,"size":1}`;
const shape1 = `{"at":{"x":2,"y":2},"kind":1,"size":3}`;
const shape2 = `{"at":{"x":5,"y":1},"kind":0,"size":0.5}`;
const rejected = (error, path) => JSON.stringify({ error, path });

const cases = [
  ["generic result", "shapes.page", `{"limit":2}`, 200, `{"ok":{"items":[${shape0},${shape1}],"next":2}}`],
  ["generic result, last page", "shapes.page", `{"after":2,"limit":5}`, 200, `{"ok":{"items":[${shape2}],"next":null}}`],
  ["generic parameter", "shapes.scale", `{"shapes":{"items":[{"at":{"x":1,"y":2},"kind":1,"size":2}],"next":4},"factor":1.5}`, 200,
    `{"ok":{"items":[{"at":{"x":1,"y":2},"kind":1,"size":3}],"next":4}}`],
  ["generic parameter: wrong field type", "shapes.scale", `{"shapes":{"items":[{"kind":0,"at":{"x":1,"y":2},"size":"2"}]},"factor":1}`, 400,
    rejected("shapes.items[0].size: expected Float64, got string", "shapes.items[0].size")],
  ["generic parameter: missing field", "shapes.scale", `{"shapes":{"next":null},"factor":1}`, 400,
    rejected("shapes.items: missing field", "shapes.items")],
  ["generic parameter: enum in an item", "shapes.scale", `{"shapes":{"items":[{"at":{"x":1,"y":2},"kind":2,"size":2}]},"factor":1}`, 400,
    rejected("shapes.items[0].kind: expected Kind (0 or 1), got 2", "shapes.items[0].kind")],
  // Types from the geometry package, including an enum from its submodule.
  ["dependency types as parameters", "shapes.offset", `{"point":{"x":1,"y":3},"unit":1}`, 200, `{"ok":1}`],
  ["dependency struct: missing field", "shapes.offset", `{"point":{"x":1},"unit":0}`, 400, rejected("point.y: missing field", "point.y")],
  ["dependency enum out of range", "shapes.offset", `{"point":{"x":1,"y":3},"unit":2}`, 400, rejected("unit: expected Unit (0 or 1), got 2", "unit")],
  // Fixed-width numbers: JSON numbers, each checked against its width.
  ["Int64 beyond Int32", "shapes.usage", `{"per_copy":{"bytes":3000000000,"files":2},"copies":4}`, 200, `{"ok":{"bytes":12000000000,"files":8}}`],
  ["Int32 out of range", "shapes.usage", `{"per_copy":{"bytes":1,"files":2147483648},"copies":1}`, 400,
    rejected("per_copy.files: expected Int32, got 2147483648", "per_copy.files")],
  ["Int64 not an integer", "shapes.usage", `{"per_copy":{"bytes":1.5,"files":1},"copies":1}`, 400,
    rejected("per_copy.bytes: expected Int64, got 1.5", "per_copy.bytes")],
  ["Int64 out of range", "shapes.usage", `{"per_copy":{"bytes":9223372036854775808,"files":1},"copies":1}`, 400,
    rejected("per_copy.bytes: expected Int64, got 9223372036854775808", "per_copy.bytes")],
];
for (const [label, route, body, status, want] of cases) expect(label, await post(route, body), status, want);

// The generated client, in a browser.
const browser = await chromium.launch();
try {
  const page = await browser.newPage();
  await page.goto(R + "/spa/");
  const result = await page.evaluate(async () => {
    const { shapes, Shapes, GeometryUnits } = await import("/_dope/rpc.js");
    const first = await shapes.page({ limit: 3 });
    const kinds = first.items.map((shape) => `${shape.kind === Shapes.Kind.circle ? "circle" : "square"} ${shape.size}`);
    const scaled = await shapes.scale({ shapes: { items: [{ kind: Shapes.Kind.square, at: { x: 0, y: 0 }, size: 1 }], next: null }, factor: 2 });
    const offset = await shapes.offset({ point: { x: 2, y: 2 }, unit: GeometryUnits.Unit.mm });
    const usage = await shapes.usage({ per_copy: { bytes: 3_000_000_000, files: 2 }, copies: 4 });
    return { kinds, next: first.next, scaled, offset, usage };
  });
  const same = (a, b) => JSON.stringify(a) === JSON.stringify(b);
  check("client: generic page", same(result.kinds, ["circle 1", "square 3", "circle 0.5"]) && result.next === null, JSON.stringify(result));
  check("client: generic parameter", same(result.scaled, { items: [{ at: { x: 0, y: 0 }, kind: 1, size: 2 }], next: null }), JSON.stringify(result.scaled));
  check("client: dependency enum const", result.offset === 1, String(result.offset));
  check("client: fixed-width numbers", same(result.usage, { bytes: 12_000_000_000, files: 8 }), JSON.stringify(result.usage));
} finally {
  await browser.close();
}
