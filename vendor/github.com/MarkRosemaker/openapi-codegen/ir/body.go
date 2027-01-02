package ir

import (
	"strconv"
	"strings"

	"github.com/MarkRosemaker/cassette"
	"github.com/MarkRosemaker/openapi"
)

// octetStream is the media type of bytes of no kind in particular.
const octetStream = "application/octet-stream"

// rawBody is the body of a request that sends an [io.Reader] as it is, nil where rb's first media type with a schema
// is of another kind, or none is binary.
func rawBody(rb *openapi.RequestBody) *ReqBody {
	var types []string

	for mr, mt := range rb.Content.ByIndex() {
		if !isRaw(string(mr), mt) {
			if mt.Schema != nil && len(types) == 0 {
				return nil
			}

			continue
		}

		types = append(types, string(mr))
	}

	if len(types) == 0 {
		return nil
	}

	body := &ReqBody{TypeName: "io.Reader", ContentType: types[0], Required: rb.Required, Raw: true}
	if len(types) > 1 || strings.Contains(types[0], "*") {
		body.ChooseFrom = types
	}

	return body
}

// isRaw reports whether a body of media type mr is sent as it is: one whose schema is a binary string, or, as OpenAPI
// 3.1 writes it, one without a schema that is neither text nor a form.
func isRaw(mr string, mt *openapi.MediaType) bool {
	if isJSONBody(mr, mt) || strings.HasPrefix(mr, "multipart/") || mr == "application/x-www-form-urlencoded" {
		return false
	}

	if mt.Schema == nil {
		return !cassette.IsText(mr)
	}

	s := deref(mt.Schema)

	return s.Type == openapi.TypeString && s.Format == openapi.FormatBinary
}

// ChooseType reports whether the caller gives the media type of the body.
func (b ReqBody) ChooseType() bool { return len(b.ChooseFrom) > 0 }

// SampleType is a media type the body may be sent as: the one declared, or, for a range, one within it.
func (b ReqBody) SampleType() string {
	switch kind, sub, _ := strings.Cut(b.ContentType, "/"); {
	case kind == "*":
		return octetStream
	case sub == "*":
		return kind + "/plain"
	default:
		return b.ContentType
	}
}

// ContentTypeExpr is the Go expression of the media type the body is sent as.
func (b ReqBody) ContentTypeExpr() string {
	if b.ChooseType() {
		return b.TypeArg
	}

	return strconv.Quote(b.ContentType)
}

// HasRawBodies reports whether any operation sends a body as it is.
func (doc Document) HasRawBodies() bool {
	for _, op := range doc.Operations {
		if op.RequestBody != nil && op.RequestBody.Raw {
			return true
		}
	}

	return false
}

// BodyArg is the argument of a request body, where op has one, of a call that gives only what it must: nil for an
// optional one.
func (doc Document) BodyArg(op Operation) string {
	switch {
	case op.RequestBody == nil:
		return ""
	case op.RequestBody.Required:
		return doc.BodyGiven(op)
	case op.RequestBody.ChooseType():
		return `, "", nil`
	default:
		return ", nil"
	}
}

// BodyGiven is BodyArg with a body given, an optional one too.
func (doc Document) BodyGiven(op Operation) string {
	b := op.RequestBody

	switch {
	case b.Raw:
		return op.rawArg(`strings.NewReader("body")`)
	case b.Required:
		return ", " + doc.MinimalLiteral(b.TypeName)
	default:
		return ", new(" + doc.MinimalLiteral(b.TypeName) + ")"
	}
}

// rawArg is the argument of a raw body, the expression body, after its media type where the caller chooses it.
func (op Operation) rawArg(body string) string {
	if op.RequestBody.ChooseType() {
		return ", " + strconv.Quote(op.RequestBody.SampleType()) + ", " + body
	}

	return ", " + body
}
