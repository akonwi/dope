package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseStillVersion(t *testing.T) {
	good := map[string]string{
		"let current = \"0.1.0\"\n":                      "0.1.0",
		"/// doc\nlet current: Str = \"1.20.3\"\n":       "1.20.3",
		"let current = \"0.2.0-rc1\"":                    "0.2.0-rc1",
		"let other = \"9.9.9\"\nlet current = \"0.3.0\"": "0.3.0",
	}
	for src, want := range good {
		got, err := parseStillVersion([]byte(src))
		if err != nil || got != want {
			t.Errorf("parseStillVersion(%q) = %q, %v; want %q", src, got, err, want)
		}
	}
	for _, src := range []string{
		"",
		"let version = \"0.1.0\"",
		"let current = \"v0.1.0\"",
		"let current = \"one\"",
		"let current = 1",
		"// let current = \"0.1.0\"",
	} {
		if got, err := parseStillVersion([]byte(src)); err == nil {
			t.Errorf("parseStillVersion(%q) = %q; want an error", src, got)
		}
	}
}

// The CLI's version and Ard constraint come from the library's own files.
func TestEmbeddedVersionMatchesLibrary(t *testing.T) {
	src, err := os.ReadFile("../../version.ard")
	if err != nil {
		t.Fatal(err)
	}
	if v, err := parseStillVersion(src); err != nil || v != stillVersion {
		t.Fatalf("version.ard = %q, %v; CLI = %q", v, err, stillVersion)
	}
	if got := ardConstraint.String(); got != ">= 0.49.0" {
		t.Fatalf("ard constraint = %q", got)
	}
}

func TestCheckArdVersion(t *testing.T) {
	for _, v := range []string{"v0.49.0", "0.49.0", "v0.49.0-rc1", "v0.49.7", "v0.50.0", "v1.0.0", "dev"} {
		if err := checkArdVersion(v, "ard"); err != nil {
			t.Errorf("%s: %v", v, err)
		}
	}
	for _, v := range []string{"v0.48.1", "v0.48.99", "v0.9.0"} {
		err := checkArdVersion(v, "/bin/ard")
		want := "still " + stillVersion + " needs Ard >= 0.49.0, but /bin/ard is " + v
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v; want %q", v, err, want)
		}
	}
	if err := checkArdVersion("Ard 0.49", "ard"); err == nil || !strings.Contains(err.Error(), "could not read the Ard version") {
		t.Errorf("garbage: %v", err)
	}
}

// fakeArd writes an `ard` script that reports version and records builds.
func fakeArd(t *testing.T, version string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ard")
	script := "#!/bin/sh\nif [ \"$1\" = version ]; then echo " + version + "; exit 0; fi\necho built > \"$(dirname \"$0\")/built\"\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCheckArdRunsBinary(t *testing.T) {
	if err := checkArd(fakeArd(t, "v0.49.0")); err != nil {
		t.Fatal(err)
	}
	old := fakeArd(t, "v0.48.1")
	err := checkArd(old)
	if err == nil || !strings.Contains(err.Error(), "needs Ard >= 0.49.0, but "+old+" is v0.48.1") {
		t.Fatalf("got %v", err)
	}
	err = checkArd(filepath.Join(t.TempDir(), "missing-ard"))
	if err == nil || !strings.Contains(err.Error(), "was not found") {
		t.Fatalf("got %v", err)
	}
}

// Every command that runs `ard` refuses an old one before doing anything.
func TestRunRefusesOldArd(t *testing.T) {
	app := newApp(t, stillVersion)
	old := fakeArd(t, "v0.48.1")
	t.Setenv("STILL_ARD", old)
	for _, cmd := range [][]string{
		{"build", app, "--out", filepath.Join(t.TempDir(), "bin")},
		{"export", app, "--out", t.TempDir()},
		{"dev", app, "--port", "0"},
	} {
		err := run(cmd)
		if err == nil || !strings.Contains(err.Error(), "needs Ard >= 0.49.0, but "+old+" is v0.48.1") {
			t.Errorf("%s: got %v", cmd[0], err)
		}
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(old), "built")); err == nil {
		t.Error("old ard was asked to build")
	}

	// A new enough Ard is used.
	current := fakeArd(t, "v0.49.0")
	t.Setenv("STILL_ARD", current)
	if err := run([]string{"build", app, "--out", filepath.Join(t.TempDir(), "bin")}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(current), "built")); err != nil {
		t.Error("ard build did not run")
	}
}

// writeFiles creates files under root.
func writeFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, content := range files {
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// newStill writes a minimal still library; an empty version omits version.ard.
func newStill(t *testing.T, root, version string) {
	files := map[string]string{
		"ard.toml":  "name = \"still\"\nard = \">= 0.49.0\"\n",
		"still.ard": "fn hello() Str { \"hi\" }\n",
	}
	if version != "" {
		files["version.ard"] = "let current = \"" + version + "\"\n"
	}
	writeFiles(t, root, files)
}

// newApp writes an app depending on a still library at version (by path).
func newApp(t *testing.T, version string) string {
	root := t.TempDir()
	newStill(t, filepath.Join(root, "still"), version)
	writeFiles(t, root, map[string]string{
		"app/ard.toml": "name = \"app\"\nard = \">= 0.49.0\"\n\n[dependencies]\nstill = { path = \"../still\" }\n",
		"app/main.ard": "use still\n\nfn main() { let _ = still::hello() }\n",
	})
	return filepath.Join(root, "app")
}

func TestCheckStill(t *testing.T) {
	if err := checkStill(newApp(t, stillVersion)); err != nil {
		t.Errorf("matching: %v", err)
	}
	// The examples use the repository's own still by path.
	if err := checkStill("../../examples/todos"); err != nil {
		t.Errorf("examples/todos: %v", err)
	}

	app := newApp(t, "9.8.7")
	lib := filepath.Join(filepath.Dir(app), "still")
	err := checkStill(app)
	want := "this still CLI is " + stillVersion + ", but the app's still library (" + lib + ") is 9.8.7"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("mismatch: got %v; want %q", err, want)
	}
	// gen refuses too, before generating anything.
	if err := run([]string{"gen", app}); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("gen: got %v", err)
	}

	err = checkStill(newApp(t, ""))
	if err == nil || !strings.Contains(err.Error(), "has no version.ard") {
		t.Errorf("unversioned: got %v", err)
	}
}

// A still library reached through another dependency is checked too.
func TestCheckStillTransitive(t *testing.T) {
	root := t.TempDir()
	newStill(t, filepath.Join(root, "still"), "9.8.7")
	writeFiles(t, root, map[string]string{
		"lib/ard.toml": "name = \"lib\"\nard = \">= 0.49.0\"\n\n[dependencies]\nstill = { path = \"../still\" }\n",
		"lib/lib.ard":  "use still\n\nfn hello() Str { still::hello() }\n",
		"app/ard.toml": "name = \"app\"\nard = \">= 0.49.0\"\n\n[dependencies]\nlib = { path = \"../lib\" }\n",
		"app/main.ard": "use lib\n\nfn main() { let _ = lib::hello() }\n",
	})
	err := checkStill(filepath.Join(root, "app"))
	if err == nil || !strings.Contains(err.Error(), "is 9.8.7") {
		t.Errorf("got %v", err)
	}
}
