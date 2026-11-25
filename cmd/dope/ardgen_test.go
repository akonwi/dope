package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/akonwi/dope/ffi/rpcargs"
)

// loadTestApp type-checks an app with a single rpc module.
func loadTestApp(t *testing.T, rpc string) (*app, *model) {
	t.Helper()
	a, m, err := loadTestFiles(t, map[string]string{"app/rpc/orders.ard": rpc})
	if err != nil {
		t.Fatal(err)
	}
	return a, m
}

// loadTestFiles writes files under a temporary directory and loads the app
// in its app/ directory ("shop", with no dependencies unless files gives
// app/ard.toml).
func loadTestFiles(t *testing.T, files map[string]string) (*app, *model, error) {
	t.Helper()
	root := t.TempDir()
	if _, ok := files["app/ard.toml"]; !ok {
		files["app/ard.toml"] = "name = \"shop\"\nard = \">= 0.48.0\"\n"
	}
	for rel, content := range files {
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a, err := findApp(filepath.Join(root, "app"))
	if err != nil {
		t.Fatal(err)
	}
	var diag strings.Builder
	l, err := loadRPC(a, &diag)
	if err != nil {
		t.Fatalf("%v\n%s", err, diag.String())
	}
	m, err := buildModel(a, l)
	return a, m, err
}

const ordersRPC = `
enum Size { small, medium, large }
enum Code { ok = 200, missing = 404 }

struct Line {
  sku: Str,
  #json(name: "qty")
  quantity: Int,
  size: Size,
  #json(skip: true)
  internal: Int,
  gift_note: Str?,
}

struct Category {
  name: Str,
  children: [Category],
}

struct Order {
  lines: [Line],
  tags: [Str: Bool],
  by_shelf: [Int: Size],
  photo: [Byte],
  weight: Float64,
}

fn place(order: Order, coupon: Str?) Int { 1 }
fn categorize(root: Category) Int { 2 }
fn status(code: Code) Bool { true }
fn ping() Str { "pong" }
`

func TestSchema(t *testing.T) {
	_, m := loadTestApp(t, ordersRPC)
	s := buildSchema(m)
	raw := schemaJSON(m)

	if args := s.Procedures["orders.ping"]; args == nil || len(args) != 0 {
		t.Errorf("procedures without parameters are listed with no arguments, got %#v", args)
	}
	place := s.Procedures["orders.place"]
	if len(place) != 2 || place[0].Name != "order" || place[1].Name != "coupon" || place[1].Type.Kind != rpcargs.KindMaybe {
		t.Errorf("orders.place arguments: %#v", place)
	}
	line := s.Types["shop/rpc/orders::Line"]
	var fields []string
	for _, f := range line.Fields {
		fields = append(fields, f.JSON)
	}
	if got := strings.Join(fields, ","); got != "gift_note,qty,size,sku" {
		t.Errorf("Line fields by JSON name without skipped ones: %s", got)
	}
	if code := s.Types["shop/rpc/orders::Code"]; !code.Enum || code.Open || len(code.Values) != 2 || code.Values[0] != 200 || code.Values[1] != 404 {
		t.Errorf("Code enum: %#v", code)
	}

	order := `{"order": {"lines": [{"sku": "a", "qty": 2, "size": 1}], "tags": {"x": true}, "by_shelf": {"3": 2}, "photo": "aGk=", "weight": 1.5}}`
	accept := []struct{ proc, body string }{
		{"orders.place", order},
		// #json(skip) fields are not on the wire, so they're unknown and dropped.
		{"orders.place", strings.Replace(order, `"sku": "a", `, `"sku": "a", "internal": 1, `, 1)},
		{"orders.categorize", `{"root": {"name": "a", "children": [{"name": "b", "children": []}]}}`},
		{"orders.status", `{"code": 404}`},
		{"orders.ping", ``},
		{"orders.ping", `{"x": 1}`},
	}
	for _, c := range accept {
		if _, err := rpcargs.Check([]byte(c.body), raw, c.proc); err != nil {
			t.Errorf("%s %s: %v", c.proc, c.body, err)
		}
	}
	reject := []struct{ proc, body, message string }{
		{"orders.place", strings.Replace(order, `"qty": 2`, `"quantity": 2`, 1),
			`order.lines[0].qty: missing field`},
		{"orders.place", strings.Replace(order, `"size": 1`, `"size": 3`, 1),
			`order.lines[0].size: expected Size (0, 1 or 2), got 3`},
		{"orders.place", strings.Replace(order, `{"3": 2}`, `{"three": 2}`, 1),
			`order.by_shelf: expected an Int key, got "three"`},
		{"orders.place", strings.Replace(order, `{"x": true}`, `{"x": "yes"}`, 1),
			`order.tags["x"]: expected Bool, got string`},
		{"orders.place", strings.Replace(order, `"aGk="`, `[104, 105]`, 1),
			`order.photo: expected [Byte], got array`},
		{"orders.place", strings.Replace(order, `, "weight": 1.5`, ``, 1),
			`order.weight: missing field`},
		{"orders.place", order[:len(order)-1] + `, "coupon": 5}`,
			`coupon: expected Str, got number`},
		{"orders.categorize", `{"root": {"name": "a", "children": [{"name": "b"}]}}`,
			`root.children[0].children: missing field`},
		{"orders.status", `{"code": 200.5}`, `code: expected Code (200 or 404), got 200.5`},
		{"orders.status", `{"code": 201}`, `code: expected Code (200 or 404), got 201`},
	}
	for _, c := range reject {
		_, err := rpcargs.Check([]byte(c.body), raw, c.proc)
		if err == nil || err.Error() != c.message {
			t.Errorf("%s %s:\n got %v\nwant %s", c.proc, c.body, err, c.message)
		}
	}
}

// Subscriptions are GETs from EventSource, which can't set headers: they
// take arguments from the query and skip the content type check.
func TestGeneratedWatchHandler(t *testing.T) {
	a, m := loadTestApp(t, ordersRPC)
	g := &ardGen{m: m, app: a, imports: map[string]string{}}
	for _, path := range a.RPCModules {
		g.alias(path)
	}
	p := m.Procs[0]
	p.Watch = p.Return
	var b strings.Builder
	g.handler(&b, p)
	out := b.String()
	want := fmt.Sprintf("  app.get(\"/_rpc/%s\", fn(request: dram::Request, response: &mut dram::Response) {\n"+
		"    mut args = %s{}\n    match dope::decode_query_args(request, schema(), \"%s\", &mut args) {\n", p.Route(), argsStruct(p), p.Route())
	if !strings.HasPrefix(out, want) || strings.Contains(out, "require_json") {
		t.Errorf("watch handler:\n%s\nwant prefix:\n%s", out, want)
	}
}

func TestGeneratedHandlers(t *testing.T) {
	a, m := loadTestApp(t, ordersRPC)
	out := generateArd(a, m)
	for _, want := range []string{
		"private struct OrdersPingArgs {}\n",
		"private struct OrdersPlaceArgs {\n  order: rpc_orders::Order?,\n  coupon: Str?,\n}\n",
		// POST procedures accept only JSON (the CSRF guard), then decode.
		"  app.post(\"/_rpc/orders.ping\", fn(request: dram::Request, response: &mut dram::Response) {\n" +
			"    if dope::require_json(request, response) {\n" +
			"      mut args = OrdersPingArgs{}\n      match dope::decode_args(request, schema(), \"orders.ping\", &mut args) {\n" +
			"        err(problem) => dope::reply_bad_input(response, problem),\n" +
			"        ok => response.json(200, [\"ok\": rpc_orders::ping()]),\n      }\n    }\n  })\n",
		"rpc_orders::place(args.order.expect(\"checked by decode_args\"), args.coupon)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("generated rpc.ard lacks:\n%s\n--- got ---\n%s", want, out)
		}
	}
	if got, want := strings.Count(out, "dope::require_json("), len(m.Procs); got != want {
		t.Errorf("%d handlers check the content type, want every POST handler (%d)", got, want)
	}
	if formatted := formatArd(out, "gen/rpc.ard"); formatted != out {
		t.Errorf("generated rpc.ard is not as `ard format` writes it")
	}
	if strings.Contains(out, "missing argument") {
		t.Errorf("decode_args reports missing arguments; the handlers should not")
	}

	// The schema literal is the schema once Ard's doubled braces are undone.
	start := strings.Index(out, "private fn schema() Str {\n  `")
	if start < 0 {
		t.Fatalf("no schema function in\n%s", out)
	}
	literal := out[start+len("private fn schema() Str {\n  `"):]
	literal = literal[:strings.Index(literal, "`\n}")]
	unescaped := strings.NewReplacer("{{", "{", "}}", "}").Replace(literal)
	if unescaped != schemaJSON(m) {
		t.Errorf("schema literal %s does not round-trip", literal)
	}
	var s rpcargs.Schema
	if err := json.Unmarshal([]byte(unescaped), &s); err != nil {
		t.Error(err)
	}
}

func TestArdStrings(t *testing.T) {
	cases := map[string][2]string{
		`{"a":"b"}`:   {`"{{\"a\":\"b\"}}"`, "`{{\"a\":\"b\"}}`"},
		"back`tick":   {"\"back`tick\"", "\"back`tick\""},
		"line\nbreak": {`"line\nbreak"`, `"line\nbreak"`},
		`C:\dir {x}`:  {`"C:\\dir {{x}}"`, "`C:\\dir {{x}}`"},
	}
	for in, want := range cases {
		if got := ardString(in); got != want[0] {
			t.Errorf("ardString(%q) = %s, want %s", in, got, want[0])
		}
		if got := ardRawString(in); got != want[1] {
			t.Errorf("ardRawString(%q) = %s, want %s", in, got, want[1])
		}
	}
}
