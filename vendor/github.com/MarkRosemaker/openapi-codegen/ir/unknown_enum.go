package ir

import (
	"strconv"
	"strings"
)

// enums tells what a Go type of the document holds of an enum, so that debug mode can record a response holding a
// value the specification does not list: it decodes, since an enum is a plain string or number, but is news.
type enums struct {
	byName map[string]*Schema
	zero   map[string]string // the zero value of each enum type, which a member holds while left out
	holds  map[string]bool   // whether a named type holds an enum, as found so far
}

func newEnums(schemas []Schema) *enums {
	e := &enums{byName: make(map[string]*Schema, len(schemas)), zero: map[string]string{}, holds: map[string]bool{}}

	for i := range schemas {
		s := &schemas[i]
		e.byName[s.Name] = s

		if s.Kind == SchemaKindEnum {
			e.zero[s.Name] = zeroOf(s.Type)
		}

		if s.Tagged != nil && len(s.Tagged.Enum) > 0 {
			e.zero[s.Tagged.Type] = `""`
		}
	}

	return e
}

func zeroOf(typ string) string {
	if typ == "string" {
		return `""`
	}

	return "0"
}

// markUnknownEnums gives each schema a response of ops may hold that holds an enum, if not through a type alias, its
// UnknownEnum. A request's is never checked, so a type only requests hold needs none.
func markUnknownEnums(schemas []Schema, ops []Operation) {
	e := newEnums(schemas)

	decoded := map[string]bool{}
	for _, op := range ops {
		if op.SuccessReturn != nil && !op.RawBytesSuccess && !op.StreamSuccess {
			e.reach(op.SuccessReturn.String(), decoded)
		}

		for _, r := range op.Responses {
			if r.GoType != nil && !r.IsRawBytes && !r.IsStream {
				e.reach(r.GoType.String(), decoded)
			}
		}
	}

	for i := range schemas {
		if s := &schemas[i]; decoded[s.Name] && !s.IsTypeAlias && e.holdsEnum(s.Name) {
			s.UnknownEnum = e.method(s)
		}
	}
}

// reach adds to seen each named type a value of the Go type typ may hold, typ's own included.
func (e *enums) reach(typ string, seen map[string]bool) {
	typ, _ = nullableOf(typ)
	typ = strings.TrimLeft(typ, "*[]")

	if key, value, ok := mapTypes(typ); ok {
		e.reach(key, seen)
		e.reach(value, seen)

		return
	}

	s := e.byName[typ]
	if s == nil || seen[typ] {
		return
	}

	seen[typ] = true

	switch s.Kind {
	case SchemaKindAlias:
		e.reach(s.Type, seen)
	case SchemaKindMap:
		e.reach(s.MapKey, seen)
		e.reach(s.MapValue, seen)
	case SchemaKindUnion:
		for _, v := range s.UnionVariants {
			e.reach(v.Type, seen)
		}
	default:
		for _, f := range s.Fields {
			e.reach(f.Type, seen)
		}
	}
}

// holdsEnum reports whether a value of the Go type typ may hold an enum.
func (e *enums) holdsEnum(typ string) bool {
	typ, _ = nullableOf(typ)

	if elem, ok := strings.CutPrefix(typ, "*"); ok {
		return e.holdsEnum(elem)
	}

	if elem, ok := strings.CutPrefix(typ, "[]"); ok {
		return e.holdsEnum(elem)
	}

	if key, value, ok := mapTypes(typ); ok {
		return e.holdsEnum(key) || e.holdsEnum(value)
	}

	if _, ok := e.zero[typ]; ok {
		return true
	}

	s := e.byName[typ]
	if s == nil {
		return false
	}

	if holds, ok := e.holds[typ]; ok {
		return holds
	}

	e.holds[typ] = false // a type that refers to itself holds an enum only if another of its members does

	holds := false

	switch s.Kind {
	case SchemaKindAlias:
		holds = e.holdsEnum(s.Type)
	case SchemaKindMap:
		holds = e.holdsEnum(s.MapKey) || e.holdsEnum(s.MapValue)
	case SchemaKindUnion:
		for _, v := range s.UnionVariants {
			holds = holds || e.holdsEnum(v.Type)
		}
	default:
		for _, f := range s.Fields {
			holds = holds || e.holdsEnum(f.Type)
		}
	}

	e.holds[typ] = holds

	return holds
}

