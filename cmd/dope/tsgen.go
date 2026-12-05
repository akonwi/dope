package main

import (
	"fmt"
	"strings"

	"github.com/akonwi/ard/compiler/air"
)

// tsGen writes gen/client/rpc.js and gen/client/rpc.d.ts.
type tsGen struct {
	m     *model
	names map[air.TypeID]string
}

// reservedNames are the client's own exports, which no namespace may take.
var reservedNames = []string{"RpcError", "CallOptions", "WatchOptions", "HeadersOption", "Unsubscribe", "configure"}

func generateClient(m *model) (js string, dts string, err error) {
	g := &tsGen{m: m, names: map[air.TypeID]string{}}
	named := m.namedTypes()

	// Every type is declared in its module's namespace (Todos.Todo), so a
	// name depends only on where the type is defined. Modules with the same
	// namespace, such as rpc/todos.ard and todos.ard, share it.
	taken := map[string]string{}
	for _, name := range reservedNames {
		taken[name] = "the client's own " + name
	}
	for _, p := range m.Procs {
		taken[p.Group] = "the procedures of rpc/" + p.Group + ".ard"
	}
	namespaces := []string{}
	members := map[string][]air.TypeID{}
	owner := map[string]air.TypeID{}
	for _, id := range named {
		t := m.T(id)
		ns := m.namespace(t.ModulePath)
		if !isIdentifier(ns) {
			return "", "", fmt.Errorf("module %s has no TypeScript namespace name: %q is not an identifier", m.displayModule(t.ModulePath), ns)
		}
		if what, clash := taken[ns]; clash {
			return "", "", fmt.Errorf("the wire types of module %s would be namespace %s in TypeScript, which is already %s; rename the module", m.displayModule(t.ModulePath), ns, what)
		}
		name := ns + "." + t.Name
		if other, clash := owner[name]; clash && other != id {
			return "", "", fmt.Errorf("wire types %s::%s and %s::%s would both be %s in TypeScript; rename one", m.displayModule(m.T(other).ModulePath), t.Name, m.displayModule(t.ModulePath), t.Name, name)
		}
		owner[name] = id
		g.names[id] = name
		if _, ok := members[ns]; !ok {
			namespaces = append(namespaces, ns)
		}
		members[ns] = append(members[ns], id)
	}
	// A type parameter named like a namespace would hide it in the
	// struct's own fields.
	for _, id := range named {
		for _, param := range m.T(id).TypeParams {
			if _, clash := members[param]; clash {
				return "", "", fmt.Errorf("type parameter %s of %s hides the TypeScript namespace %s; rename it", param, g.names[id], param)
			}
		}
	}

	var d, j strings.Builder
	d.WriteString(generatedBanner + "\n")
	j.WriteString(generatedBanner + "// @ts-self-types=\"./rpc.d.ts\"\n\n")

	d.WriteString(dtsPrelude)
	j.WriteString(jsPrelude)

	for _, ns := range namespaces {
		g.namespace(&d, &j, ns, members[ns])
	}

	groups := []string{}
	byGroup := map[string][]procedure{}
	for _, p := range m.Procs {
		if _, ok := byGroup[p.Group]; !ok {
			groups = append(groups, p.Group)
		}
		byGroup[p.Group] = append(byGroup[p.Group], p)
	}
	for _, group := range groups {
		fmt.Fprintf(&d, "export declare const %s: {\n", group)
		fmt.Fprintf(&j, "export const %s = Object.freeze({\n", group)
		for _, p := range byGroup[group] {
			g.procedure(&d, &j, p)
		}
		d.WriteString("};\n\n")
		j.WriteString("});\n\n")
	}
	return j.String(), d.String(), nil
}

// isIdentifier reports whether s can name a TypeScript namespace.
func isIdentifier(s string) bool {
	return s != "" && tsKey(s) == s
}

