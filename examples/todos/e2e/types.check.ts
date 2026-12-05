// Compile-time checks of the generated client types for rpc/shapes.ard;
// `tsc -p .` checks this file, nothing runs it.
import { shapes, Shapes, GeometryUnits, type Geometry } from "/_dope/rpc.js";

// Every type is in its module's namespace: Shapes for rpc/shapes.ard,
// Geometry and GeometryUnits for the geometry package's modules. Geometry
// holds only types, so it is imported with `type`.
type Page<T> = Shapes.Page<T>;
type Shape = Shapes.Shape;

// Generic structs.
export async function sizes(page: Page<Shape>): Promise<number[]> {
  const scaled: Shapes.Page<Shapes.Shape> = await shapes.scale({ shapes: page, factor: 2 });
  const first = await shapes.page({ limit: 10 });
  return [...scaled.items.map((s) => s.size), first.next ?? -1];
}

// @ts-expect-error: a page of points is not a page of shapes
shapes.scale({ shapes: { items: [{ x: 0, y: 0 }], next: null }, factor: 1 });

// @ts-expect-error: items are required
export const empty: Page<Shape> = { next: null };

export const circles = (page: Page<Shape>): Shape[] => page.items.filter((s) => s.kind === Shapes.Kind.circle);
export const kind: Shapes.Kind = Shapes.Kind.square;

// Types from the geometry package.
const origin: Geometry.Point = { x: 0, y: 0 };
shapes.offset({ point: origin, unit: GeometryUnits.Unit.px });
// @ts-expect-error: Unit is 0 | 1
shapes.offset({ point: origin, unit: 2 });
// @ts-expect-error: types are only in their module's namespace
export const bare: Point = origin;

// Fixed-width numbers (Int64, Int32) are numbers.
export async function storage(): Promise<number> {
  const usage: Shapes.Usage = await shapes.usage({ per_copy: { bytes: 3_000_000_000, files: 2 }, copies: 4 });
  return usage.bytes + usage.files;
}
// @ts-expect-error: Int64 is a number, not a bigint
shapes.usage({ per_copy: { bytes: 1n, files: 1 }, copies: 1 });
