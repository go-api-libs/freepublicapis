package ir

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"

	"github.com/MarkRosemaker/openapi"
)

// ExtensionRefusal names, at the document's root, the schema of a refusal the API answers with a success status in
// place of the data, as Alpha Vantage's {"Information": "…"} past the day's limit: {"x-refusal": {"$ref": "#/components/schemas/Notice"}}.
const ExtensionRefusal = "x-refusal"

// refusalSchema is the component schema the document's x-refusal names, or nil where it names none.
func refusalSchema(doc *openapi.Document) (*openapi.Schema, error) {
	if len(doc.Extensions) == 0 {
		return nil, nil
	}

	var ext struct {
		Refusal *struct {
			Ref string `json:"$ref"`
		} `json:"x-refusal"`
	}

	if err := json.Unmarshal(doc.Extensions, &ext); err != nil {
		return nil, fmt.Errorf("%s: %w", ExtensionRefusal, err)
	}

	if ext.Refusal == nil {
		return nil, nil
	}

	name, ok := strings.CutPrefix(ext.Refusal.Ref, "#/components/schemas/")
	if !ok {
		return nil, fmt.Errorf("%s: %q is no component schema", ExtensionRefusal, ext.Refusal.Ref)
	}

	s, ok := doc.Components.Schemas[name]
	if !ok {
		return nil, fmt.Errorf("%s: no component schema %q", ExtensionRefusal, name)
	}

	return s, nil
}

// refusalGoName is the Go type of the refusal schema s, once the components are named as the code names them.
func refusalGoName(doc *openapi.Document, s *openapi.Schema) (string, error) {
	if s == nil {
		return "", nil
	}

	for name, c := range doc.Components.Schemas {
		if c == s {
			return componentGoName(name, c), nil
		}
	}

	return "", errors.New(ExtensionRefusal + ": its schema is no longer a component")
}
