package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/akonwi/ard/air"
	"github.com/akonwi/ard/checker"
	"github.com/akonwi/ard/diagnostics"
	"github.com/akonwi/ard/parse"
	toml "github.com/pelletier/go-toml/v2"
)

// app describes an Ard package that uses still.
type app struct {
	Dir     string
	Package string
	// RPC module paths (e.g. "todos/rpc/todos") in a stable order.
	RPCModules []string
}

func findApp(dir string) (*app, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(filepath.Join(abs, "ard.toml"))
	if err != nil {
		return nil, fmt.Errorf("%s is not an Ard package: %w", dir, err)
	}
	var manifest struct {
		Name string `toml:"name"`
	}
	if err := toml.Unmarshal(raw, &manifest); err != nil {
		return nil, fmt.Errorf("parse ard.toml: %w", err)
	}
	if manifest.Name == "" {
		return nil, fmt.Errorf("ard.toml has no name")
	}
	files, err := filepath.Glob(filepath.Join(abs, "rpc", "*.ard"))
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	a := &app{Dir: abs, Package: manifest.Name}
	for _, file := range files {
		if strings.HasSuffix(file, "_test.ard") {
			continue
		}
		stem := strings.TrimSuffix(filepath.Base(file), ".ard")
		a.RPCModules = append(a.RPCModules, manifest.Name+"/rpc/"+stem)
	}
	return a, nil
}

// loadRPC type-checks every rpc module through a synthetic entry program and
// lowers them to AIR, the compiler's typed, backend-neutral representation.
func loadRPC(a *app, diag io.Writer) (*air.Program, map[string]checker.Module, error) {
	var src strings.Builder
	for i, path := range a.RPCModules {
		fmt.Fprintf(&src, "use %s as still_rpc_%d\n", path, i)
	}
	src.WriteString("\nfn main() {}\n")

	entryPath := filepath.Join(a.Dir, ".still-entry.ard")
	parsed := parse.Parse([]byte(src.String()), entryPath)
	if len(parsed.Errors) > 0 {
		_ = diagnostics.RenderParseErrors(diag, entryPath, parsed.Errors)
		return nil, nil, fmt.Errorf("internal: synthetic entry did not parse")
	}

	resolver, err := checker.NewModuleResolverWithOptions(a.Dir, checker.BuildOptions{})
	if err != nil {
		return nil, nil, fmt.Errorf("initialize module resolver: %w", err)
	}
	if err := checker.VerifyDependencies(a.Dir); err != nil {
		return nil, nil, err
	}
	project := resolver.GetProjectInfo()
	goResolver := checker.NewGoPackagesResolver(project.RootPath, project.Go.BuildTags)
	goResolver.DependencyModuleRoots = checker.DependencyGoModuleRoots(project)
	goResolver.Platform = project.Platform

	c := checker.New(".still-entry.ard", parsed.Program, resolver, checker.CheckOptions{GoResolver: goResolver})
	c.Check()
	if c.HasErrors() {
		cwd, _ := os.Getwd()
		_ = diagnostics.RenderRelative(diag, c.Diagnostics(), project.RootPath, cwd)
		return nil, nil, diagnostics.AlreadyReported(fmt.Errorf("type errors"))
	}

	byPath := map[string]checker.Module{}
	for _, imported := range c.Module().Program().Imports {
		byPath[imported.Path()] = imported
	}
	roots := make([]checker.Module, 0, len(a.RPCModules))
	for _, path := range a.RPCModules {
		module, ok := byPath[path]
		if !ok {
			return nil, nil, fmt.Errorf("internal: rpc module %s was not loaded", path)
		}
		roots = append(roots, module)
	}
	// Lowering each rpc module as a root declares all of its public
	// functions, not only those some entry program happens to call.
	prog, err := air.LowerModulesWithOptions(roots, air.LowerOptions{})
	return prog, byPath, err
}
