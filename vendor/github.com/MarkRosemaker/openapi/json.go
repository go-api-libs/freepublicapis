package openapi

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"

	"github.com/MarkRosemaker/jsonutil"
)

// errNull is for a null in a list of objects, which reads as a nil pointer.
var errNull = errors.New("must not be null")

var jsonOpts = json.JoinOptions([]json.Options{
	// unevaluatedProperties is set to false in most objects according to the OpenAPI specification
	// also protect against deleting unknown fields when overwriting later
	json.RejectUnknownMembers(true),
	json.WithMarshalers(json.JoinMarshalers(
		json.MarshalToFunc(jsonutil.URLMarshal),
		json.MarshalToFunc(patternMarshal),
	)),
	json.WithUnmarshalers(json.JoinUnmarshalers(
		json.UnmarshalFromFunc(jsonutil.URLUnmarshal),
		json.UnmarshalFromFunc(patternUnmarshal),
	)),
	json.Deterministic(true),  // a map writes its keys sorted, so writing twice gives the same file
	jsontext.WithIndent("  "), // indent with two spaces
}...)
