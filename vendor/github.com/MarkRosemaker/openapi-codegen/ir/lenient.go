package ir

import (
	"fmt"
	"slices"
	"strings"
)

// DecodeOpts is the Go expression of the options the client decodes a response with: a client that can record what the
// specification does not know ignores such members where it does not record.
func (doc Document) DecodeOpts() string {
	if doc.Debug {
		return "c.decodeOpts()"
	}

	return "jsonOpts"
}

// VariantMembers is the Go literal of the members an alternative of a union declares, nil where it may hold others.
func (doc Document) VariantMembers(v UnionVariant) string {
	members, ok := doc.variantMembers(v)
	if !ok {
		return "nil"
	}

	var b strings.Builder

	b.WriteString("map[string]bool{")

	for _, m := range members {
		fmt.Fprintf(&b, "%q: true, ", m)
	}

	return strings.TrimSuffix(b.String(), ", ") + "}"
}

// variantMembers are the members an alternative declares, those of any of its own alternatives where it is a union
// too; ok is false where it may hold others.
func (doc Document) variantMembers(v UnionVariant) (members []string, ok bool) {
	if v.Object {
		return v.Members, true
	}

	i := slices.IndexFunc(doc.Schemas, func(s Schema) bool { return s.Name == v.Type && s.Kind == SchemaKindUnion })
	if i < 0 {
		return nil, false
	}

	for _, nested := range doc.Schemas[i].UnionVariants {
		m, ok := doc.variantMembers(nested)
		if !ok {
			return nil, false
		}

		members = append(members, m...)
	}

	slices.Sort(members)

	return slices.Compact(members), true
}
