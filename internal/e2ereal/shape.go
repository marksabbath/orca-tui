package e2ereal

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
)

// Shapes maps a field path (`bots[].id`, `needsYou.*`) to the JSON kinds
// seen there: string, number, bool, object, array, null. Values are never
// kept, and map keys become `*`.
type Shapes map[string]map[string]bool

func kind(v any) string {
	switch v.(type) {
	case nil:
		return "null"
	case string:
		return "string"
	case float64, json.Number:
		return "number"
	case bool:
		return "bool"
	case []any:
		return "array"
	case map[string]any:
		return "object"
	}
	return "unknown"
}

// Shape walks raw guided by t, the Go type the TUI decodes the reply
// into: only fields t declares are recorded.
func Shape(t reflect.Type, raw []byte) (Shapes, error) {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, fmt.Errorf("not JSON")
	}
	s := Shapes{}
	s.walk(t, v, "")
	return s, nil
}

func (s Shapes) add(path, k string) {
	if s[path] == nil {
		s[path] = map[string]bool{}
	}
	s[path][k] = true
}

func join(path, name string) string {
	if path == "" {
		return name
	}
	return path + "." + name
}

func (s Shapes) walk(t reflect.Type, v any, path string) {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if path != "" {
		s.add(path, kind(v))
	}
	switch t.Kind() {
	case reflect.Struct:
		obj, ok := v.(map[string]any)
		if !ok {
			return
		}
		for i := range t.NumField() {
			f := t.Field(i)
			name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
			if name == "-" || !f.IsExported() {
				continue
			}
			if name == "" {
				name = f.Name
			}
			if fv, ok := obj[name]; ok {
				s.walk(f.Type, fv, join(path, name))
			}
		}
	case reflect.Slice, reflect.Array:
		arr, ok := v.([]any)
		if !ok {
			return
		}
		for _, e := range arr {
			s.walk(t.Elem(), e, path+"[]")
		}
	case reflect.Map:
		obj, ok := v.(map[string]any)
		if !ok {
			return
		}
		for _, e := range obj {
			s.walk(t.Elem(), e, join(path, "*"))
		}
	}
}

// parent is the container one level up ("" for a top-level field).
func parent(path string) string {
	if strings.HasSuffix(path, "[]") {
		return strings.TrimSuffix(path, "[]")
	}
	if i := strings.LastIndex(path, "."); i >= 0 {
		return path[:i]
	}
	return ""
}

func kinds(m map[string]bool) string {
	var out []string
	for k := range m {
		if k != "null" {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return strings.Join(out, "|")
}

// Compare reports where the runtime's reply (real) and the fake's differ:
// a path with other kinds on each side (null aside), and a required path
// missing from either side while its container is there.
func Compare(method string, real, fake Shapes, required []string) []string {
	return CompareSides(method, "runtime", real, "fake", fake, required)
}

// CompareSides is Compare between any two replies (the CLI's and the
// socket's, say), named a and b in the messages.
func CompareSides(method, aName string, a Shapes, bName string, b Shapes, required []string) []string {
	var out []string
	var paths []string
	for p := range a {
		if _, ok := b[p]; ok {
			paths = append(paths, p)
		}
	}
	slices.Sort(paths)
	for _, p := range paths {
		ka, kb := kinds(a[p]), kinds(b[p])
		if ka != "" && kb != "" && ka != kb {
			out = append(out, fmt.Sprintf("%s %s: the %s sends %s, the %s sends %s", method, p, aName, ka, bName, kb))
		}
	}
	for _, p := range required {
		if _, ok := a[p]; !ok && presentFor(a, p) {
			out = append(out, fmt.Sprintf("%s %s: missing from the %s's reply (the TUI reads it)", method, p, aName))
		}
		if _, ok := b[p]; !ok && b != nil && presentFor(b, p) {
			out = append(out, fmt.Sprintf("%s %s: missing from the %s's reply", method, p, bName))
		}
	}
	return out
}

// presentFor: the container of p holds at least one element (for a field
// of array elements, `bots[].id` needs some `bots[]`).
func presentFor(s Shapes, p string) bool {
	par := parent(p)
	if par == "" {
		return true
	}
	if strings.HasSuffix(p, "[]") || strings.HasSuffix(p, ".*") {
		return false // an empty container is fine
	}
	_, ok := s[par]
	return ok && s[par]["object"]
}
