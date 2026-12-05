package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/akonwi/ard/compiler/diagnostics"
	toml "github.com/pelletier/go-toml/v2"
)

// dev runs the app behind a reload proxy:
//
//   - Ard (or other non-public) changes regenerate, rebuild, and swap the
//     process; the proxy holds requests during the swap.
//   - public/ changes only reload the browser; the app reads public/ from
//     disk under DOPE_DEV_ROOT.
//   - Failed builds are shown in the browser until the next good build.
//   - A frontend in web/ is served by the bundler's dev server, behind the
//     app: GETs the app doesn't answer, and the bundler's HMR socket, go
//     to it.
//
// The proxy listens on host, 127.0.0.1 unless --host says otherwise: build
// errors show source, so it stays off other interfaces by default.
func dev(a *app, host string, port int) error {
	tmp, err := os.MkdirTemp("", "dope-dev-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)

	s := &devServer{app: a, tmp: tmp, clients: map[chan string]struct{}{}}
	s.ready = make(chan struct{})
	if fe := findFrontend(a.Dir); fe != nil {
		bundlerPort, stop, err := fe.serve()
		if err != nil {
			return err
		}
		defer stop()
		s.web = fe.dir
		s.bundler = &url.URL{Scheme: "http", Host: fmt.Sprintf("127.0.0.1:%d", bundlerPort)}
	}

	listener, err := net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		return err
	}
	server := &http.Server{Handler: s}
	go server.Serve(listener)
	fmt.Printf("dope dev: %s (watching %s)\n", devURL(host, port), a.Dir)

	s.rebuild()
	trigger := make(chan bool, 1) // true = rebuild, false = reload only
	go s.watch(trigger)

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	for {
		select {
		case needsBuild := <-trigger:
			if needsBuild {
				s.rebuild()
			} else {
				fmt.Println("dope dev: public/ changed, reloading")
				s.broadcast("reload")
			}
		case <-stop:
			fmt.Println("\ndope dev: stopping")
			s.stopChild()
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			server.Shutdown(ctx)
			return nil
		}
	}
}

// devURL is where the dev server can be opened: localhost for loopback and
// wildcard hosts (the latter also listen on every other interface).
func devURL(host string, port int) string {
	if ip := net.ParseIP(host); host == "" || host == "localhost" || ip != nil && (ip.IsLoopback() || ip.IsUnspecified()) {
		host = "localhost"
	}
	return "http://" + net.JoinHostPort(host, strconv.Itoa(port))
}

type devServer struct {
	app *app
	tmp string
	// compile builds the app; nil means compile. Tests replace it.
	compile func(a *app, out string, extra []string, diag io.Writer, bundle bool) error

	// The frontend's directory and its bundler's dev server, when the app
	// has web/package.json.
	web     string
	bundler *url.URL

	mu       sync.Mutex
	ready    chan struct{} // closed when target/buildErr are usable
	target   *url.URL
	buildErr string
	child    *exec.Cmd
	exited   chan struct{} // closed when child exits
	binary   string
	builds   int

	cmu     sync.Mutex
	clients map[chan string]struct{}
}

// rebuild builds a new binary while the old one keeps serving, then swaps.
func (s *devServer) rebuild() {
	s.builds++
	started := time.Now()
	binary := filepath.Join(s.tmp, fmt.Sprintf("app-%d", s.builds))
	var output bytes.Buffer
	// rpc modules added, removed, or renamed since the last build. Only
	// this goroutine reads them; the watcher reads only Dir.
	err := s.app.rediscover()
	if err == nil {
		build := s.compile
		if build == nil {
			build = compile
		}
		err = build(s.app, binary, nil, io.MultiWriter(&output, os.Stderr), false)
	}
	if err != nil {
		// Generator errors are returned, not written; show them too.
		if !diagnostics.IsAlreadyReported(err) {
			fmt.Fprintln(os.Stderr, "dope:", err)
			fmt.Fprintln(&output, err)
		}
		fmt.Printf("dope dev: build failed (%s)\n", time.Since(started).Round(time.Millisecond))
		s.mu.Lock()
		s.buildErr = output.String()
		s.markReady()
		s.mu.Unlock()
		s.broadcast("reload")
		return
	}

	s.mu.Lock()
	s.holdRequests()
	s.mu.Unlock()
	s.stopChild()

	port, err := freePort()
	if err == nil {
		err = s.startChild(binary, port)
	}
	s.mu.Lock()
	if err != nil {
		s.buildErr = "failed to start the app: " + err.Error()
	} else {
		s.buildErr = ""
		s.target = &url.URL{Scheme: "http", Host: fmt.Sprintf("127.0.0.1:%d", port)}
	}
	s.markReady()
	s.mu.Unlock()
	if err == nil {
		fmt.Printf("dope dev: ready in %s\n", time.Since(started).Round(time.Millisecond))
	}
	s.broadcast("reload")
}

