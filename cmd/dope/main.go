// Command dope builds and serves Ard web apps.
//
//	dope new   <dir> [--name NAME] [--local DOPE-DIR] [--no-git]  create an app
//	dope gen   [app-dir]                 generate the typed RPC layer
//	dope build [app-dir] [--out FILE] [-- ARD-BUILD-FLAGS...]
//	dope dev   [app-dir] [--port N] [--host HOST]  rebuild, restart, and live-reload on change;
//	                                     listens on 127.0.0.1 unless --host says otherwise
//	dope export [app-dir] [--out DIR] [--route PATH]...  render to static files
//	dope version                         print dope's version
//
// The CLI and the dope library share one version (version.ard); every
// command refuses an app whose dope library has another. build, dev and
// export also refuse an installed Ard older than dope's ard.toml allows.
//
// Every public function in the app's rpc/*.ard modules becomes a POST
// endpoint at /_rpc/<module>.<function>. Generation writes:
//
//	gen/rpc.ard          Ard glue: decoding, dispatch, and client serving
//	gen/client/rpc.js    browser ES module client
//	gen/client/rpc.d.ts  its TypeScript types
//
// The app's entry point is main.ard in the app directory.
package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/akonwi/ard/compiler/diagnostics"
)

const usage = `usage:
  dope new   <dir> [--name NAME] [--local DOPE-DIR] [--no-git]
  dope gen   [app-dir]
  dope build [app-dir] [--out FILE] [-- ARD-BUILD-FLAGS...]
  dope dev   [app-dir] [--port N] [--host HOST]
  dope export [app-dir] [--out DIR] [--route PATH]...
  dope version`

func main() {
	if os.Getenv(watchdogEnv) == "1" {
		runWatchdog()
		return
	}
	if err := run(os.Args[1:]); err != nil {
		if !diagnostics.IsAlreadyReported(err) {
			fmt.Fprintln(os.Stderr, "dope:", err)
		}
		os.Exit(1)
	}
}

type options struct {
	dir    string
	out    string
	port   int
	host   string
	routes []string
	extra  []string
}

func parseOptions(args []string) (options, error) {
	opts := options{dir: ".", port: 3000, host: "127.0.0.1"}
	positional := 0
	for i := 0; i < len(args); i++ {
		switch arg := args[i]; {
		case arg == "--":
			opts.extra = args[i+1:]
			return opts, nil
		case arg == "--out" || arg == "--port" || arg == "--host" || arg == "--route":
			if i+1 >= len(args) {
				return opts, fmt.Errorf("%s needs a value", arg)
			}
			i++
			if arg == "--out" {
				opts.out = args[i]
			} else if arg == "--host" {
				// An empty host would listen on every interface.
				if args[i] == "" {
					return opts, errors.New("--host needs a value, e.g. 127.0.0.1 or 0.0.0.0")
				}
				opts.host = args[i]
			} else if arg == "--route" {
				opts.routes = append(opts.routes, args[i])
			} else {
				port, err := strconv.Atoi(args[i])
				if err != nil {
					return opts, fmt.Errorf("--port: %w", err)
				}
				opts.port = port
			}
		case positional == 0 && len(arg) > 0 && arg[0] != '-':
			opts.dir = arg
			positional++
		default:
			return opts, fmt.Errorf("unexpected argument %q\n%s", arg, usage)
		}
	}
	return opts, nil
}

func run(args []string) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	if args[0] == "version" || args[0] == "--version" {
		printVersion()
		return nil
	}
	if args[0] == "new" {
		opts, err := parseNewOptions(args[1:])
		if err != nil {
			return err
		}
		return scaffold(opts, os.Stderr)
	}
	opts, err := parseOptions(args[1:])
	if err != nil {
		return err
	}
	a, err := findApp(opts.dir)
	if err != nil {
		return err
	}
	switch args[0] {
	case "gen", "build", "dev", "export":
	default:
		return errors.New(usage)
	}
	if err := checkDope(a.Dir); err != nil {
		return err
	}
	if args[0] != "gen" {
		// Before dev starts serving, so a too-old Ard fails fast.
		if err := checkArd(ardBinary()); err != nil {
			return err
		}
	}
	switch args[0] {
	case "gen":
		count, err := generate(a, os.Stderr)
		if err != nil {
			return err
		}
		fmt.Printf("dope: %d procedures from %d modules -> gen/\n", count, len(a.RPCModules))
		return nil
	case "build":
		out := opts.out
		if out == "" {
			out = a.Package
		}
		out, err := filepath.Abs(out)
		if err != nil {
			return err
		}
		if err := build(a, out, opts.extra, os.Stderr); err != nil {
			return err
		}
		fmt.Printf("dope: built %s\n", out)
		return nil
	case "dev":
		return dev(a, opts.host, opts.port)
	case "export":
		out := opts.out
		if out == "" {
			out = "dist"
		}
		out, err := filepath.Abs(out)
		if err != nil {
			return err
		}
		return export(a, out, opts.routes)
	}
	return errors.New(usage)
}

