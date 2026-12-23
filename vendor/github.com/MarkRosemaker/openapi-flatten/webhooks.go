package flatten

import (
	"github.com/MarkRosemaker/errpath"
	"github.com/MarkRosemaker/openapi"
)

// webhooks flattens the operations of each webhook as a path's are, one without an ID named after the webhook.
func webhooks(d *openapi.Document, ws openapi.Webhooks) error {
	for name, pi := range ws.ByIndex() {
		if pi.Ref != nil {
			continue // a component path item, flattened there
		}

		if err := pathItem(d, pi.Value, goName(name)); err != nil {
			return &errpath.ErrKey{Key: name, Err: err}
		}
	}

	return nil
}

// callbacks flattens the operations of each callback as a path's are, one without an ID named after the operation
// opID that makes the callback, if any, and the callback.
func callbacks(d *openapi.Document, cs openapi.CallbackRefs, opID string) error {
	for name, c := range cs.ByIndex() {
		if c.Ref != nil {
			continue // a component callback, flattened there
		}

		for expr, pi := range c.Value.ByIndex() {
			if pi.Ref != nil {
				continue // a component path item, flattened there
			}

			if err := pathItem(d, pi.Value, goName(opID, name)); err != nil {
				return &errpath.ErrKey{Key: name, Err: &errpath.ErrKey{Key: string(expr), Err: err}}
			}
		}
	}

	return nil
}
