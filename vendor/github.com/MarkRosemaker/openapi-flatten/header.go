package flatten

import (
	"github.com/MarkRosemaker/errpath"
	"github.com/MarkRosemaker/openapi"
)

// headers flattens the schema or content of each header, named after prefix, what holds the header, as a response,
// and the header's name.
func headers(d *openapi.Document, hs openapi.Headers, prefix string) error {
	for name, h := range hs.ByIndex() {
		if h.Ref != nil {
			continue // a component header, flattened there
		}

		if err := header(d, h.Value, joinName(prefix, name)); err != nil {
			return &errpath.ErrKey{Key: name, Err: err}
		}
	}

	return nil
}

func header(d *openapi.Document, h *openapi.Header, name string) error {
	if h.Schema != nil {
		if err := inlineSchema(d, h.Schema, name, false); err != nil {
			return &errpath.ErrField{Field: "schema", Err: err}
		}
	}

	if err := content(d, h.Content, name, "Header", "", false); err != nil {
		return &errpath.ErrField{Field: "content", Err: err}
	}

	return nil
}
