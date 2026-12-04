// Compile-time checks of the generated client types for rpc/shapes.ard;
// `tsc -p .` checks this file, nothing runs it.
import { shapes, Kind, Unit, type Page, type Shape, type Point, type Usage } from "/_dope/rpc.js";

// Generic structs.
export async function sizes(page: Page<Shape>): Promise<number[]> {
  const scaled: Page<Shape> = await shapes.scale({ shapes: page, factor: 2 });
  const first = await shapes.page({ limit: 10 });
  return [...scaled.items.map((s) => s.size), first.next ?? -1];
}

// @ts-expect-error: a page of points is not a page of shapes
shapes.scale({ shapes: { items: [{ x: 0, y: 0 }], next: null }, factor: 1 });

// @ts-expect-error: items are required
export const empty: Page<Shape> = { next: null };

export const circles = (page: Page<Shape>): Shape[] => page.items.filter((s) => s.kind === Kind.circle);

// Types from the geometry package.
const origin: Point = { x: 0, y: 0 };
shapes.offset({ point: origin, unit: Unit.px });
// @ts-expect-error: Unit is 0 | 1
shapes.offset({ point: origin, unit: 2 });

// Fixed-width numbers (Int64, Int32) are numbers.
export async function storage(): Promise<number> {
  const usage: Usage = await shapes.usage({ per_copy: { bytes: 3_000_000_000, files: 2 }, copies: 4 });
  return usage.bytes + usage.files;
}
// @ts-expect-error: Int64 is a number, not a bigint
shapes.usage({ per_copy: { bytes: 1n, files: 1 }, copies: 1 });
