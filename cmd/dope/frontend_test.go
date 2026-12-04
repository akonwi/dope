package main

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestPackageManager(t *testing.T) {
	none := func(string) (string, error) { return "", errors.New("not found") }
	all := func(name string) (string, error) { return "/usr/bin/" + name, nil }
	for lock, want := range map[string]string{
		"bun.lock":          "bun",
		"bun.lockb":         "bun",
		"pnpm-lock.yaml":    "pnpm",
		"yarn.lock":         "yarn",
		"package-lock.json": "npm",
	} {
		dir := t.TempDir()
		os.WriteFile(filepath.Join(dir, lock), nil, 0o644)
		if got := packageManager(dir, none); got != want {
			t.Errorf("%s: %s, want %s", lock, got, want)
		}
	}
	if got := packageManager(t.TempDir(), all); got != "bun" {
		t.Errorf("no lockfile, bun installed: %s", got)
	}
	if got := packageManager(t.TempDir(), none); got != "npm" {
		t.Errorf("no lockfile, no bun: %s", got)
	}
}

func TestFrontendRuntime(t *testing.T) {
	only := func(names ...string) func(string) (string, error) {
		return func(name string) (string, error) {
			for _, n := range names {
				if n == name {
					return "/usr/bin/" + name, nil
				}
			}
			return "", errors.New("not found")
		}
	}
	cases := []struct {
		pm, want string
		path     []string
	}{
		{"bun", "bun", []string{"bun", "node"}},
		{"npm", "node", []string{"bun", "node"}},
		{"pnpm", "bun", []string{"bun"}},
		{"bun", "node", []string{"node"}},
	}
	for _, c := range cases {
		got, err := (&frontend{pm: c.pm}).runtime(only(c.path...))
		if err != nil || got != c.want {
			t.Errorf("%s with %v: %s, %v; want %s", c.pm, c.path, got, err, c.want)
		}
	}
	if _, err := (&frontend{pm: "npm"}).runtime(only()); err == nil {
		t.Error("no runtime is accepted")
	}
}

func TestFindFrontendAndPrepare(t *testing.T) {
	app := t.TempDir()
	if findFrontend(app) != nil {
		t.Fatal("frontend without web/package.json")
	}
	os.MkdirAll(filepath.Join(app, "web"), 0o755)
	os.WriteFile(filepath.Join(app, "web", "package.json"), []byte("{}"), 0o644)
	fe := findFrontend(app)
	if fe == nil {
		t.Fatal("web/package.json not found")
	}

	if err := fe.prepare(map[string]string{"rpc.js": "js", "rpc.d.ts": "dts"}); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"src/gen/rpc.js": "js", "src/gen/rpc.d.ts": "dts"} {
		got, err := os.ReadFile(filepath.Join(app, "web", filepath.FromSlash(name)))
		if err != nil || string(got) != want {
			t.Errorf("web/%s = %q, %v", name, got, err)
		}
	}
	placeholder, err := os.ReadFile(filepath.Join(app, "web", "dist", "index.html"))
	if err != nil || !strings.Contains(string(placeholder), "dope build") {
		t.Errorf("placeholder: %q, %v", placeholder, err)
	}

	// A bundle that exists is left alone.
	os.WriteFile(filepath.Join(app, "web", "dist", "index.html"), []byte("built"), 0o644)
	fe.prepare(nil)
	if got, _ := os.ReadFile(filepath.Join(app, "web", "dist", "index.html")); string(got) != "built" {
		t.Errorf("bundle overwritten: %q", got)
	}
}

