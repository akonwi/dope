package main

import (
	"strings"
	"testing"

	"github.com/akonwi/dope/ffi/rpcargs"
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
		"  export interface Page<T> {\n    items: T[];\n    next: number | null;\n  }\n",
		"  export interface Pair<A, B> {\n    label: string;\n    left: A;\n    right: B;\n  }\n",
		"scale(args: { page: Orders.Page<Orders.Line>; by: number }, options?: CallOptions): Promise<Orders.Page<Orders.Line>>;",
		"pairs(args: { lines: Orders.Page<string>[] }, options?: CallOptions): Promise<Orders.Pair<Orders.Line, Orders.Page<number>> | null>;",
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
	// Each type is in its module's namespace: a dependency's is named by
	// the path the app imports it by.
	contains(t, "rpc.d.ts", dts,
		"export declare namespace Geo {\n  export interface Point {\n    x: number;\n    y: number;\n  }\n",
		"export declare namespace Orders {\n  export interface Point {\n    lat: number;\n    lng: number;\n  }\n}\n",
		"export declare namespace GeoUnits {\n  export const Unit: {\n",
		"move(args: { to: Geo.Point; unit?: GeoUnits.Unit | null; near: Orders.Point }, options?: CallOptions): Promise<Geo.Point>;",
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

// The fixed-width numbers Ard has for Go interop cross the wire as JSON
// numbers, checked against their widths.
func TestFixedWidthNumbers(t *testing.T) {
	a, m := loadTestApp(t, `
struct File {
  size: Int64,
  mode: Uint32,
  offset: Int32?,
  flags: [Uint16],
  scale: Float32,
  raw: [Uint8],
  totals: [Str: Uint64],
}

fn stat(size: Int64, small: Int8, wide: Int16, count: Uint, tiny: Uint8, mask: Uint64?, like: File) File { like }
fn total(files: [File]) Int64 { Int64::from(0) }
`)
	ard, dts := generated(t, a, m)
	contains(t, "gen/rpc.ard", ard,
		"  size: Int64?,\n",
		"  small: Int8?,\n",
		"  count: Uint?,\n",
		"  mask: Uint64?,\n",
	)
	contains(t, "rpc.d.ts", dts,
		"  export interface File {\n    flags: number[];\n    mode: number;\n    offset: number | null;\n    raw: string /* base64 */;\n    scale: number;\n    size: number;\n    totals: Record<string, number>;\n  }\n",
		"stat(args: { size: number; small: number; wide: number; count: number; tiny: number; mask?: number | null; like: Orders.File }, options?: CallOptions): Promise<Orders.File>;",
		"total(args: { files: Orders.File[] }, options?: CallOptions): Promise<number>;",
	)

	raw := schemaJSON(m)
	file := `{"size": 1, "mode": 0, "flags": [], "scale": 1, "raw": "", "totals": {}}`
	ok := `{"size": 9007199254740993, "small": -128, "wide": 300, "count": 18446744073709551615, "tiny": 255, "mask": null, "like": ` + file + `}`
	if _, err := rpcargs.Check([]byte(ok), raw, "orders.stat"); err != nil {
		t.Error(err)
	}
	for body, want := range map[string]string{
		`{"size": 1.5, "small": 0, "wide": 0, "count": 0, "tiny": 0, "like": {}}`:                 "size: expected Int64, got 1.5",
		`{"size": 9223372036854775808, "small": 0, "wide": 0, "count": 0, "tiny": 0, "like": {}}`: "size: expected Int64, got 9223372036854775808",
		`{"size": 0, "small": 128, "wide": 0, "count": 0, "tiny": 0, "like": {}}`:                 "small: expected Int8, got 128",
		`{"size": 0, "small": 0, "wide": 0, "count": -1, "tiny": 0, "like": {}}`:                  "count: expected Uint, got -1",
		`{"size": 0, "small": 0, "wide": 0, "count": 0, "tiny": 256}`:                             "tiny: expected Uint8, got 256",
		`{"size": 0, "small": 0, "wide": 0, "count": 0, "tiny": 0, "mask": -1, "like": {}}`:       "mask: expected Uint64, got -1",
		`{"size": "1", "small": 0, "wide": 0, "count": 0, "tiny": 0, "like": {}}`:                 "size: expected Int64, got string",
	} {
		if _, err := rpcargs.Check([]byte(body), raw, "orders.stat"); err == nil || err.Error() != want {
			t.Errorf("%s: got %v, want %s", body, err, want)
		}
	}
	file = `{"size": 1, "mode": 0, "flags": [65536], "scale": 1, "raw": "", "totals": {}}`
	if _, err := rpcargs.Check([]byte(`{"files": [`+file+`]}`), raw, "orders.total"); err == nil || err.Error() != "files[0].flags[0]: expected Uint16, got 65536" {
		t.Errorf("a field's width is checked: %v", err)
	}
	file = `{"size": 1, "mode": 0, "flags": [], "scale": 3.5e38, "raw": "", "totals": {}}`
	if _, err := rpcargs.Check([]byte(`{"files": [`+file+`]}`), raw, "orders.total"); err == nil || err.Error() != "files[0].scale: expected Float32, got 3.5e38" {
		t.Errorf("Float32's range is checked: %v", err)
	}
	file = `{"size": 1, "mode": 0, "flags": [], "scale": 1, "raw": [1], "totals": {}}`
	if _, err := rpcargs.Check([]byte(`{"files": [`+file+`]}`), raw, "orders.total"); err == nil || !strings.Contains(err.Error(), "files[0].raw: expected [Byte]") {
		t.Errorf("[Uint8] is a base64 string, like [Byte]: %v", err)
	}
}

func TestUintptrIsRejected(t *testing.T) {
	_, _, err := loadTestFiles(t, map[string]string{"app/rpc/orders.ard": `
fn address(at: Uintptr) Int { 1 }
`})
	if want := `shop/rpc/orders::address: parameter at: type "Uintptr" cannot be sent as JSON`; err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("got %v, want %s", err, want)
	}
}

// Every wire type is named by its module's namespace, whatever the order of
// the procedures that reach it.
func TestWireTypeNamespaces(t *testing.T) {
	files := withFiles(geometryFiles, map[string]string{
		"app/orders.ard":       "struct Line { sku: Str }\n",
		"app/models/views.ard": "struct Card { title: Str }\nenum Tone { calm, loud }\n",
		"app/rpc/orders.ard": `
use geo
use shop/orders
use shop/models/views

enum Size { small, large }
struct Order { lines: [orders::Line], size: Size }

fn place(order: Order) Int { 1 }
fn card() views::Card { views::Card{title: "a"} }
fn tone(tone: views::Tone) geo::Thing { geo::Thing{n: 1} }
`,
		"app/rpc/users.ard": `
use shop/models/views

struct Line { name: Str }

fn line() Line { Line{name: "a"} }
fn card() views::Card { views::Card{title: "b"} }
`,
	})
	_, m, err := loadTestFiles(t, files)
	if err != nil {
		t.Fatal(err)
	}
	js, dts, err := generateClient(m)
	if err != nil {
		t.Fatal(err)
	}
	contains(t, "rpc.d.ts", dts,
		// rpc/orders.ard and orders.ard share Orders.
		"export declare namespace Orders {\n  export interface Order {\n    lines: Orders.Line[];\n    size: Orders.Size;\n  }\n",
		"  export interface Line {\n    sku: string;\n  }\n",
		"export declare namespace ModelsViews {\n  export interface Card {\n",
		"export declare namespace Users {\n  export interface Line {\n    name: string;\n  }\n}\n",
		// A package the app doesn't depend on directly: its path within that package.
		"export declare namespace Base {\n  export interface Thing {\n",
		"  place(args: { order: Orders.Order }, options?: CallOptions): Promise<number>;\n",
		"  tone(args: { tone: ModelsViews.Tone }, options?: CallOptions): Promise<Base.Thing>;\n",
		"  line(args?: {}, options?: CallOptions): Promise<Users.Line>;\n",
	)
	contains(t, "rpc.js", js,
		"export const Orders = Object.freeze({\n  Size: Object.freeze({\n    small: 0,\n    large: 1,\n  }),\n});\n",
		"export const ModelsViews = Object.freeze({\n  Tone: Object.freeze({\n",
	)
	// Namespaces without enums have no value.
	if strings.Contains(js, "export const Users") || strings.Contains(js, "export const Base") {
		t.Errorf("rpc.js declares a namespace without enums:\n%s", js)
	}

	// Reversing the procedures changes no name.
	for i, j := 0, len(m.Procs)-1; i < j; i, j = i+1, j-1 {
		m.Procs[i], m.Procs[j] = m.Procs[j], m.Procs[i]
	}
	_, reversed, err := generateClient(m)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Orders.Order", "Orders.Line", "Users.Line", "ModelsViews.Card", "ModelsViews.Tone", "Base.Thing"} {
		if strings.Count(reversed, name) != strings.Count(dts, name) {
			t.Errorf("%s: %d uses, %d after reversing the procedures", name, strings.Count(dts, name), strings.Count(reversed, name))
		}
	}
}

