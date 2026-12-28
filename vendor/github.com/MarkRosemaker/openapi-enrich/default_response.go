package enrich

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"mime"

	"github.com/MarkRosemaker/cassette"
	"github.com/MarkRosemaker/openapi"
)

// fitsResponse reports whether the body of resp is one the declared response r describes: a JSON object whose
// members its schema declares, all it requires among them. An error an operation answers with a status it does not
// declare is then the operation's default response, as the specification says, and needs no response of its own,
// with a type of its own for the same error.
func fitsResponse(r *openapi.Response, resp *cassette.Response) bool {
	if r == nil {
		return false
	}

	mediaType, _, err := mime.ParseMediaType(resp.Headers.Get("Content-Type"))
	if err != nil {
		return false
	}

	mt, ok := r.Content[openapi.MediaRange(mediaType)]
	if !ok || mt.Schema == nil {
		return false
	}

	s := deref(mt.Schema)
	if s == nil || len(s.Properties) == 0 {
		return false
	}

	var body map[string]jsontext.Value
	if err := json.Unmarshal(resp.Body, &body); err != nil {
		return false
	}

	for k := range body {
		if _, ok := s.Properties[k]; !ok {
			return false
		}
	}

	for _, k := range s.Required {
		if _, ok := body[k]; !ok {
			return false
		}
	}

	return true
}
