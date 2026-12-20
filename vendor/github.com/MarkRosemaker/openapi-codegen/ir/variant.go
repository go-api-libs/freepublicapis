package ir

import (
	"fmt"
	"path"
	"reflect"
	"slices"

	"github.com/MarkRosemaker/cassette"
	goname "github.com/MarkRosemaker/codegen/name"
	"github.com/MarkRosemaker/openapi"
)

// Answer is what an operation returns whose success response comes in more than one content type, as IBKR Flex's
// statement comes as CSV or, while it is being made, as XML that says so: a struct of a field for each, of which the
// one the response came in is set.
type Answer struct {
	// Name is the Go name of the struct: the response's own name where it is a component, else the operation's name
	// and Ok.
	Name        string    `json:"name,omitzero"`
	Description string    `json:"description,omitzero"`
	Variants    []Variant `json:"variants,omitempty"`
}

// Variant is one of the content types of an Answer, and the field of it that holds the body that comes in it.
type Variant struct {
	ContentType string `json:"contentType,omitzero"`
	Field       string `json:"field,omitzero"`
	// GoType is the type of the body decoded, as its schema says; it is nil for text, which is held as it came.
	GoType *GoType `json:"goType,omitempty"`
	IsXML  bool    `json:"isXML,omitzero"`
}

// IsText reports whether the variant is text, held as it came.
func (v Variant) IsText() bool { return v.GoType == nil }

// IsJSON reports whether the variant's body is JSON, decoded with encoding/json.
func (v Variant) IsJSON() bool { return v.GoType != nil && !v.IsXML }

// FieldType is the type of the variant's field: a decoded body by pointer, unless it is nilable by itself, so that
// only the one the response came in is set; text as a string.
func (v Variant) FieldType() string {
	if v.IsText() {
		return "string"
	}

	return v.GoType.Nilable()
}

// answerOf is the Answer of the success response r of the operation opName, referred to by ref if it is a component,
// or nil if r comes in fewer than two content types the client can decode, each with a schema: JSON, XML, and text. A
// media type of none of them, such as a PDF, or one without a schema, is left to the response's other handling.
func answerOf(r *openapi.Response, ref *openapi.Reference, opName string) (*Answer, error) {
	var variants []Variant

	text := ""

	for mr, mt := range r.Content.ByIndex() {
		ct := string(mr)

		switch {
		case isXMLMediaType(ct) && mt.Schema != nil, isJSONBody(ct, mt) && mt.Schema != nil:
			goType, err := SchemaGoType(mt.Schema)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", ct, err)
			}

			variants = append(variants, Variant{ContentType: ct, Field: goType.Name, GoType: goType, IsXML: isXMLMediaType(ct)})
		case cassette.IsText(ct) && !isXMLMediaType(ct) && !isJSONBody(ct, mt) && mt.Schema != nil &&
			!isJSONLD(mt) && !hasExtension(mt, extensionHTML):
			if text != "" {
				return nil, fmt.Errorf("%s and %s: a response may come in only one content type of text", text, ct)
			}

			text = ct
			variants = append(variants, Variant{ContentType: ct, Field: "Text"})
		}
	}

	if len(variants) < 2 {
		return nil, nil
	}

	fields := map[string]string{}
	for _, v := range variants {
		if other, ok := fields[v.Field]; ok {
			return nil, fmt.Errorf("%s and %s would both be held in the field %s", other, v.ContentType, v.Field)
		}

		fields[v.Field] = v.ContentType
	}

	name := opName + "Ok"
	if ref != nil && ref.Identifier != "" {
		name = goname.Pascal(path.Base(ref.Identifier))
	}

	return &Answer{Name: name, Description: r.Description, Variants: variants}, nil
}

// Answer is what the operation returns if its success comes in more than one content type, see [Answer], or nil.
func (op Operation) Answer() *Answer {
	for _, r := range op.Responses {
		if r.IsSuccess && r.Answer != nil {
			return r.Answer
		}
	}

	return nil
}

// collectAnswers is the Answers of operations, each once, as operations that share a response component share its
// struct. It fails if one takes the name of a schema, or two of one name differ.
func collectAnswers(operations []Operation, schemas []Schema) ([]Answer, error) {
	var answers []Answer

	for _, op := range operations {
		a := op.Answer()
		if a == nil {
			continue
		}

		if slices.ContainsFunc(schemas, func(s Schema) bool { return s.Name == a.Name }) {
			return nil, fmt.Errorf("%s: answers with %s, which a schema is named too", op.Name, a.Name)
		}

		if i := slices.IndexFunc(answers, func(b Answer) bool { return b.Name == a.Name }); i >= 0 {
			if !reflect.DeepEqual(answers[i], *a) {
				return nil, fmt.Errorf("%s: answers with %s, which another operation answers with differently", op.Name, a.Name)
			}

			continue
		}

		answers = append(answers, *a)
	}

	return answers, nil
}
