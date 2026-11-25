package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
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
