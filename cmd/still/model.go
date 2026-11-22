package main

import (
	"fmt"
	"strings"

	"github.com/akonwi/ard/air"
	"github.com/akonwi/ard/checker"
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
	Prog  *air.Program
	Procs []procedure
}

func (m *model) T(id air.TypeID) air.TypeInfo { return m.Prog.Types[id-1] }

func (m *model) isVoid(id air.TypeID) bool {
	return id == air.NoType || m.T(id).Kind == air.TypeVoid
}

func buildModel(a *app, prog *air.Program, modules map[string]checker.Module) (*model, error) {
	m := &model{Prog: prog}
	var problems []string
	for _, path := range a.RPCModules {
		group := path[strings.LastIndex(path, "/")+1:]
		for _, mod := range prog.Modules {
			if mod.Path != path {
				continue
			}
			for _, fid := range mod.Functions {
				fn := prog.Functions[fid]
				if fn.Private || fn.Receiver != air.NoType || fn.IsTest || fn.Name == "main" {
					continue
				}
				// AIR also lists closures; only public top-level declarations
				// in the checker's symbol table are procedures.
				def, ok := modules[path].Get(fn.Name).Type.(*checker.FunctionDef)
				if !ok || def.Receiver != "" || def.LocalNamed {
					continue
				}
				proc := procedure{Module: path, Group: group, Name: fn.Name, Return: fn.Signature.Return}
				where := fmt.Sprintf("%s::%s", path, fn.Name)
				for _, p := range fn.Signature.Params {
					prm := param{Name: p.Name, Type: p.Type, Kind: m.injectedKind(p.Type)}
					if prm.Kind == paramWire {
						if err := m.checkWire(p.Type, true); err != nil {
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

// still/live, as the root package or lowered as a dependency.
func isLiveModule(path string) bool {
	return path == "still/live" || strings.HasPrefix(path, "_pkg_") && strings.HasSuffix(path, "/live")
}

// watchElem reports T when id is still's live::Watch<T>.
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

func isDependencyModule(path string) bool { return strings.HasPrefix(path, "_pkg_") }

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
		if input && isDependencyModule(t.ModulePath) {
			return fmt.Errorf("parameter types from dependencies (%s) are not supported yet", t.Name)
		}
		if t.Generic != air.NoType || len(t.TypeParams) > 0 {
			return fmt.Errorf("generic struct %s is not supported yet", t.Name)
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
		if input {
			return fmt.Errorf("union %s cannot be decoded; Ard unions are encode-only", t.Name)
		}
		for _, member := range t.Members {
			if err := m.checkWireSeen(member.Type, input, seen); err != nil {
				return err
			}
		}
		return nil
	case air.TypeAny:
		return nil
	default:
		return fmt.Errorf("type %q cannot be sent as JSON", t.Name)
	}
}

// namedTypes returns every struct, enum, and union reachable from the
// procedures' wire types, in first-seen order.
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
			out = append(out, id)
			for _, f := range t.Fields {
				if !f.JSON.Skip {
					visit(f.Type)
				}
			}
		case air.TypeEnum:
			out = append(out, id)
		case air.TypeUnion:
			out = append(out, id)
			for _, member := range t.Members {
				visit(member.Type)
			}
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
