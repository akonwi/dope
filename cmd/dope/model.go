package main

import (
	"fmt"
	"strings"

	"github.com/akonwi/ard/compiler/air"
	"github.com/akonwi/ard/compiler/checker"
	"github.com/akonwi/dope/ffi/rpcargs"
)

// A procedure is one public function in an rpc module.
type procedure struct {
	Module string // module path, e.g. "todos/rpc/todos"
	Group  string // client namespace, e.g. "todos"
	Name   string
	Params []param
	Return air.TypeID
	// Watch is T when the procedure returns live::Watch<T>: a subscription
	// rather than a one-shot call. NoType otherwise.
	Watch air.TypeID
}

func (p procedure) IsWatch() bool { return p.Watch != air.NoType }

type paramKind int

const (
	paramWire     paramKind = iota // decoded from the request JSON
	paramRequest                   // dram::Request, injected
	paramResponse                  // &mut dram::Response, injected
)

type param struct {
	Name string
	Type air.TypeID
	Kind paramKind
}

func (p procedure) Route() string { return p.Group + "." + p.Name }

func (p procedure) WireParams() []param {
	var out []param
	for _, prm := range p.Params {
		if prm.Kind == paramWire {
			out = append(out, prm)
		}
	}
	return out
}

type model struct {
	Prog    *air.Program
	Procs   []procedure
	Project *checker.ProjectInfo
	// Package is the app's package name, which its module paths start with.
	Package string
}

// importPath is the path gen/rpc.ard imports a module by: dependency
// modules are lowered under "_pkg_<hash>/" and imported through the alias
// the app's ard.toml gives their package. False for modules of packages
// the app does not declare (transitive dependencies).
func (m *model) importPath(module string) (string, bool) {
	return m.Project.ImportPath(module)
}

func (m *model) T(id air.TypeID) air.TypeInfo { return m.Prog.Types[id-1] }

func (m *model) isVoid(id air.TypeID) bool {
	return id == air.NoType || m.T(id).Kind == air.TypeVoid
}

func buildModel(a *app, l *loaded) (*model, error) {
	prog := l.Prog
	m := &model{Prog: prog, Project: l.Project, Package: a.Package}
	var problems []string
	for _, path := range a.RPCModules {
		group := path[strings.LastIndex(path, "/")+1:]
		for _, mod := range prog.Modules {
			if mod.Path != path {
				continue
			}
			for _, fid := range mod.Functions {
				fn := prog.Functions[fid]
				if !isProcedure(fn) {
					continue
				}
				proc := procedure{Module: path, Group: group, Name: fn.Name, Return: fn.Signature.Return}
				where := fmt.Sprintf("%s::%s", path, fn.Name)
				for _, p := range fn.Signature.Params {
					prm := param{Name: p.Name, Type: p.Type, Kind: m.injectedKind(p.Type)}
					if prm.Kind == paramWire {
						err := m.checkWire(p.Type, true)
						if err == nil {
							err = m.checkNameable(p.Type)
						}
						if err != nil {
							problems = append(problems, fmt.Sprintf("%s: parameter %s: %v", where, p.Name, err))
						}
					}
					proc.Params = append(proc.Params, prm)
				}
				if elem, ok := m.watchElem(fn.Signature.Return); ok {
					proc.Watch = elem
					if err := m.checkWire(elem, false); err != nil {
						problems = append(problems, fmt.Sprintf("%s: watched type: %v", where, err))
					}
				} else if err := m.checkReturn(fn.Signature.Return); err != nil {
					problems = append(problems, fmt.Sprintf("%s: return type: %v", where, err))
				}
				m.Procs = append(m.Procs, proc)
			}
		}
	}
	if len(problems) > 0 {
		return nil, fmt.Errorf("unsupported rpc signatures:\n  %s", strings.Join(problems, "\n  "))
	}
	return m, nil
}

// isProcedure reports whether an rpc module function is a procedure: a public
// top-level fn declaration. Module.Functions also holds methods and the
// closures and nested functions lowering lifts out of bodies; Kind tells
// those apart. Static functions are FunctionDeclared too, and AIR has no
// field for them: only their "Type::name" form, which a plain fn name can't
// take.
func isProcedure(fn air.Function) bool {
	return fn.Kind == air.FunctionDeclared && !fn.Private && !fn.IsTest &&
		fn.Name != "main" && !strings.Contains(fn.Name, "::")
}

