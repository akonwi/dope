package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAffectsBuild(t *testing.T) {
	root := t.TempDir()
	write := func(rel, content string) {
		path := filepath.Join(root, rel)
		os.MkdirAll(filepath.Dir(path), 0o755)
		os.WriteFile(path, []byte(content), 0o644)
	}
	write("main.ard", `let a = embed::fs(["public", "templates/*.html", "all:content"])
let b = embed::text("LICENSE")`)

	embedded := embeddedPaths([]string{root})
	cases := map[string]bool{
		"pages.ard":            true,
		"ard.toml":             true,
		"ffi/adapter.go":       true,
		"templates/page.html":  true,
		"content/.hidden/x.md": true,
		"LICENSE":              true,
		"e2e/browser.mjs":      false,
		"README.md":            false,
		"tsconfig.json":        false,
	}
	for rel, want := range cases {
		if got := affectsBuild(filepath.Join(root, rel), embedded); got != want {
			t.Errorf("affectsBuild(%s) = %v, want %v (embedded %v)", rel, got, want, embedded)
		}
	}
}

func TestDevHost(t *testing.T) {
	opts, err := parseOptions([]string{"app", "--port", "8000"})
	if err != nil || opts.host != "127.0.0.1" || opts.port != 8000 {
		t.Errorf("default: %+v, %v; want host 127.0.0.1", opts, err)
	}
	opts, err = parseOptions([]string{"--host", "0.0.0.0"})
	if err != nil || opts.host != "0.0.0.0" {
		t.Errorf("--host 0.0.0.0: %+v, %v", opts, err)
	}
	for _, args := range [][]string{{"--host"}, {"--host", ""}} {
		if _, err := parseOptions(args); err == nil {
			t.Errorf("%q is accepted", args)
		}
	}
	for host, want := range map[string]string{
		"127.0.0.1":   "http://localhost:3000",
		"0.0.0.0":     "http://localhost:3000",
		"::":          "http://localhost:3000",
		"localhost":   "http://localhost:3000",
		"10.0.0.5":    "http://10.0.0.5:3000",
		"::1":         "http://localhost:3000",
		"fd00::1":     "http://[fd00::1]:3000",
		"myhost.test": "http://myhost.test:3000",
	} {
		if got := devURL(host, 3000); got != want {
			t.Errorf("devURL(%q) = %s, want %s", host, got, want)
		}
	}
}

// The proxy keeps forwarding the request body after the response starts.
// An upstream that answers with an SSE stream before it has read the whole
// body must still get the body, and the client the whole stream.
func TestDevProxyStreamsWhileForwardingBody(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NewResponseController(w).EnableFullDuplex()
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "event: started\n\n")
		w.(http.Flusher).Flush()
		body, err := io.ReadAll(r.Body)
		if err != nil {
			return
		}
		fmt.Fprintf(w, "event: done\ndata: %s\n\n", body)
	}))
	defer upstream.Close()
	target, _ := url.Parse(upstream.URL)
	s := &devServer{app: &app{}, ready: make(chan struct{}), target: target, clients: map[chan string]struct{}{}}
	close(s.ready)
	proxy := httptest.NewServer(s)
	defer proxy.Close()

	// Without full duplex the proxy can't start the response: first it
	// closes the request body, which waits on the forwarding read of the
	// rest, which the client sends only once the response starts. Timing
	// out then fails the forward, and the transport drops the upstream
	// connection mid-reply ("use of closed network connection"), as it did
	// in the flaky browser e2e when the close raced the final body read.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	body, send := io.Pipe()
	context.AfterFunc(ctx, func() { send.CloseWithError(ctx.Err()) })
	req, _ := http.NewRequestWithContext(ctx, "POST", proxy.URL+"/todos", body)
	req.ContentLength = int64(len("first second"))
	go send.Write([]byte("first "))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	// The response has started; now finish the request body.
	go func() {
		send.Write([]byte("second"))
		send.Close()
	}()
	got, err := io.ReadAll(resp.Body)
	if want := "event: started\n\nevent: done\ndata: first second\n\n"; err != nil || string(got) != want {
		t.Errorf("got %q (%v), want %q", got, err, want)
	}
}

