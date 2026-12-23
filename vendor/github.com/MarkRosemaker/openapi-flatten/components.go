package flatten

import (
	"github.com/MarkRosemaker/errpath"
	"github.com/MarkRosemaker/openapi"
)

func components(d *openapi.Document, c openapi.Components) error {
	if err := schemas(d, c.Schemas); err != nil {
		return &errpath.ErrField{Field: "schemas", Err: err}
	}

	if err := responses(d, c.Responses); err != nil {
		return &errpath.ErrField{Field: "responses", Err: err}
	}

	if err := parameters(d, c.Parameters); err != nil {
		return &errpath.ErrField{Field: "parameters", Err: err}
	}

	if err := requestBodies(d, c.RequestBodies); err != nil {
		return &errpath.ErrField{Field: "requestBodies", Err: err}
	}

	if err := headers(d, c.Headers, ""); err != nil {
		return &errpath.ErrField{Field: "headers", Err: err}
	}

	if err := callbacks(d, c.Callbacks, ""); err != nil {
		return &errpath.ErrField{Field: "callbacks", Err: err}
	}

	for name, pi := range c.PathItems.ByIndex() {
		if pi.Ref != nil {
			continue
		}

		if err := pathItem(d, pi.Value, goName(name)); err != nil {
			return &errpath.ErrField{Field: "pathItems", Err: &errpath.ErrKey{Key: name, Err: err}}
		}
	}

	return nil
}