func (m *model) injectedKind(id air.TypeID) paramKind {
	t := m.T(id)
	if t.Kind == air.TypeStruct && isDramModule(t.ModulePath) && t.Name == "Request" {
		return paramRequest
	}
	if t.Kind == air.TypeReference {
		inner := m.T(t.Elem)
		if inner.Kind == air.TypeStruct && isDramModule(inner.ModulePath) && inner.Name == "Response" {
			return paramResponse
		}
	}
	return paramWire
}

// Dependency modules are lowered under an internal "_pkg_<hash>/" prefix.
func isDramModule(path string) bool {
	return path == "dram" || strings.HasPrefix(path, "_pkg_") && strings.HasSuffix(path, "/dram")
}

// dope/live, as the root package or lowered as a dependency.
func isLiveModule(path string) bool {
	return path == "dope/live" || strings.HasPrefix(path, "_pkg_") && strings.HasSuffix(path, "/live")
}

// watchElem reports T when id is dope's live::Watch<T>.
func (m *model) watchElem(id air.TypeID) (air.TypeID, bool) {
	if m.isVoid(id) {
		return air.NoType, false
	}
	t := m.T(id)
	if t.Kind != air.TypeStruct || t.Generic == air.NoType || len(t.GenericArgs) != 1 || !isLiveModule(t.ModulePath) {
		return air.NoType, false
	}
	if m.T(t.Generic).Name != "Watch" {
		return air.NoType, false
	}
	return t.GenericArgs[0], true
}

// jsonKey is a struct field's name on the wire.
func jsonKey(f air.FieldInfo) string {
	if f.JSON.HasName {
		return f.JSON.Name
	}
	return f.Name
}

// displayModule names a module for people: the path the app imports it by,
// or for a module of a package the app can't import, its path within that
// package.
func (m *model) displayModule(module string) string {
	if path, ok := m.importPath(module); ok {
		return path
	}
	_, rest, _ := strings.Cut(module, "/")
	return rest
}

// namespace is the TypeScript namespace for a module's wire types: its path
// within the app without a leading rpc/ (rpc/todos.ard and todos.ard are
// both Todos, models/views.ard is ModelsViews), a dependency's path as the
// app imports it (geometry/units is GeometryUnits), or for a package the
// app can't import, the module's path within that package.
func (m *model) namespace(module string) string {
	path := m.displayModule(module)
	if rest, ok := strings.CutPrefix(path, m.Package+"/"); ok && !strings.HasPrefix(module, "_pkg_") {
		path = strings.TrimPrefix(rest, "rpc/")
	}
	return pascal(strings.ReplaceAll(path, "/", "_"))
}

// checkNameable reports whether gen/rpc.ard can spell a parameter's type
// in its argument struct: every named type in the expression (not those
// only reached through struct fields) must be importable, and a type from a
// package the app doesn't depend on directly is not.
func (m *model) checkNameable(id air.TypeID) error {
	t := m.T(id)
	switch t.Kind {
	case air.TypeList, air.TypeMaybe:
		return m.checkNameable(t.Elem)
	case air.TypeMap:
		return m.checkNameable(t.Value)
	case air.TypeStruct, air.TypeEnum:
		if _, ok := m.importPath(t.ModulePath); !ok {
			return fmt.Errorf("%s comes from a package the app does not depend on directly; add that package to ard.toml to use %s in a parameter type", t.Name, t.Name)
		}
		for _, arg := range t.GenericArgs {
			if err := m.checkNameable(arg); err != nil {
				return err
			}
		}
	}
	return nil
}

func (m *model) checkReturn(id air.TypeID) error {
	if m.isVoid(id) {
		return nil
	}
	t := m.T(id)
	if t.Kind == air.TypeResult {
		if !m.isVoid(t.Value) {
			if err := m.checkWire(t.Value, false); err != nil {
				return err
			}
		}
		if m.isVoid(t.Error) {
			return fmt.Errorf("Void error types are not supported")
		}
		return m.checkWire(t.Error, false)
	}
	return m.checkWire(id, false)
}

// checkWire reports whether a type survives a JSON round trip in the given
// direction. input=true means the server must decode it.
func (m *model) checkWire(id air.TypeID, input bool) error {
	return m.checkWireSeen(id, input, map[air.TypeID]bool{})
}

