package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// clientRPC has one call and, once its Watch is set, one subscription.
const clientRPC = `
fn ping() Int { 1 }
fn count() Int { 2 }
`

func generatedClient(t *testing.T) (js, dts string) {
	t.Helper()
	_, m := loadTestApp(t, clientRPC)
	for i := range m.Procs {
		if m.Procs[i].Name == "count" {
			m.Procs[i].Watch = m.Procs[i].Return
		}
	}
	js, dts, err := generateClient(m)
	if err != nil {
		t.Fatal(err)
	}
	return js, dts
}

func TestClientConfigureTypes(t *testing.T) {
	_, dts := generatedClient(t)
	contains(t, "rpc.d.ts", dts,
		"export declare function configure(options: {\n",
		"  baseUrl?: string;\n",
		"  fetch?: (input: RequestInfo | URL, init?: RequestInit) => Promise<Response>;\n",
		"  credentials?: RequestCredentials;\n",
		"count(args: {} | undefined, onValue: (value: number) => void, options?: WatchOptions): Unsubscribe;",
	)
}

// clientHarness runs the generated client against a recording fetch and
// EventSource and prints what each request was given.
const clientHarness = `
const seen = [];
// "credentials" is "absent" when the init has no such key at all.
const record = (kind, url, init) =>
  seen.push({ kind, url, method: init.method ?? "GET", credentials: "credentials" in init ? String(init.credentials) : "absent" });
globalThis.fetch = async (url, init) => {
  record("global", url, init);
  return new Response(url.includes("?args=") ? JSON.stringify({ error: "bad", path: "x" }) : '{"ok": 1}', {
    status: url.includes("?args=") ? 400 : 200,
  });
};
globalThis.EventSource = class {
  static CLOSED = 2;
  constructor(url, options) {
    seen.push({ kind: "eventsource", url, withCredentials: options?.withCredentials ?? "absent" });
    this.readyState = 2;
    this.listeners = {};
    queueMicrotask(() => this.onerror?.());
  }
  addEventListener() {}
  close() {}
};
const rpc = await import("./rpc.mjs");
const watched = () => new Promise((resolve) => rpc.orders.count({}, () => {}, { onError: resolve }));

await rpc.orders.ping();
await watched();
rpc.configure({ baseUrl: "https://api.example/_rpc", credentials: "include" });
await rpc.orders.ping();
await watched();
rpc.configure({
  credentials: "omit",
  fetch: (url, init) => {
    record("custom", url, init);
    return globalThis.fetch(url, init);
  },
});
await rpc.orders.ping();
console.log(JSON.stringify(seen));
`

type clientRequest struct {
	Kind            string `json:"kind"`
	URL             string `json:"url"`
	Method          string `json:"method"`
	Credentials     string `json:"credentials"`
	WithCredentials any    `json:"withCredentials"`
}

// The client passes credentials to every fetch, including the refusal probe
// and a custom fetch, and opens subscriptions with withCredentials only for
// "include". Unset, it leaves fetch's credentials out entirely.
func TestClientCredentials(t *testing.T) {
	runtime, err := exec.LookPath("node")
	if err != nil {
		if runtime, err = exec.LookPath("bun"); err != nil {
			t.Skip("needs node or bun")
		}
	}
	js, _ := generatedClient(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "rpc.mjs"), []byte(js), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "harness.mjs"), []byte(clientHarness), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(runtime, "harness.mjs")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("%s: %v\n%s", runtime, err, out)
	}
	var seen []clientRequest
	if err := json.Unmarshal(out, &seen); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	ping, count := "/_rpc/orders.ping", "/_rpc/orders.count?args=%7B%7D"
	api := "https://api.example"
	wants := []clientRequest{
		// Unset: no credentials key, so the browser's and a custom fetch's defaults hold.
		{Kind: "global", URL: ping, Method: "POST", Credentials: "absent"},
		{Kind: "eventsource", URL: count, WithCredentials: false},
		{Kind: "global", URL: count, Method: "GET", Credentials: "absent"},
		// "include": every fetch, the refusal probe, and withCredentials.
		{Kind: "global", URL: api + ping, Method: "POST", Credentials: "include"},
		{Kind: "eventsource", URL: api + count, WithCredentials: true},
		{Kind: "global", URL: api + count, Method: "GET", Credentials: "include"},
		// A custom fetch receives it in the init.
		{Kind: "custom", URL: api + ping, Method: "POST", Credentials: "omit"},
		{Kind: "global", URL: api + ping, Method: "POST", Credentials: "omit"},
	}
	if len(seen) != len(wants) {
		t.Fatalf("requests:\n%s", out)
	}
	for i, want := range wants {
		if seen[i] != want {
			t.Errorf("request %d: got %+v, want %+v", i, seen[i], want)
		}
	}
}

