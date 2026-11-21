// Command still generates the typed RPC layer for an Ard web app.
//
//	still gen [app-dir]
//
// Every public function in the app's rpc/*.ard modules becomes a POST
// endpoint at /_rpc/<module>.<function>. Generation writes:
//
//	gen/rpc.ard          Ard glue: decoding, dispatch, and client serving
//	gen/client/rpc.js    browser ES module client
//	gen/client/rpc.d.ts  its TypeScript types
package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/akonwi/ard/diagnostics"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		if !diagnostics.IsAlreadyReported(err) {
			fmt.Fprintln(os.Stderr, "still:", err)
		}
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 || args[0] != "gen" {
		return errors.New("usage: still gen [app-dir]")
	}
	dir := "."
	if len(args) > 1 {
		dir = args[1]
	}
	a, err := findApp(dir)
	if err != nil {
		return err
	}
	if len(a.RPCModules) == 0 {
		return fmt.Errorf("no rpc modules found in %s", filepath.Join(a.Dir, "rpc"))
	}
	prog, modules, err := loadRPC(a)
	if err != nil {
		return err
	}
	m, err := buildModel(a, prog, modules)
	if err != nil {
		return err
	}
	js, dts, err := generateClient(m)
	if err != nil {
		return err
	}
	glue := generateArd(a, m)

	if err := os.MkdirAll(filepath.Join(a.Dir, "gen", "client"), 0o755); err != nil {
		return err
	}
	files := map[string]string{
		filepath.Join(a.Dir, "gen", "rpc.ard"):            glue,
		filepath.Join(a.Dir, "gen", "client", "rpc.js"):   js,
		filepath.Join(a.Dir, "gen", "client", "rpc.d.ts"): dts,
	}
	for path, content := range files {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			return err
		}
	}
	fmt.Printf("still: %d procedures from %d modules -> gen/\n", len(m.Procs), len(a.RPCModules))
	return nil
}
