package main

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/akonwi/ard/compiler/air"
	"github.com/akonwi/dope/ffi/rpcargs"
)

// buildSchema describes every procedure's wire parameters for
// dope::decode_args, which checks requests against it before decoding.
func buildSchema(m *model) rpcargs.Schema {
	s := rpcargs.Schema{Procedures: map[string][]rpcargs.Arg{}, Types: map[string]rpcargs.Named{}}
	for _, p := range m.Procs {
		args := []rpcargs.Arg{}
		for _, prm := range p.WireParams() {
			args = append(args, rpcargs.Arg{Name: prm.Name, Type: schemaType(m, &s, prm.Type)})
		}
		s.Procedures[p.Route()] = args

	}
	if len(s.Types) == 0 {
		s.Types = nil
	}
	return s
}

func schemaJSON(m *model) string {
	var out strings.Builder
	enc := json.NewEncoder(&out)
	// Keep Page<Todo> readable in gen/rpc.ard.
	enc.SetEscapeHTML(false)
	if err := enc.Encode(buildSchema(m)); err != nil {
		panic(fmt.Sprintf("dope: encoding rpc schema: %v", err))
	}
	return strings.TrimSuffix(out.String(), "\n")
}

// schemaType mirrors model.checkWire for inputs, which has already rejected
// every kind not handled here.
func schemaType(m *model, s *rpcargs.Schema, id air.TypeID) rpcargs.Type {
	t := m.T(id)
	switch t.Kind {
	case air.TypeInt:
		return rpcargs.Type{Kind: rpcargs.KindInt}
	case air.TypeFloat64:
		return rpcargs.Type{Kind: rpcargs.KindFloat}
	case air.TypeBool:
		return rpcargs.Type{Kind: rpcargs.KindBool}
	case air.TypeStr:
		return rpcargs.Type{Kind: rpcargs.KindStr}
	case air.TypeByte:
		return rpcargs.Type{Kind: rpcargs.KindByte}
	case air.TypeScalar:
		return rpcargs.Type{Kind: scalarKinds[t.Name]}
	case air.TypeAny:
		return rpcargs.Type{Kind: rpcargs.KindAny}
	case air.TypeList:
		if m.isBytes(t) {
			return rpcargs.Type{Kind: rpcargs.KindBytes}
		}
		elem := schemaType(m, s, t.Elem)
		return rpcargs.Type{Kind: rpcargs.KindList, Elem: &elem}
	case air.TypeMap:
		elem := schemaType(m, s, t.Value)
		return rpcargs.Type{Kind: rpcargs.KindMap, Elem: &elem, IntKeys: m.T(t.Key).Kind == air.TypeInt}
	case air.TypeMaybe:
		elem := schemaType(m, s, t.Elem)
		return rpcargs.Type{Kind: rpcargs.KindMaybe, Elem: &elem}
	case air.TypeEnum:
		ref := typeKey(m, id)
		if _, ok := s.Types[ref]; !ok {
			named := rpcargs.Named{Name: t.Name, Enum: true, Open: t.EnumOpen}
			for _, v := range t.Variants {
				named.Values = append(named.Values, v.Discriminant)
			}
			s.Types[ref] = named
		}
		return rpcargs.Type{Kind: rpcargs.KindRef, Ref: ref}
	case air.TypeStruct:
		ref := typeKey(m, id)
		if _, ok := s.Types[ref]; !ok {
			// Register before visiting fields so recursive structs terminate.
			s.Types[ref] = rpcargs.Named{Name: t.Name}
			named := rpcargs.Named{Name: t.Name, Fields: []rpcargs.Field{}}
			for _, f := range t.Fields {
				if f.JSON.Skip {
					continue
				}
				named.Fields = append(named.Fields, rpcargs.Field{JSON: jsonKey(f), Type: schemaType(m, s, f.Type)})
			}
			s.Types[ref] = named
		}
		return rpcargs.Type{Kind: rpcargs.KindRef, Ref: ref}
	}
	panic(fmt.Sprintf("dope: no rpc schema for type kind %d", t.Kind))
}

// typeKey identifies a type in Schema.Types: its module path and name, with
// a generic struct's type arguments spelled out the same way, e.g.
// "shop/rpc/orders::Page<shop/rpc/orders::Line>".
func typeKey(m *model, id air.TypeID) string {
	t := m.T(id)
	switch t.Kind {
	case air.TypeList:
		return "[" + typeKey(m, t.Elem) + "]"
	case air.TypeMap:
		return "[" + typeKey(m, t.Key) + ": " + typeKey(m, t.Value) + "]"
	case air.TypeMaybe:
		return typeKey(m, t.Elem) + "?"
	case air.TypeStruct, air.TypeEnum:
		if t.Generic != air.NoType {
			args := make([]string, len(t.GenericArgs))
			for i, arg := range t.GenericArgs {
				args[i] = typeKey(m, arg)
			}
			return t.ModulePath + "::" + m.T(t.Generic).Name + "<" + strings.Join(args, ", ") + ">"
		}
		return t.ModulePath + "::" + t.Name
	}
	return t.Name
}
