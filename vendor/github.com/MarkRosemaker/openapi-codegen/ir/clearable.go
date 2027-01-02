package ir

import (
	"encoding/json/v2"
	"fmt"
	"slices"
	"strings"

	"github.com/MarkRosemaker/openapi"
)

// ExtensionClearable is the document extension that, where true, lets a request body clear its members: a string be
// sent empty, and any member that may be null be sent as null.
const ExtensionClearable = "x-clearable"

// rootFlag reports whether the document extension name is set to true. Anything but a boolean is an error.
func rootFlag(doc *openapi.Document, name string) (bool, error) {
	if len(doc.Extensions) == 0 {
		return false, nil
	}

	var ext map[string]any
	if err := json.Unmarshal(doc.Extensions, &ext); err != nil {
		return false, fmt.Errorf("%s: %w", name, err)
	}

	v, ok := ext[name]
	if !ok {
		return false, nil
	}

	on, ok := v.(bool)
	if !ok {
		return false, fmt.Errorf("%s: must be true or false", name)
	}

	return on, nil
}

// nullableOf is the Go type T of typ, if typ is an api.Nullable[T].
func nullableOf(typ string) (string, bool) {
	inner, ok := strings.CutPrefix(typ, "api.Nullable[")
	if !ok {
		return typ, false
	}

	return strings.TrimSuffix(inner, "]"), true
}

// setLiteralOf is the Go expression of the value lit, of the type typ holds, as a field of typ: a pointer to it, or a
// nullable that is not null, where typ is one.
func setLiteralOf(typ, lit string) string {
	if inner, ok := nullableOf(typ); ok {
		return "api.NotNull[" + inner + "](" + setLiteralOf(inner, lit) + ")"
	}

	if base, ok := strings.CutPrefix(typ, "*"); ok {
		return "new(" + base + "(" + lit + "))"
	}

	return lit
}

// mayBeNull reports whether s, the schema of a member, allows null beside values of the Go type tp.
func mayBeNull(s *openapi.Schema, tp *GoType) bool {
	return tp.Name != "any" && tp.Name != "struct{}" && allowsNull(s) && !isNull(s)
}

// emptyIsLost reports whether an empty string is a value of s, the schema of an optional member, that a field of the
// Go type string cannot tell from leaving it out.
func emptyIsLost(s *openapi.Schema) bool {
	s = deref(s)
	if s == nil || s.Type != openapi.TypeString || s.MinLength > 0 || len(s.Enum) > 0 || len(s.Const) > 0 ||
		string(s.Default) == `""` {
		return false
	}

	tp, err := SchemaGoType(s)

	return err == nil && tp.String() == "string" // and no date or the like
}

// clearFields gives each field of a type a JSON request body holds, however deep, the type that can clear it: a
// pointer for a string that may be empty, and an api.Nullable for what may be null. The members that tell the
// alternatives of a tagged struct apart stay as they are, as the struct checks which are set.
func clearFields(schemas []Schema, ops []Operation) {
	e := newEnums(schemas)
	sent, forms := map[string]bool{}, map[string]bool{}

	for _, op := range ops {
		switch {
		case op.RequestBody == nil:
		case op.RequestBody.Form != nil:
			forms[op.RequestBody.TypeName] = true
		default:
			e.reach(op.RequestBody.TypeName, sent)
		}
	}

	for i := range schemas {
		s := &schemas[i]
		if !sent[s.Name] || forms[s.Name] || s.Kind != SchemaKindStruct && s.Kind != SchemaKindAllOf {
			continue
		}

		for j := range s.Fields {
			f := &s.Fields[j]

			switch {
			case f.Embedded || f.ReadOnly || s.Tagged != nil && (f.Name == s.Tagged.Field ||
				slices.ContainsFunc(s.Tagged.Members, func(m TaggedMember) bool { return m.Field == f.Name })):
			case f.nullable:
				f.Type = "api.Nullable[" + strings.TrimPrefix(f.Type, "*") + "]"
			case f.emptyIsLost:
				f.Type = "*" + f.Type
			}
		}
	}

	pointRecursiveFields(schemas) // a pointer taken off may have kept a struct from holding itself
}
