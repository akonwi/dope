// Package rpcargs validates RPC arguments against the Ard types of the
// procedures they are sent to, before they are decoded.
//
// encoding/json alone is too lenient for RPC input: it zero-fills missing
// and null fields, accepts any integer for an enum, keeps the last of
// duplicate keys, and reports problems in terms of Go types. Like
// encoding/json, Decode drops unknown arguments and fields, so clients and
// servers can change APIs gradually. `dope gen` describes
// every procedure's parameters as a Schema; Decode checks a request body
// against it and reports the first problem with the path of the offending
// value and its expected Ard type, then decodes the body as before.
package rpcargs

// Schema describes the wire parameters of every procedure in an app.
// `dope gen` emits it as JSON into gen/rpc.ard.
type Schema struct {
	// Procedures maps a route ("todos.add") to its parameters, in order.
	Procedures map[string][]Arg `json:"procedures"`
	// Types maps a Ref to the struct or enum it names.
	Types map[string]Named `json:"types,omitempty"`
}

// Arg is one wire parameter. A Maybe-typed parameter is optional.
type Arg struct {
	Name string `json:"name"`
	Type Type   `json:"type"`
}

// Kinds of Type.
const (
	KindInt   = "int"
	KindFloat = "float"
	KindBool  = "bool"
	KindStr   = "str"
	KindByte  = "byte"
	// Fixed-width numbers, which Ard has for Go interop. Each must fit its
	// width; integer kinds take only integers.
	KindInt8    = "int8"
	KindInt16   = "int16"
	KindInt32   = "int32"
	KindInt64   = "int64"
	KindUint    = "uint"
	KindUint8   = "uint8"
	KindUint16  = "uint16"
	KindUint32  = "uint32"
	KindUint64  = "uint64"
	KindFloat32 = "float32"
	KindBytes   = "bytes" // [Byte]: a base64 string, as encoding/json sends []byte
	KindAny     = "any"
	KindList    = "list"
	KindMap     = "map"
	KindMaybe   = "maybe"
	KindRef     = "ref" // a struct or enum in Schema.Types
)

// Type is an Ard type expression.
type Type struct {
	Kind string `json:"k"`
	// Elem is the element of a list, the value of a map, or the payload of
	// a Maybe.
	Elem *Type `json:"elem,omitempty"`
	// IntKeys marks a map keyed by Int (JSON object keys are always strings).
	IntKeys bool `json:"int_keys,omitempty"`
	// Ref keys Schema.Types for KindRef.
	Ref string `json:"ref,omitempty"`
}

// Named is a struct or an enum.
type Named struct {
	// Name is the Ard name shown in messages, e.g. "Priority".
	Name string `json:"name"`
	// Struct fields in declaration order (fields skipped by #json(skip)
	// are left out). Nil for enums.
	Fields []Field `json:"fields,omitempty"`
	// Enum discriminants in declaration order. Nil for structs.
	Values []int `json:"values,omitempty"`
	Enum   bool  `json:"enum,omitempty"`
	// Open enums (foreign Go enums) accept any integer.
	Open bool `json:"open,omitempty"`
}

// Field is a struct field by its JSON name. A Maybe-typed field is optional.
type Field struct {
	JSON string `json:"json"`
	Type Type   `json:"type"`
}