func TestWireTypeNamespaceClashes(t *testing.T) {
	for _, tc := range []struct {
		name  string
		files map[string]string
		want  string
	}{
		{
			"two modules of one namespace with one type name",
			map[string]string{
				"app/orders.ard":     "struct Line { sku: Str }\n",
				"app/rpc/orders.ard": "use shop/orders as o\n\nstruct Line { n: Int }\n\nfn a() o::Line { o::Line{sku: \"a\"} }\nfn b() Line { Line{n: 1} }\n",
			},
			"wire types shop/orders::Line and shop/rpc/orders::Line would both be Orders.Line in TypeScript; rename one",
		},
		{
			"a namespace the client already exports",
			map[string]string{
				"app/rpc_error.ard":  "struct Detail { n: Int }\n",
				"app/rpc/orders.ard": "use shop/rpc_error\n\nfn a() rpc_error::Detail { rpc_error::Detail{n: 1} }\n",
			},
			"the wire types of module shop/rpc_error would be namespace RpcError in TypeScript, which is already the client's own RpcError; rename the module",
		},
		{
			"a type parameter named like a namespace",
			map[string]string{
				"app/rpc/orders.ard": "struct Box { item: $Orders }\n\nfn a() Box<Int> { Box{item: 1} }\n",
			},
			"type parameter Orders of Orders.Box hides the TypeScript namespace Orders; rename it",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, m, err := loadTestFiles(t, tc.files)
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err := generateClient(m); err == nil || err.Error() != tc.want {
				t.Errorf("got %v\nwant %s", err, tc.want)
			}
		})
	}
}
