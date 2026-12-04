package main

import (
	"fmt"
	"sort"
	"strings"

	"github.com/akonwi/ard/compiler/air"
	"github.com/akonwi/ard/compiler/formatter"
)

// ardGen writes gen/rpc.ard: argument structs, decoding, dispatch, and
// serving of the generated client.
type ardGen struct {
	m       *model
	app     *app
	imports map[string]string // module path -> alias
}

func generateArd(a *app, m *model) string {
	g := &ardGen{m: m, app: a, imports: map[string]string{}}
	for _, path := range a.RPCModules {
		g.alias(path)
	}

	var body strings.Builder
	// Procedures without parameters get an empty struct too, so their
	// calls are checked the same way (e.g. malformed JSON is a 400).
	for _, p := range m.Procs {
		wire := p.WireParams()
		if len(wire) == 0 {
			fmt.Fprintf(&body, "private struct %s {}\n\n", argsStruct(p))
			continue
		}
		fmt.Fprintf(&body, "private struct %s {\n", argsStruct(p))
		for _, prm := range wire {
			fmt.Fprintf(&body, "  %s: %s,\n", prm.Name, g.optional(prm.Type))
		}
		body.WriteString("}\n\n")
	}

	body.WriteString("// Every procedure's parameters, for dope::decode_args.\n")
	fmt.Fprintf(&body, "private fn schema() Str {\n  %s\n}\n\n", ardRawString(schemaJSON(m)))

	body.WriteString("// Register every rpc procedure and the generated client on `app`.\n")
	body.WriteString("fn register(app: &mut dram::App) {\n")
	body.WriteString("  dope::serve_file(app, \"/_dope/rpc.js\", client_files, \"gen/client/rpc.js\", \"text/javascript; charset=utf-8\")\n")
	body.WriteString("  dope::serve_file(app, \"/_dope/rpc.d.ts\", client_files, \"gen/client/rpc.d.ts\", \"text/plain; charset=utf-8\")\n")
	for _, p := range m.Procs {
		body.WriteString("\n")
		g.handler(&body, p)
	}
	body.WriteString("}\n")

	var out strings.Builder
	out.WriteString(generatedBanner + "\n")
	out.WriteString("use ard/embed\nuse dram\nuse dope\n")
	for _, p := range m.Procs {
		if p.IsWatch() {
			out.WriteString("use dope/live\n")
			break
		}
	}
	paths := make([]string, 0, len(g.imports))
	for path := range g.imports {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	for _, path := range paths {
		fmt.Fprintf(&out, "use %s as %s\n", path, g.imports[path])
	}
	out.WriteString("\nlet client_files = embed::fs([\"gen/client\"])\n\n")
	out.WriteString(body.String())
	return formatArd(out.String(), "gen/rpc.ard")
}

// formatArd runs Ard's formatter, so generated code reads like code
// `ard format` would leave alone. Source the formatter can't parse is
// returned as is: the compiler then reports the problem with a location.
func formatArd(src, name string) string {
	formatted, err := formatter.Format([]byte(src), name)
	if err != nil {
		return src
	}
	return string(formatted)
}

func argsStruct(p procedure) string {
	return pascal(p.Group) + pascal(p.Name) + "Args"
}

func (g *ardGen) alias(path string) string {
	if path == "dram" {
		return "dram"
	}
	if alias, ok := g.imports[path]; ok {
		return alias
	}
	var alias string
	if strings.HasPrefix(path, g.app.Package+"/rpc/") {
		alias = "rpc_" + strings.TrimPrefix(path, g.app.Package+"/rpc/")
	} else {
		alias = "m_" + strings.NewReplacer("/", "_", "-", "_", ".", "_").Replace(path)
	}
	g.imports[path] = alias
	return alias
}

// optional renders the type of an argument-struct field. Every field is
// optional so the struct literal needs no zero values; decode_args checks
// that required arguments are present.
func (g *ardGen) optional(id air.TypeID) string {
	if g.m.T(id).Kind == air.TypeMaybe {
		return g.typeExpr(id)
	}
	return g.typeExpr(id) + "?"
}

func (g *ardGen) typeExpr(id air.TypeID) string {
	t := g.m.T(id)
	switch t.Kind {
	case air.TypeInt:
		return "Int"
	case air.TypeFloat64:
		return "Float64"
	case air.TypeBool:
		return "Bool"
	case air.TypeStr:
		return "Str"
	case air.TypeByte:
		return "Byte"
	case air.TypeScalar:
		return t.Name
	case air.TypeAny:
		return "Any"
	case air.TypeList:
		return "[" + g.typeExpr(t.Elem) + "]"
	case air.TypeMap:
		return "[" + g.typeExpr(t.Key) + ": " + g.typeExpr(t.Value) + "]"
	case air.TypeMaybe:
		return g.typeExpr(t.Elem) + "?"
	case air.TypeStruct, air.TypeEnum:
		module, ok := g.m.importPath(t.ModulePath)
		if !ok {
			panic(fmt.Sprintf("dope: %s cannot be imported; model.checkWire should have rejected it", t.Name))
		}
		if t.Generic != air.NoType {
			args := make([]string, len(t.GenericArgs))
			for i, arg := range t.GenericArgs {
				args[i] = g.typeExpr(arg)
			}
			return g.alias(module) + "::" + g.m.T(t.Generic).Name + "<" + strings.Join(args, ", ") + ">"
		}
		return g.alias(module) + "::" + t.Name
	}
	panic(fmt.Sprintf("dope: no Ard type expression for kind %d", t.Kind))
}

func (g *ardGen) handler(b *strings.Builder, p procedure) {
	// Subscriptions are event streams, which browsers open with GET and
	// arguments in the query string.
	method, decode := "post", "dope::decode_args"
	if p.IsWatch() {
		method, decode = "get", "dope::decode_query_args"
	}
	fmt.Fprintf(b, "  app.%s(\"/_rpc/%s\", fn(request: dram::Request, response: &mut dram::Response) {\n", method, p.Route())
	indent := "    "
	if method == "post" {
		// CSRF guard: only JSON, which cross-site forms can't send and
		// cross-origin fetch can't send without a CORS preflight.
		b.WriteString("    if dope::require_json(request, response) {\n")
		indent = "      "
	}
	fmt.Fprintf(b, "%smut args = %s{}\n", indent, argsStruct(p))
	fmt.Fprintf(b, "%smatch %s(request, schema(), %s, &mut args) {\n", indent, decode, ardString(p.Route()))
	fmt.Fprintf(b, "%s  err(problem) => dope::reply_bad_input(response, problem),\n", indent)
	fmt.Fprintf(b, "%s  ok => {\n", indent)
	g.reply(b, p, indent+"    ")
	fmt.Fprintf(b, "%s  },\n", indent)
	fmt.Fprintf(b, "%s}\n", indent)
	if method == "post" {
		b.WriteString("    }\n")
	}
	b.WriteString("  })\n")
}

func (g *ardGen) call(p procedure) string {
	args := make([]string, 0, len(p.Params))
	for _, prm := range p.Params {
		switch prm.Kind {
		case paramRequest:
			args = append(args, "request")
		case paramResponse:
			args = append(args, "response")
		default:
			if g.m.T(prm.Type).Kind == air.TypeMaybe {
				args = append(args, "args."+prm.Name)
			} else {
				// decode_args rejects calls missing a required argument.
				args = append(args, fmt.Sprintf("args.%s.expect(\"checked by decode_args\")", prm.Name))
			}
		}
	}
	return fmt.Sprintf("%s::%s(%s)", g.alias(p.Module), p.Name, strings.Join(args, ", "))
}

func (g *ardGen) reply(b *strings.Builder, p procedure, indent string) {
	call := g.call(p)
	switch {
	case p.IsWatch():
		fmt.Fprintf(b, "%slive::serve(request, response, %s)\n", indent, call)
	case g.m.isVoid(p.Return):
		fmt.Fprintf(b, "%s%s\n", indent, call)
		fmt.Fprintf(b, "%sdope::reply_void(response)\n", indent)
	case g.m.T(p.Return).Kind == air.TypeResult:
		t := g.m.T(p.Return)
		fmt.Fprintf(b, "%smatch %s {\n", indent, call)
		if g.m.isVoid(t.Value) {
			fmt.Fprintf(b, "%s  ok => dope::reply_void(response),\n", indent)
		} else {
			fmt.Fprintf(b, "%s  ok(value) => response.json(200, [\"ok\": value]),\n", indent)
		}
		fmt.Fprintf(b, "%s  err(error) => response.json(200, [\"err\": error]),\n", indent)
		fmt.Fprintf(b, "%s}\n", indent)
	default:
		fmt.Fprintf(b, "%sresponse.json(200, [\"ok\": %s])\n", indent, call)
	}
}

func pascal(s string) string {
	parts := strings.FieldsFunc(s, func(r rune) bool { return r == '_' || r == '-' || r == '.' })
	for i, part := range parts {
		parts[i] = strings.ToUpper(part[:1]) + part[1:]
	}
	return strings.Join(parts, "")
}

// ardString renders s as an Ard string literal: braces are doubled so they
// are not interpolation.
func ardString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '{':
			b.WriteString("{{")
		case '}':
			b.WriteString("}}")
		case '\n':
			b.WriteString(`\n`)
		case '\t':
			b.WriteString(`\t`)
		case '\r':
			b.WriteString(`\r`)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// ardRawString renders s as a one-line Ard raw string literal, which reads
// better for JSON. It falls back to ardString when s contains a backtick or
// a line break.
func ardRawString(s string) string {
	if strings.ContainsAny(s, "`\r\n") {
		return ardString(s)
	}
	return "`" + strings.NewReplacer("{", "{{", "}", "}}").Replace(s) + "`"
}
