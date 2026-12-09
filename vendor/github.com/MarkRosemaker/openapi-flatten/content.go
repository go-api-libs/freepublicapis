package flatten

import (
	"github.com/MarkRosemaker/errpath"
	"github.com/MarkRosemaker/openapi"
)

// content flattens the media types of what is named rspOrReqBodyName, of the kind tp. Where noun is not "", it is what
// the operation reads, and a schema is named after it, if it can be.
func content(d *openapi.Document, c openapi.Content,
	rspOrReqBodyName, tp, noun string, alwaysMove bool,
) error {
	for mr, mt := range c.ByIndex() {
		if err := mediaType(d, mt, nameMediaType(rspOrReqBodyName, tp), noun, alwaysMove); err != nil {
			return &errpath.ErrKey{Key: string(mr), Err: err}
		}
	}

	return nil
}
