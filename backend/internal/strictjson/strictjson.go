// Package strictjson finds the fields of a JSON document that a Go type does
// not know. encoding/json drops them silently, so a typo such as "auth_env"
// instead of "authEnv" would have no effect and no message.
//
// Unlike Decoder.DisallowUnknownFields it reports every unknown field, not
// only the first, and names each by its path, e.g. "mapping.title.paht".
// Names are matched case-insensitively, like encoding/json does, so a file
// that decodes into a field today is not reported.
package strictjson

import (
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"strings"
)

// Error lists the unknown fields of a document, by path.
type Error struct {
	Fields []string
}

func (e *Error) Error() string {
	q := make([]string, len(e.Fields))
	for i, f := range e.Fields {
		q[i] = strconv.Quote(f)
	}
	if len(q) == 1 {
		return "unknown field " + q[0]
	}
	return "unknown fields " + strings.Join(q, ", ")
}

// Check returns an *Error if data, a JSON object, has fields that v (a
// pointer to or a value of the type data is decoded into) has no field for.
// It returns nil if data is not valid JSON: decoding reports that.
func Check(data []byte, v any) error {
	if f := Unknown(data, v); len(f) > 0 {
		return &Error{Fields: f}
	}
	return nil
}

// Unknown returns the paths of the unknown fields of data, sorted.
func Unknown(data []byte, v any) []string {
	var tree any
	if err := json.Unmarshal(data, &tree); err != nil {
		return nil
	}
	var out []string
	walk(reflect.TypeOf(v), tree, "", &out)
	sort.Strings(out)
	return out
}

func walk(t reflect.Type, raw any, path string, out *[]string) {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch t.Kind() {
	case reflect.Struct:
		obj, ok := raw.(map[string]any)
		if !ok {
			return // a custom shorthand or a type error: decoding decides
		}
		fields := fieldsOf(t)
		for key, val := range obj {
			ft, ok := fields[strings.ToLower(key)]
			if !ok {
				*out = append(*out, join(path, key))
				continue
			}
			walk(ft, val, join(path, key), out)
		}
	case reflect.Map:
		obj, ok := raw.(map[string]any)
		if !ok {
			return
		}
		for key, val := range obj {
			walk(t.Elem(), val, join(path, key), out)
		}
	case reflect.Slice, reflect.Array:
		list, ok := raw.([]any)
		if !ok {
			return
		}
		for i, val := range list {
			walk(t.Elem(), val, fmt.Sprintf("%s[%d]", path, i), out)
		}
	}
}

func join(path, key string) string {
	if path == "" {
		return key
	}
	return path + "." + key
}

// fieldsOf maps the lower-cased JSON names of struct type t to the types of
// their fields, embedded structs flattened.
func fieldsOf(t reflect.Type) map[string]reflect.Type {
	m := map[string]reflect.Type{}
	collect(t, m)
	return m
}

func collect(t reflect.Type, m map[string]reflect.Type) {
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		tag := f.Tag.Get("json")
		if tag == "-" {
			continue
		}
		name, _, _ := strings.Cut(tag, ",")
		ft := f.Type
		if f.Anonymous && name == "" {
			et := ft
			for et.Kind() == reflect.Pointer {
				et = et.Elem()
			}
			if et.Kind() == reflect.Struct {
				collect(et, m)
				continue
			}
		}
		if !f.IsExported() {
			continue
		}
		if name == "" {
			name = f.Name
		}
		key := strings.ToLower(name)
		if _, dup := m[key]; !dup {
			m[key] = ft
		}
	}
}
