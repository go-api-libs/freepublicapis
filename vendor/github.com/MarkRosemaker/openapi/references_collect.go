package openapi

import (
	"net/url"
	"strconv"
	"strings"
)

// escapeToken escapes a key as a token of a JSON pointer, as ~1pets for /pets.
var escapeToken = strings.NewReplacer("~", "~0", "/", "~1")

// pointer is the JSON pointer the identifier of a reference holds: as the fragment of a URI, it may have characters
// percent-encoded, as the braces in #/paths/~1pets~1%7Bid%7D.
func pointer(identifier string) string {
	if p, err := url.PathUnescape(identifier); err == nil {
		return p
	}

	return identifier
}

func (l *loader) collectPaths(ps Paths, ref ref) {
	for path, p := range ps.ByIndex() {
		l.collectPathItem(p, append(ref, string(path)))
	}
}

func (l *loader) collectWebhooks(ws Webhooks, ref ref) {
	for name, w := range ws.ByIndex() {
		l.collectPathItemRef(w, append(ref, name))
	}
}

func (l *loader) collectOperation(o *Operation, ref ref) {
	l.collectParameterList(o.Parameters, append(ref, "parameters"))

	if o.RequestBody != nil {
		l.collectRequestBodyRef(o.RequestBody, append(ref, "requestBody"))
	}

	for code, r := range o.Responses.ByIndex() {
		l.collectResponseRef(r, append(ref, "responses", string(code)))
	}

	l.collectCallbackRefs(o.Callbacks, append(ref, "callbacks"))
}

func (l *loader) collectParameterList(ps ParameterList, ref ref) {
	for i, p := range ps {
		if p != nil { // a null, which resolveParameterList reports
			l.collectParameterRef(p, append(ref, strconv.Itoa(i)))
		}
	}
}

func (l *loader) collectContent(c Content, ref ref) {
	for mr, mt := range c.ByIndex() {
		ref := append(ref, string(mr))

		if mt.Schema != nil {
			l.collectSchema(mt.Schema, append(ref, "schema"))
		}

		l.collectExamples(mt.Examples, append(ref, "examples"))

		for name, e := range mt.Encoding.ByIndex() {
			l.collectHeaders(e.Headers, append(ref, "encoding", name, "headers"))
		}
	}
}

func (l *loader) collectSchemaList(ss SchemaList, ref ref) {
	for i, s := range ss {
		if s != nil { // a null, which resolveSchemaList reports
			l.collectSchema(s, append(ref, strconv.Itoa(i)))
		}
	}
}
