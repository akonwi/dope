package rpcargs

import (
	"encoding/json"
	"strings"
	"testing"
)

func ref(name string) Type         { return Type{Kind: KindRef, Ref: name} }
func maybe(t Type) Type            { return Type{Kind: KindMaybe, Elem: &t} }
func listOf(t Type) Type           { return Type{Kind: KindList, Elem: &t} }
func mapOf(t Type) Type            { return Type{Kind: KindMap, Elem: &t} }
func intMapOf(t Type) Type         { return Type{Kind: KindMap, Elem: &t, IntKeys: true} }
func prim(kind string) Type        { return Type{Kind: kind} }
func field(n string, t Type) Field { return Field{JSON: n, Type: t} }

var testSchema = Schema{
	Procedures: map[string][]Arg{
		"todos.add":    {{Name: "todo", Type: ref("m::NewTodo")}},
		"todos.toggle": {{Name: "id", Type: prim(KindInt)}},
		"todos.search": {{Name: "query", Type: maybe(prim(KindStr))}, {Name: "limit", Type: maybe(prim(KindInt))}},
		"todos.list":   {},
		"todos.sized": {
			{Name: "i8", Type: maybe(prim(KindInt8))},
			{Name: "i16", Type: maybe(prim(KindInt16))},
			{Name: "i32", Type: maybe(prim(KindInt32))},
			{Name: "i64", Type: maybe(prim(KindInt64))},
			{Name: "u", Type: maybe(prim(KindUint))},
			{Name: "u8", Type: maybe(prim(KindUint8))},
			{Name: "u16", Type: maybe(prim(KindUint16))},
			{Name: "u32", Type: maybe(prim(KindUint32))},
			{Name: "u64", Type: maybe(listOf(prim(KindUint64)))},
			{Name: "f32", Type: maybe(prim(KindFloat32))},
		},
		"todos.bulk": {
			{Name: "todos", Type: listOf(ref("m::NewTodo"))},
			{Name: "counts", Type: maybe(mapOf(prim(KindInt)))},
			{Name: "by_id", Type: maybe(intMapOf(ref("m::Priority")))},
			{Name: "blob", Type: maybe(prim(KindBytes))},
			{Name: "small", Type: maybe(prim(KindByte))},
			{Name: "ratio", Type: maybe(prim(KindFloat))},
			{Name: "flag", Type: maybe(prim(KindBool))},
			{Name: "extra", Type: maybe(prim(KindAny))},
			{Name: "status", Type: maybe(ref("m::Status"))},
			{Name: "tree", Type: maybe(ref("m::Node"))},
		},
	},
	Types: map[string]Named{
		"m::NewTodo": {Name: "NewTodo", Fields: []Field{
			field("title", prim(KindStr)),
			field("priority", ref("m::Priority")),
			field("note", maybe(prim(KindStr))),
			field("display name", maybe(prim(KindStr))),
		}},
		"m::Priority": {Name: "Priority", Enum: true, Values: []int{0, 1, 2}},
		"m::Status":   {Name: "Status", Enum: true, Values: []int{200, 404}, Open: true},
		"m::Node": {Name: "Node", Fields: []Field{
			field("value", prim(KindInt)),
			field("children", listOf(ref("m::Node"))),
		}},
	},
}

