package main

import (
	"strings"
	"testing"

	"github.com/akonwi/still/ffi/rpcargs"
)

// generated runs both generators.
func generated(t *testing.T, a *app, m *model) (ard, dts string) {
	t.Helper()
	_, dts, err := generateClient(m)
	if err != nil {
		t.Fatal(err)
	}
	return generateArd(a, m), dts
}

func contains(t *testing.T, what, out string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(out, want) {
			t.Errorf("%s lacks:\n%s\n--- got ---\n%s", what, want, out)
		}
	}
}

func TestGenericStructs(t *testing.T) {
	a, m := loadTestApp(t, `
struct Line { sku: Str, qty: Int }
struct Page { items: [$T], next: Int? }
struct Pair { left: $A, right: $B, label: Str }

fn scale(page: Page<Line>, by: Int) Page<Line> { page }
fn pairs(lines: [Page<Str>]) Pair<Line, Page<Int>>? { Maybe::new() }
`)
	ard, dts := generated(t, a, m)
	contains(t, "gen/rpc.ard", ard,
		"  page: rpc_orders::Page<rpc_orders::Line>?,\n",
		"  lines: [rpc_orders::Page<Str>]?,\n",
	)
	contains(t, "rpc.d.ts", dts,
		"export interface Page<T> {\n  items: T[];\n  next: number | null;\n}\n",
		"export interface Pair<A, B> {\n  label: string;\n  left: A;\n  right: B;\n}\n",
		"scale(args: { page: Page<Line>; by: number }, options?: CallOptions): Promise<Page<Line>>;",
		"pairs(args: { lines: Page<string>[] }, options?: CallOptions): Promise<Pair<Line, Page<number>> | null>;",
	)
	if strings.Count(dts, "export interface Page") != 1 {
		t.Errorf("Page is declared once for all its instances:\n%s", dts)
	}

	s := buildSchema(m)
	if page := s.Types["shop/rpc/orders::Page<shop/rpc/orders::Line>"]; page.Name != "Page<Line>" || len(page.Fields) != 2 {
		t.Errorf("Page<Line> in the schema: %#v", page)
	}
	raw := schemaJSON(m)
	if _, err := rpcargs.Check([]byte(`{"page": {"items": [{"sku": "a", "qty": 1}], "next": null}, "by": 2}`), raw, "orders.scale"); err != nil {
		t.Error(err)
	}
	_, err := rpcargs.Check([]byte(`{"page": {"items": [{"sku": 5, "qty": 1}]}, "by": 2}`), raw, "orders.scale")
	if want := "page.items[0].sku: expected Str, got number"; err == nil || err.Error() != want {
		t.Errorf("got %v, want %s", err, want)
	}
	_, err = rpcargs.Check([]byte(`{"page": {"next": 1}, "by": 2}`), raw, "orders.scale")
	if want := "page.items: missing field"; err == nil || err.Error() != want {
		t.Errorf("got %v, want %s", err, want)
	}
}

// geometry is a dependency package with a main module and a submodule; it
// depends on base, which the app doesn't declare.
var geometryFiles = map[string]string{
	"app/ard.toml":          "name = \"shop\"\nard = \">= 0.48.0\"\n\n[dependencies]\ngeo = { path = \"../geometry\" }\n",
	"geometry/ard.toml":     "name = \"geometry\"\nard = \">= 0.48.0\"\n\n[dependencies]\nbase = { path = \"../base\" }\n",
	"geometry/geometry.ard": "use base\n\nstruct Point { x: Int, y: Int }\nstruct Holder { thing: base::Thing }\ntype Thing = base::Thing\n",
	"geometry/units.ard":    "enum Unit { px, mm }\n",
	"base/ard.toml":         "name = \"base\"\nard = \">= 0.48.0\"\n",
	"base/base.ard":         "struct Thing { n: Int }\n",
}

func withFiles(base map[string]string, extra map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range base {
		out[k] = v
	}
	for k, v := range extra {
		out[k] = v
	}
	return out
}

func TestDependencyTypes(t *testing.T) {
	a, m, err := loadTestFiles(t, withFiles(geometryFiles, map[string]string{"app/rpc/orders.ard": `
use geo
use geo/units

struct Point { lat: Float64, lng: Float64 }

fn move(to: geo::Point, unit: units::Unit?, near: Point) geo::Point { to }
fn hold(holders: [geo::Holder]) Int { holders.size() }
`}))
	if err != nil {
		t.Fatal(err)
	}
	ard, dts := generated(t, a, m)
	contains(t, "gen/rpc.ard", ard,
		"use geo as m_geo\n",
		"use geo/units as m_geo_units\n",
		"  to: m_geo::Point?,\n  unit: m_geo_units::Unit?,\n  near: rpc_orders::Point?,\n",
		// Holder's field types needn't be named, so base needn't be imported.
		"  holders: [m_geo::Holder]?,\n",
	)
	if strings.Contains(ard, "use _pkg_") {
		t.Errorf("gen/rpc.ard imports an internal module path:\n%s", ard)
	}
	// The app's own Point keeps its name; the dependency's is prefixed by
	// the path the app imports it by.
	contains(t, "rpc.d.ts", dts,
		"export interface GeoPoint {\n  x: number;\n  y: number;\n}\n",
		"export interface Point {\n  lat: number;\n  lng: number;\n}\n",
		"move(args: { to: GeoPoint; unit?: Unit | null; near: Point }, options?: CallOptions): Promise<GeoPoint>;",
	)
	if _, err := rpcargs.Check([]byte(`{"to": {"x": 1, "y": 2}, "unit": 1, "near": {"lat": 0, "lng": 0}}`), schemaJSON(m), "orders.move"); err != nil {
		t.Error(err)
	}

	_, _, err = loadTestFiles(t, withFiles(geometryFiles, map[string]string{"app/rpc/orders.ard": `
use geo

fn take(thing: geo::Thing) Int { thing.n }
fn give() geo::Thing { geo::Thing{n: 1} }
`}))
	want := "shop/rpc/orders::take: parameter thing: Thing comes from a package the app does not depend on directly; add that package to ard.toml to use Thing in a parameter type"
	if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "give") {
		t.Errorf("transitive dependency types are fine as results but not parameters, got:\n%v", err)
	}
}

func TestUnionsAreRejected(t *testing.T) {
	_, _, err := loadTestFiles(t, map[string]string{"app/rpc/orders.ard": `
struct Circle { radius: Float64 }
struct Square { side: Float64 }
type Shape = Circle | Square
struct Drawing { shapes: [Shape] }
fn draw(drawing: Drawing) Int { 1 }
fn pick(shape: Shape?) Int { 1 }
fn shape() Shape { Circle{radius: 1.0} }
fn shapes() [Shape]!Str { Result::ok([]) }
type Label = Str | Int
fn label() Label { 1 }
`})
	const fix = "cannot cross the wire; use a struct with a kind field (an enum) instead"
	want := "unsupported rpc signatures:\n" +
		"  shop/rpc/orders::draw: parameter drawing: Drawing.shapes: union Shape " + fix + "\n" +
		"  shop/rpc/orders::pick: parameter shape: union Shape " + fix + "\n" +
		"  shop/rpc/orders::shape: return type: union Shape " + fix + "\n" +
		"  shop/rpc/orders::shapes: return type: union Shape " + fix + "\n" +
		"  shop/rpc/orders::label: return type: union Label " + fix
	if err == nil || err.Error() != want {
		t.Errorf("got:\n%v\nwant:\n%s", err, want)
	}
}
