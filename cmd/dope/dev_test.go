package main

import (
	"os"
	"path/filepath"
	"testing"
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