func (m *model) checkWireSeen(id air.TypeID, input bool, seen map[air.TypeID]bool) error {
	if seen[id] {
		return nil
	}
	seen[id] = true
	t := m.T(id)
	switch t.Kind {
	case air.TypeInt, air.TypeFloat64, air.TypeBool, air.TypeStr, air.TypeByte:
		return nil
	case air.TypeScalar:
		if _, ok := scalarKinds[t.Name]; !ok {
			return fmt.Errorf("type %q cannot be sent as JSON", t.Name)
		}
		return nil
	case air.TypeList:
		return m.checkWireSeen(t.Elem, input, seen)
	case air.TypeMaybe:
		return m.checkWireSeen(t.Elem, input, seen)
	case air.TypeMap:
		if k := m.T(t.Key).Kind; k != air.TypeStr && k != air.TypeInt {
			return fmt.Errorf("map keys must be Str or Int")
		}
		return m.checkWireSeen(t.Value, input, seen)
	case air.TypeStruct:
		if t.Generic == air.NoType && len(t.TypeParams) > 0 {
			return fmt.Errorf("generic struct %s needs concrete type arguments", t.Name)
		}
		if t.Private {
			return fmt.Errorf("private struct %s cannot cross the wire", t.Name)
		}
		for _, f := range t.Fields {
			if f.JSON.Skip {
				continue
			}
			if err := m.checkWireSeen(f.Type, input, seen); err != nil {
				return fmt.Errorf("%s.%s: %w", t.Name, f.Name, err)
			}
		}
		return nil
	case air.TypeEnum:
		if t.Private {
			return fmt.Errorf("private enum %s cannot cross the wire", t.Name)
		}
		return nil
	case air.TypeUnion:
		// Unions are left out on purpose: a struct with a kind field
		// says the same thing more plainly on the wire and in TypeScript.
		return fmt.Errorf("union %s cannot cross the wire; use a struct with a kind field (an enum) instead", t.Name)
	case air.TypeAny:
		return nil
	default:
		return fmt.Errorf("type %q cannot be sent as JSON", t.Name)
	}
}

// scalarKinds maps the fixed-width numbers Ard has for Go interop (AIR's
// scalar types) to their kinds in the rpc schema. They cross the wire as
// JSON numbers, like Int and Float64. Uintptr, a Go pointer as an integer,
// does not.
var scalarKinds = map[string]string{
	"Int8":    rpcargs.KindInt8,
	"Int16":   rpcargs.KindInt16,
	"Int32":   rpcargs.KindInt32,
	"Int64":   rpcargs.KindInt64,
	"Uint":    rpcargs.KindUint,
	"Uint8":   rpcargs.KindUint8,
	"Uint16":  rpcargs.KindUint16,
	"Uint32":  rpcargs.KindUint32,
	"Uint64":  rpcargs.KindUint64,
	"Float32": rpcargs.KindFloat32,
}

// isBytes reports whether a list holds bytes, which Go's encoding/json
// sends as one base64 string: [Byte], or [Uint8], the same Go type.
func (m *model) isBytes(list air.TypeInfo) bool {
	elem := m.T(list.Elem)
	return elem.Kind == air.TypeByte || elem.Kind == air.TypeScalar && elem.Name == "Uint8"
}

// namedTypes returns every struct and enum reachable from the
// procedures' wire types, in first-seen order. Generic structs are listed
// by their definitions rather than their instances.
func (m *model) namedTypes() []air.TypeID {
	var out []air.TypeID
	seen := map[air.TypeID]bool{}
	var visit func(air.TypeID)
	visit = func(id air.TypeID) {
		if id == air.NoType || seen[id] {
			return
		}
		seen[id] = true
		t := m.T(id)
		switch t.Kind {
		case air.TypeList, air.TypeMaybe:
			visit(t.Elem)
		case air.TypeMap:
			visit(t.Value)
		case air.TypeResult:
			visit(t.Value)
			visit(t.Error)
		case air.TypeStruct:
			if t.Generic != air.NoType {
				// An instance (Page<Todo>) is declared once, generically,
				// by its definition (Page<T>).
				if !seen[t.Generic] {
					seen[t.Generic] = true
					out = append(out, t.Generic)
				}
				for _, arg := range t.GenericArgs {
					visit(arg)
				}
			} else {
				out = append(out, id)
			}
			for _, f := range t.Fields {
				if !f.JSON.Skip {
					visit(f.Type)
				}
			}
		case air.TypeEnum:
			out = append(out, id)
		}
	}
	for _, p := range m.Procs {
		for _, prm := range p.WireParams() {
			visit(prm.Type)
		}
		if p.IsWatch() {
			visit(p.Watch)
		} else {
			visit(p.Return)
		}
	}
	return out
}
