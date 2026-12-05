package enrich

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"

	"github.com/MarkRosemaker/errpath"
	"github.com/MarkRosemaker/openapi"
	"github.com/go-api-libs/api/nextflight"
)

// ExtensionHTML marks an HTML media type whose schema is that of values the page carries, not of the page itself: an
// object of a property for each, which a client reads from the page. The extension is an object of the same names,
// each saying where on the page its value is, as an [HTMLSource], in the order of the properties. It is written by
// hand, and openapi-enrich infers the schema of each value from the pages recorded, e.g.
//
//	"x-html": {
//	  "linkedData": {"jsonLD": true},
//	  "profile": {"nextFlight": {"member": "publicProfile"}},
//	  "liveStory": {"nextFlight": {"props": "PublishProfileLiveStory"}}
//	}
const ExtensionHTML = "x-html"

// HTMLSource is where on a page a value is: one of its fields is set.
type HTMLSource struct {
	// JSONLD is the page's JSON-LD, an array of what its <script type="application/ld+json"> elements hold.
	JSONLD bool `json:"jsonLD,omitzero"`
	// NextFlight is a value of the data a Next.js page is rendered from, see package nextflight.
	NextFlight *NextFlightSource `json:"nextFlight,omitzero"`
}

// NextFlightSource is a value of the React Server Components payload of a Next.js page: one of its fields is set.
type NextFlightSource struct {
	// Member is the value of the first member of that name.
	Member string `json:"member,omitzero"`
	// Props are the props of the first element of the client component the payload imports by that name.
	Props string `json:"props,omitzero"`
}

// htmlSource is an HTMLSource and the name of its value.
type htmlSource struct {
	HTMLSource

	name string
}

// htmlSources are the sources an [ExtensionHTML] holds, in its order.
type htmlSources []htmlSource

// htmlSourcesOf are the sources the HTML media type mediaType of r names, or nil if r is nil or names none.
func htmlSourcesOf(r *openapi.Response, mediaType string) (htmlSources, error) {
	if r == nil {
		return nil, nil
	}

	mt, ok := r.Content[openapi.MediaRange(mediaType)]
	if !ok || len(mt.Extensions) == 0 {
		return nil, nil
	}

	var ext struct {
		HTML jsontext.Value `json:"x-html"`
	}

	if err := json.Unmarshal(mt.Extensions, &ext); err != nil {
		return nil, err
	}

	if len(ext.HTML) == 0 {
		return nil, nil
	}

	sources, err := parseHTMLSources(ext.HTML)
	if err != nil {
		return nil, &errpath.ErrField{Field: ExtensionHTML, Err: err}
	}

	return sources, nil
}

// parseHTMLSources parses the value of an [ExtensionHTML], keeping its order.
func parseHTMLSources(v jsontext.Value) (htmlSources, error) {
	dec := jsontext.NewDecoder(bytes.NewReader(v))

	if tkn, err := dec.ReadToken(); err != nil {
		return nil, err
	} else if tkn.Kind() != '{' {
		return nil, fmt.Errorf("got %s, want an object", tkn.Kind())
	}

	var sources htmlSources

	for dec.PeekKind() != '}' {
		tkn, err := dec.ReadToken()
		if err != nil {
			return nil, err
		}

		src := htmlSource{name: tkn.String()}
		if err := json.UnmarshalDecode(dec, &src.HTMLSource, json.RejectUnknownMembers(true)); err != nil {
			return nil, &errpath.ErrKey{Key: src.name, Err: err}
		}

		if err := src.validate(); err != nil {
			return nil, &errpath.ErrKey{Key: src.name, Err: err}
		}

		sources = append(sources, src)
	}

	if len(sources) == 0 {
		return nil, errors.New("names no value")
	}

	return sources, nil
}

// validate checks that the source says where its value is, in one way.
func (s HTMLSource) validate() error {
	switch {
	case s.JSONLD && s.NextFlight != nil:
		return errors.New("both jsonLD and nextFlight")
	case s.JSONLD:
		return nil
	case s.NextFlight == nil:
		return errors.New("neither jsonLD nor nextFlight")
	case s.NextFlight.Member != "" && s.NextFlight.Props != "":
		return errors.New("nextFlight: both member and props")
	case s.NextFlight.Member == "" && s.NextFlight.Props == "":
		return errors.New("nextFlight: neither member nor props")
	default:
		return nil
	}
}

// extension is the media type's extensions that hold the sources.
func (sources htmlSources) extension() (openapi.Extensions, error) {
	var buf bytes.Buffer

	enc := jsontext.NewEncoder(&buf)

	for _, tkn := range []jsontext.Token{jsontext.BeginObject, jsontext.String(ExtensionHTML), jsontext.BeginObject} {
		if err := enc.WriteToken(tkn); err != nil {
			return nil, err
		}
	}

	for _, src := range sources {
		if err := enc.WriteToken(jsontext.String(src.name)); err != nil {
			return nil, err
		}

		if err := json.MarshalEncode(enc, src.HTMLSource); err != nil {
			return nil, err
		}
	}

	for range 2 {
		if err := enc.WriteToken(jsontext.EndObject); err != nil {
			return nil, err
		}
	}

	return openapi.Extensions(bytes.TrimSpace(buf.Bytes())), nil
}

// find is the value the source names in p.
func (s *NextFlightSource) find(p *nextflight.Payload) (jsontext.Value, bool, error) {
	if s.Member != "" {
		return p.Member(s.Member)
	}

	return p.Props(s.Props)
}