// holdRequests makes incoming requests wait for the next markReady, as
// during a swap. Requests already waiting keep waiting on the same channel:
// while it's still open (the first build), it's kept, not replaced, so they
// are released with the rest. Callers hold s.mu.
func (s *devServer) holdRequests() {
	select {
	case <-s.ready:
		s.ready = make(chan struct{})
	default:
	}
}

// markReady releases held requests. Callers hold s.mu.
func (s *devServer) markReady() {
	select {
	case <-s.ready:
	default:
		close(s.ready)
	}
}

func (s *devServer) startChild(binary string, port int) error {
	return s.startChildEnv(binary, port, "DOPE_DEV_ROOT="+s.app.Dir)
}

func (s *devServer) startChildEnv(binary string, port int, env ...string) error {
	cmd := exec.Command(binary)
	cmd.Dir = s.app.Dir
	// The proxy (dev) and crawler (export) reach the app on loopback, so
	// keep it off other interfaces whatever $HOST says.
	cmd.Env = append(append(os.Environ(), "PORT="+strconv.Itoa(port), "HOST=127.0.0.1"), env...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	release, err := startOwned(cmd)
	if err != nil {
		return err
	}
	exited := make(chan struct{})
	var exitErr error
	go func() {
		exitErr = cmd.Wait()
		release()
		close(exited)
		if s.isChild(cmd) {
			fmt.Printf("dope dev: app exited: %v\n", exitErr)
		}
	}()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-exited:
			return fmt.Errorf("app exited during startup: %v", exitErr)
		default:
		}
		conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 100*time.Millisecond)
		if err == nil {
			conn.Close()
			s.mu.Lock()
			s.child, s.exited, s.binary = cmd, exited, binary
			s.mu.Unlock()
			return nil
		}
		time.Sleep(25 * time.Millisecond)
	}
	cmd.Process.Kill()
	<-exited
	return fmt.Errorf("app did not listen on $PORT (%d) within 10s; use dope::listen(app)", port)
}

func (s *devServer) isChild(cmd *exec.Cmd) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.child == cmd
}

func (s *devServer) stopChild() {
	s.mu.Lock()
	child, exited, binary := s.child, s.exited, s.binary
	s.child = nil
	s.mu.Unlock()
	if child == nil {
		return
	}
	child.Process.Signal(syscall.SIGTERM)
	select {
	case <-exited:
	case <-time.After(2 * time.Second):
		child.Process.Kill()
		<-exited
	}
	os.Remove(binary)
}

func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

// HTTP

func (s *devServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/_dope/dev/events" {
		s.events(w, r)
		return
	}
	if s.bundler != nil && isBundlerSocket(r) {
		s.proxyBundler(w, r, r.URL.Path, nil)
		return
	}
	s.mu.Lock()
	ready := s.ready
	s.mu.Unlock()
	select {
	case <-ready:
	case <-time.After(30 * time.Second):
		http.Error(w, "dope dev: app is not ready", http.StatusServiceUnavailable)
		return
	case <-r.Context().Done():
		return
	}
	s.mu.Lock()
	target, buildErr := s.target, s.buildErr
	s.mu.Unlock()
	if buildErr != "" || target == nil {
		s.errorPage(w, buildErr)
		return
	}
	// The transport forwards the request body while the response streams
	// back. By default the server closes the request body once the response
	// starts (an SSE reply starts at once); the transport's final read of
	// the body then fails, and it drops the upstream connection mid-reply.
	http.NewResponseController(w).EnableFullDuplex()
	var unmatched *heldResponse
	proxy := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			pr.Out.Host = pr.In.Host
		},
		ModifyResponse: func(resp *http.Response) error {
			marked := resp.Header.Get(unmatchedHeader) != ""
			resp.Header.Del(unmatchedHeader)
			if err := injectReload(resp); err != nil {
				return err
			}
			if marked && s.bundler != nil && resp.StatusCode == http.StatusNotFound {
				// dope::bundle had nothing: hold the app's 404 and ask the
				// bundler.
				held, err := holdResponse(resp)
				if err != nil {
					return err
				}
				unmatched = held
				return errUnmatched
			}
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			if errors.Is(err, errUnmatched) {
				s.toBundler(w, r, unmatched)
				return
			}
			http.Error(w, "dope dev: "+err.Error(), http.StatusBadGateway)
		},
	}
	proxy.ServeHTTP(w, r)
}