// headersHarness records the headers of each call and subscription.
const headersHarness = `
const seen = [];
globalThis.fetch = async (url, init) => {
  seen.push({ url, headers: init.headers ?? null });
  return new Response(url.includes("?args=") ? '{"error": "unauthorized"}' : '{"ok": 1}', { status: url.includes("?args=") ? 401 : 200 });
};
globalThis.EventSource = class {
  static CLOSED = 2;
  constructor(url, options) {
    seen.push({ url, eventsource: true, options: options ?? null });
    this.readyState = 2;
    queueMicrotask(() => this.onerror?.());
  }
  addEventListener() {}
  close() {}
};
const rpc = await import("./rpc.mjs");
const failure = async (promise) => {
  try {
    await promise;
    return "resolved";
  } catch (error) {
    return error.name + " " + error.status + " " + error.message;
  }
};

await rpc.orders.ping();
await rpc.orders.ping({}, { headers: { "X-Call": "1" } });
rpc.configure({ headers: { Authorization: "Bearer static", "X-Both": "global" } });
await rpc.orders.ping({}, { headers: { "x-both": "call", "Content-Type": "application/json; charset=utf-8" } });
await rpc.orders.ping({}, { headers: { "X-Dup": "first", "x-dup": "second" } });
let token = 0;
rpc.configure({ headers: async () => ({ authorization: "Bearer " + ++token }) });
await rpc.orders.ping();
await rpc.orders.ping();
await new Promise((resolve) => rpc.orders.count({}, () => {}, { onError: resolve }));
rpc.configure({ headers: () => { throw new Error("no token"); } });
const thrown = await failure(rpc.orders.ping());
rpc.configure({ headers: undefined });
await rpc.orders.ping();
console.log(JSON.stringify({ seen, thrown }));
`

// configure({ headers }) adds headers to every call, as an object or a
// function called per call; a call's own headers win, whatever their case.
// Subscriptions send none.
func TestClientHeaders(t *testing.T) {
	runtime, err := exec.LookPath("node")
	if err != nil {
		if runtime, err = exec.LookPath("bun"); err != nil {
			t.Skip("needs node or bun")
		}
	}
	js, dts := generatedClient(t)
	contains(t, "rpc.d.ts", dts,
		"export type HeadersOption = Record<string, string> | (() => Record<string, string> | Promise<Record<string, string>>);\n",
		"  headers?: HeadersOption;\n}): void;\n",
	)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "rpc.mjs"), []byte(js), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "harness.mjs"), []byte(headersHarness), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(runtime, "harness.mjs")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("%s: %v\n%s", runtime, err, out)
	}
	var got struct {
		Seen []struct {
			URL         string            `json:"url"`
			Headers     map[string]string `json:"headers"`
			EventSource bool              `json:"eventsource"`
			Options     map[string]any    `json:"options"`
		} `json:"seen"`
		Thrown string `json:"thrown"`
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	ping, count := "/_rpc/orders.ping", "/_rpc/orders.count?args=%7B%7D"
	jsonType := map[string]string{"content-type": "application/json"}
	with := func(extra map[string]string) map[string]string {
		out := map[string]string{"content-type": "application/json"}
		for k, v := range extra {
			out[k] = v
		}
		return out
	}
	wants := []struct {
		url     string
		headers map[string]string // nil for an EventSource
	}{
		{ping, jsonType},
		{ping, with(map[string]string{"x-call": "1"})},
		{ping, map[string]string{"authorization": "Bearer static", "x-both": "call", "content-type": "application/json; charset=utf-8"}},
		// Within one layer too, a later name replaces one differing in case.
		{ping, with(map[string]string{"authorization": "Bearer static", "x-both": "global", "x-dup": "second"})},
		{ping, with(map[string]string{"authorization": "Bearer 1"})},
		{ping, with(map[string]string{"authorization": "Bearer 2"})},
		// The subscription and its refusal probe send no configured headers.
		{count, nil},
		{count, map[string]string{}},
		// After the throwing function, cleared: only the content type.
		{ping, jsonType},
	}
	if len(got.Seen) != len(wants) {
		t.Fatalf("requests:\n%s", out)
	}
	for i, want := range wants {
		seen := got.Seen[i]
		if seen.URL != want.url {
			t.Errorf("request %d: url %s, want %s", i, seen.URL, want.url)
		}
		if want.headers == nil {
			if !seen.EventSource {
				t.Errorf("request %d: not an EventSource: %+v", i, seen)
			}
			continue
		}
		if fmt.Sprint(seen.Headers) != fmt.Sprint(want.headers) {
			t.Errorf("request %d: headers %v, want %v", i, seen.Headers, want.headers)
		}
	}
	if got.Thrown != "RpcError 0 Error: no token" {
		t.Errorf("a throwing headers function: %q", got.Thrown)
	}
}

