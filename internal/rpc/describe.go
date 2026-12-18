package rpc

import (
	"context"
	"reflect"
	"slices"
	"strings"
)

// Describe writes out every method with the shape of its arguments and results,
// as they travel in JSON. Two servers that describe themselves the same way
// can serve the same clients.
func (s *Server) Describe() string {
	var b strings.Builder
	for _, name := range s.Methods() {
		sig, _ := s.Signature(name)
		b.WriteString(name + "(")
		for _, in := range sig.Params {
			b.WriteString(DescribeType(in) + ",")
		}
		b.WriteString(")")
		if sig.Result != nil {
			b.WriteString(DescribeType(sig.Result))
		}
		b.WriteString("\n")
	}
	return b.String()
}

// Signature describes a method as a caller sees it: its arguments, without
// the context the server supplies itself, and its result. Front ends other
// than the app, such as the command line, build their calls from it.
type Signature struct {
	Params []reflect.Type
	// Result is nil for a method that returns only an error, or nothing.
	Result reflect.Type
}

func (s *Server) Signature(name string) (Signature, bool) {
	m, ok := s.methods[name]
	if !ok {
		return Signature{}, false
	}
	sig := m.signature
	sig.Params = slices.Clone(sig.Params)
	return sig, true
}

type handler struct {
	fn          reflect.Value
	withContext bool
	signature   Signature
}

func describeHandler(fn reflect.Value) handler {
	t := fn.Type()
	h := handler{fn: fn}
	for i := range t.NumIn() {
		if i == 0 && t.In(i) == contextType {
			h.withContext = true
			continue
		}
		h.signature.Params = append(h.signature.Params, t.In(i))
	}
	if t.NumOut() > 0 && t.Out(0) != errorType {
		h.signature.Result = t.Out(0)
	}
	return h
}

// DescribeType writes out the JSON shape of a type: the fields of structs, by
// their JSON names, and the elements of lists and maps. Types from other
// modules, such as time.Time, are named rather than expanded.
func DescribeType(t reflect.Type) string {
	var b strings.Builder
	describe(&b, t, map[reflect.Type]bool{})
	return b.String()
}

func describe(b *strings.Builder, t reflect.Type, seen map[reflect.Type]bool) {
	switch t.Kind() {
	case reflect.Pointer:
		b.WriteString("*")
		describe(b, t.Elem(), seen)
	case reflect.Slice, reflect.Array:
		b.WriteString("[]")
		describe(b, t.Elem(), seen)
	case reflect.Map:
		b.WriteString("map[")
		describe(b, t.Key(), seen)
		b.WriteString("]")
		describe(b, t.Elem(), seen)
	case reflect.Struct:
		if t.PkgPath() != "" && !strings.HasPrefix(t.PkgPath(), modulePath) {
			b.WriteString(t.String())
			return
		}
		if seen[t] {
			b.WriteString(t.String())
			return
		}
		seen[t] = true
		defer delete(seen, t)
		b.WriteString("{")
		for i := range t.NumField() {
			f := t.Field(i)
			if !f.IsExported() {
				continue
			}
			name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
			if name == "-" {
				continue
			}
			if name == "" {
				name = f.Name
			}
			b.WriteString(name + ":")
			describe(b, f.Type, seen)
			b.WriteString(";")
		}
		b.WriteString("}")
	default:
		b.WriteString(t.Kind().String())
	}
}

const modulePath = "github.com/literallyJoel/stack-orchestrator/"

var contextType = reflect.TypeFor[context.Context]()
