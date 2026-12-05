package main

import (
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/akonwi/ard/compiler/formatter"
	"github.com/akonwi/dope"
	toml "github.com/pelletier/go-toml/v2"
)

func TestParseNewOptions(t *testing.T) {
	opts, err := parseNewOptions([]string{"app", "--name", "x", "--local", "../dope", "--no-git"})
	if err != nil {
		t.Fatal(err)
	}
	if opts != (newOptions{dir: "app", name: "x", local: "../dope", noGit: true}) {
		t.Errorf("got %+v", opts)
	}
	for _, args := range [][]string{{}, {"a", "b"}, {"a", "--name"}, {"--port", "1"}} {
		if _, err := parseNewOptions(args); err == nil {
			t.Errorf("%q: want an error", args)
		}
	}
}

func TestPackageName(t *testing.T) {
	ok := map[[2]string]string{
		{"my-app", ""}:           "my_app",
		{"/tmp/x/blog2", ""}:     "blog2",
		{"My App", "site"}:       "site",
		{"apps/hello_world", ""}: "hello_world",
	}
	for in, want := range ok {
		if got, err := packageName(in[0], in[1]); err != nil || got != want {
			t.Errorf("packageName(%q, %q) = %q, %v; want %q", in[0], in[1], got, err, want)
		}
	}
	for _, in := range [][2]string{{"My App", ""}, {"2fast", ""}, {"match", ""}, {"app", "Bad"}, {"dope", ""}, {"x", "dram"}, {"ard", ""}, {"a.b", ""}} {
		if got, err := packageName(in[0], in[1]); err == nil {
			t.Errorf("packageName(%q, %q) = %q; want an error", in[0], in[1], got)
		}
	}
}

func TestCheckTarget(t *testing.T) {
	root := t.TempDir()
	if existed, err := checkTarget(filepath.Join(root, "missing")); existed || err != nil {
		t.Errorf("missing: %v, %v", existed, err)
	}
	if existed, err := checkTarget(root); !existed || err != nil {
		t.Errorf("empty: %v, %v", existed, err)
	}
	writeFiles(t, root, map[string]string{"x": ""})
	if _, err := checkTarget(root); err == nil || !strings.Contains(err.Error(), "not empty") {
		t.Errorf("non-empty: %v", err)
	}
}

func TestDramSpec(t *testing.T) {
	// The template follows dope's own pin.
	var lib libraryManifest
	if err := toml.Unmarshal(dope.Manifest, &lib); err != nil {
		t.Fatal(err)
	}
	dram := lib.Dependencies["dram"]
	got, err := dramSpec(dope.Manifest)
	if err != nil || got != dram.Git+"@"+dram.Commit || dram.Commit == "" {
		t.Errorf("dramSpec(dope's ard.toml) = %q, %v; ard.toml has %+v", got, err, dram)
	}
	tag := `[dependencies]
dram = { git = "https://example.com/dram.git", tag = "v1.2.3" }`
	if got, err := dramSpec([]byte(tag)); err != nil || got != "https://example.com/dram.git@v1.2.3" {
		t.Errorf("tag: %q, %v", got, err)
	}
	for _, bad := range []string{"", "[dependencies]\ndram = { path = \"../dram\" }", "[dependencies]\nother = { path = \"x\" }"} {
		if got, err := dramSpec([]byte(bad)); err == nil {
			t.Errorf("%q: got %q, want an error", bad, got)
		}
	}
}

func TestRenderTemplate(t *testing.T) {
	dir := t.TempDir()
	if err := renderTemplate(dir, "my_app"); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{".gitignore", "README.md", "main.ard", "pages.ard", "rpc/counter.ard", "public/app.js", "public/style.css", "tsconfig.json"} {
		if _, err := os.Stat(filepath.Join(dir, file)); err != nil {
			t.Errorf("missing %s: %v", file, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "gitignore")); err == nil {
		t.Error("gitignore was not renamed to .gitignore")
	}
	filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			src, _ := os.ReadFile(path)
			if strings.Contains(string(src), appToken) {
				t.Errorf("%s still contains %s", path, appToken)
			}
		}
		return err
	})
	// The app's own imports sort after dope's here, before them for "my_app".
	other := t.TempDir()
	if err := renderTemplate(other, "zz_app"); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{dir, other} {
		filepath.WalkDir(d, func(path string, entry fs.DirEntry, err error) error {
			if err == nil && filepath.Ext(path) == ".ard" {
				src, _ := os.ReadFile(path)
				if formatted, ferr := formatter.Format(src, path); ferr != nil || string(formatted) != string(src) {
					t.Errorf("%s is not formatted (%v):\n%s", path, ferr, src)
				}
			}
			return err
		})
	}
	main, _ := os.ReadFile(filepath.Join(dir, "main.ard"))
	if !strings.Contains(string(main), "use my_app/gen/rpc") {
		t.Errorf("main.ard:\n%s", main)
	}
	ignore, _ := os.ReadFile(filepath.Join(dir, ".gitignore"))
	for _, want := range []string{"/gen/", "/ard-out/", "/.dope-entry.ard", "/my_app\n"} {
		if !strings.Contains(string(ignore), want) {
			t.Errorf(".gitignore lacks %q:\n%s", want, ignore)
		}
	}
}