// generate writes the RPC layer and returns the number of procedures. An
// app without rpc modules gets an empty one: register(app) serves a client
// with no procedures, so main.ard compiles before the first module and
// after the last one is removed.
//
// When the app has a frontend in web/, the client is also written to
// web/src/gen/, and web/dist/ gets a placeholder until it is bundled.
func generate(a *app, diag io.Writer) (int, error) {
	fe := findFrontend(a.Dir)
	m := &model{Package: a.Package}
	if len(a.RPCModules) > 0 {
		l, err := loadRPC(a, diag)
		if err != nil {
			return 0, err
		}
		if m, err = buildModel(a, l); err != nil {
			return 0, err
		}
	}
	js, dts, err := generateClient(m)
	if err != nil {
		return 0, err
	}
	glue := generateArd(a, m)
	if err := os.MkdirAll(filepath.Join(a.Dir, "gen", "client"), 0o755); err != nil {
		return 0, err
	}
	files := map[string]string{
		filepath.Join(a.Dir, "gen", "rpc.ard"):            glue,
		filepath.Join(a.Dir, "gen", "client", "rpc.js"):   js,
		filepath.Join(a.Dir, "gen", "client", "rpc.d.ts"): dts,
	}
	// Without rpc modules, a file of the app's own at one of these paths,
	// one without dope's banner, is left alone.
	keepOwn := len(a.RPCModules) == 0
	for path, content := range files {
		if keepOwn && isOwnFile(path) {
			continue
		}
		if err := writeIfChanged(path, content); err != nil {
			return 0, err
		}
	}
	if fe != nil {
		client := map[string]string{"rpc.js": js, "rpc.d.ts": dts}
		if keepOwn {
			for name := range client {
				if isOwnFile(filepath.Join(fe.dir, "src", "gen", name)) {
					delete(client, name)
				}
			}
		}
		if err := fe.prepare(client); err != nil {
			return 0, err
		}
	}
	return len(m.Procs), nil
}

// generatedBanner starts every file generate writes.
const generatedBanner = "// Code generated by `dope gen`. DO NOT EDIT.\n"

// isOwnFile reports whether a file exists without generate's banner.
func isOwnFile(path string) bool {
	content, err := os.ReadFile(path)
	return err == nil && !strings.HasPrefix(string(content), generatedBanner)
}

// writeIfChanged avoids touching generated files whose content is current,
// so file watchers and build caches see no spurious change.
func writeIfChanged(path, content string) error {
	if existing, err := os.ReadFile(path); err == nil && string(existing) == content {
		return nil
	}
	return os.WriteFile(path, []byte(content), 0o644)
}

// build generates the RPC layer, bundles the frontend in web/ if there is
// one, and compiles main.ard into one binary.
func build(a *app, out string, extra []string, diag io.Writer) error {
	return compile(a, out, extra, diag, true)
}

// compile is build, bundling web/ only when asked: under dope dev the
// bundler's dev server serves it instead.
func compile(a *app, out string, extra []string, diag io.Writer, bundle bool) error {
	// Re-checked on every build: under dope dev, ard.toml or a path
	// dependency's version.ard can change.
	if err := checkDope(a.Dir); err != nil {
		return err
	}
	if _, err := generate(a, diag); err != nil {
		return err
	}
	if fe := findFrontend(a.Dir); fe != nil && bundle {
		if err := fe.bundle(diag); err != nil {
			return err
		}
	}
	ard := ardBinary()
	cmd := exec.Command(ard, append([]string{"build", "main.ard", "--out", out}, extra...)...)
	cmd.Dir = a.Dir
	cmd.Stdout = diag
	cmd.Stderr = diag
	if err := cmd.Run(); err != nil {
		return diagnostics.AlreadyReported(fmt.Errorf("ard build: %w", err))
	}
	return nil
}
