package rpcargs

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"strconv"
	"strings"
	"sync"
)

// Error is a rejected argument value. Message is complete on its own, e.g.
// "todo.priority: expected Priority (0, 1 or 2), got 7"; Path locates the
// value ("todo.priority") and is empty when the problem is the whole body.
type Error struct {
	Path    string
	Message string
}

func (e *Error) Error() string { return e.Message }

// Rejected reports whether err is a problem with the input (an *Error)
// rather than with the generated schema.
func Rejected(err error) bool {
	var e *Error
	return errors.As(err, &e)
}

// Path returns the argument path of a Decode error, or "" if there is none.
func Path(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Path
	}
	return ""
}

// IsJSON reports whether a request's Content-Type header values are one
// application/json, in any case and with any parameters (e.g.
// "application/json; charset=utf-8"). No value, or several, is not JSON.
func IsJSON(contentType []string) bool {
	if len(contentType) != 1 {
		return false
	}
	mediaType, _, err := mime.ParseMediaType(contentType[0])
	return err == nil && mediaType == "application/json"
}

// Decode checks the JSON arguments in data against the parameters of
// procedure in schema (a JSON-encoded Schema), then decodes them into
// target. Empty data means no arguments. Every problem with the input is an
// *Error; a schema that does not parse or lacks procedure is reported as a
// plain error, since it means the generated code is out of date.
func Decode(data []byte, schema string, procedure string, target any) error {
	data, err := Check(data, schema, procedure)
	if err != nil {
		return err
	}
	// data no longer holds unknown keys, which encoding/json would
	// otherwise match to fields case-insensitively.
	if err := json.Unmarshal(data, target); err != nil {
		// Check accepts only what the generated argument struct can hold,
		// so this means the schema and the struct disagree.
		return fmt.Errorf("dope: decoding checked arguments: %w", err)
	}
	return nil
}

// Check is Decode without the decoding. It returns the arguments without
// unknown arguments and fields, which are dropped; empty data becomes "{}".
func Check(data []byte, schema string, procedure string) ([]byte, error) {
	s, err := parseSchema(schema)
	if err != nil {
		return nil, err
	}
	args, ok := s.Procedures[procedure]
	if !ok {
		return nil, fmt.Errorf("dope: rpc schema has no procedure %q; run `dope gen`", procedure)
	}
	if len(bytes.TrimSpace(data)) == 0 {
		data = []byte("{}")
	}
	return Validate(data, s, args)
}

var schemas sync.Map // schema JSON -> *Schema

func parseSchema(raw string) (*Schema, error) {
	if cached, ok := schemas.Load(raw); ok {
		return cached.(*Schema), nil
	}
	s := &Schema{}
	if err := json.Unmarshal([]byte(raw), s); err != nil {
		return nil, fmt.Errorf("dope: invalid rpc schema: %w", err)
	}
	schemas.Store(raw, s)
	return s, nil
}