// unmatchedHeader marks a 404 from dope::bundle under dope dev: no route or
// file matched, so the bundler's dev server may have the path.
const unmatchedHeader = "X-Dope-Unmatched"

// errUnmatched hands a request from ModifyResponse to the ErrorHandler,
// which passes it on.
var errUnmatched = errors.New("unmatched")

// A response read in full, to be replayed.
type heldResponse struct {
	status int
	header http.Header
	body   []byte
}

func holdResponse(resp *http.Response) (*heldResponse, error) {
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		return nil, err
	}
	return &heldResponse{resp.StatusCode, resp.Header.Clone(), body}, nil
}

func (h *heldResponse) replay(w http.ResponseWriter) {
	for name, values := range h.header {
		w.Header()[name] = values
	}
	w.WriteHeader(h.status)
	w.Write(h.body)
}

// isBundlerSocket reports whether a request opens the bundler's HMR
// socket (Vite's protocols are vite-hmr and vite-ping).
func isBundlerSocket(r *http.Request) bool {
	return strings.EqualFold(r.Header.Get("Upgrade"), "websocket") &&
		strings.HasPrefix(r.Header.Get("Sec-WebSocket-Protocol"), "vite-")
}

// isNavigation reports whether a request is the browser loading a page, as
// dope::bundle decides it.
func isNavigation(r *http.Request) bool {
	if r.Header.Get("Datastar-Request") != "" {
		return false
	}
	switch r.Header.Get("Sec-Fetch-Mode") {
	case "navigate":
		return true
	case "":
		return strings.Contains(r.Header.Get("Accept"), "text/html")
	}
	return false
}

// toBundler serves a GET that the app didn't match from the bundler's dev
// server. A page navigation the bundler can't answer gets the nearest page
// above it, as dope::bundle serves it in production; anything else gets the
// app's 404.
func (s *devServer) toBundler(w http.ResponseWriter, r *http.Request, app *heldResponse) {
	p := r.URL.Path
	navigation := isNavigation(r)
	if navigation && !strings.HasSuffix(p, "/") && s.page(p) {
		p += "/" // a folder with an index.html, as dope::bundle serves it
	}
	s.proxyBundler(w, r, p, func() {
		if navigation && (r.Header.Get("Sec-Fetch-Mode") != "" || path.Ext(path.Clean(p)) == "") {
			if page, ok := s.nearestPage(p); ok {
				s.proxyBundler(w, r, page, func() { app.replay(w) })
				return
			}
		}
		app.replay(w)
	})
}

// page reports whether the folder at URL path p has an index.html in web/.
func (s *devServer) page(p string) bool {
	clean := path.Clean("/" + p)
	// The folders the bundler doesn't take pages from: web/dist, and
	// node_modules and dot folders at any depth.
	for i, segment := range strings.Split(clean, "/")[1:] {
		if i == 0 && segment == "dist" || segment == "node_modules" || strings.HasPrefix(segment, ".") {
			return false
		}
	}
	info, err := os.Stat(filepath.Join(s.web, filepath.FromSlash(clean), "index.html"))
	return err == nil && !info.IsDir()
}

// nearestPage is the URL of the closest folder above p with an index.html.
func (s *devServer) nearestPage(p string) (string, bool) {
	dir := path.Dir(path.Clean("/" + p))
	for {
		if s.page(dir) {
			if dir != "/" {
				dir += "/"
			}
			return dir, true
		}
		if dir == "/" {
			return "", false
		}
		dir = path.Dir(dir)
	}
}