func TestAppManifest(t *testing.T) {
	if got, want := appManifest("blog", ">= 0.49.1", ""), "name = \"blog\"\nard = \">= 0.49.1\"\n\n[dependencies]\n"; got != want {
		t.Errorf("got %q", got)
	}
	if got := appManifest("blog", ">= 0.49.1", "../dope"); !strings.HasSuffix(got, "[dependencies]\ndope = { path = \"../dope\" }\n") {
		t.Errorf("local: got %q", got)
	}
}

func TestTidyManifest(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "ard.toml")
	in := "name = \"x\"\nard = \">= 0.49.1\"\n\n[dependencies]\n\ndope = { path = \"../dope\" }\n\ndram = { git = \"g\", commit = \"c\" }"
	writeFiles(t, dir, map[string]string{"ard.toml": in})
	if err := tidyManifest(file); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(file)
	want := "name = \"x\"\nard = \">= 0.49.1\"\n\n[dependencies]\ndope = { path = \"../dope\" }\ndram = { git = \"g\", commit = \"c\" }\n"
	if string(got) != want {
		t.Errorf("got %q", got)
	}
}

// A failing `ard add` leaves nothing behind: no new directory, and an
// existing empty one is empty again.
func TestScaffoldCleansUpOnFailure(t *testing.T) {
	bin := t.TempDir()
	fake := filepath.Join(bin, "ard")
	script := "#!/bin/sh\nif [ \"$1\" = version ]; then echo 0.49.1; exit 0; fi\necho \"no network\" >&2\nexit 1\n"
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DOPE_ARD", fake)
	root := t.TempDir()

	missing := filepath.Join(root, "fresh")
	err := scaffold(newOptions{dir: missing, noGit: true}, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "--local") {
		t.Errorf("want an ard add error hinting at --local, got %v", err)
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Errorf("%s was left behind", missing)
	}

	empty := filepath.Join(root, "empty")
	os.Mkdir(empty, 0o755)
	if err := scaffold(newOptions{dir: empty, noGit: true}, io.Discard); err == nil {
		t.Error("want an error")
	}
	if entries, _ := os.ReadDir(empty); len(entries) != 0 {
		t.Errorf("%s is not empty again: %v", empty, entries)
	}
	// Only the untouched empty dir remains: no staging directories.
	if entries, _ := os.ReadDir(root); len(entries) != 1 || entries[0].Name() != "empty" {
		t.Errorf("left behind in %s: %v", root, entries)
	}
}