const dtsPrelude = `/** Thrown when a call fails outside the procedure's typed result: bad input, a server crash, or a network error. */
export declare class RpcError extends Error {
  readonly status: number;
  /** For rejected arguments (status 400), where in the arguments the problem is, e.g. "todo.priority". */
  readonly path?: string;
  constructor(message: string, status: number, path?: string);
}

/** Options for every call. */
export interface CallOptions {
  signal?: AbortSignal;
  /** Headers for this call, over those from configure({ headers }). */
  headers?: Record<string, string>;
}

/**
 * Options for subscriptions. Subscriptions use EventSource, which can't send headers:
 * neither configure({ headers }) nor per-call headers apply, so authenticate them with cookies.
 */
export interface WatchOptions {
  /** Called when the stream fails permanently (e.g. rejected arguments, status 400). Network drops reconnect automatically. */
  onError?: (error: RpcError) => void;
}

/** Headers for every call: an object, or a function the client calls before each call, which may be async. */
export type HeadersOption = Record<string, string> | (() => Record<string, string> | Promise<Record<string, string>>);

/** Stops a subscription. */
export type Unsubscribe = () => void;

/** Changes the client's settings for every call and subscription. Options not given keep their current values. */
export declare function configure(options: {
  /** Where procedures are served. Defaults to "/_rpc". Another origin's, e.g. "https://api.example.com/_rpc", needs CORS on that server. */
  baseUrl?: string;
  /**
   * The fetch calls use. Defaults to the global fetch. Any function with fetch's call signature will do,
   * without statics a runtime's typings may add to the global fetch (such as Bun's fetch.preconnect).
   */
  fetch?: (input: RequestInfo | URL, init?: RequestInit) => Promise<Response>;
  /**
   * Whether calls send cookies, passed to fetch. Unset, the browser default ("same-origin") applies.
   * "include" also sends them to another origin, and opens subscriptions with withCredentials.
   * Otherwise subscriptions send cookies to their own origin only (EventSource can't omit them).
   */
  credentials?: RequestCredentials;
  /**
   * Headers sent with every call, such as an Authorization header. A function is called before each call,
   * so it can return a fresh token; if it throws, the call fails with an RpcError of status 0.
   * A call's own headers win over these, compared case-insensitively. Subscriptions don't send them (see WatchOptions).
   * Calls to another origin need the server's CORS grant to allow these headers.
   */
  headers?: HeadersOption;
}): void;

`

const jsPrelude = `export class RpcError extends Error {
  constructor(message, status, path) {
    super(message);
    this.name = "RpcError";
    this.status = status;
    if (path !== undefined) this.path = path;
  }
}

let settings = { baseUrl: "/_rpc", fetch: (...args) => globalThis.fetch(...args) };

export function configure(options) {
  settings = { ...settings, ...options };
}

// Fetch options every request shares. credentials is left out unless set,
// so the browser default applies and a custom fetch's own default holds.
function shared() {
  return settings.credentials === undefined ? {} : { credentials: settings.credentials };
}

// A call's headers: the content type, then configure's headers, then the
// call's own, later ones replacing earlier ones whatever their case.
async function headers(options) {
  const configured = typeof settings.headers === "function" ? await settings.headers() : settings.headers;
  const merged = new Headers({ "content-type": "application/json" });
  for (const layer of [configured, options.headers]) {
    // Entry by entry, so that within one layer too a later name replaces
    // an earlier one that differs only in case, rather than joining it.
    for (const [name, value] of Object.entries(layer ?? {})) merged.set(name, value);
  }
  return Object.fromEntries(merged);
}

async function call(route, args, options = {}) {
  let response;
  try {
    response = await settings.fetch(settings.baseUrl + "/" + route, {
      method: "POST",
      headers: await headers(options),
      body: JSON.stringify(args ?? {}),
      signal: options.signal,
      ...shared(),
    });
  } catch (error) {
    throw new RpcError(String(error), 0);
  }
  const text = await response.text();
  let payload;
  try {
    payload = JSON.parse(text);
  } catch {
    throw new RpcError(text || response.statusText, response.status);
  }
  if (!response.ok) {
    throw new RpcError(payload.error ?? response.statusText, response.status, payload.path);
  }
  return payload;
}

// Why a stream was refused. EventSource hides the response, so ask again
// with fetch: rejected arguments get the same 400 every time. A stream that
// opens instead is closed at once, as is the probe when controller aborts.
async function refusal(url, controller) {
  try {
    const response = await settings.fetch(url, { signal: controller.signal, ...shared() });
    if (!response.ok) {
      const text = await response.text();
      try {
        const payload = JSON.parse(text);
        return new RpcError(payload.error ?? response.statusText, response.status, payload.path);
      } catch {
        return new RpcError(text || response.statusText, response.status);
      }
    }
  } catch {
    // fall through
  } finally {
    controller.abort();
  }
  return new RpcError("subscription closed by the server", 0);
}

// Subscriptions use EventSource: it reconnects after network drops and the
// server re-sends the current value on every (re)connect. It can't send
// headers, so configure's headers don't apply here or to the probe, which
// must be refused the same way the stream was.
function watch(route, args, onValue, options = {}) {
  const url = settings.baseUrl + "/" + route + "?args=" + encodeURIComponent(JSON.stringify(args ?? {}));
  const source = new EventSource(url, { withCredentials: settings.credentials === "include" });
  source.addEventListener("value", (event) => onValue(JSON.parse(event.data)));
  source.addEventListener("failure", (event) => options.onError?.(new RpcError(event.data, 500)));
  let stopped = false;
  let probe;
  source.onerror = () => {
    if (source.readyState !== EventSource.CLOSED || !options.onError || probe) return;
    probe = new AbortController();
    refusal(url, probe).then((error) => stopped || options.onError(error));
  };
  return () => {
    stopped = true;
    probe?.abort();
    source.close();
  };
}

`

