// Package pyjson reads and writes JSON the way Python's json module does, so generated files stay
// byte-identical to what the Python generators produced: insertion-ordered objects, ensure_ascii
// escaping, and Python's separators and indentation.
package pyjson

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"unicode/utf8"
)

// Object is a JSON object that keeps its key order, like a Python dict.
type Object struct {
	keys   []string
	values map[string]any
}

func NewObject() *Object { return &Object{values: map[string]any{}} }

// Set adds or updates key. Like a Python dict, an existing key keeps its position.
func (o *Object) Set(key string, v any) *Object {
	if _, ok := o.values[key]; !ok {
		o.keys = append(o.keys, key)
	}
	o.values[key] = v
	return o
}

func (o *Object) Get(key string) (any, bool) { v, ok := o.values[key]; return v, ok }
func (o *Object) Keys() []string             { return o.keys }
func (o *Object) Len() int                   { return len(o.keys) }

// Delete removes key, like `del d[key]`.
func (o *Object) Delete(key string) {
	if _, ok := o.values[key]; !ok {
		return
	}
	delete(o.values, key)
	for i, k := range o.keys {
		if k == key {
			o.keys = append(o.keys[:i], o.keys[i+1:]...)
			break
		}
	}
}

// Options mirror json.dumps arguments.
type Options struct {
	// EnsureASCII escapes non-ASCII characters (Python's default).
	EnsureASCII bool
	// Indent > 0 pretty-prints with that many spaces and ", "/": " separators become ","/": ".
	// 0 with Compact false gives Python's default ", " and ": " separators.
	Indent int
	// Compact uses separators=(",", ":").
	Compact bool
	// SortKeys sorts the keys of every object.
	SortKeys bool
}

// Marshal encodes v, which may hold nil, bool, int, string, []any, []string, *Object and
// map[string]any (encoded in sorted key order, as Go has no insertion order for maps).
func Marshal(v any, opts Options) ([]byte, error) {
	var b bytes.Buffer
	if err := encode(&b, v, opts, 0); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func encode(b *bytes.Buffer, v any, opts Options, depth int) error {
	switch v := v.(type) {
	case nil:
		b.WriteString("null")
	case bool:
		b.WriteString(strconv.FormatBool(v))
	case int:
		b.WriteString(strconv.Itoa(v))
	case string:
		writeString(b, v, opts.EnsureASCII)
	case []string:
		items := make([]any, len(v))
		for i, s := range v {
			items[i] = s
		}
		return encode(b, items, opts, depth)
	case []any:
		if len(v) == 0 {
			b.WriteString("[]")
			return nil
		}
		b.WriteByte('[')
		for i, item := range v {
			if i > 0 {
				b.WriteString(itemSep(opts))
			}
			newline(b, opts, depth+1)
			if err := encode(b, item, opts, depth+1); err != nil {
				return err
			}
		}
		newline(b, opts, depth)
		b.WriteByte(']')
	case map[string]any:
		o := NewObject()
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			o.Set(k, v[k])
		}
		return encode(b, o, opts, depth)
	case *Object:
		if v.Len() == 0 {
			b.WriteString("{}")
			return nil
		}
		keys := v.keys
		if opts.SortKeys {
			keys = append([]string(nil), keys...)
			sort.Strings(keys) // Python sorts str keys by code point; UTF-8 byte order is the same.
		}
		b.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				b.WriteString(itemSep(opts))
			}
			newline(b, opts, depth+1)
			writeString(b, k, opts.EnsureASCII)
			b.WriteString(keySep(opts))
			if err := encode(b, v.values[k], opts, depth+1); err != nil {
				return err
			}
		}
		newline(b, opts, depth)
		b.WriteByte('}')
	default:
		return fmt.Errorf("pyjson: unsupported type %T", v)
	}
	return nil
}

func itemSep(o Options) string {
	if o.Compact || o.Indent > 0 {
		return ","
	}
	return ", "
}

func keySep(o Options) string {
	if o.Compact {
		return ":"
	}
	return ": "
}

func newline(b *bytes.Buffer, o Options, depth int) {
	if o.Indent <= 0 {
		return
	}
	b.WriteByte('\n')
	for range depth * o.Indent {
		b.WriteByte(' ')
	}
}

// writeString follows CPython's py_encode_basestring(_ascii).
func writeString(b *bytes.Buffer, s string, ensureASCII bool) {
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		default:
			switch {
			case r < 0x20:
				fmt.Fprintf(b, `\u%04x`, r)
			case r < 0x7f || !ensureASCII:
				if r == utf8.RuneError {
					b.WriteString(`�`)
				} else {
					b.WriteRune(r)
				}
			case r > 0xffff:
				r -= 0x10000
				fmt.Fprintf(b, `\u%04x\u%04x`, 0xd800|(r>>10)&0x3ff, 0xdc00|r&0x3ff)
			default:
				fmt.Fprintf(b, `\u%04x`, r)
			}
		}
	}
	b.WriteByte('"')
}

// Field is one member of a JSON object, in document order.
type Field struct {
	Key   string
	Value json.RawMessage
}

// Fields decodes a JSON object into its members, keeping their order (Python's json.loads keeps it
// too, which the old generators relied on). Duplicate keys keep the first position and the last
// value, like a Python dict.
func Fields(data []byte) ([]Field, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return nil, fmt.Errorf("pyjson: expected an object, got %v", tok)
	}
	var fields []Field
	index := map[string]int{}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key := tok.(string)
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return nil, err
		}
		if i, ok := index[key]; ok {
			fields[i].Value = raw
			continue
		}
		index[key] = len(fields)
		fields = append(fields, Field{key, raw})
	}
	return fields, nil
}
