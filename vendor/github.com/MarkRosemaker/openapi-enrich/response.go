package enrich

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"mime"
	"net/http"
	"slices"
	"strings"

	"github.com/MarkRosemaker/cassette"
	"github.com/MarkRosemaker/openapi"
	merge "github.com/MarkRosemaker/openapi-merge"
	"github.com/go-api-libs/api/jsonld"
)

// buildResponse constructs an openapi.Response from an observed HTTP response.
func buildResponse(resp *cassette.Response) (*openapi.Response, error) {
	description := http.StatusText(resp.StatusCode)
	if description == "" {
		description = "response"
	}

	r := &openapi.Response{Description: description}

	ct := resp.Headers.Get("Content-Type")
	if ct == "" || len(resp.Body) == 0 && !resp.BodyOmitted {
		return r, nil
	}

	mediaType, _, err := mime.ParseMediaType(ct)
	if err != nil {
		return r, nil
	}

	switch {
	case !cassette.IsText(mediaType):
		// a zip, a PDF, an image or the like, which the recording does not keep
		r.Content = openapi.Content{}
		r.Content.Set(openapi.MediaRange(mediaType), &openapi.MediaType{Schema: binarySchema()})

	case isJSONMediaType(mediaType):
		schema, err := newSchemaFromJSON(resp.Body)
		if err != nil {
			return nil, fmt.Errorf("creating schema from JSON: %w", err)
		}

		r.Content = openapi.Content{}
		r.Content.Set(openapi.MediaRange(mediaType), &openapi.MediaType{
			Schema: schema,
		})

	case isXMLMediaType(mediaType):
		schema, err := newSchemaFromXML(resp.Body)
		if err != nil {
			return nil, fmt.Errorf("creating schema from XML: %w", err)
		}

		r.Content = openapi.Content{}
		r.Content.Set(openapi.MediaRange(mediaType), &openapi.MediaType{Schema: schema})

	case mediaType == "text/plain":
		bodyStr := strings.TrimSpace(string(resp.Body))
		if !strings.EqualFold(bodyStr, description) {
			r.Content = openapi.Content{}
			r.Content.Set(openapi.MediaRange(mediaType), &openapi.MediaType{
				Schema: &openapi.Schema{Type: openapi.TypeString},
			})
		}

	case mediaType == "text/html":
		mt, err := htmlMediaType(resp.Body)
		if err != nil {
			return nil, err
		}

		r.Content = openapi.Content{}
		r.Content.Set(openapi.MediaRange(mediaType), mt)
	}

	return r, nil
}

func isJSONMediaType(mediaType string) bool {
	return mediaType == "application/json" ||
		strings.HasSuffix(mediaType, "+json") ||
		strings.Contains(mediaType, "/json")
}

// ExtensionJSONLD marks an HTML media type whose schema is that of the JSON-LD the page carries, a JSON array of what
// its <script type="application/ld+json"> elements hold, not of the page itself: a client decodes that data from it.
const ExtensionJSONLD = "x-json-ld"

// htmlMediaType is the media type of an HTML page: with the schema of the JSON-LD it carries, if it carries any.
//
// The items of JSON-LD are typed by their @type, a ProfilePage beside a VideoObject sharing little but it, so the
// schema is a union of an object for each @type, pinned to it and titled with it, for a client to decode each item
// into its own type; items of one @type alone are that object.
func htmlMediaType(body []byte) (*openapi.MediaType, error) {
	var groups []*ldGroup

	if err := jsonld.Each(bytes.NewReader(body), func(dec *jsontext.Decoder) error {
		v, err := dec.ReadValue()
		if err != nil {
			return err
		}

		typ := ldType(v)

		i := slices.IndexFunc(groups, func(g *ldGroup) bool { return g.typ == typ })
		if i < 0 {
			i = len(groups)
			groups = append(groups, &ldGroup{typ: typ})
		}

		groups[i].items = append(groups[i].items, bytes.Clone(v))

		return nil
	}); err != nil {
		return nil, fmt.Errorf("reading the page's JSON-LD: %w", err)
	}

	if len(groups) == 0 {
		return &openapi.MediaType{}, nil
	}

	var variants openapi.SchemaList

	for _, g := range groups {
		item, err := g.schema()
		if err != nil {
			return nil, fmt.Errorf("creating schema from the page's JSON-LD: %w", err)
		}

		variants = append(variants, item)
	}

	items := variants[0]
	if len(variants) > 1 {
		items = &openapi.Schema{OneOf: variants}
	}

	return &openapi.MediaType{
		Schema:     &openapi.Schema{Type: openapi.TypeArray, Items: items},
		Extensions: openapi.Extensions(`{"` + ExtensionJSONLD + `":true}`),
	}, nil
}

// ldGroup is the JSON-LD items of one @type.
type ldGroup struct {
	typ   string
	items []jsontext.Value
}

// schema is the schema of the group's items, inferred as JSON is: an object pinned to its @type and titled with it,
// where the items have one.
func (g *ldGroup) schema() (*openapi.Schema, error) {
	items := make([][]byte, len(g.items))
	for i, v := range g.items {
		items[i] = v
	}

	list, err := newSchemaFromJSON(append(append([]byte{'['}, bytes.Join(items, []byte{','})...), ']'))
	if err != nil {
		return nil, err
	}

	// items of one @type, as samples, merge into the one object they share
	item := list.Items
	if merge.IsSamples(item) {
		if merged, ok := mergeHomogeneous(item.AnyOf); ok {
			item = merged
		}
	}

	if item == nil || g.typ == "" || item.Properties["@type"] == nil {
		return item, nil
	}

	pinned, err := json.Marshal(g.typ)
	if err != nil {
		return nil, err
	}

	item.Title = g.typ
	item.Properties["@type"].Const, item.Properties["@type"].Example = pinned, nil

	return item, nil
}

// ldType is the @type of the JSON-LD item v, or "" for an item without one, or with several, which no one value pins.
func ldType(v jsontext.Value) string {
	var item struct {
		Type jsontext.Value `json:"@type"`
	}

	var typ string
	if json.Unmarshal(v, &item) != nil || json.Unmarshal(item.Type, &typ) != nil {
		return ""
	}

	return typ
}