// namespace declares a module's types. Enums have values too, so a
// namespace with enums is also an object in the JavaScript.
func (g *tsGen) namespace(d, j *strings.Builder, ns string, ids []air.TypeID) {
	fmt.Fprintf(d, "export declare namespace %s {\n", ns)
	var values strings.Builder
	for i, id := range ids {
		if i > 0 {
			d.WriteString("\n")
		}
		g.declare(d, &values, id)
	}
	d.WriteString("}\n\n")
	if values.Len() > 0 {
		fmt.Fprintf(j, "export const %s = Object.freeze({\n%s});\n\n", ns, values.String())
	}
}

func (g *tsGen) declare(d, j *strings.Builder, id air.TypeID) {
	t := g.m.T(id)
	name := t.Name
	switch t.Kind {
	case air.TypeStruct:
		if len(t.TypeParams) > 0 {
			fmt.Fprintf(d, "  export interface %s<%s> {\n", name, strings.Join(t.TypeParams, ", "))
		} else {
			fmt.Fprintf(d, "  export interface %s {\n", name)
		}
		for _, f := range t.Fields {
			if f.JSON.Skip {
				continue
			}
			key := f.Name
			if f.JSON.HasName {
				key = f.JSON.Name
			}
			ft := g.m.T(f.Type)
			if f.JSON.OmitNone && ft.Kind == air.TypeMaybe {
				fmt.Fprintf(d, "    %s?: %s;\n", tsKey(key), g.expr(ft.Elem))
			} else {
				fmt.Fprintf(d, "    %s: %s;\n", tsKey(key), g.expr(f.Type))
			}
		}
		d.WriteString("  }\n")
	case air.TypeEnum:
		// Ard enums cross the wire as their integer discriminants; the
		// companion object maps variant names to those values.
		values := []string{}
		fmt.Fprintf(d, "  export const %s: {\n", name)
		fmt.Fprintf(j, "  %s: Object.freeze({\n", name)
		for _, v := range t.Variants {
			fmt.Fprintf(d, "    readonly %s: %d;\n", tsKey(v.Name), v.Discriminant)
			fmt.Fprintf(j, "    %s: %d,\n", tsKey(v.Name), v.Discriminant)
			values = append(values, fmt.Sprint(v.Discriminant))
		}
		d.WriteString("  };\n")
		j.WriteString("  }),\n")
		fmt.Fprintf(d, "  export type %s = %s;\n", name, strings.Join(values, " | "))
	}
}