// optionalRPC has calls and subscriptions whose parameters are all
// optional, none, or not all optional.
const optionalRPC = `
fn none() Int { 1 }
fn find(query: Str?, limit: Int?) Int { 2 }
fn get(id: Int, note: Str?) Int { 3 }
fn watch_none() Int { 4 }
fn watch_find(query: Str?) Int { 5 }
fn watch_get(id: Int) Int { 6 }
`

const optionalHarness = `
const seen = [];
globalThis.fetch = async (url, init) => {
  seen.push({ url, body: init.body ?? null });
  return new Response('{"ok": 1}');
};
globalThis.EventSource = class {
  constructor(url) {
    seen.push({ url, body: null });
  }
  addEventListener() {}
  close() {}
};
const rpc = await import("./rpc.mjs");
await rpc.orders.none();
await rpc.orders.find();
await rpc.orders.find(undefined, { headers: { "X-Call": "1" } });
await rpc.orders.find({ limit: 2 });
await rpc.orders.get({ id: 1 });
rpc.orders.watch_none(undefined, () => {})();
rpc.orders.watch_find(undefined, () => {})();
rpc.orders.watch_find({ query: "a" }, () => {})();
rpc.orders.watch_get({ id: 1 }, () => {})();
console.log(JSON.stringify(seen));
`

// When every parameter may be left out, so may the arguments: calls take
// `args?`, subscriptions `args | undefined`, and both send {}.
func TestClientOptionalArgs(t *testing.T) {
	_, m := loadTestApp(t, optionalRPC)
	for i := range m.Procs {
		if strings.HasPrefix(m.Procs[i].Name, "watch_") {
			m.Procs[i].Watch = m.Procs[i].Return
		}
	}
	js, dts, err := generateClient(m)
	if err != nil {
		t.Fatal(err)
	}
	contains(t, "rpc.d.ts", dts,
		"  none(args?: {}, options?: CallOptions): Promise<number>;\n",
		"  find(args?: { query?: string | null; limit?: number | null }, options?: CallOptions): Promise<number>;\n",
		"  get(args: { id: number; note?: string | null }, options?: CallOptions): Promise<number>;\n",
		"  watch_none(args: {} | undefined, onValue: (value: number) => void, options?: WatchOptions): Unsubscribe;\n",
		"  watch_find(args: { query?: string | null } | undefined, onValue: (value: number) => void, options?: WatchOptions): Unsubscribe;\n",
		"  watch_get(args: { id: number }, onValue: (value: number) => void, options?: WatchOptions): Unsubscribe;\n",
	)
	runtime, err := exec.LookPath("node")
	if err != nil {
		if runtime, err = exec.LookPath("bun"); err != nil {
			t.Skip("needs node or bun")
		}
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "rpc.mjs"), []byte(js), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "harness.mjs"), []byte(optionalHarness), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(runtime, "harness.mjs")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("%s: %v\n%s", runtime, err, out)
	}
	var seen []struct {
		URL  string  `json:"url"`
		Body *string `json:"body"`
	}
	if err := json.Unmarshal(out, &seen); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	body := func(s string) *string { return &s }
	show := func(s *string) string {
		if s == nil {
			return "(subscription)"
		}
		return *s
	}
	wants := []struct {
		url  string
		body *string // nil for a subscription
	}{
		{"/_rpc/orders.none", body("{}")},
		{"/_rpc/orders.find", body("{}")},
		{"/_rpc/orders.find", body("{}")},
		{"/_rpc/orders.find", body(`{"limit":2}`)},
		{"/_rpc/orders.get", body(`{"id":1}`)},
		{"/_rpc/orders.watch_none?args=%7B%7D", nil},
		{"/_rpc/orders.watch_find?args=%7B%7D", nil},
		{"/_rpc/orders.watch_find?args=%7B%22query%22%3A%22a%22%7D", nil},
		{"/_rpc/orders.watch_get?args=%7B%22id%22%3A1%7D", nil},
	}
	if len(seen) != len(wants) {
		t.Fatalf("requests:\n%s", out)
	}
	for i, want := range wants {
		got := seen[i]
		if got.URL != want.url || (got.Body == nil) != (want.body == nil) || got.Body != nil && *got.Body != *want.body {
			t.Errorf("request %d: got %s %s, want %s %s", i, got.URL, show(got.Body), want.url, show(want.body))
		}
	}
}