func schemaJSON(t *testing.T) string {
	t.Helper()
	raw, err := json.Marshal(testSchema)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestCheck(t *testing.T) {
	schema := schemaJSON(t)
	cases := []struct {
		proc, body string
		message    string // "" means accepted
		path       string
	}{
		// accepted
		{"todos.toggle", `{"id": 3}`, "", ""},
		{"todos.list", ``, "", ""},
		{"todos.list", `{}`, "", ""},
		{"todos.search", ``, "", ""},
		{"todos.search", `{"query": null, "limit": 5}`, "", ""},
		{"todos.add", `{"todo": {"title": "a", "priority": 2}}`, "", ""},
		{"todos.add", `{"todo": {"title": "a", "priority": 0, "note": null, "display name": "x"}}`, "", ""},
		{"todos.bulk", `{"todos": [], "counts": {"a": 1}, "by_id": {"7": 1}, "blob": "aGk=", "small": 255,
			"ratio": 1.5e3, "flag": true, "extra": {"any": [1, {"x": null}]}, "status": 418,
			"tree": {"value": 1, "children": [{"value": 2, "children": []}]}}`, "", ""},

		{"todos.sized", `{"i8": -128, "i16": 32767, "i32": -2147483648, "i64": 9223372036854775807, "u": 18446744073709551615,
			"u8": 255, "u16": 65535, "u32": 4294967295, "u64": [0, 18446744073709551615], "f32": 3.4e38}`, "", ""},
		{"todos.sized", `{"i64": -9223372036854775808, "f32": -1.5}`, "", ""},

		// fixed-width numbers must fit
		{"todos.sized", `{"i8": 128}`, "i8: expected Int8, got 128", "i8"},
		{"todos.sized", `{"i16": -32769}`, "i16: expected Int16, got -32769", "i16"},
		{"todos.sized", `{"i32": 2147483648}`, "i32: expected Int32, got 2147483648", "i32"},
		{"todos.sized", `{"i64": 9223372036854775808}`, "i64: expected Int64, got 9223372036854775808", "i64"},
		{"todos.sized", `{"i64": 1.5}`, "i64: expected Int64, got 1.5", "i64"},
		{"todos.sized", `{"i64": 1e3}`, "i64: expected Int64, got 1e3", "i64"},
		{"todos.sized", `{"i64": "1"}`, "i64: expected Int64, got string", "i64"},
		{"todos.sized", `{"u": -1}`, "u: expected Uint, got -1", "u"},
		{"todos.sized", `{"u8": 256}`, "u8: expected Uint8, got 256", "u8"},
		{"todos.sized", `{"u16": 65536}`, "u16: expected Uint16, got 65536", "u16"},
		{"todos.sized", `{"u32": 4294967296}`, "u32: expected Uint32, got 4294967296", "u32"},
		{"todos.sized", `{"u64": [1, 18446744073709551616]}`, "u64[1]: expected Uint64, got 18446744073709551616", "u64[1]"},
		{"todos.sized", `{"u64": [1, "2"]}`, "u64[1]: expected Uint64, got string", "u64[1]"},
		{"todos.sized", `{"f32": 3.5e38}`, "f32: expected Float32, got 3.5e38", "f32"},
		{"todos.sized", `{"f32": true}`, "f32: expected Float32, got boolean", "f32"},

		// malformed
		{"todos.toggle", `{bad`, "malformed JSON: invalid character 'b' looking for beginning of object key string", ""},
		{"todos.toggle", `{"id": 1} trailing`, "malformed JSON: invalid character 't' after top-level value", ""},
		{"todos.toggle", `[1]`, "expected an object of named arguments, got array", ""},
		{"todos.toggle", `"x"`, "expected an object of named arguments, got string", ""},

		// top-level arguments
		{"todos.search", `{"q": {"x": [1, {"y": null}]}}`, "", ""},
		{"todos.toggle", `{}`, "missing argument: id", "id"},
		{"todos.toggle", `{"id": null}`, "missing argument: id", "id"},
		{"todos.toggle", `{"id": 1, "id": 2}`, "duplicate argument: id", "id"},
		{"todos.toggle", `{"id": "x"}`, "id: expected Int, got string", "id"},
		{"todos.toggle", `{"id": 1.5}`, "id: expected Int, got 1.5", "id"},
		{"todos.toggle", `{"id": 99999999999999999999}`, "id: expected Int, got 99999999999999999999", "id"},
		{"todos.toggle", `{"id": true}`, "id: expected Int, got boolean", "id"},
		{"todos.search", `{"query": 5}`, "query: expected Str, got number", "query"},

		// inside structs
		{"todos.add", `{"todo": {"title": "a", "priority": 1, "bogus": {"title": 5}}}`, "", ""},
		{"todos.add", `{"todo": {"Title": 5, "title": "a", "priority": 1}}`, "", ""},
		{"todos.add", `{"todo": {"Title": "a", "priority": 1}}`, "todo.title: missing field", "todo.title"},
		{"todos.add", `{"todo": {"title": 5, "priority": 1}}`, "todo.title: expected Str, got number", "todo.title"},
		{"todos.add", `{"todo": {"title": null, "priority": 1}}`, "todo.title: expected Str, got null", "todo.title"},
		{"todos.add", `{"todo": {"title": "a"}}`, "todo.priority: missing field", "todo.priority"},
		{"todos.add", `{"todo": {"title": "a", "title": "b", "priority": 1}}`, "todo.title: duplicate field", "todo.title"},
		{"todos.add", `{"todo": {"title": "a", "priority": "high"}}`, "todo.priority: expected Priority (0, 1 or 2), got string", "todo.priority"},
		{"todos.add", `{"todo": {"title": "a", "priority": 7}}`, "todo.priority: expected Priority (0, 1 or 2), got 7", "todo.priority"},
		{"todos.add", `{"todo": {"title": "a", "priority": -1}}`, "todo.priority: expected Priority (0, 1 or 2), got -1", "todo.priority"},
		{"todos.add", `{"todo": {"title": "a", "priority": 1, "note": 3}}`, "todo.note: expected Str, got number", "todo.note"},
		{"todos.add", `{"todo": "x"}`, "todo: expected NewTodo, got string", "todo"},
		{"todos.add", `{"todo": [1]}`, "todo: expected NewTodo, got array", "todo"},

		// lists, maps, and other kinds
		{"todos.bulk", `{"todos": {}}`, "todos: expected [NewTodo], got object", "todos"},
		{"todos.bulk", `{"todos": [{"title": "a", "priority": 1}, {"title": "b", "priority": 7}]}`,
			"todos[1].priority: expected Priority (0, 1 or 2), got 7", "todos[1].priority"},
		{"todos.bulk", `{"todos": [], "counts": {"a": 1, "b": "2"}}`, `counts["b"]: expected Int, got string`, `counts["b"]`},
		{"todos.bulk", `{"todos": [], "counts": {"a": 1, "a": 2}}`, `counts["a"]: duplicate key`, `counts["a"]`},
		{"todos.bulk", `{"todos": [], "counts": []}`, `counts: expected [Str: Int], got array`, "counts"},
		{"todos.bulk", `{"todos": [], "by_id": {"x": 1}}`, `by_id: expected an Int key, got "x"`, `by_id["x"]`},
		{"todos.bulk", `{"todos": [], "by_id": {"3": 9}}`, `by_id[3]: expected Priority (0, 1 or 2), got 9`, `by_id[3]`},
		{"todos.bulk", `{"todos": [], "blob": "!!"}`, `blob: expected [Byte] as a base64 string, got invalid base64`, "blob"},
		{"todos.bulk", `{"todos": [], "small": 256}`, `small: expected Byte, got 256`, "small"},
		{"todos.bulk", `{"todos": [], "ratio": "1"}`, `ratio: expected Float64, got string`, "ratio"},
		{"todos.bulk", `{"todos": [], "flag": 1}`, `flag: expected Bool, got number`, "flag"},
		{"todos.bulk", `{"todos": [], "status": 1.5}`, `status: expected Status, got 1.5`, "status"},
		{"todos.bulk", `{"todos": [], "tree": {"value": 1, "children": [{"value": 2, "children": [{"value": "x", "children": []}]}]}}`,
			`tree.children[0].children[0].value: expected Int, got string`, "tree.children[0].children[0].value"},
		{"todos.bulk", `{"todos": [], "by_id": {"1": 0, "01": 1}}`, `by_id[1]: duplicate key`, `by_id[1]`},
		{"todos.bulk", `{"todos": [], "by_id": {"0": 0, "-0": 1}}`, `by_id[0]: duplicate key`, `by_id[0]`},
		{"todos.bulk", `{"todos": [], "extra": 1e400}`, `extra: number out of range, got 1e400`, "extra"},
		{"todos.bulk", `{"todos": [], "extra": {"a": [1, {"b": -1e999}]}}`,
			`extra["a"][1]["b"]: number out of range, got -1e999`, `extra["a"][1]["b"]`},
		{"todos.bulk", `{"todos": [], "extra": {"a": {"x": 1, "x": 2}}}`, `extra["a"]["x"]: duplicate key`, `extra["a"]["x"]`},
	}
	for _, c := range cases {
		_, err := Check([]byte(c.body), schema, c.proc)
		if c.message == "" {
			if err != nil {
				t.Errorf("%s %s: unexpected error %q", c.proc, c.body, err)
			}
			continue
		}
		if err == nil {
			t.Errorf("%s %s: accepted, want %q", c.proc, c.body, c.message)
			continue
		}
		if err.Error() != c.message {
			t.Errorf("%s %s:\n got %q\nwant %q", c.proc, c.body, err.Error(), c.message)
		}
		if Path(err) != c.path {
			t.Errorf("%s %s: path %q, want %q", c.proc, c.body, Path(err), c.path)
		}
	}
}

func TestUnknownKeysAreDropped(t *testing.T) {
	schema := schemaJSON(t)
	cases := map[string]string{
		`{"id": 1, "extra": {"a": [1, 2]}, "more": null}`: `{"id":1}`,
		`{"extra": 1, "id": 2}`:                           `{"id":2}`,
		`{"x": 1}`:                                        `{}`,
	}
	for in, want := range cases {
		proc := "todos.toggle"
		if want == `{}` {
			proc = "todos.list"
		}
		got, err := Check([]byte(in), schema, proc)
		if err != nil || string(got) != want {
			t.Errorf("%s: got %s, %v; want %s", in, got, err, want)
		}
	}
	got, err := Check([]byte(`{"todos": [{"title": "a<b", "Title": 5, "priority": 1, "x": {}}],
		"counts": {"A": 1, "a": 2}, "extra": {"k": [true, null, 1.5e3]}}`), schema, "todos.bulk")
	want := `{"todos":[{"title":"a\u003cb","priority":1}],"counts":{"A":1,"a":2},"extra":{"k":[true,null,1.5e3]}}`
	if err != nil || string(got) != want {
		t.Errorf("cleaned bulk:\n got %s, %v\nwant %s", got, err, want)
	}
}

func TestDecode(t *testing.T) {
	schema := schemaJSON(t)
	var target struct {
		Todo *struct {
			Title    string `json:"title"`
			Priority int    `json:"priority"`
		} `json:"todo"`
	}
	if err := Decode(nil, schema, "todos.add", &target); err == nil || err.Error() != "missing argument: todo" {
		t.Fatalf("empty body: %v", err)
	}
	if err := Decode([]byte(`{"todo": {"title": "milk", "priority": 2}}`), schema, "todos.add", &target); err != nil {
		t.Fatal(err)
	}
	if target.Todo == nil || target.Todo.Title != "milk" || target.Todo.Priority != 2 {
		t.Fatalf("decoded %+v", target.Todo)
	}
	// encoding/json would match "TITLE" to title case-insensitively; it is
	// dropped before decoding instead.
	target.Todo = nil
	if err := Decode([]byte(`{"todo": {"title": "milk", "TITLE": "eggs", "priority": 0}}`), schema, "todos.add", &target); err != nil {
		t.Fatal(err)
	}
	if target.Todo.Title != "milk" {
		t.Errorf("unknown TITLE overrode title: %+v", target.Todo)
	}
	target.Todo = nil
	if err := Decode([]byte(`{"todo": {"title": "milk", "Title": 5, "priority": 0}}`), schema, "todos.add", &target); err != nil {
		t.Errorf("unknown Title with another type: %v", err)
	}
}

func TestSchemaProblems(t *testing.T) {
	if _, err := Check(nil, "{", "x"); err == nil || !strings.Contains(err.Error(), "invalid rpc schema") {
		t.Errorf("bad schema: %v", err)
	}
	_, err := Check(nil, schemaJSON(t), "todos.nope")
	if err == nil || !strings.Contains(err.Error(), "run `dope gen`") {
		t.Errorf("unknown procedure: %v", err)
	}
	if Rejected(err) || Path(err) != "" {
		t.Errorf("schema problems are not rejected input")
	}
	if _, err := Check([]byte(`{"id": "x"}`), schemaJSON(t), "todos.toggle"); !Rejected(err) {
		t.Errorf("input problems are rejected input: %v", err)
	}
}

func TestIsJSON(t *testing.T) {
	for _, c := range []struct {
		contentType string
		want        bool
	}{
		{"application/json", true},
		{"application/json; charset=utf-8", true},
		{"Application/JSON;charset=UTF-8", true},
		{" application/json ", true},
		{"", false},
		{"text/plain", false},
		{"text/plain; charset=utf-8", false},
		{"application/x-www-form-urlencoded", false},
		{"multipart/form-data; boundary=x", false},
		{"application/json-patch+json", false},
		{"application/jsonx", false},
		{"application/json; charset", false},
	} {
		if got := IsJSON([]string{c.contentType}); got != c.want {
			t.Errorf("IsJSON(%q) = %v, want %v", c.contentType, got, c.want)
		}
	}
	for _, values := range [][]string{nil, {"application/json", "text/plain"}, {"application/json", "application/json"}} {
		if IsJSON(values) {
			t.Errorf("IsJSON(%q) = true, want false", values)
		}
	}
}