func (g *tsGen) expr(id air.TypeID) string {
	if g.m.isVoid(id) {
		return "null"
	}
	t := g.m.T(id)
	switch t.Kind {
	case air.TypeInt, air.TypeFloat64, air.TypeByte, air.TypeScalar:
		// Integers beyond 2^53 lose precision in a JavaScript number.
		return "number"
	case air.TypeBool:
		return "boolean"
	case air.TypeStr:
		return "string"
	case air.TypeAny:
		return "unknown"
	case air.TypeList:
		if g.m.isBytes(t) {
			return "string /* base64 */"
		}
		return wrapArray(g.expr(t.Elem))
	case air.TypeMap:
		return "Record<string, " + g.expr(t.Value) + ">"
	case air.TypeMaybe:
		return g.expr(t.Elem) + " | null"
	case air.TypeResult:
		// A Result nested inside a value is encoded untagged.
		return g.expr(t.Value) + " | " + g.expr(t.Error)
	case air.TypeParam:
		return t.Name
	case air.TypeStruct, air.TypeEnum:
		if t.Generic != air.NoType {
			args := make([]string, len(t.GenericArgs))
			for i, arg := range t.GenericArgs {
				args[i] = g.expr(arg)
			}
			return g.names[t.Generic] + "<" + strings.Join(args, ", ") + ">"
		}
		return g.names[id]
	}
	return "unknown"
}

func wrapArray(elem string) string {
	if strings.ContainsAny(elem, " |") {
		return "Array<" + elem + ">"
	}
	return elem + "[]"
}

func (g *tsGen) procedure(d, j *strings.Builder, p procedure) {
	wire := p.WireParams()
	argsType := "{}"
	// Arguments may be left out when every parameter may: the client
	// then sends {}, as for a procedure without parameters.
	optional := true
	if len(wire) > 0 {
		fields := []string{}
		for _, prm := range wire {
			pt := g.m.T(prm.Type)
			if pt.Kind == air.TypeMaybe {
				fields = append(fields, fmt.Sprintf("%s?: %s", tsKey(prm.Name), g.expr(prm.Type)))
			} else {
				optional = false
				fields = append(fields, fmt.Sprintf("%s: %s", tsKey(prm.Name), g.expr(prm.Type)))
			}
		}
		argsType = "{ " + strings.Join(fields, "; ") + " }"
	}

	if p.IsWatch() {
		// onValue follows args, so args can't be an optional parameter;
		// undefined stands for none.
		if optional {
			argsType += " | undefined"
		}
		fmt.Fprintf(d, "  %s(args: %s, onValue: (value: %s) => void, options?: WatchOptions): Unsubscribe;\n", tsKey(p.Name), argsType, g.expr(p.Watch))
		fmt.Fprintf(j, "  %s: (args, onValue, options) => watch(%q, args, onValue, options),\n", tsKey(p.Name), p.Route())
		return
	}

	var result string
	unwrap := true
	if !g.m.isVoid(p.Return) && g.m.T(p.Return).Kind == air.TypeResult {
		t := g.m.T(p.Return)
		result = fmt.Sprintf("{ ok: %s; err?: never } | { err: %s; ok?: never }", g.expr(t.Value), g.expr(t.Error))
		unwrap = false
	} else if g.m.isVoid(p.Return) {
		result = "void"
	} else {
		result = g.expr(p.Return)
	}

	if optional {
		fmt.Fprintf(d, "  %s(args?: %s, options?: CallOptions): Promise<%s>;\n", tsKey(p.Name), argsType, result)
	} else {
		fmt.Fprintf(d, "  %s(args: %s, options?: CallOptions): Promise<%s>;\n", tsKey(p.Name), argsType, result)
	}
	if unwrap {
		fmt.Fprintf(j, "  %s: async (args, options) => (await call(%q, args, options)).ok,\n", tsKey(p.Name), p.Route())
	} else {
		fmt.Fprintf(j, "  %s: (args, options) => call(%q, args, options),\n", tsKey(p.Name), p.Route())
	}
}

func tsKey(name string) string {
	for i, r := range name {
		if !(r == '_' || r == '$' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || i > 0 && r >= '0' && r <= '9') {
			return fmt.Sprintf("%q", name)
		}
	}
	return name
}