// proxyBundler forwards a request to the bundler's dev server at URL path
// p. When onMissing is set, a 404 from the bundler calls it instead.
func (s *devServer) proxyBundler(w http.ResponseWriter, r *http.Request, p string, onMissing func()) {
	proxy := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			// SetURL also sends the bundler's own Host, which Vite checks.
			pr.SetURL(s.bundler)
			if p != pr.In.URL.Path {
				pr.Out.URL.Path, pr.Out.URL.RawPath = p, ""
			}
		},
		ModifyResponse: func(resp *http.Response) error {
			if resp.StatusCode == http.StatusNotFound && onMissing != nil {
				resp.Body.Close()
				return errUnmatched
			}
			return injectReload(resp)
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			if errors.Is(err, errUnmatched) {
				onMissing()
				return
			}
			http.Error(w, "dope dev: web/ dev server: "+err.Error(), http.StatusBadGateway)
		},
	}
	proxy.ServeHTTP(w, r)
}

const reloadScript = `<script>new EventSource("/_dope/dev/events").addEventListener("reload", () => location.reload())</script>`

// injectReload adds the live-reload script to full HTML pages. Datastar
// patches (which also use text/html) are left alone.
func injectReload(resp *http.Response) error {
	if !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/html") ||
		resp.Request.Header.Get("Datastar-Request") != "" ||
		resp.Header.Get("Content-Encoding") != "" {
		return nil
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		return err
	}
	if i := bytes.LastIndex(body, []byte("</body>")); i >= 0 {
		body = append(body[:i:i], append([]byte(reloadScript), body[i:]...)...)
	}
	resp.Body = io.NopCloser(bytes.NewReader(body))
	resp.ContentLength = int64(len(body))
	resp.Header.Set("Content-Length", strconv.Itoa(len(body)))
	return nil
}

var ansi = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func (s *devServer) errorPage(w http.ResponseWriter, message string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusInternalServerError)
	fmt.Fprintf(w, `<!doctype html><html><head><meta charset="utf-8"><title>Build failed</title>
<style>body{margin:0;font:14px/1.5 ui-monospace,monospace;background:#1b1b1f;color:#eee}
h1{font:600 16px system-ui;margin:0;padding:14px 20px;background:#b3261e}pre{padding:20px;margin:0;white-space:pre-wrap}</style>
</head><body><h1>dope dev · build failed</h1><pre>%s</pre>%s</body></html>`,
		html.EscapeString(ansi.ReplaceAllString(message, "")), reloadScript)
}

func (s *devServer) events(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	fmt.Fprint(w, ": connected\n\n")
	flusher.Flush()
	ch := make(chan string, 4)
	s.cmu.Lock()
	s.clients[ch] = struct{}{}
	s.cmu.Unlock()
	defer func() {
		s.cmu.Lock()
		delete(s.clients, ch)
		s.cmu.Unlock()
	}()
	for {
		select {
		case event := <-ch:
			fmt.Fprintf(w, "event: %s\ndata: %d\n\n", event, time.Now().UnixMilli())
			flusher.Flush()
		case <-r.Context().Done():
			return
		}
	}
}

func (s *devServer) broadcast(event string) {
	s.cmu.Lock()
	defer s.cmu.Unlock()
	for ch := range s.clients {
		select {
		case ch <- event:
		default:
		}
	}
}

// Watching

type fileStamp struct {
	mod  time.Time
	size int64
}

// watch polls the app (and its path dependencies) for changes.
func (s *devServer) watch(trigger chan<- bool) {
	roots := append([]string{s.app.Dir}, pathDependencies(s.app.Dir)...)
	last := snapshot(roots, s.app.Dir)
	for {
		time.Sleep(250 * time.Millisecond)
		current := snapshot(roots, s.app.Dir)
		changed := diff(last, current)
		if len(changed) == 0 {
			continue
		}
		// Let a burst of saves settle.
		time.Sleep(100 * time.Millisecond)
		current = snapshot(roots, s.app.Dir)
		changed = diff(last, current)
		last = current
		needsBuild, needsReload := false, false
		public := filepath.Join(s.app.Dir, "public") + string(filepath.Separator)
		embedded := embeddedPaths(roots)
		var cause string
		for _, path := range changed {
			switch {
			case strings.HasPrefix(path, public):
				needsReload = true
			case affectsBuild(path, embedded):
				needsBuild = true
				cause = path
			}
		}
		if !needsBuild && !needsReload {
			continue
		}
		if needsBuild {
			rel, err := filepath.Rel(s.app.Dir, cause)
			if err != nil || strings.HasPrefix(rel, "..") {
				rel = cause
			}
			fmt.Printf("dope dev: %s changed, rebuilding\n", rel)
		}
		select {
		case trigger <- needsBuild:
		default:
		}
	}
}