func TestWatcherSkipsFrontend(t *testing.T) {
	app := t.TempDir()
	for _, f := range []string{"main.ard", "web/src/App.tsx", "web/package.json"} {
		os.MkdirAll(filepath.Join(app, filepath.Dir(f)), 0o755)
		os.WriteFile(filepath.Join(app, f), nil, 0o644)
	}
	stamps := snapshot([]string{app}, app)
	if _, ok := stamps[filepath.Join(app, "main.ard")]; !ok {
		t.Error("main.ard not watched")
	}
	if _, ok := stamps[filepath.Join(app, "web", "src", "App.tsx")]; ok {
		t.Error("web/ watched though the bundler watches it")
	}
	// Without package.json, web/ is an ordinary folder.
	os.Remove(filepath.Join(app, "web", "package.json"))
	if _, ok := snapshot([]string{app}, app)[filepath.Join(app, "web", "src", "App.tsx")]; !ok {
		t.Error("plain web/ folder not watched")
	}
}

// The dev proxy asks the app first and hands what dope::bundle doesn't
// match to the bundler, with dope::bundle's rules for pages.
func TestDevProxyHandsUnmatchedToBundler(t *testing.T) {
	web := t.TempDir()
	for _, page := range []string{"admin/index.html", "stats/index.html"} {
		os.MkdirAll(filepath.Join(web, filepath.Dir(page)), 0o755)
		os.WriteFile(filepath.Join(web, page), nil, 0o644)
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api" {
			w.Write([]byte("app route"))
			return
		}
		if r.Method == "GET" || r.Method == "HEAD" {
			w.Header().Set(unmatchedHeader, "1")
		}
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusNotFound)
		w.Write([]byte("app 404"))
	}))
	defer upstream.Close()
	var bundlerHost string
	bundler := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bundlerHost = r.Host
		if r.Header.Get("Upgrade") != "" {
			w.Write([]byte("bundler socket"))
			return
		}
		switch r.URL.Path {
		case "/src/main.tsx":
			w.Write([]byte("module"))
		case "/admin/", "/stats/":
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte("<html><body>page " + r.URL.Path + "</body></html>"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer bundler.Close()
	target, _ := url.Parse(upstream.URL)
	bundlerURL, _ := url.Parse(bundler.URL)
	s := &devServer{app: &app{}, ready: make(chan struct{}), target: target, web: web, bundler: bundlerURL,
		clients: map[chan string]struct{}{}}
	close(s.ready)
	proxy := httptest.NewServer(s)
	defer proxy.Close()

	get := func(path string, headers ...string) (int, string, http.Header) {
		req, _ := http.NewRequest("GET", proxy.URL+path, nil)
		for i := 0; i+1 < len(headers); i += 2 {
			req.Header.Set(headers[i], headers[i+1])
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(body), resp.Header
	}
	nav := []string{"Sec-Fetch-Mode", "navigate", "Accept", "text/html"}

	if _, body, _ := get("/api"); body != "app route" {
		t.Errorf("app route: %q", body)
	}
	if _, body, _ := get("/src/main.tsx"); body != "module" {
		t.Errorf("bundler file: %q", body)
	}
	if bundlerHost != bundlerURL.Host {
		t.Errorf("bundler saw Host %q, want its own %q", bundlerHost, bundlerURL.Host)
	}
	for path, want := range map[string]string{
		"/admin/users/7": "page /admin/",
		"/admin":         "page /admin/",
		"/stats/x":       "page /stats/",
	} {
		status, body, _ := get(path, nav...)
		if status != 200 || !strings.Contains(body, want) {
			t.Errorf("%s: %d %q, want %q", path, status, body, want)
		}
		if !strings.Contains(body, "/_dope/dev/events") {
			t.Errorf("%s: no reload script", path)
		}
	}
	// No page above: the app's 404, without the marker.
	for _, c := range []struct {
		path    string
		headers []string
	}{
		{"/nope", nav},
		{"/admin/missing.js", nil},
		{"/admin/x", []string{"Accept", "text/html", "Datastar-Request", "true"}},
	} {
		status, body, header := get(c.path, c.headers...)
		if status != 404 || body != "app 404" || header.Get(unmatchedHeader) != "" {
			t.Errorf("%s: %d %q marker %q; want the app's 404", c.path, status, body, header.Get(unmatchedHeader))
		}
	}
	if _, body, _ := get("/", "Upgrade", "websocket", "Connection", "Upgrade", "Sec-WebSocket-Protocol", "vite-hmr"); body != "bundler socket" {
		t.Errorf("HMR socket: %q", body)
	}
}

// Dev's page lookup skips the folders the bundler takes no pages from, by
// whole path segment.
func TestDevPageFolders(t *testing.T) {
	web := t.TempDir()
	for _, page := range []string{"index.html", "node_modules-guide/index.html", "docs/dist/index.html",
		"dist/index.html", "node_modules/x/index.html", ".hidden/index.html"} {
		os.MkdirAll(filepath.Join(web, filepath.Dir(page)), 0o755)
		os.WriteFile(filepath.Join(web, page), nil, 0o644)
	}
	s := &devServer{web: web}
	for p, want := range map[string]bool{
		"/": true, "/node_modules-guide": true, "/docs/dist": true,
		"/dist": false, "/node_modules/x": false, "/.hidden": false, "/../outside": false, "/missing": false,
	} {
		if got := s.page(p); got != want {
			t.Errorf("page(%q) = %v, want %v", p, got, want)
		}
	}
	if got, ok := s.nearestPage("/node_modules-guide/a/b"); !ok || got != "/node_modules-guide/" {
		t.Errorf("nearestPage: %q %v", got, ok)
	}
	if got, ok := s.nearestPage("/dist/x"); !ok || got != "/" {
		t.Errorf("nearestPage under dist: %q %v", got, ok)
	}
}

// typescriptForTest finds an installed typescript package for the
// type-check tests: $DOPE_TEST_TYPESCRIPT, or the notes example's.
func typescriptForTest(t *testing.T) string {
	t.Helper()
	candidates := []string{os.Getenv("DOPE_TEST_TYPESCRIPT"), filepath.Join("..", "..", "examples", "notes", "web", "node_modules", "typescript")}
	for _, dir := range candidates {
		if dir == "" {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, "package.json")); err == nil {
			abs, err := filepath.Abs(dir)
			if err != nil {
				t.Fatal(err)
			}
			return abs
		}
	}
	t.Skip("no typescript package: set DOPE_TEST_TYPESCRIPT or install examples/notes/web")
	return ""
}

// Vite's templates write a solution-style tsconfig.json, with no files of
// its own and references to tsconfig.app.json and tsconfig.node.json. The
// check builds the references, and writes nothing outside node_modules.
func TestTypeCheckFollowsProjectReferences(t *testing.T) {
	typescript := typescriptForTest(t)
	app := t.TempDir()
	web := filepath.Join(app, "web")
	write := func(name, content string) {
		t.Helper()
		path := filepath.Join(web, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("package.json", `{"devDependencies": {"typescript": "*"}}`)
	write("tsconfig.json", `{
  "files": [],
  "references": [{ "path": "./tsconfig.app.json" }, { "path": "./tsconfig.node.json" }]
}`)
	// No noEmit or tsBuildInfoFile here: the check must not write .js or
	// .tsbuildinfo files beside the sources.
	write("tsconfig.app.json", `{
  "compilerOptions": {
    "target": "es2022",
    "module": "esnext",
    "moduleResolution": "bundler",
    "strict": true,
    /* Vite's templates have comments and trailing commas. */
    "skipLibCheck": true,
  },
  "include": ["src"]
}`)
	write("tsconfig.node.json", `{
  "compilerOptions": { "module": "esnext", "moduleResolution": "bundler", "noEmit": true, "strict": true },
  "include": ["bundle.config.ts"]
}`)
	write("bundle.config.ts", "export default {};\n")
	write("src/main.ts", "export const count: number = \"three\";\n")
	if err := os.MkdirAll(filepath.Join(web, "node_modules"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(typescript, filepath.Join(web, "node_modules", "typescript")); err != nil {
		t.Fatal(err)
	}
	fe := findFrontend(app)
	if _, err := fe.runtime(exec.LookPath); err != nil {
		t.Skip(err)
	}
	if err := fe.install(io.Discard); err != nil {
		t.Fatal(err)
	}
	sources := func() []string {
		var files []string
		filepath.WalkDir(web, func(path string, d fs.DirEntry, err error) error {
			if d.IsDir() && d.Name() == "node_modules" {
				return filepath.SkipDir
			}
			if !d.IsDir() {
				rel, _ := filepath.Rel(web, path)
				files = append(files, filepath.ToSlash(rel))
			}
			return nil
		})
		return files
	}
	before := sources()

	var out strings.Builder
	if err := fe.run(&out, "type-checking web/", "check", app); err == nil {
		t.Fatalf("a type error in a referenced project passed the check:\n%s", out.String())
	}
	if !strings.Contains(out.String(), "src/main.ts") || !strings.Contains(out.String(), "TS2322") {
		t.Errorf("check output doesn't name the error:\n%s", out.String())
	}

	write("src/main.ts", "export const count: number = 3;\n")
	out.Reset()
	if err := fe.run(&out, "type-checking web/", "check", app); err != nil {
		t.Fatalf("check failed: %v\n%s", err, out.String())
	}
	if after := sources(); strings.Join(after, " ") != strings.Join(before, " ") {
		t.Errorf("the check wrote into web/: %v, was %v", after, before)
	}
}

// A referenced composite project may bundle with outFile, which TypeScript
// 5 has and later versions removed. Its declarations go to the scratch
// folder too, without outDir, which outFile excludes.
func TestTypeCheckCompositeOutFile(t *testing.T) {
	typescript := typescriptForTest(t)
	raw, err := os.ReadFile(filepath.Join(typescript, "package.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct{ Version string }
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(manifest.Version, "5.") {
		t.Skipf("typescript %s has no outFile; set DOPE_TEST_TYPESCRIPT to a 5.x package", manifest.Version)
	}
	app := t.TempDir()
	web := filepath.Join(app, "web")
	files := map[string]string{
		"package.json":         `{"devDependencies": {"typescript": "*"}}`,
		"tsconfig.json":        `{ "files": [], "references": [{ "path": "./app" }] }`,
		"shared/tsconfig.json": `{ "compilerOptions": { "composite": true, "module": "amd", "outFile": "../out/shared.js", "strict": true }, "include": ["*.ts"] }`,
		"app/tsconfig.json":    `{ "compilerOptions": { "noEmit": true, "module": "amd", "strict": true }, "include": ["*.ts"], "references": [{ "path": "../shared" }] }`,
		"shared/lib.ts":        "const shared: number = 1;\n",
		"app/main.ts":          "const local: string = shared;\nexport {};\n",
	}
	for name, content := range files {
		path := filepath.Join(web, filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	os.MkdirAll(filepath.Join(web, "node_modules"), 0o755)
	if err := os.Symlink(typescript, filepath.Join(web, "node_modules", "typescript")); err != nil {
		t.Fatal(err)
	}
	fe := findFrontend(app)
	if _, err := fe.runtime(exec.LookPath); err != nil {
		t.Skip(err)
	}
	if err := fe.install(io.Discard); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := fe.run(&out, "type-checking web/", "check", app); err == nil || !strings.Contains(out.String(), "app/main.ts") || strings.Contains(out.String(), "TS5053") {
		t.Errorf("want only the type error in app/main.ts, got %v:\n%s", err, out.String())
	}
	os.WriteFile(filepath.Join(web, "app", "main.ts"), []byte("const local: number = shared;\nexport {};\n"), 0o644)
	out.Reset()
	if err := fe.run(&out, "type-checking web/", "check", app); err != nil {
		t.Errorf("check failed: %v\n%s", err, out.String())
	}
	if _, err := os.Stat(filepath.Join(web, "out")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the outFile was written into web/: %v", err)
	}
}
