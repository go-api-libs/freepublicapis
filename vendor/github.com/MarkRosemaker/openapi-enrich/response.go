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
	"github.com/MarkRosemaker/errpath"
	"github.com/MarkRosemaker/openapi"
	merge "github.com/MarkRosemaker/openapi-merge"
	"github.com/go-api-libs/api/jsonld"
	"github.com/go-api-libs/api/nextflight"
)

// buildResponse constructs an openapi.Response from an observed HTTP response; existing is the response the document
// already has for it, or nil, whose HTML media type may say what values its page carries, see [ExtensionHTML].
//
// It also returns the JSON its schema describes: the body, or what a page carries, for enums to grow from.
func buildResponse(resp *cassette.Response, existing *openapi.Response) (*openapi.Response, []byte, error) {
	description := http.StatusText(resp.StatusCode)
	if description == "" {
		description = "response"
	}

	r := &openapi.Response{Description: description}

	ct := resp.Headers.Get("Content-Type")
	if ct == "" || len(resp.Body) == 0 && !resp.BodyOmitted {
		return r, resp.Body, nil
	}

	mediaType, _, err := mime.ParseMediaType(ct)
	if err != nil {
		return r, resp.Body, nil
	}

	switch {
	case !cassette.IsText(mediaType):
		// a zip, a PDF, an image or the like, which the recording does not keep
		r.Content = openapi.Content{}
		r.Content.Set(openapi.MediaRange(mediaType), &openapi.MediaType{Schema: binarySchema()})

	case isJSONMediaType(mediaType):
		schema, err := jsonBodySchema(resp.Body, existing, mediaType)
		if err != nil {
			return nil, nil, fmt.Errorf("creating schema from JSON: %w", err)
		}

		r.Content = openapi.Content{}
		r.Content.Set(openapi.MediaRange(mediaType), &openapi.MediaType{
			Schema: schema,
		})

	case cassette.IsText(mediaType) && isJSONValue(resp.Body):
		// JSON that calls itself something else, as LeetCode's problem lists call themselves text/html
		schema, err := jsonBodySchema(resp.Body, existing, mediaType)
		if err != nil {
			return nil, nil, fmt.Errorf("creating schema from JSON: %w", err)
		}

		r.Content = openapi.Content{}
		r.Content.Set(openapi.MediaRange(mediaType), &openapi.MediaType{
			Schema:     schema,
			Extensions: openapi.Extensions(`{"` + ExtensionJSON + `":true}`),
		})

	case isXMLMediaType(mediaType):
		schema, err := newSchemaFromXML(resp.Body)
		if err != nil {
			return nil, nil, fmt.Errorf("creating schema from XML: %w", err)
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
		sources, err := htmlSourcesOf(existing, mediaType)
		if err != nil {
			return nil, nil, err
		}

		mt, data, err := htmlMediaType(resp.Body, sources)
		if err != nil {
			return nil, nil, err
		}

		r.Content = openapi.Content{}
		r.Content.Set(openapi.MediaRange(mediaType), mt)

		return r, data, nil
	}

	return r, resp.Body, nil
}

// ExtensionJSON marks a media type whose body is JSON whatever it says: a client decodes it as JSON.
const ExtensionJSON = "x-json"

// isJSONValue reports whether body is a JSON object or array, which no HTML, XML or plain text is.
func isJSONValue(body []byte) bool {
	body = bytes.TrimSpace(body)

	return len(body) > 0 && (body[0] == '{' || body[0] == '[') && jsontext.Value(body).IsValid()
}

func isJSONMediaType(mediaType string) bool {
	return mediaType == "application/json" ||
		strings.HasSuffix(mediaType, "+json") ||
		strings.Contains(mediaType, "/json")
}

// ExtensionJSONLD marks an HTML media type whose schema is that of the JSON-LD the page carries, a JSON array of what
// its <script type="application/ld+json"> elements hold, not of the page itself: a client decodes that data from it.
const ExtensionJSONLD = "x-json-ld"

// htmlMediaType is the media type of an HTML page: with the schema of the values sources say it carries, if they say
// any, see [ExtensionHTML], else with that of the JSON-LD it carries, if it carries any.
//
// The items of JSON-LD are typed by their @type, a ProfilePage beside a VideoObject sharing little but it, so the
// schema is a union of an object for each @type, pinned to it and titled with it, for a client to decode each item
// into its own type; items of one @type alone are that object.
//
// It also returns the JSON the schema describes.
func htmlMediaType(body []byte, sources htmlSources) (*openapi.MediaType, []byte, error) {
	if sources != nil {
		return htmlValues(body, sources)
	}

	var groups ldGroups
	if err := jsonld.Each(bytes.NewReader(body), groups.add); err != nil {
		return nil, nil, fmt.Errorf("reading the page's JSON-LD: %w", err)
	}

	items, err := groups.schema()
	if err != nil {
		return nil, nil, err
	}

	if items == nil {
		return &openapi.MediaType{}, nil, nil
	}

	return &openapi.MediaType{
		Schema:     &openapi.Schema{Type: openapi.TypeArray, Items: items},
		Extensions: openapi.Extensions(`{"` + ExtensionJSONLD + `":true}`),
	}, groups.json(), nil
}

// htmlValues is the media type of an HTML page that carries the values sources say, with the schema of an object of a
// property for each the page has: a value the page lacks, such as a profile's current story when there is none, is
// left out, which leaves every property optional.
func htmlValues(body []byte, sources htmlSources) (*openapi.MediaType, []byte, error) {
	var groups ldGroups

	p, err := nextflight.Read(bytes.NewReader(body), nextflight.WithJSONLD(groups.add))
	if err != nil {
		return nil, nil, fmt.Errorf("reading the page: %w", err)
	}

	obj := &openapi.Schema{Type: openapi.TypeObject, Properties: openapi.Schemas{}}

	var data bytes.Buffer

	data.WriteByte('{')

	for _, src := range sources {
		var v jsontext.Value

		switch {
		case src.JSONLD:
			if len(groups) > 0 {
				v = groups.json()
			}
		default:
			if v, _, err = src.NextFlight.find(p); err != nil {
				return nil, nil, &errpath.ErrKey{Key: src.name, Err: err}
			}
		}

		if v == nil {
			continue
		}

		schema, err := valueSchema(v, src, groups)
		if err != nil {
			return nil, nil, &errpath.ErrKey{Key: src.name, Err: err}
		}

		obj.Properties.Set(src.name, schema)

		if data.Len() > 1 {
			data.WriteByte(',')
		}

		name, err := jsontext.AppendQuote(nil, src.name)
		if err != nil {
			return nil, nil, err
		}

		data.Write(name)
		data.WriteByte(':')
		data.Write(v)
	}

	data.WriteByte('}')

	ext, err := sources.extension()
	if err != nil {
		return nil, nil, err
	}

	return &openapi.MediaType{Schema: obj, Extensions: ext}, data.Bytes(), nil
}

// jsonBodySchema is the schema inferred from body, read position by position where existing, the response the document
// has, or nil, declares a tuple of its length: alone, the World Bank's [page details, null] reads as a list of objects.
func jsonBodySchema(body []byte, existing *openapi.Response, mediaType string) (*openapi.Schema, error) {
	s, err := newSchemaFromJSON(body)
	if err != nil || s.Items == nil || existing == nil || existing.Content[openapi.MediaRange(mediaType)] == nil {
		return s, err
	}

	declared := deref(existing.Content[openapi.MediaRange(mediaType)].Schema)
	if declared == nil || len(declared.PrefixItems) == 0 {
		return s, nil
	}

	var elems []jsontext.Value
	if err := json.Unmarshal(body, &elems); err != nil {
		return nil, err
	}

	if len(elems) != len(declared.PrefixItems) {
		return s, nil
	}

	tuple := &openapi.Schema{Type: openapi.TypeArray, PrefixItems: make(openapi.SchemaList, len(elems))}
	for i, elem := range elems {
		if tuple.PrefixItems[i], err = newSchemaFromJSON(elem); err != nil {
			return nil, err
		}
	}

	return tuple, nil
}

// valueSchema is the schema of the value v the page carries at src, inferred as JSON is, and that of its JSON-LD as
// groups are, an array of items typed by their @type.
func valueSchema(v jsontext.Value, src htmlSource, groups ldGroups) (*openapi.Schema, error) {
	if !src.JSONLD {
		return newSchemaFromJSON(v)
	}

	items, err := groups.schema()
	if err != nil {
		return nil, err
	}

	return &openapi.Schema{Type: openapi.TypeArray, Items: items}, nil
}

// ldGroups are the JSON-LD items of a page, grouped by their @type.
type ldGroups []*ldGroup

// add adds the JSON-LD item dec holds to its group.
func (gs *ldGroups) add(dec *jsontext.Decoder) error {
	v, err := dec.ReadValue()
	if err != nil {
		return err
	}

	typ := ldType(v)

	i := slices.IndexFunc(*gs, func(g *ldGroup) bool { return g.typ == typ })
	if i < 0 {
		i = len(*gs)
		*gs = append(*gs, &ldGroup{typ: typ})
	}

	(*gs)[i].items = append((*gs)[i].items, bytes.Clone(v))

	return nil
}

// json is the items of the groups, as a JSON array.
func (gs ldGroups) json() []byte {
	var items [][]byte

	for _, g := range gs {
		for _, v := range g.items {
			items = append(items, v)
		}
	}

	return append(append([]byte{'['}, bytes.Join(items, []byte{','})...), ']')
}

// schema is the schema of an item of the groups, a union of an object for each if there are several, or nil if there
// are none.
func (gs ldGroups) schema() (*openapi.Schema, error) {
	if len(gs) == 0 {
		return nil, nil
	}

	var variants openapi.SchemaList

	for _, g := range gs {
		item, err := g.schema()
		if err != nil {
			return nil, fmt.Errorf("creating schema from the page's JSON-LD: %w", err)
		}

		variants = append(variants, item)
	}

	if len(variants) == 1 {
		return variants[0], nil
	}

	return &openapi.Schema{OneOf: variants}, nil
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
