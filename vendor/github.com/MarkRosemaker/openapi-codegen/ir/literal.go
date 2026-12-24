package ir

import (
	"go/types"
	"slices"
	"strconv"
	"strings"
)

// MinimalLiteral is a Go literal of goType that marshals: every union in it that a value
// requires, itself included, has its first variant set, and every enum it requires its first member.
func (doc Document) MinimalLiteral(goType string) string {
	lit, set := doc.minimalLiteral(goType, map[string]bool{})
	if !set && doc.isScalar(goType) {
		return "*new(" + goType + ")" // a composite literal cannot build it
	}

	return lit
}

// isScalar reports whether goType is any, a string, a number or a boolean, or declared from one.
func (doc Document) isScalar(goType string) bool {
	for _, s := range doc.Schemas {
		if s.Name == goType {
			return s.Kind == SchemaKindEnum || s.Kind == SchemaKindAlias && doc.isScalar(s.Type)
		}
	}

	return goType == "any" || goType == "types.Email" || types.Universe.Lookup(goType) != nil
}

// minimalLiteral also reports whether the literal sets anything.
func (doc Document) minimalLiteral(goType string, seen map[string]bool) (string, bool) {
	zero := goType + "{}"

	if seen[goType] {
		return zero, false
	}

	var s *Schema
	for j := range doc.Schemas {
		if doc.Schemas[j].Name == goType {
			s = &doc.Schemas[j]
			break
		}
	}

	if s == nil {
		return zero, false
	}

	seen[goType] = true
	defer delete(seen, goType)

	var parts []string

	switch s.Kind {
	case SchemaKindEnum:
		// its zero value is no member, which a request body cannot hold
		if len(s.EnumValues) > 0 {
			return s.EnumValues[0].GoName, true
		}

		return zero, false
	case SchemaKindUnion:
		if len(s.UnionVariants) == 0 {
			return zero, false
		}

		v := s.UnionVariants[0]

		lit := doc.setLiteral(v.Type, v.Zero, seen)
		if v.Zero == "nil" && v.Type != "any" {
			// the field holds the variant itself, as a named slice or map, never a pointer to it
			lit = v.Type + "{}"
		}

		parts = append(parts, v.FieldName+": "+lit)
	case SchemaKindStruct, SchemaKindAllOf:
		for _, f := range s.Fields {
			if strings.HasPrefix(f.Type, "*") || !f.Required && !f.Embedded || s.Tagged != nil && f.Name == s.Tagged.Field {
				continue // the tag is set below, to the value whose members it sets
			}

			if lit, set := doc.minimalLiteral(f.Type, seen); set {
				name := f.Name
				if f.Embedded {
					name = f.Type
				}

				parts = append(parts, name+": "+lit)
			}
		}

		if t := s.Tagged; t != nil {
			v := t.Values[0]
			parts = append(parts, t.Field+": "+strconv.Quote(v.Value))

			for _, m := range t.Members {
				if !slices.Contains(v.Members, TaggedOwn{Name: m.Name, Required: true}) { // null cannot be told from unset
					continue
				}

				i := slices.IndexFunc(s.Fields, func(f Field) bool { return f.Name == m.Field })
				parts = append(parts, m.Field+": "+doc.setLiteral(strings.TrimPrefix(s.Fields[i].Type, "*"), m.Zero, seen))
			}
		}
	default:
	}

	if len(parts) == 0 {
		return zero, false
	}

	return goType + "{" + strings.Join(parts, ", ") + "}", true
}

// setLiteral is a Go literal of a field of type goType, or of a pointer to it if zero, its unset value, is "nil" and
// goType itself cannot be nil, that reads as set: any value but zero.
func (doc Document) setLiteral(goType, zero string, seen map[string]bool) string {
	switch {
	case zero == "" || zero == "nil" && !nilable(goType):
		if l, set := doc.minimalLiteral(goType, seen); set {
			return "&" + l
		}

		return "new(" + goType + ")"
	case zero == `""`:
		return `"-"` // any but the empty string, which reads as not set
	case goType == "any":
		return "struct{}{}"
	default:
		return goType + "{}" // empty, but not nil
	}
}

// nilable reports whether a value of goType can be nil.
func nilable(goType string) bool {
	return goType == "any" || strings.HasPrefix(goType, "[]") || strings.HasPrefix(goType, "map[")
}
