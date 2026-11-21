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
