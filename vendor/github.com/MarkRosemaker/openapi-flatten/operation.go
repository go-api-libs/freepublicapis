package flatten

import (
	"github.com/MarkRosemaker/errpath"
	"github.com/MarkRosemaker/openapi"
)

// operation flattens o, what it is sent and answers and its callbacks, naming what it moves after opID.
func operation(d *openapi.Document, o *openapi.Operation, opID string) error {
	if err := parameterList(d, o.Parameters); err != nil {
		return &errpath.ErrField{Field: "parameters", Err: err}
	}

	if o.RequestBody != nil {
		if err := requestBodyRef(d, o.RequestBody, nameRequestBody(opID)); err != nil {
			return &errpath.ErrField{Field: "requestBody", Err: err}
		}
	}

	if err := operationResponses(d, o.Responses, opID); err != nil {
		return &errpath.ErrField{Field: "responses", Err: err}
	}

	if err := callbacks(d, o.Callbacks, opID); err != nil {
		return &errpath.ErrField{Field: "callbacks", Err: err}
	}

	return nil
}
