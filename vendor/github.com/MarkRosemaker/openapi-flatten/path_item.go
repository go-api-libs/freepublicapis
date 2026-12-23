package flatten

import (
	"cmp"

	"github.com/MarkRosemaker/errpath"
	"github.com/MarkRosemaker/openapi"
)

// pathItem flattens the parameters and operations of pi. An operation without an ID is named name, as a webhook's is
// after the webhook, where name is not "".
func pathItem(d *openapi.Document, pi *openapi.PathItem, name string) error {
	if err := parameterList(d, pi.Parameters); err != nil {
		return &errpath.ErrField{Field: "parameters", Err: err}
	}

	for method, op := range pi.Operations {
		if err := operation(d, op, cmp.Or(op.OperationID, name)); err != nil {
			return &errpath.ErrField{Field: method, Err: err}
		}
	}

	return nil
}
