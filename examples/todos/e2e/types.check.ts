// Compile-time checks of the generated client types for rpc/shapes.ard;
// `tsc -p .` checks this file, nothing runs it.
import { shapes, Kind, Unit, type Page, type Shape, type Point } from "/_still/rpc.js";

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