// method is the body of the unknownEnum method of the schema s, which holds an enum: an expression of its receiver,
// v, true if any enum v holds has a value the enum does not list.
func (e *enums) method(s *Schema) string {
	var checks []string

	add := func(expr, typ string, optional bool) {
		if c := e.check(expr, typ, optional, 0); c != "" {
			checks = append(checks, c)
		}
	}

	switch s.Kind {
	case SchemaKindAlias:
		if e.byName[s.Type] != nil || e.zero[s.Type] != "" {
			add(convert(s.Type, "v"), s.Type, false) // a new type of another, which has its methods
		} else {
			add("v", s.Type, false)
		}
	case SchemaKindMap:
		add("v", "map["+s.MapKey+"]"+s.MapValue, false)
	case SchemaKindUnion:
		for _, u := range s.UnionVariants {
			if u.Zero != "" {
				add("v."+u.FieldName, u.Type, true)
			} else {
				add("v."+u.FieldName, "*"+u.Type, false)
			}
		}
	case SchemaKindTuple:
		for _, f := range s.Fields {
			add("v."+f.Name, f.Type, true)
		}
	default:
		for _, f := range s.Fields {
			name := f.Name
			if f.Embedded {
				name = strings.TrimPrefix(f.Type, "*")
			}

			// even a required member is at its zero value where what holds it was left out or null
			add("v."+name, f.Type, true)
		}
	}

	return strings.Join(checks, " ||\n")
}

// convert is expr, a value of a new type of typ, as one of typ, whose methods it then has.
func convert(typ, expr string) string {
	if strings.HasPrefix(typ, "*") || strings.HasPrefix(typ, "[]") || strings.HasPrefix(typ, "map[") {
		return "(" + typ + ")(" + expr + ")"
	}

	return typ + "(" + expr + ")"
}

// check is an expression true if expr, of the Go type typ, holds a value of an enum the enum does not list, or ""
// if typ holds no enum. Where optional, as for a member, the zero value of an enum is one left out, and fine. depth names the
// variables of nested loops.
func (e *enums) check(expr, typ string, optional bool, depth int) string {
	if !e.holdsEnum(typ) {
		return ""
	}

	if inner, ok := nullableOf(typ); ok {
		if strings.HasPrefix(inner, "*") {
			return e.check(expr+".Value()", inner, optional, depth)
		}

		return e.check(expr+".Ptr()", "*"+inner, optional, depth)
	}

	if elem, ok := strings.CutPrefix(typ, "*"); ok {
		inner := expr
		if strings.HasPrefix(elem, "[]") || strings.HasPrefix(elem, "map[") {
			inner = "(*" + expr + ")"
		}

		return expr + " != nil && " + e.check(inner, elem, false, depth)
	}

	x := "x"
	if depth > 0 {
		x += strconv.Itoa(depth + 1)
	}

	if elem, ok := strings.CutPrefix(typ, "[]"); ok {
		return "slices.ContainsFunc(" + expr + ", func(" + x + " " + elem + ") bool { return " +
			e.check(x, elem, false, depth+1) + " })"
	}

	if key, value, ok := mapTypes(typ); ok {
		k, v := "_", "_"

		var checks []string

		if c := e.check("k"+x[1:], key, false, depth+1); c != "" {
			k = "k" + x[1:]

			checks = append(checks, c)
		}

		if c := e.check(x, value, false, depth+1); c != "" {
			v = x

			checks = append(checks, c)
		}

		vars := k + ", " + v
		if v == "_" {
			vars = k
		}

		return "func() bool {\nfor " + vars + " := range " + expr + " {\nif " + strings.Join(checks, " || ") +
			" {\nreturn true\n}\n}\n\nreturn false\n}()"
	}

	if zero, ok := e.zero[typ]; ok {
		if optional {
			return expr + " != " + zero + " && !" + expr + ".Valid()"
		}

		return "!" + expr + ".Valid()"
	}

	if s := e.byName[typ]; s.IsTypeAlias {
		return e.check(expr, s.Type, optional, depth)
	}

	return expr + ".unknownEnum()"
}

// mapTypes is the key and value types of typ, if it is a map type.
func mapTypes(typ string) (key, value string, ok bool) {
	rest, ok := strings.CutPrefix(typ, "map[")
	if !ok {
		return "", "", false
	}

	depth := 1
	for i, r := range rest {
		switch r {
		case '[':
			depth++
		case ']':
			if depth--; depth == 0 {
				return rest[:i], rest[i+1:], true
			}
		}
	}

	return "", "", false
}

// UnknownEnum is, for the decoded value expr of the Go type typ, an expression true if it holds a value of an enum
// the enum does not list, or "" if it can hold none: a response debug mode records.
func (d *Document) UnknownEnum(expr, typ string) string {
	if d.enums == nil {
		d.enums = newEnums(d.Schemas)
	}

	return d.enums.check(expr, typ, false, 0)
}

// requestEnums are the enum types a request body may hold, in the order of schemas, which a client checks before it
// sends one, so that an API never sees a value it does not list.
func requestEnums(schemas []Schema, ops []Operation) []string {
	e := newEnums(schemas)

	sent := map[string]bool{}
	for _, op := range ops {
		if op.RequestBody != nil && op.RequestBody.Form == nil {
			e.reach(op.RequestBody.TypeName, sent)
		}
	}

	var names []string
	for _, s := range schemas {
		if sent[s.Name] && s.Kind == SchemaKindEnum {
			names = append(names, s.Name)
		}
	}

	return names
}
