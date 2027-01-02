package openapi

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"reflect"
)

// schemaFields is Schema without its methods, so (un)marshaling it doesn't recurse.
type schemaFields Schema

// schemaJSON overrides the embedded "type" with a shallower one, and writes "$ref" after the keywords beside it; Title and Description only keep Schema's field order.
type schemaJSON struct {
	Title       string     `json:"title,omitempty"`
	Description string     `json:"description,omitempty"`
	Type        schemaType `json:"type,omitzero"`

	*schemaFields

	Ref string `json:"$ref,omitempty"`
}

// schemaType is a schema's "type": a single type, or an array of one type and optionally "null".
type schemaType struct {
	Type     DataType
	Nullable bool
}

var errMultipleTypes = errors.New(`multiple types other than "null" are not supported`)

func (t *schemaType) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if dec.PeekKind() != jsontext.KindBeginArray {
		return json.UnmarshalDecode(dec, &t.Type)
	}

	var types []DataType
	if err := json.UnmarshalDecode(dec, &types); err != nil {
		return err
	}

	*t = schemaType{}

	for _, tp := range types {
		switch {
		case tp == TypeNull:
			t.Nullable = true
		case t.Type != "":
			return errMultipleTypes
		default:
			t.Type = tp
		}
	}

	// ["null"] on its own is just the null type.
	if t.Type == "" && t.Nullable {
		*t = schemaType{Type: TypeNull}
	}

	return nil
}

func (t *schemaType) MarshalJSONTo(enc *jsontext.Encoder) error {
	if !t.Nullable {
		return json.MarshalEncode(enc, t.Type)
	}

	return json.MarshalEncode(enc, []DataType{t.Type, TypeNull})
}

var (
	_ json.UnmarshalerFrom = (*Schema)(nil)
	_ json.MarshalerTo     = (*Schema)(nil)
)

// UnmarshalJSONFrom unmarshals a schema, reading a "type" of [X, "null"] as Type X with Nullable set.
func (s *Schema) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	v := schemaJSON{schemaFields: (*schemaFields)(s)}
	if err := json.UnmarshalDecode(dec, &v); err != nil {
		return err
	}

	s.Title, s.Description = v.Title, v.Description
	s.Ref = nil
	if v.Ref != "" {
		s.Ref = &SchemaRef{Identifier: v.Ref}
	}

	s.Type, s.Nullable = v.Type.Type, v.Type.Nullable

	s.migrateNullable("x-nullable")

	return nil
}

// migrateNullable turns the boolean keyword name into how JSON Schema 2020-12 allows null: a type of [X, "null"], or
// null as an alternative of its own. It is either x-nullable, the extension of Swagger 2.0 tools, or the nullable of
// OpenAPI 3.0. False is the default and dropped; a value other than a boolean is left as it is.
//
// OpenAPI 3.0.3 gives nullable no effect without a type beside it, but a document that has it there means it.
//
// See https://spec.openapis.org/oas/v3.1.0#data-types, https://spec.openapis.org/oas/v3.0.3#schema-nullable and
// https://json-schema.org/draft/2020-12/json-schema-validation#name-type.
func (s *Schema) migrateNullable(name string) {
	val, rest, ok := takeExtension(s.Extensions, name)
	if !ok {
		return
	}

	var nullable bool
	if err := json.Unmarshal(val, &nullable); err != nil {
		return
	}

	s.Extensions = rest

	if !nullable {
		return
	}

	null := &Schema{Type: TypeNull}

	switch {
	case s.Type == TypeNull:
	case len(s.AllOf) > 0: // null must satisfy those too, so it is an alternative to all s demands
		s.AnyOf = SchemaList{s.takeAssertions(), null}
	case s.Type != "":
		s.Nullable = true
	case s.Ref != nil:
		s.AnyOf = SchemaList{{Ref: s.Ref}, null}
		s.Ref = nil
	case len(s.OneOf) > 0:
		s.OneOf = append(s.OneOf, null)
	case len(s.AnyOf) > 0:
		s.AnyOf = append(s.AnyOf, null)
	}
	// a schema of no type and no alternatives allows null already
}

// takeAssertions moves what s demands of a value to the schema it returns, leaving s what only describes it. An allOf
// of one schema and nothing more is that schema.
func (s *Schema) takeAssertions() *Schema {
	a := *s
	a.Title, a.Description, a.Default, a.Example, a.Examples, a.Extensions = "", "", nil, nil, nil, nil
	a.Deprecated, a.ReadOnly, a.WriteOnly, a.XML, a.idx = false, false, false, nil, 0

	*s = Schema{
		Title: s.Title, Description: s.Description, Default: s.Default, Example: s.Example, Examples: s.Examples,
		Deprecated: s.Deprecated, ReadOnly: s.ReadOnly, WriteOnly: s.WriteOnly, XML: s.XML,
		Extensions: s.Extensions, idx: s.idx,
	}

	if allOf := a.AllOf; len(allOf) == 1 {
		a.AllOf = nil
		if reflect.ValueOf(a).IsZero() {
			return allOf[0]
		}

		a.AllOf = allOf
	}

	return &a
}

// MarshalJSONTo marshals a schema, writing a nullable Type X as [X, "null"].
func (s *Schema) MarshalJSONTo(enc *jsontext.Encoder) error {
	v := &schemaJSON{
		Title:        s.Title,
		Description:  s.Description,
		Type:         schemaType{Type: s.Type, Nullable: s.Nullable},
		schemaFields: (*schemaFields)(s),
	}
	if s.Ref != nil {
		v.Ref = s.Ref.Identifier
	}

	return json.MarshalEncode(enc, v)
}