// dope dev finds rpc modules again on every rebuild: one added while it
// runs appears in the generated code, and one removed or renamed leaves it.
func TestDevRebuildRediscoversRPCModules(t *testing.T) {
	dir := t.TempDir()
	write := func(rel, content string) {
		t.Helper()
		path := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("ard.toml", "name = \"shop\"\nard = \">= 0.48.0\"\n")
	write("rpc/orders.ard", "fn count() Int { 1 }\n")
	a, err := findApp(dir)
	if err != nil {
		t.Fatal(err)
	}
	// Generate as a build does, and stop before ard build.
	built := 0
	s := &devServer{app: a, tmp: t.TempDir(), ready: make(chan struct{}), clients: map[chan string]struct{}{},
		compile: func(a *app, out string, extra []string, diag io.Writer, bundle bool) error {
			built++
			if _, err := generate(a, diag); err != nil {
				return err
			}
			return errors.New("stopping before ard build")
		}}
	client := func() string {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(dir, "gen", "client", "rpc.d.ts"))
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	glue := func() string {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(dir, "gen", "rpc.ard"))
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}

	s.rebuild()
	if !strings.Contains(client(), "export declare const orders") {
		t.Fatalf("first build lacks orders:\n%s", client())
	}

	write("rpc/users.ard", "fn me() Str { \"ada\" }\n")
	s.rebuild()
	if dts := client(); !strings.Contains(dts, "export declare const users") || !strings.Contains(dts, "me(args?: {}") {
		t.Errorf("a module added during dev is missing from the client:\n%s", dts)
	}
	if !strings.Contains(glue(), "shop/rpc/users") || !strings.Contains(glue(), "/_rpc/users.me") {
		t.Errorf("a module added during dev is missing from gen/rpc.ard:\n%s", glue())
	}

	if err := os.Rename(filepath.Join(dir, "rpc", "users.ard"), filepath.Join(dir, "rpc", "people.ard")); err != nil {
		t.Fatal(err)
	}
	os.Remove(filepath.Join(dir, "rpc", "orders.ard"))
	s.rebuild()
	if dts := client(); strings.Contains(dts, "users") || strings.Contains(dts, "orders") || !strings.Contains(dts, "export declare const people") {
		t.Errorf("removed and renamed modules are stale in the client:\n%s", dts)
	}
	if strings.Contains(glue(), "shop/rpc/users") || strings.Contains(glue(), "shop/rpc/orders") {
		t.Errorf("removed and renamed modules are stale in gen/rpc.ard:\n%s", glue())
	}

	// With the last module gone, the generated files name no module, and
	// register(app) remains for main.ard. A file of the app's own at one of
	// those paths stays.
	os.Remove(filepath.Join(dir, "rpc", "people.ard"))
	write("gen/client/rpc.js", "// mine\n")
	s.rebuild()
	if dts := client(); strings.Contains(dts, "people") || !strings.Contains(dts, "export declare function configure") {
		t.Errorf("the client outlived the last rpc module:\n%s", dts)
	}
	if ard := glue(); strings.Contains(ard, "people") || !strings.Contains(ard, "fn register(app: &mut dram::App)") {
		t.Errorf("gen/rpc.ard outlived the last rpc module:\n%s", ard)
	}
	if raw, err := os.ReadFile(filepath.Join(dir, "gen", "client", "rpc.js")); err != nil || string(raw) != "// mine\n" {
		t.Errorf("a file dope didn't generate was removed or changed: %q, %v", raw, err)
	}
	if built != 4 {
		t.Errorf("compiled %d times, want 4", built)
	}
}

// Requests waiting on an open ready channel (the first build) keep it
// across holdRequests, and the next markReady releases them. A closed
// channel is replaced, so requests are held during a later swap.
func TestDevHoldRequestsKeepsOpenChannel(t *testing.T) {
	s := &devServer{ready: make(chan struct{})}
	waiting := s.ready
	s.holdRequests()
	if s.ready != waiting {
		t.Fatal("holdRequests replaced a channel requests may be waiting on")
	}
	s.markReady()
	select {
	case <-waiting:
	default:
		t.Fatal("markReady didn't release requests held since the first build")
	}
	s.holdRequests()
	select {
	case <-s.ready:
		t.Fatal("holdRequests after markReady doesn't hold requests")
	default:
	}
	s.markReady()
	s.markReady() // closing twice is a no-op
}

// An app without rpc modules gets an empty RPC layer: register(app) and a
// client without procedures, in web/src/gen/ too. Files of the app's own
// there are left alone.
func TestGenerateWithoutRPCModules(t *testing.T) {
	dir := t.TempDir()
	for rel, content := range map[string]string{
		"ard.toml":            "name = \"shop\"\nard = \">= 0.48.0\"\n",
		"web/package.json":    "{}\n",
		"web/src/gen/rpc.js":  "// mine\n",
		"rpc/orders_test.ard": "test fn nothing() {}\n",
	} {
		path := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a, err := findApp(dir)
	if err != nil {
		t.Fatal(err)
	}
	count, err := generate(a, io.Discard)
	if err != nil || count != 0 {
		t.Fatalf("generate: %d, %v", count, err)
	}
	read := func(rel string) string {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(dir, rel))
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	glue := read("gen/rpc.ard")
	contains(t, "gen/rpc.ard", glue, generatedBanner, "fn register(app: &mut dram::App) {\n", `"/_dope/rpc.js"`)
	if strings.Contains(glue, "app.post(") || strings.Contains(glue, "use shop/") {
		t.Errorf("gen/rpc.ard of an app without rpc modules:\n%s", glue)
	}
	for _, rel := range []string{"gen/client/rpc.d.ts", "web/src/gen/rpc.d.ts"} {
		dts := read(rel)
		contains(t, rel, dts, generatedBanner, "export declare function configure(", "export declare class RpcError")
		if strings.Contains(dts, "export declare const ") {
			t.Errorf("%s declares procedures:\n%s", rel, dts)
		}
	}
	contains(t, "gen/client/rpc.js", read("gen/client/rpc.js"), "export function configure(")
	if got := read("web/src/gen/rpc.js"); got != "// mine\n" {
		t.Errorf("the app's own web/src/gen/rpc.js was replaced:\n%s", got)
	}
}
