package ir

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/MarkRosemaker/openapi"
)

// extensionHTML marks an HTML media type whose schema is that of values the page carries, an object of a property for
// each, and names where on the page each is, as openapi-enrich writes it.
const extensionHTML = "x-html"

// HTMLSource is where on an HTML page a value is, and the property of the page's schema that holds it: one of JSONLD,
// Member and Props is set, as in github.com/go-api-libs/api/nextflight.Source.
type HTMLSource struct {
	Name   string `json:"name,omitzero"`
	JSONLD bool   `json:"jsonLD,omitzero"`
	Member string `json:"member,omitzero"`
	Props  string `json:"props,omitzero"`
}

// Literal is the source as a nextflight.Source literal, without its type.
func (s HTMLSource) Literal() string {
	fields := []string{"Name: " + strconv.Quote(s.Name)}

	switch {
	case s.JSONLD:
		fields = append(fields, "JSONLD: true")
	case s.Member != "":
		fields = append(fields, "Member: "+strconv.Quote(s.Member))
	case s.Props != "":
		fields = append(fields, "Props: "+strconv.Quote(s.Props))
	}

	return "{" + strings.Join(fields, ", ") + "}"
}

// HTMLSourcesLiteral is the response's sources as a []nextflight.Source literal, see [Response.HTMLSources].
func (r Response) HTMLSourcesLiteral() string { return htmlSourcesLiteral(r.HTMLSources) }

// HTMLSuccessLiteral is the sources of the operation's success as a []nextflight.Source literal, see
// [Operation.HTMLSuccess].
func (op Operation) HTMLSuccessLiteral() string { return htmlSourcesLiteral(op.HTMLSuccess()) }

func htmlSourcesLiteral(sources []HTMLSource) string {
	lits := make([]string, len(sources))
	for i, s := range sources {
		lits[i] = s.Literal()
	}

	return "[]nextflight.Source{" + strings.Join(lits, ", ") + "}"
}

// extensionJSON marks a media type whose body is JSON whatever it says, as openapi-enrich marks one recorded so:
// LeetCode answers /api/problems/all/ with JSON it calls text/html.
const extensionJSON = "x-json"

// isJSONBody reports whether a body of the media type mediaType, described by mt, is JSON: the media type says so, or
// mt is marked x-json.
func isJSONBody(mediaType string, mt *openapi.MediaType) bool {
	return strings.Contains(mediaType, "json") || hasExtension(mt, extensionJSON)
}

// hasExtension reports whether mt has the extension name.
func hasExtension(mt *openapi.MediaType, name string) bool {
	if len(mt.Extensions) == 0 {
		return false
	}

	var ext map[string]jsontext.Value

	return json.Unmarshal(mt.Extensions, &ext) == nil && ext[name] != nil
}

// htmlSourcesOf are the sources mt's x-html names, in its order, or nil if it has none. It fails on one that names no
// place on the page, or more than one. A value no page recorded so far carried has no property in the schema yet, but
// is still looked for: a page that carries it fails to decode, as strictly as a new member does.
func htmlSourcesOf(mt *openapi.MediaType) ([]HTMLSource, error) {
	if !hasExtension(mt, extensionHTML) {
		return nil, nil
	}

	var ext map[string]jsontext.Value
	if err := json.Unmarshal(mt.Extensions, &ext); err != nil {
		return nil, err
	}

	dec := jsontext.NewDecoder(bytes.NewReader(ext[extensionHTML]))
	if tkn, err := dec.ReadToken(); err != nil {
		return nil, fmt.Errorf("%s: %w", extensionHTML, err)
	} else if tkn.Kind() != '{' {
		return nil, fmt.Errorf("%s: got %s, want an object", extensionHTML, tkn.Kind())
	}

	var sources []HTMLSource

	for dec.PeekKind() != '}' {
		tkn, err := dec.ReadToken()
		if err != nil {
			return nil, fmt.Errorf("%s: %w", extensionHTML, err)
		}

		var src struct {
			JSONLD     bool `json:"jsonLD,omitzero"`
			NextFlight *struct {
				Member string `json:"member,omitzero"`
				Props  string `json:"props,omitzero"`
			} `json:"nextFlight,omitzero"`
		}

		name := tkn.String()
		if err := json.UnmarshalDecode(dec, &src, json.RejectUnknownMembers(true)); err != nil {
			return nil, fmt.Errorf("%s: %s: %w", extensionHTML, name, err)
		}

		s := HTMLSource{Name: name, JSONLD: src.JSONLD}
		if src.NextFlight != nil {
			s.Member, s.Props = src.NextFlight.Member, src.NextFlight.Props
		}

		places := 0

		for _, set := range []bool{s.JSONLD, s.Member != "", s.Props != ""} {
			if set {
				places++
			}
		}

		if places != 1 {
			return nil, fmt.Errorf("%s: %s: names %d places on the page, want one", extensionHTML, name, places)
		}

		sources = append(sources, s)
	}

	if len(sources) == 0 {
		return nil, errors.New(extensionHTML + ": names no value")
	}

	return sources, nil
}
