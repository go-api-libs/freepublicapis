package enrich

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"strings"

	"github.com/MarkRosemaker/cassette"
	"github.com/MarkRosemaker/openapi"
)

// ExtensionRefusal names, at the document's root, the schema of a refusal the API answers with a success status in
// place of the data, as Alpha Vantage's {"Information": "…"} past the day's limit: {"x-refusal": {"$ref": "#/components/schemas/Notice"}}.
const ExtensionRefusal = "x-refusal"

// refusalSchema is the schema the document's x-refusal names, or nil.
func refusalSchema(doc *openapi.Document) *openapi.Schema {
	if len(doc.Extensions) == 0 {
		return nil
	}

	var ext struct {
		Refusal *struct {
			Ref string `json:"$ref"`
		} `json:"x-refusal"`
	}

	if json.Unmarshal(doc.Extensions, &ext) != nil || ext.Refusal == nil {
		return nil
	}

	name, ok := strings.CutPrefix(ext.Refusal.Ref, "#/components/schemas/")
	if !ok {
		return nil
	}

	s, ok := doc.Components.Schemas[name]
	if !ok {
		return nil
	}

	return deref(s)
}

// isRefusal reports whether resp is a success whose JSON body is a refusal: an object with a member, each a property of refusal.
func isRefusal(refusal *openapi.Schema, resp *cassette.Response) bool {
	if refusal == nil || resp.StatusCode < 200 || resp.StatusCode >= 300 || !isJSONValue(resp.Body) {
		return false
	}

	var members map[string]jsontext.Value
	if json.Unmarshal(resp.Body, &members) != nil || len(members) == 0 {
		return false
	}

	for name := range members {
		if _, ok := refusal.Properties[name]; !ok {
			return false
		}
	}

	return true
}