func TestScaffoldRefuses(t *testing.T) {
	bin := t.TempDir()
	fake := filepath.Join(bin, "ard")
	script := "#!/bin/sh\nif [ \"$1\" = version ]; then echo 0.49.1; exit 0; fi\nexit 1\n"
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DOPE_ARD", fake)
	root := t.TempDir()

	file := filepath.Join(root, "file")
	writeFiles(t, root, map[string]string{"file": "x"})
	if err := scaffold(newOptions{dir: file}, io.Discard); err == nil || !strings.Contains(err.Error(), "not a directory") {
		t.Errorf("file target: %v", err)
	}

	// A --local checkout's own Ard requirement applies.
	local := filepath.Join(root, "dope")
	writeFiles(t, local, map[string]string{
		"ard.toml":    "name = \"dope\"\nard = \">= 99.0.0\"\n\n[dependencies]\ndram = { git = \"https://example.com/dram.git\", commit = \"abc1234\" }\n",
		"version.ard": "let current = \"" + dopeVersion + "\"\n",
	})
	err := scaffold(newOptions{dir: filepath.Join(root, "app"), local: local}, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "needs Ard >= 99.0.0") {
		t.Errorf("local Ard requirement: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "app")); !os.IsNotExist(err) {
		t.Error("app dir was created")
	}
}

// TestScaffoldE2E creates an app, builds it, serves it, and requests the
// page, an RPC call, and the generated client. It needs Ard and network
// access, so it runs only when DOPE_NEW_E2E is set:
//
//	DOPE_NEW_E2E=local  the app uses this checkout by path (--local)
//	DOPE_NEW_E2E=git    the app uses dope v<version> from Git (the tag must exist)
func TestScaffoldE2E(t *testing.T) {
	mode := os.Getenv("DOPE_NEW_E2E")
	if mode == "" {
		t.Skip("set DOPE_NEW_E2E=local or DOPE_NEW_E2E=git")
	}
	opts := newOptions{dir: filepath.Join(t.TempDir(), "e2e-app")}
	switch mode {
	case "local":
		opts.local = "../.."
		// An existing empty directory is filled in.
		if err := os.Mkdir(opts.dir, 0o750); err != nil {
			t.Fatal(err)
		}
	case "git":
	default:
		t.Fatalf("DOPE_NEW_E2E=%q: want local or git", mode)
	}
	if err := scaffold(opts, testWriter{t}); err != nil {
		t.Fatal(err)
	}
	dir := opts.dir
	for _, file := range []string{"ard.lock", ".git", "gen/rpc.ard", "gen/client/rpc.js", "gen/client/rpc.d.ts"} {
		if _, err := os.Stat(filepath.Join(dir, file)); err != nil {
			t.Errorf("missing %s: %v", file, err)
		}
	}
	verify := exec.Command(ardBinary(), "deps", "verify")
	verify.Dir = dir
	if out, err := verify.CombinedOutput(); err != nil {
		t.Fatalf("ard deps verify: %v\n%s", err, out)
	}

	a, err := findApp(dir)
	if err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(dir, "e2e_app")
	var base string
	// serve builds the app and starts it, stopping the previous build.
	stop := func() {}
	defer func() { stop() }()
	serve := func() {
		t.Helper()
		stop()
		if err := build(a, binary, nil, testWriter{t}); err != nil {
			t.Fatal(err)
		}
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		port := listener.Addr().(*net.TCPAddr).Port
		listener.Close()
		server := exec.Command(binary)
		server.Env = append(os.Environ(), fmt.Sprintf("PORT=%d", port), "HOST=127.0.0.1")
		if err := server.Start(); err != nil {
			t.Fatal(err)
		}
		stop = func() {
			server.Process.Kill()
			server.Wait()
		}
		base = fmt.Sprintf("http://127.0.0.1:%d", port)
	}
	serve()

	get := func(method, path, body string) (int, string) {
		t.Helper()
		var resp *http.Response
		var err error
		for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(100 * time.Millisecond) {
			req, _ := http.NewRequest(method, base+path, strings.NewReader(body))
			if strings.HasPrefix(path, "/_rpc/") {
				req.Header.Set("Content-Type", "application/json")
			} else if method == "POST" {
				req.Header.Set("Datastar-Request", "true")
			}
			if resp, err = http.DefaultClient.Do(req); err == nil || time.Now().After(deadline) {
				break
			}
		}
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(raw)
	}
	checks := []struct{ method, path, body, want string }{
		{"GET", "/", "", `<h1>e2e_app</h1>`},
		{"POST", "/_rpc/counter.increment", `{"by":3}`, `{"ok":3}`},
		{"POST", "/increment", "", ""},
		{"POST", "/_rpc/counter.current", "", `{"ok":4}`},
		{"GET", "/_dope/rpc.js", "", "export const counter"},
		{"GET", "/_dope/datastar.js", "", ""},
		{"GET", "/app.js", "", `from "/_dope/rpc.js"`},
		{"GET", "/style.css", "", ".count"},
	}
	for _, c := range checks {
		status, body := get(c.method, c.path, c.body)
		if status >= 300 || !strings.Contains(body, c.want) {
			t.Errorf("%s %s: %d %.200q; want %q", c.method, c.path, status, body, c.want)
		}
	}
	// CSRF guards: RPC calls must be JSON, Datastar actions must say so.
	for _, c := range []struct {
		path, contentType string
		status            int
	}{
		{"/_rpc/counter.increment", "text/plain", http.StatusUnsupportedMediaType},
		{"/increment", "application/x-www-form-urlencoded", http.StatusForbidden},
	} {
		resp, err := http.Post(base+c.path, c.contentType, strings.NewReader(`{"by":1}`))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != c.status {
			t.Errorf("POST %s as %s: %d, want %d", c.path, c.contentType, resp.StatusCode, c.status)
		}
	}

	// Without rpc modules, main.ard's rpc::register(app) still compiles and
	// serves a client without procedures.
	if err := os.RemoveAll(filepath.Join(dir, "rpc")); err != nil {
		t.Fatal(err)
	}
	page := "use dope\nuse dope/html as h\nuse dram\n\nfn register(app: &mut dram::App) {\n  app.get(\"/\", fn(request: dram::Request, response: &mut dram::Response) {\n    dope::page(response, h::h1(text: \"no rpc\"))\n  })\n}\n"
	if err := os.WriteFile(filepath.Join(dir, "pages.ard"), []byte(page), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := a.rediscover(); err != nil {
		t.Fatal(err)
	}
	serve()
	if status, body := get("GET", "/", ""); status != 200 || !strings.Contains(body, "no rpc") {
		t.Errorf("GET / without rpc modules: %d %.200q", status, body)
	}
	if status, body := get("GET", "/_dope/rpc.js", ""); status != 200 || !strings.Contains(body, "export function configure") || strings.Contains(body, "counter") {
		t.Errorf("GET /_dope/rpc.js without rpc modules: %d %.200q", status, body)
	}
}

type testWriter struct{ t *testing.T }

func (w testWriter) Write(p []byte) (int, error) {
	w.t.Log(strings.TrimRight(string(p), "\n"))
	return len(p), nil
}
