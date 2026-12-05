package main

import (
	_ "embed"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
)

// A frontend is the bundled browser code in web/, found by its
// package.json. dope runs Vite on it with its own configuration
// (bundler/run.mjs), so the app has no Vite config.
type frontend struct {
	app string // the app directory
	dir string // web/
	pm  string // package manager: bun, pnpm, yarn, or npm
}

//go:embed bundler/run.mjs
var bundlerScript string

// bundlerImports is run.mjs's import scanner, beside it in node_modules/.dope/.
//
//go:embed bundler/imports.mjs
var bundlerImports string

// findFrontend returns the app's frontend, or nil when web/package.json
// doesn't exist.
func findFrontend(appDir string) *frontend {
	dir := filepath.Join(appDir, "web")
	if _, err := os.Stat(filepath.Join(dir, "package.json")); err != nil {
		return nil
	}
	return &frontend{app: appDir, dir: dir, pm: packageManager(dir, exec.LookPath)}
}

// packageManager picks the package manager from web/'s lockfile, else bun
// when it's installed, else npm.
func packageManager(dir string, lookPath func(string) (string, error)) string {
	for _, lock := range []struct{ file, pm string }{
		{"bun.lock", "bun"},
		{"bun.lockb", "bun"},
		{"pnpm-lock.yaml", "pnpm"},
		{"yarn.lock", "yarn"},
		{"package-lock.json", "npm"},
	} {
		if _, err := os.Stat(filepath.Join(dir, lock.file)); err == nil {
			return lock.pm
		}
	}
	if _, err := lookPath("bun"); err == nil {
		return "bun"
	}
	return "npm"
}

// runtime is the JavaScript runtime that runs Vite: bun for bun projects,
// otherwise node, or bun when node isn't installed.
func (f *frontend) runtime(lookPath func(string) (string, error)) (string, error) {
	order := []string{"node", "bun"}
	if f.pm == "bun" {
		order = []string{"bun", "node"}
	}
	for _, name := range order {
		if _, err := lookPath(name); err == nil {
			return name, nil
		}
	}
	return "", errors.New("bundling web/ needs bun or node on PATH")
}

// prepare writes what the app's Ard build and the frontend's sources need
// before anything is bundled: the RPC client in web/src/gen/, and a
// placeholder web/dist/ so `embed::fs(["web/dist"])` compiles before the
// first bundle.
func (f *frontend) prepare(client map[string]string) error {
	if len(client) > 0 {
		gen := filepath.Join(f.dir, "src", "gen")
		if err := os.MkdirAll(gen, 0o755); err != nil {
			return err
		}
		for name, content := range client {
			if err := writeIfChanged(filepath.Join(gen, name), content); err != nil {
				return err
			}
		}
	}
	dist := filepath.Join(f.dir, "dist")
	entries, err := os.ReadDir(dist)
	if err == nil && len(entries) > 0 {
		return nil
	}
	if err := os.MkdirAll(dist, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dist, "index.html"), []byte(placeholderPage), 0o644)
}

const placeholderPage = `<!doctype html><meta charset="utf-8"><title>Not built</title>
<p>The frontend in web/ hasn't been bundled. Build the app with <code>dope build</code>.</p>
`

// install runs the package manager's install when web/node_modules is
// missing, then writes the bundler script into it.
func (f *frontend) install(out io.Writer) error {
	if _, err := os.Stat(filepath.Join(f.dir, "node_modules")); errors.Is(err, os.ErrNotExist) {
		if _, err := exec.LookPath(f.pm); err != nil {
			return fmt.Errorf("web/ needs %s to install its packages: %w", f.pm, err)
		}
		fmt.Fprintf(out, "dope: installing web/ packages with %s\n", f.pm)
		cmd := exec.Command(f.pm, "install")
		cmd.Dir = f.dir
		cmd.Stdout = out
		cmd.Stderr = out
		release, err := startOwned(cmd)
		if err == nil {
			err = cmd.Wait()
			release()
		}
		if err != nil {
			return fmt.Errorf("%s install in web/: %w", f.pm, err)
		}
	}
	dir := filepath.Join(f.dir, "node_modules", ".dope")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := writeIfChanged(filepath.Join(dir, "imports.mjs"), bundlerImports); err != nil {
		return err
	}
	return writeIfChanged(filepath.Join(dir, "run.mjs"), bundlerScript)
}

// command runs the bundler script in one of its modes.
func (f *frontend) command(args ...string) (*exec.Cmd, error) {
	runtime, err := f.runtime(exec.LookPath)
	if err != nil {
		return nil, err
	}
	script := filepath.Join(f.dir, "node_modules", ".dope", "run.mjs")
	cmd := exec.Command(runtime, append([]string{script}, args...)...)
	cmd.Dir = f.dir
	return cmd, nil
}

// bundle type-checks web/ when it has a tsconfig.json, then builds it into
// web/dist.
func (f *frontend) bundle(out io.Writer) error {
	if err := f.install(out); err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(f.dir, "tsconfig.json")); err == nil {
		if err := f.run(out, "type-checking web/", "check", f.app); err != nil {
			return err
		}
	}
	return f.run(out, "bundling web/", "build", f.app)
}

func (f *frontend) run(out io.Writer, what string, args ...string) error {
	cmd, err := f.command(args...)
	if err != nil {
		return err
	}
	cmd.Stdout = out
	cmd.Stderr = out
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	return nil
}

// serve starts the bundler's dev server on a loopback port and waits until
// it accepts connections. stop ends it.
func (f *frontend) serve() (port int, stop func(), err error) {
	if err := f.install(os.Stderr); err != nil {
		return 0, nil, err
	}
	port, err = freePort()
	if err != nil {
		return 0, nil, err
	}
	cmd, err := f.command("dev", f.app, strconv.Itoa(port))
	if err != nil {
		return 0, nil, err
	}
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	release, err := startOwned(cmd)
	if err != nil {
		return 0, nil, err
	}
	exited := make(chan struct{})
	var exitErr error
	go func() {
		exitErr = cmd.Wait()
		release()
		close(exited)
	}()
	stop = func() {
		cmd.Process.Signal(syscall.SIGTERM)
		select {
		case <-exited:
		case <-time.After(2 * time.Second):
			cmd.Process.Kill()
			<-exited
		}
	}
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-exited:
			return 0, nil, fmt.Errorf("the web/ dev server exited during startup: %v", exitErr)
		default:
		}
		conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), 100*time.Millisecond)
		if err == nil {
			conn.Close()
			return port, stop, nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	stop()
	return 0, nil, errors.New("the web/ dev server did not start within 30s")
}