// Validate reports the first problem with the JSON arguments in data for a
// procedure with the given parameters. If there is none, it returns the
// arguments without unknown arguments and struct fields.
func Validate(data []byte, s *Schema, args []Arg) ([]byte, error) {
	if !json.Valid(data) {
		var discard any
		err := json.Unmarshal(data, &discard)
		message := "malformed JSON"
		if err != nil {
			message += ": " + err.Error()
		}
		return nil, &Error{Message: message}
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	w := &walker{dec: dec, schema: s}
	if err := w.arguments(args); err != nil {
		return nil, err
	}
	return w.out.Bytes(), nil
}

// walker reads the token stream of valid JSON and writes back everything
// it doesn't skip.
type walker struct {
	dec    *json.Decoder
	schema *Schema

	out     bytes.Buffer
	pending []bool // per open container: no member written yet
	keyed   bool   // a key was just written, so no separator is due
}

// token reads and writes the next token. Object keys are read with key.
func (w *walker) token() json.Token {
	tok := w.read()
	switch tok {
	case json.Delim('{'), json.Delim('['):
		w.separate()
		w.out.WriteString(tok.(json.Delim).String())
		w.pending = append(w.pending, true)
	case json.Delim('}'), json.Delim(']'):
		w.pending = w.pending[:len(w.pending)-1]
		w.out.WriteString(tok.(json.Delim).String())
	default:
		w.separate()
		raw, _ := json.Marshal(tok) // strings, json.Number, bools, null
		w.out.Write(raw)
	}
	return tok
}

// key reads an object key without writing it; keep writes it.
func (w *walker) key() string { return w.read().(string) }

func (w *walker) keep(key string) {
	w.separate()
	raw, _ := json.Marshal(key)
	w.out.Write(raw)
	w.out.WriteByte(':')
	w.keyed = true
}

func (w *walker) separate() {
	if w.keyed {
		w.keyed = false
		return
	}
	if n := len(w.pending); n > 0 {
		if !w.pending[n-1] {
			w.out.WriteByte(',')
		}
		w.pending[n-1] = false
	}
}

func (w *walker) read() json.Token {
	tok, err := w.dec.Token()
	if err != nil && err != io.EOF {
		// The input was checked with json.Valid, so the token stream is
		// well formed.
		panic(fmt.Sprintf("rpcargs: token stream of valid JSON failed: %v", err))
	}
	return tok
}

// drop skips the value of an unknown key without writing it.
func (w *walker) drop() {
	if tok := w.read(); tok != json.Delim('{') && tok != json.Delim('[') {
		return
	}
	for depth := 1; depth > 0; {
		switch w.read() {
		case json.Delim('{'), json.Delim('['):
			depth++
		case json.Delim('}'), json.Delim(']'):
			depth--
		}
	}
}

func (w *walker) arguments(args []Arg) error {
	tok := w.token()
	if tok != json.Delim('{') {
		return &Error{Message: "expected an object of named arguments, got " + describe(tok, false)}
	}
	byName := make(map[string]int, len(args))
	for i, a := range args {
		byName[a.Name] = i
	}
	seen := make([]bool, len(args))
	for w.dec.More() {
		name := w.key()
		i, ok := byName[name]
		if !ok {
			// Unknown arguments are dropped, so clients and servers can
			// add and remove parameters independently.
			w.drop()
			continue
		}
		if seen[i] {
			return &Error{Path: name, Message: "duplicate argument: " + name}
		}
		seen[i] = true
		w.keep(name)
		tok := w.token()
		if tok == nil && args[i].Type.Kind != KindMaybe {
			return &Error{Path: name, Message: "missing argument: " + name}
		}
		if err := w.value(args[i].Type, name, tok); err != nil {
			return err
		}
	}
	w.token() // '}'
	for i, a := range args {
		if !seen[i] && a.Type.Kind != KindMaybe {
			return &Error{Path: a.Name, Message: "missing argument: " + a.Name}
		}
	}
	return nil
}

// value checks one value whose first token, tok, has been read.
func (w *walker) value(t Type, path string, tok json.Token) error {
	mismatch := func() error {
		return &Error{Path: path, Message: fmt.Sprintf("%s: expected %s, got %s", path, w.expected(t), describe(tok, w.numeric(t)))}
	}
	switch t.Kind {
	case KindMaybe:
		if tok == nil {
			return nil
		}
		return w.value(*t.Elem, path, tok)
	case KindAny:
		return w.any(path, tok)
	case KindInt, KindByte, KindFloat, KindInt8, KindInt16, KindInt32, KindInt64,
		KindUint, KindUint8, KindUint16, KindUint32, KindUint64, KindFloat32:
		n, ok := tok.(json.Number)
		if !ok {
			return mismatch()
		}
		width := numbers[t.Kind]
		var err error
		switch {
		case width.float:
			_, err = strconv.ParseFloat(string(n), width.bits)
		case width.unsigned:
			_, err = strconv.ParseUint(string(n), 10, width.bits)
		default:
			_, err = strconv.ParseInt(string(n), 10, width.bits)
		}
		if err != nil {
			return mismatch()
		}
		return nil
	case KindBool:
		if _, ok := tok.(bool); !ok {
			return mismatch()
		}
		return nil
	case KindStr:
		if _, ok := tok.(string); !ok {
			return mismatch()
		}
		return nil
	case KindBytes:
		s, ok := tok.(string)
		if !ok {
			return mismatch()
		}
		if _, err := base64.StdEncoding.DecodeString(s); err != nil {
			return &Error{Path: path, Message: path + ": expected [Byte] as a base64 string, got invalid base64"}
		}
		return nil
	case KindList:
		if tok != json.Delim('[') {
			return mismatch()
		}
		for i := 0; w.dec.More(); i++ {
			if err := w.value(*t.Elem, fmt.Sprintf("%s[%d]", path, i), w.token()); err != nil {
				return err
			}
		}
		w.token() // ']'
		return nil
	case KindMap:
		if tok != json.Delim('{') {
			return mismatch()
		}
		// Keys are compared as decoded: "1", "01" and "+1" are one Int key.
		seen := map[any]bool{}
		for w.dec.More() {
			key := w.key()
			keyPath := path + "[" + strconv.Quote(key) + "]"
			var decoded any = key
			if t.IntKeys {
				n, err := strconv.ParseInt(key, 10, 64)
				if err != nil {
					return &Error{Path: keyPath, Message: fmt.Sprintf("%s: expected an Int key, got %s", path, strconv.Quote(key))}
				}
				decoded = n
				keyPath = path + "[" + strconv.FormatInt(n, 10) + "]"
			}
			if seen[decoded] {
				return &Error{Path: keyPath, Message: keyPath + ": duplicate key"}
			}
			seen[decoded] = true
			w.keep(key)
			if err := w.value(*t.Elem, keyPath, w.token()); err != nil {
				return err
			}
		}
		w.token() // '}'
		return nil
	case KindRef:
		named := w.schema.Types[t.Ref]
		if named.Enum {
			n, ok := tok.(json.Number)
			if !ok {
				return mismatch()
			}
			v, err := strconv.ParseInt(string(n), 10, 64)
			if err != nil {
				return mismatch()
			}
			if named.Open {
				return nil
			}
			for _, allowed := range named.Values {
				if int64(allowed) == v {
					return nil
				}
			}
			return mismatch()
		}
		if tok != json.Delim('{') {
			return mismatch()
		}
		return w.object(named, path)
	}
	return fmt.Errorf("dope: rpc schema has unknown type kind %q", t.Kind)
}

func (w *walker) object(named Named, path string) error {
	byName := make(map[string]int, len(named.Fields))
	for i, f := range named.Fields {
		byName[f.JSON] = i
	}
	seen := make([]bool, len(named.Fields))
	for w.dec.More() {
		key := w.key()
		fieldPath := member(path, key)
		i, ok := byName[key]
		if !ok {
			// Dropped, like unknown arguments.
			w.drop()
			continue
		}
		if seen[i] {
			return &Error{Path: fieldPath, Message: fieldPath + ": duplicate field"}
		}
		seen[i] = true
		w.keep(key)
		if err := w.value(named.Fields[i].Type, fieldPath, w.token()); err != nil {
			return err
		}
	}
	w.token() // '}'
	for i, f := range named.Fields {
		if !seen[i] && f.Type.Kind != KindMaybe {
			fieldPath := member(path, f.JSON)
			return &Error{Path: fieldPath, Message: fieldPath + ": missing field"}
		}
	}
	return nil
}

// any checks a value of type Any: anything goes, except what
// encoding/json can't put in an `any` (numbers beyond Float64) and
// duplicate object keys.
func (w *walker) any(path string, tok json.Token) error {
	switch tok {
	case json.Delim('['):
		for i := 0; w.dec.More(); i++ {
			if err := w.any(fmt.Sprintf("%s[%d]", path, i), w.token()); err != nil {
				return err
			}
		}
		w.token() // ']'
		return nil
	case json.Delim('{'):
		seen := map[string]bool{}
		for w.dec.More() {
			key := w.key()
			keyPath := path + "[" + strconv.Quote(key) + "]"
			if seen[key] {
				return &Error{Path: keyPath, Message: keyPath + ": duplicate key"}
			}
			seen[key] = true
			w.keep(key)
			if err := w.any(keyPath, w.token()); err != nil {
				return err
			}
		}
		w.token() // '}'
		return nil
	}
	if n, ok := tok.(json.Number); ok {
		if _, err := strconv.ParseFloat(string(n), 64); err != nil {
			return &Error{Path: path, Message: fmt.Sprintf("%s: number out of range, got %s", path, describe(tok, true))}
		}
	}
	return nil
}

// numbers gives each numeric kind's Ard name and what its Go type holds.
// Int and Uint are Go's int and uint, checked as 64-bit like they are on
// 64-bit platforms.
var numbers = map[string]struct {
	name     string
	bits     int
	unsigned bool
	float    bool
}{
	KindInt:     {name: "Int", bits: 64},
	KindInt8:    {name: "Int8", bits: 8},
	KindInt16:   {name: "Int16", bits: 16},
	KindInt32:   {name: "Int32", bits: 32},
	KindInt64:   {name: "Int64", bits: 64},
	KindUint:    {name: "Uint", bits: 64, unsigned: true},
	KindByte:    {name: "Byte", bits: 8, unsigned: true},
	KindUint8:   {name: "Uint8", bits: 8, unsigned: true},
	KindUint16:  {name: "Uint16", bits: 16, unsigned: true},
	KindUint32:  {name: "Uint32", bits: 32, unsigned: true},
	KindUint64:  {name: "Uint64", bits: 64, unsigned: true},
	KindFloat:   {name: "Float64", bits: 64, float: true},
	KindFloat32: {name: "Float32", bits: 32, float: true},
}

func member(path, key string) string {
	for i, r := range key {
		if !(r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || i > 0 && r >= '0' && r <= '9') {
			return path + "[" + strconv.Quote(key) + "]"
		}
	}
	if key == "" {
		return path + `[""]`
	}
	return path + "." + key
}

// numeric reports whether a mismatch for t should show a number's value
// rather than just "number": the value is then what is wrong.
func (w *walker) numeric(t Type) bool {
	if _, ok := numbers[t.Kind]; ok {
		return true
	}
	switch t.Kind {
	case KindRef:
		return w.schema.Types[t.Ref].Enum
	}
	return false
}

// expected names t for a message, listing an enum's values.
func (w *walker) expected(t Type) string {
	if t.Kind == KindRef {
		named := w.schema.Types[t.Ref]
		if named.Enum && !named.Open && len(named.Values) > 0 {
			values := make([]string, len(named.Values))
			for i, v := range named.Values {
				values[i] = strconv.Itoa(v)
			}
			return named.Name + " (" + list(values, "or") + ")"
		}
	}
	return w.typeName(t)
}

// typeName renders t in Ard syntax.
func (w *walker) typeName(t Type) string {
	if number, ok := numbers[t.Kind]; ok {
		return number.name
	}
	switch t.Kind {
	case KindBool:
		return "Bool"
	case KindStr:
		return "Str"
	case KindBytes:
		return "[Byte]"
	case KindAny:
		return "Any"
	case KindList:
		return "[" + w.typeName(*t.Elem) + "]"
	case KindMap:
		key := "Str"
		if t.IntKeys {
			key = "Int"
		}
		return "[" + key + ": " + w.typeName(*t.Elem) + "]"
	case KindMaybe:
		return w.typeName(*t.Elem) + "?"
	case KindRef:
		return w.schema.Types[t.Ref].Name
	}
	return t.Kind
}

// describe names the JSON value starting with tok.
func describe(tok json.Token, showNumber bool) string {
	switch v := tok.(type) {
	case nil:
		return "null"
	case bool:
		return "boolean"
	case string:
		return "string"
	case json.Number:
		if showNumber && len(v) <= 32 {
			return string(v)
		}
		return "number"
	case json.Delim:
		if v == '[' {
			return "array"
		}
		return "object"
	}
	return fmt.Sprintf("%v", tok)
}

// list joins items as "a, b or c".
func list(items []string, conjunction string) string {
	if len(items) == 1 {
		return items[0]
	}
	return strings.Join(items[:len(items)-1], ", ") + " " + conjunction + " " + items[len(items)-1]
}
