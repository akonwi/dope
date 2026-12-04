//go:build unix

package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

// helperApp stands in for a built app: it answers every request with
// $DOPE_TEST_APP_BODY on $PORT.
func helperApp() {
	l, err := net.Listen("tcp", "127.0.0.1:"+os.Getenv("PORT"))
	if err != nil {
		fmt.Println("error:", err)
		os.Exit(1)
	}
	body := os.Getenv("DOPE_TEST_APP_BODY")
	http.Serve(l, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, body)
	}))
	os.Exit(0)
}

// fakeBuilds is a devServer compile that waits for a release per build and
// writes a script that runs helperApp, answering "build-N". Build N's app
// sleeps startDelay[N] before it listens.
type fakeBuilds struct {
	started    chan int      // receives N when build N starts compiling
	release    chan struct{} // one value lets one build finish
	startDelay map[int]string
	n          int
}

func newFakeBuilds() *fakeBuilds {
	return &fakeBuilds{started: make(chan int, 8), release: make(chan struct{}, 8), startDelay: map[int]string{}}
}

func (f *fakeBuilds) compile(a *app, out string, extra []string, diag io.Writer, bundle bool) error {
	f.n++
	f.started <- f.n
	<-f.release
	delay := f.startDelay[f.n]
	if delay == "" {
		delay = "0"
	}
	script := fmt.Sprintf("#!/bin/sh\nsleep %s\n%s=app DOPE_TEST_APP_BODY=build-%d exec '%s'\n",
		delay, helperEnv, f.n, os.Args[0])
	return os.WriteFile(out, []byte(script), 0o755)
}

// newDevTestServer is a devServer as dev starts it: no build yet, so
// requests wait for the first.
func newDevTestServer(t *testing.T, f *fakeBuilds) (*devServer, *httptest.Server) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(dir+"/ard.toml", []byte("name = \"app\"\nard = \">= 0.48.0\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a, err := findApp(dir)
	if err != nil {
		t.Fatal(err)
	}
	s := &devServer{app: a, tmp: t.TempDir(), ready: make(chan struct{}), clients: map[chan string]struct{}{},
		compile: f.compile}
	proxy := httptest.NewServer(s)
	t.Cleanup(func() {
		proxy.CloseClientConnections()
		proxy.Close()
		s.stopChild()
	})
	return s, proxy
}

type devResponse struct {
	status int
	body   string
	err    error
	took   time.Duration
}

// get requests url in the background. The request gives up after 10s,
// well short of the proxy's 30s wait.
func get(url string) <-chan devResponse {
	out := make(chan devResponse, 1)
	go func() {
		start := time.Now()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		req, _ := http.NewRequestWithContext(ctx, "GET", url, nil)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			out <- devResponse{err: err, took: time.Since(start)}
			return
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		out <- devResponse{resp.StatusCode, string(body), err, time.Since(start)}
	}()
	return out
}

// await waits for a response and checks it came from the given build.
func await(t *testing.T, name string, ch <-chan devResponse, want string) {
	t.Helper()
	select {
	case r := <-ch:
		if r.err != nil || r.status != http.StatusOK || r.body != want {
			t.Fatalf("%s: got %d %q, %v after %s; want 200 %q", name, r.status, r.body, r.err, r.took.Round(time.Millisecond), want)
		}
	case <-time.After(15 * time.Second):
		t.Fatalf("%s: no response", name)
	}
}

// waitHolding waits until the proxy holds requests: a swap has begun.
func waitHolding(t *testing.T, s *devServer) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		s.mu.Lock()
		ready := s.ready
		s.mu.Unlock()
		select {
		case <-ready:
		default:
			return
		}
	}
	t.Fatal("the proxy never started holding requests")
}

// A request sent during the first build is answered once the app is up,
// not held until the proxy gives up.
func TestDevHoldsRequestsDuringFirstBuild(t *testing.T) {
	f := newFakeBuilds()
	s, proxy := newDevTestServer(t, f)
	done := make(chan struct{})
	go func() { s.rebuild(); close(done) }()
	<-f.started

	early := get(proxy.URL + "/")
	time.Sleep(200 * time.Millisecond) // let it reach the proxy and wait
	f.release <- struct{}{}
	await(t, "request during the first build", early, "build-1")
	<-done
	await(t, "request after the first build", get(proxy.URL+"/"), "build-1")
}

// A rebuild straight after the first (two quick edits) holds requests
// during its swap and releases them to the new app; requests held through
// the first build are released too.
func TestDevHoldsRequestsAcrossQuickRebuilds(t *testing.T) {
	f := newFakeBuilds()
	f.startDelay[2] = "0.5" // a swap long enough to send a request into
	s, proxy := newDevTestServer(t, f)
	done := make(chan struct{})
	go func() {
		s.rebuild()
		s.rebuild()
		close(done)
	}()
	<-f.started
	first := get(proxy.URL + "/")
	time.Sleep(200 * time.Millisecond)
	f.release <- struct{}{}
	await(t, "request during the first build", first, "build-1")

	<-f.started // the second build is compiling; the first app serves
	await(t, "request during the second build", get(proxy.URL+"/"), "build-1")
	f.release <- struct{}{}
	waitHolding(t, s)
	swap := get(proxy.URL + "/")
	await(t, "request during the second swap", swap, "build-2")
	<-done
	await(t, "request after both builds", get(proxy.URL+"/"), "build-2")
}