func snapshot(roots []string, appDir string) map[string]fileStamp {
	stamps := map[string]fileStamp{}
	for _, root := range roots {
		filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			name := d.Name()
			if d.IsDir() {
				if path != root && (strings.HasPrefix(name, ".") || name == "gen" || name == "ard-out" ||
					name == "node_modules" || name == "bin") {
					return filepath.SkipDir
				}
				// A frontend is watched by its bundler.
				if path == filepath.Join(appDir, "web") && findFrontend(appDir) != nil {
					return filepath.SkipDir
				}
				// Nested packages (other examples, the app inside a
				// dependency's tree) are watched only via their own roots.
				if path != root && path != appDir {
					if _, err := os.Stat(filepath.Join(path, "ard.toml")); err == nil {
						return filepath.SkipDir
					}
				}
				return nil
			}
			if strings.HasPrefix(name, ".") || strings.HasSuffix(name, ".png") {
				return nil
			}
			if root != appDir && !strings.HasSuffix(name, ".ard") && name != "ard.toml" && !isEmbeddedAsset(path) {
				return nil
			}
			if info, err := d.Info(); err == nil {
				stamps[path] = fileStamp{info.ModTime(), info.Size()}
			}
			return nil
		})
	}
	return stamps
}

// isEmbeddedAsset approximates files a dependency might embed.
func isEmbeddedAsset(path string) bool {
	return strings.Contains(path, string(filepath.Separator)+"assets"+string(filepath.Separator))
}

// affectsBuild reports whether a changed file can change the binary: Ard
// sources, manifests, Go FFI, or a file under an embed:: path.
func affectsBuild(path string, embedded []string) bool {
	name := filepath.Base(path)
	switch {
	case strings.HasSuffix(name, ".ard"), name == "ard.toml", strings.HasSuffix(name, ".go"),
		name == "go.mod", name == "go.sum":
		return true
	}
	for _, prefix := range embedded {
		if path == prefix || strings.HasPrefix(path, prefix+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

var (
	embedCall     = regexp.MustCompile(`embed::(?:text|bytes|fs)\(\s*\[?([^)\]]*)`)
	stringLiteral = regexp.MustCompile(`"([^"]*)"`)
)

// embeddedPaths finds the static path prefixes named by embed:: calls in
// each root's Ard sources. Embed paths resolve from the package root.
func embeddedPaths(roots []string) []string {
	var out []string
	for _, root := range roots {
		filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".ard") {
				return nil
			}
			src, err := os.ReadFile(path)
			if err != nil {
				return nil
			}
			for _, call := range embedCall.FindAllStringSubmatch(string(src), -1) {
				for _, lit := range stringLiteral.FindAllStringSubmatch(call[1], -1) {
					pattern := strings.TrimPrefix(lit[1], "all:")
					if i := strings.IndexAny(pattern, "*?["); i >= 0 {
						pattern = filepath.Dir(pattern[:i] + "x")
					}
					out = append(out, filepath.Join(root, filepath.FromSlash(pattern)))
				}
			}
			return nil
		})
	}
	return out
}
func diff(before, after map[string]fileStamp) []string {
	var changed []string
	for path, stamp := range after {
		if old, ok := before[path]; !ok || old != stamp {
			changed = append(changed, path)
		}
	}
	for path := range before {
		if _, ok := after[path]; !ok {
			changed = append(changed, path)
		}
	}
	return changed
}

// pathDependencies lists local dependency directories from ard.toml, so
// framework edits trigger rebuilds too.
func pathDependencies(dir string) []string {
	raw, err := os.ReadFile(filepath.Join(dir, "ard.toml"))
	if err != nil {
		return nil
	}
	var manifest struct {
		Dependencies map[string]any `toml:"dependencies"`
	}
	if toml.Unmarshal(raw, &manifest) != nil {
		return nil
	}
	var out []string
	for _, dep := range manifest.Dependencies {
		table, ok := dep.(map[string]any)
		if !ok {
			continue
		}
		if path, ok := table["path"].(string); ok {
			if !filepath.IsAbs(path) {
				path = filepath.Join(dir, path)
			}
			out = append(out, filepath.Clean(path))
		}
	}
	return out
}
