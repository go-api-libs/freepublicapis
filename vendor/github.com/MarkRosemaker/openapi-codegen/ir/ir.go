// Package ir builds the intermediate representation of an OpenAPI document, which render's templates turn into code.
package ir

import (
	"cmp"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// Document is the top-level IR type passed to templates.
type Document struct {
	// If enabled, debug mode will record responses that failed to unmarshal.
	Debug bool `json:"debug,omitzero"`
	// Refusal is the type of the refusal the API answers with a success status in place of the data, as the document's
	// x-refusal names it: a body that is one is returned as an error.
	Refusal string `json:"refusal,omitzero"`
	// enums tells what each type holds of an enum, see [Document.UnknownEnum].
	enums *enums
	// RequestEnums are the enum types a request body may hold, each checked before a request is sent.
	RequestEnums []string `json:"requestEnums,omitempty"`
	Title        string   `json:"title,omitzero"`
	Production   bool     `json:"production,omitzero"`
	PackageName  string   `json:"packageName,omitzero"`
	// ImportPath is the generated package's import path, which the package <package>test of a fake imports.
	ImportPath string   `json:"-"`
	BaseURL    URLParts `json:"baseURL,omitzero"`
	// OtherServers are the servers the specification lists after the first: the API is served at each, so a recording
	// made against one is a call to the operation at the same path below it.
	OtherServers []URLParts `json:"otherServers,omitempty"`
	UserAgent    string     `json:"userAgent,omitzero"`
	// UserAgentParam is the required User-Agent header the operations declare, if any: the client then reads the agent
	// from its environment variable, takes one by WithUserAgent, and requires it, as an API that refuses a request whose
	// agent names no contact needs one from the caller.
	UserAgentParam *Param      `json:"userAgentParam,omitzero"`
	Operations     []Operation `json:"operations,omitempty"`
	// Answers are the structs operations return whose success comes in more than one content type.
	Answers                 []Answer `json:"answers,omitempty"`
	GlobalParams            Params   `json:"globalParams,omitempty"`
	Schemas                 []Schema `json:"schemas,omitempty"`
	Auth                    Auth     `json:"security,omitzero"`
	HasURLFields            bool     `json:"hasURLFields,omitzero"`
	HasDurationFields       bool     `json:"hasDurationFields,omitzero"`
	HasDateFields           bool     `json:"hasDateFields,omitzero"`
	HasDateTimeOrIntFields  bool     `json:"hasDateTimeOrIntFields,omitzero"`
	HasStringOrNumberFields bool     `json:"hasStringOrNumberFields,omitzero"`
	// HasUnixTimeFields and HasUnixDateFields are set when every time.Time, or every civil.Date, a JSON body holds is
	// an integer of unix time, so that a marshaler for the type writes them all.
	HasUnixTimeFields bool `json:"hasUnixTimeFields,omitzero"`
	HasUnixDateFields bool `json:"hasUnixDateFields,omitzero"`
	// UnixTimeMembers and UnixDateMembers are, where some date-times, or dates, are integers of unix time and others
	// strings, the names of the object members holding the former: a marshaler for the type writes those alone.
	UnixTimeMembers []string `json:"unixTimeMembers,omitempty"`
	UnixDateMembers []string `json:"unixDateMembers,omitempty"`
	// HasBasicDateFields and BasicDateMembers are the same for dates in ISO 8601's basic form, such as "20260320".
	HasBasicDateFields bool     `json:"hasBasicDateFields,omitzero"`
	BasicDateMembers   []string `json:"basicDateMembers,omitempty"`
	// HasUnixMilliTimeFields and UnixMilliTimeMembers are the same for date-times that are integers of unix milliseconds.
	HasUnixMilliTimeFields bool     `json:"hasUnixMilliTimeFields,omitzero"`
	UnixMilliTimeMembers   []string `json:"unixMilliTimeMembers,omitempty"`
	// HasUnixTextTimeFields and UnixTextTimeMembers are the same for date-times that are strings of unix seconds, such as
	// "1795464914", and HasUnixMilliTextTimeFields and UnixMilliTextTimeMembers for strings of unix milliseconds.
	HasUnixTextTimeFields      bool     `json:"hasUnixTextTimeFields,omitzero"`
	UnixTextTimeMembers        []string `json:"unixTextTimeMembers,omitempty"`
	HasUnixMilliTextTimeFields bool     `json:"hasUnixMilliTextTimeFields,omitzero"`
	UnixMilliTextTimeMembers   []string `json:"unixMilliTextTimeMembers,omitempty"`
	// HasDurationMilliFields and DurationMilliMembers are the same for durations that are integers of milliseconds,
	// beside those of seconds, which HasDurationFields writes and reads.
	HasDurationMilliFields bool     `json:"hasDurationMilliFields,omitzero"`
	DurationMilliMembers   []string `json:"durationMilliMembers,omitempty"`
	// HasStringDateFields and HasStringTimeFields are set when a JSON body holds a civil.Date, or a time.Time, as the
	// type writes it, so that an empty string, which an API may send for one it leaves out, reads as the zero value. A zero
	// date is written as null, since civil.Date would write it as "0000-00-00", which is no date.
	HasStringDateFields bool `json:"hasStringDateFields,omitzero"`
	HasStringTimeFields bool `json:"hasStringTimeFields,omitzero"`

	// HasServerOverrides is true when any path item names a server of its own,
	// which is what the generated serverURL helper is for.
	HasServerOverrides bool `json:"hasServerOverrides,omitzero"`

	// InteractionCalls holds one entry per matched interaction.
	// Populated at code-gen time; not serialized to ir.json (too noisy).
	InteractionCalls InteractionCalls `json:"-"`
	// InteractionClients are the clients beside the plain one that interaction calls are made on, one per server
	// besides the first a recording was made against and set of optional keys it carried.
	InteractionClients []InteractionClient `json:"-"`
}

// InteractionClient is a client of the interactions test that calls another server than the first, or also sends
// optional keys, each set by its Option.
type InteractionClient struct {
	Name string
	// Server is the server it calls, one of [Document.OtherServers]; nil for the first.
	Server  *URLParts
	Options []string
}

// InteractionCalls are the operation calls extracted from the recorded interactions, one per matched interaction.
type InteractionCalls []InteractionCall

// On reports whether a call is made on the client of that variable: one no call is made on is not declared.
func (calls InteractionCalls) On(client string) bool {
	for _, call := range calls {
		if call.Client == client {
			return true
		}
	}

	return false
}

// InteractionCall is one operation call extracted from a recorded interaction.
type InteractionCall struct {
	Op         *Operation         // matched operation
	PathArgs   []string           // Go literal per path param, same order as Op.PathParams
	QueryArgs  []InteractionParam // set query params only (omitted = use nil params)
	HeaderArgs []InteractionParam // set query params only (omitted = use nil params)
	// IsSuccess is true when StatusCode matches one of Op's declared success responses.
	IsSuccess bool
	// ErrorType is the Go type name of the declared error response schema for
	// StatusCode, empty when the operation has no schema for that status (the
	// client falls back to a generic status-string error in that case).
	ErrorType string
	// BodyLiteral is a Go expression for the recorded request body, set
	// whenever Op.RequestBody is non-nil: a composite literal of the
	// request body's type when every field could be expressed that way,
	// falling back to a runtime JSON decode (apitest.MustDecode) for values a
	// literal can't cleanly represent. Either way the replayed request
	// carries the same body the interaction was recorded with, instead of
	// a zero value.
	BodyLiteral string
	// Client is the variable of the client the call is made on: c, or an [InteractionClient] that calls the server
	// the recording was made against and sends the optional keys it carried.
	Client string
}

// InteractionParam is one query param with its Go literal value.
type InteractionParam struct {
	FieldName string // PascalCase field name on the params struct
	Literal   string // Go expression, e.g. `3` or `"abc"`
}

// URLParts holds a decomposed server URL.
type URLParts struct {
	Scheme string `json:"scheme,omitzero"`
	Host   string `json:"host,omitzero"`
	Path   string `json:"path,omitzero"`
}

// Operation represents a single API operation.
type Operation struct {
	// BaseURL is set when the path item names a server of its own, overriding
	// the document's for this operation only.
	BaseURL *URLParts `json:"baseURL,omitzero"`
	// Auth is the scheme whose credential the operation sends, if any.
	Auth AuthScheme `json:"auth,omitzero"`
	// AuthOptional is set if the operation may also be called without credentials, which it sends only where they are set.
	AuthOptional bool `json:"authOptional,omitzero"`
	// Beside is the scheme whose credential the operation sends beside the API key Auth names, if any: as a user's
	// bearer token beside an app's key. It is sent where it is set, and has to be where BesideRequired is set.
	Beside         AuthScheme `json:"beside,omitzero"`
	BesideRequired bool       `json:"besideRequired,omitzero"`
	Name           string     `json:"name,omitzero"`
	Description    string     `json:"description,omitzero"`
	Summary        string     `json:"summary,omitzero"`
	Method         string     `json:"method,omitzero"`
	PathTemplate   string     `json:"pathTemplate,omitzero"`
	// PathQuery is the query the path key fixes, as function=OVERVIEW in /query?function=OVERVIEW, which tells the
	// operation apart from others at its path; its parameters are among FixedParams.
	PathQuery    string   `json:"pathQuery,omitzero"`
	JoinPathArgs []string `json:"joinPathArgs,omitempty"`
	PathParams   Params   `json:"pathParams,omitempty"`
	QueryParams  Params   `json:"queryParams,omitempty"`
	HeaderParams Params   `json:"headerParams,omitempty"`
	// FixedParams are the required parameters the specification pins to one value, which the client sends itself.
	FixedParams     Params    `json:"fixedParams,omitempty"`
	HasParams       bool      `json:"hasParams,omitzero"`
	ParamStructName string    `json:"paramStructName,omitzero"`
	RequestBody     *ReqBody  `json:"requestBody,omitempty"`
	Responses       Responses `json:"responses,omitempty"`
	SuccessReturn   *GoType   `json:"successReturn,omitempty"`
	Deprecated      bool      `json:"deprecated,omitzero"`
	// EmptySuccess is true when the operation's success body is an empty object: the client decodes it, so anything in
	// it is an error, and returns no value; the server writes {}.
	EmptySuccess bool `json:"emptySuccess,omitzero"`
	// RawBytesSuccess is true when the operation's success response has no
	// JSON media type, so SuccessReturn is a raw []byte read directly from
	// the response body rather than a JSON-decoded type. Such operations
	// are generated as a single concrete method, not a generic function.
	RawBytesSuccess bool `json:"rawBytesSuccess,omitzero"`
	// StreamSuccess is true when the operation's success response is not text (see Response.IsStream), so
	// SuccessReturn is io.ReadCloser and the method leaves the response body open for the caller.
	StreamSuccess bool `json:"streamSuccess,omitzero"`
	// XMLSuccess is true when the operation's success response is XML (see Response.IsXML).
	XMLSuccess bool `json:"xmlSuccess,omitzero"`
	// Pagination is how the operation's list is paged through, if it is: the client then has an iterator
	// of its pages and one of their items.
	Pagination *Pagination `json:"pagination,omitempty"`
	// TimeoutMS is how long, in milliseconds, api.js waits for the operation's answer, from its x-timeout; 0 for the
	// client's default.
	TimeoutMS int64 `json:"timeoutMS,omitzero"`

	pagination paginationExt // what the operation's x-pagination says
	linkHeader bool          // whether its success declares a Link header
}

// OptionalHeaders are the header parameters the client sends only where they are set.
func (op Operation) OptionalHeaders() Params {
	return slices.DeleteFunc(slices.Clone(op.HeaderParams), func(p Param) bool { return p.Required })
}

// ParamsInStruct are the query and header parameters, which the client method takes in its params struct.
func (op Operation) ParamsInStruct() Params {
	return append(op.QueryParams, op.HeaderParams...)
}

// NilParamsExpr is the params argument of a call that sets none: "" if the method takes no params struct, an empty
// struct if it takes one by value because a parameter is required, and nil otherwise.
func (op Operation) NilParamsExpr() string {
	params := op.ParamsInStruct()
	if len(params) == 0 {
		return ""
	}

	if params.Required() {
		return op.ParamStructName + "{}"
	}

	return "nil"
}

// ServePattern is the path template as an [http.ServeMux] pattern: a path parameter that keeps its slashes, see
// [Param.AllowSlashes], matches the rest of the path where it comes last, as {path...}. Elsewhere a pattern cannot hold
// more than one segment of it.
func (op Operation) ServePattern() string {
	pattern := op.wholeSegments(op.PathTemplate)

	for _, p := range op.PathParams {
		if placeholder := "{" + p.JSONName + "}"; p.AllowSlashes && strings.HasSuffix(pattern, placeholder) {
			return strings.TrimSuffix(pattern, placeholder) + "{" + p.JSONName + "...}"
		}
	}

	// a pattern that ends in a slash would match every path below it as well
	if pattern != "/" && strings.HasSuffix(pattern, "/") {
		return pattern + "{$}"
	}

	return pattern
}

// JSPathTemplate returns the path template with {jsonName} placeholders replaced
// by ${goName} JavaScript template-literal interpolations, and those of fixed
// parameters by their value.
func (op Operation) JSPathTemplate() string {
	result := op.PathTemplate
	for _, p := range op.PathParams {
		result = strings.ReplaceAll(result, "{"+p.JSONName+"}", "${"+p.GoName+"}")
	}

	for _, p := range op.FixedParams {
		if v, err := strconv.Unquote(p.Value); err == nil && p.In == "path" {
			result = strings.ReplaceAll(result, "{"+p.JSONName+"}", escapePathSegment(v))
		}
	}

	return result
}

// JSPath is JSPathTemplate with the fixed query, for an operation that takes no query parameters.
func (op Operation) JSPath() string {
	if q := op.FixedQuery(); q != "" {
		return op.JSPathTemplate() + "?" + q
	}

	return op.JSPathTemplate()
}

// FixedHeaders are the fixed parameters sent as headers.
func (op Operation) FixedHeaders() Params {
	return slices.DeleteFunc(slices.Clone(op.FixedParams), func(p Param) bool {
		return p.In != "header"
	})
}

// FixedQuery is the encoded query of the fixed parameters sent in it.
func (op Operation) FixedQuery() string {
	q := url.Values{}
	for _, p := range op.FixedParams {
		if v, err := strconv.Unquote(p.Value); err == nil && p.In == "query" {
			q.Set(p.JSONName, v)
		}
	}

	return q.Encode()
}

// Schema represents a named component schema.
type Schema struct {
	Name        string      `json:"name,omitzero"`
	Description string      `json:"description,omitzero"`
	Kind        SchemaKind  `json:"kind,omitzero"`
	Type        string      `json:"type,omitzero"`
	Fields      []Field     `json:"fields,omitempty"`
	EnumValues  []EnumValue `json:"enumValues,omitempty"`
	MapKey      string      `json:"mapKey,omitzero"`
	MapValue    string      `json:"mapValue,omitzero"`

	// UnionVariants is set for SchemaKindUnion: one pointer field per
	// oneOf/anyOf variant. IsOneOf selects the cardinality rule enforced by
	// the generated UnmarshalJSONFrom: exactly one variant must match for
	// oneOf, at least one for anyOf.
	UnionVariants []UnionVariant `json:"unionVariants,omitempty"`
	// Choices are what decoding a union picks from: its variants, or, for a variant that is a union of its own,
	// each of that union's alternatives.
	Choices []UnionVariant `json:"choices,omitempty"`
	IsOneOf bool           `json:"isOneOf,omitzero"`
	// IsTypeAlias declares the type as an alias of Type rather than a new type.
	IsTypeAlias bool `json:"isTypeAlias,omitzero"`
	// Discriminator is the member a union's variants are told apart by, if one is: the generated decoder reads it and
	// decodes the one variant it names.
	Discriminator string `json:"discriminator,omitzero"`
	// AllOfUnion is the union among the parts of an allOf, held as a field of its own rather than embedded, since its
	// methods would otherwise encode the whole struct.
	AllOfUnion *AllOfUnion `json:"allOfUnion,omitzero"`
	// Members are the JSON members an allOf's fields and embedded parts declare, outside its union.
	Members []string `json:"members,omitempty"`
	// Unimplemented says why encoding this type is not supported yet; its methods return an error saying so.
	Unimplemented string `json:"unimplemented,omitzero"`
	// Streamed is set for a union, or an allOf with a union part, that decodes as it reads: its discriminator comes
	// first and picks the alternative, which then decodes each further member straight from the decoder.
	Streamed bool `json:"streamed,omitzero"`
	// MemberDecoder is set for a struct that decodes one member at a time, as an alternative of a streamed union.
	MemberDecoder bool `json:"memberDecoder,omitzero"`
	// Tagged is set for a struct made from a tagged union, whose methods check that only the member the tag names is set.
	Tagged *Tagged `json:"tagged,omitzero"`
	// ReadOnly and WriteOnly are the fields, as Go selectors through embedded parts, that a request leaves out and a
	// response leaves out.
	ReadOnly  []string `json:"readOnly,omitempty"`
	WriteOnly []string `json:"writeOnly,omitempty"`

	// Scoped are the members this type writes and reads itself in an encoding of their own, as a time of unix seconds,
	// as their names hold the same Go type in another form in other types: see [scopeAmbiguous].
	Scoped []Scoped `json:"scoped,omitempty"`
	// UnknownEnum is set in debug mode for a type that holds an enum: the body of its unknownEnum method, an
	// expression of its receiver v, true if an enum it holds has a value the specification does not list.
	UnknownEnum string `json:"unknownEnum,omitzero"`
}

// AllOfUnion is the union part of an allOf.
type AllOfUnion struct {
	// FieldName is the field holding the union, named after its type.
	FieldName string `json:"fieldName,omitzero"`
	IsOneOf   bool   `json:"isOneOf,omitzero"`
	// Discriminator is the member the variants are told apart by, if one is; otherwise by the members present.
	Discriminator string         `json:"discriminator,omitzero"`
	Variants      []UnionVariant `json:"variants,omitempty"`
	// Choices are what decoding picks from, as for a union's Choices.
	Choices []UnionVariant `json:"choices,omitempty"`
}

// SchemaKind categorizes a schema into struct, enum, or array alias.
type SchemaKind int

// The kinds of schema, each generated as a Go type of its own shape.
const (
	SchemaKindStruct SchemaKind = iota // object with properties
	SchemaKindEnum                     // string with enum values
	SchemaKindAlias                    // named type alias: array or plain scalar
	SchemaKindAllOf                    // allOf composition (struct with embedded types)
	SchemaKindMap
	SchemaKindUnion // untagged oneOf/anyOf composition (pointer-bag struct)
	SchemaKindTuple // fixed-length, positionally-typed array (prefixItems)
)

// UnionVariant is one member of a SchemaKindUnion's pointer bag.
type UnionVariant struct {
	// FieldName is the exported Go field name, derived from the variant's
	// resolved type name (e.g. "Card" for a field of type *Card).
	FieldName string `json:"fieldName,omitzero"`
	// Type is the variant's own Go type, without the pointer the field may add.
	Type string `json:"type,omitzero"`
	// Zero is the value the field holds while the variant is not set, if Type has one no variant can take: nil for a
	// slice or a map, "" for a string. The field then is Type itself; otherwise it is a pointer to Type, nil until set.
	Zero string `json:"zero,omitzero"`
	// Value is the variant's value of the union's discriminator.
	Value string `json:"value,omitzero"`
	// Members and Required are the JSON members the variant declares and requires, if it is a plain Object.
	Members  []string `json:"members,omitempty"`
	Required []string `json:"required,omitempty"`
	// Nullable are the members of Required whose schema allows null: only for these does a null value count as
	// present.
	Nullable []string `json:"nullable,omitempty"`
	Object   bool     `json:"object,omitzero"`
	// Pinned are the members the variant allows one value for, by its const or a one-value enum.
	Pinned []PinnedMember `json:"pinned,omitempty"`
	// Enums are the members the variant allows several values for, by an enum.
	Enums []EnumMember `json:"enums,omitempty"`
	// Path is set for a choice that is an alternative of a union nested in this one, however deep: the fields of the
	// unions on the way to it, outermost first, each set to its union with the next one set.
	Path []UnionStep `json:"path,omitempty"`
}

// PinnedMember is a member an alternative allows one value for, written as JSON.
type PinnedMember struct {
	Name  string `json:"name,omitzero"`
	Value string `json:"value,omitzero"`
}

// EnumMember is a member an alternative allows the values of its enum for, each written as JSON.
type EnumMember struct {
	Name   string   `json:"name,omitzero"`
	Values []string `json:"values,omitempty"`
}

// HasEnums reports whether an alternative of the union s allows a member only the values of its enum.
func (s Schema) HasEnums() bool {
	return slices.ContainsFunc(s.UnionVariants, func(v UnionVariant) bool { return len(v.Enums) > 0 })
}

// UnionStep is a field holding a nested union, on the way to one of its alternatives.
type UnionStep struct {
	Field string `json:"field,omitzero"`
	Type  string `json:"type,omitzero"`
}

// FieldType is the Go type of the variant's field.
func (c UnionVariant) FieldType() string {
	if c.Zero != "" {
		return c.Type
	}

	return "*" + c.Type
}

// IsSet is the Go expression that reports whether field, the variant's field, is set.
func (c UnionVariant) IsSet(field string) string {
	return field + " != " + cmp.Or(c.Zero, "nil")
}

// Assign returns the statement setting the union v holds to this choice, decoded into vv.
func (c UnionVariant) Assign(v string) string {
	value := "&vv"
	if c.Zero != "" {
		value = "vv"
	}

	if len(c.Path) == 0 {
		return v + "." + c.FieldName + " = " + value
	}

	for i, v := range slices.Backward(c.Path) {
		field := c.FieldName
		if i < len(c.Path)-1 {
			field = c.Path[i+1].Field
		}

		value = "&" + v.Type + "{" + field + ": " + value + "}"
	}

	return v + "." + c.Path[0].Field + " = " + value
}

// Field is a named field within a struct schema.
type Field struct {
	Name        string `json:"name,omitzero"`
	JSONName    string `json:"jsonName,omitzero"`
	Type        string `json:"type,omitzero"`
	JSONTag     string `json:"jsonTag,omitzero"`
	Description string `json:"description,omitzero"`
	Required    bool   `json:"required,omitzero"`
	Embedded    bool   `json:"embedded,omitzero"` // true for allOf $ref entries rendered as embedded structs
	// ReadOnly and WriteOnly mark a property only responses carry, or only requests: a request leaves the former out,
	// a response the latter, and neither requires it.
	ReadOnly  bool `json:"readOnly,omitzero"`
	WriteOnly bool `json:"writeOnly,omitzero"`
	// Fixed is the one value the property allows, by its const or a one-value enum, written as compact JSON.
	Fixed string `json:"fixed,omitzero"`

	// IsDateTimeOrInt is true when the property's schema is a oneOf of a
	// date-time string and an integer. The Go type is time.Time, but a custom
	// (un)marshaller is required to accept either form on the wire.
	IsDateTimeOrInt bool `json:"isDateTimeOrInt,omitzero"`

	// IsStringOrNumber is true when the property's schema is a oneOf of a string and a number: a float64, read from
	// either with jsonutil.Float64UnmarshalStringOrNumber and written as a string, through its tag's string option.
	IsStringOrNumber bool `json:"isStringOrNumber,omitzero"`

	// IsUnix is true when Type is time.Time or civil.Date but the property's schema itself is an integer (format:
	// date-time or date), see [integerGoType]: it is written and read as unix time, not as a string, see
	// [Document.HasUnixTimeFields] and [Document.UnixTimeMembers]. It is true too for a string of unix seconds
	// (format: date-time-s), which IsUnixText marks.
	IsUnix bool `json:"isUnix,omitzero"`

	// IsDateBasic is true when Type is civil.Date but the property's schema is a string of format date-basic, such as
	// "20260320", see [Document.HasBasicDateFields] and [Document.BasicDateMembers].
	IsDateBasic bool `json:"isDateBasic,omitzero"`

	// IsUnixMilli is true when Type is time.Time but the property's schema is an integer of format date-time-ms: it is
	// written and read as unix milliseconds, see [Document.HasUnixMilliTimeFields] and [Document.UnixMilliTimeMembers].
	// It is true too for a string of unix milliseconds (format: date-time-ms), which IsUnixText marks.
	IsUnixMilli bool `json:"isUnixMilli,omitzero"`

	// IsUnixText is true, beside IsUnix or IsUnixMilli, when the unix time is written as a string of digits, such as
	// "1795464914": see [Document.HasUnixTextTimeFields] and [Document.HasUnixMilliTextTimeFields].
	IsUnixText bool `json:"isUnixText,omitzero"`

	// zeroPointer is set where the field is a pointer only so that a request can send its zero value, see
	// [zeroIsAValue]: a type no request sends drops it, see [dropDecodedPointers].
	zeroPointer bool
	// nullable and emptyIsLost are set where the property may be null, and where it is an optional string that may be
	// empty: what a request body can clear where the document says so, see [clearFields].
	nullable, emptyIsLost bool
}

// EnumValue is one member of an enum type.
type EnumValue struct {
	GoName string `json:"goName,omitzero"`
	// Value is the human-readable string form of the enum member, e.g. "active" or "3.14".
	Value string `json:"value,omitzero"`
	// Literal is the Go source literal to embed in the generated constant,
	// e.g. `"active"` (quoted) for a string enum or `3.14` for a number enum.
	Literal string `json:"literal,omitzero"`
}

// GlobalType marks a parameter the client holds and sends with every request, rather than one each call takes.
type GlobalType string

// The global parameters, by what they hold.
const (
	GlobalAPIKey    GlobalType = "APIKey"
	GlobalAPIUser   GlobalType = "APIUser"
	GlobalClient    GlobalType = "Client"
	GlobalUserAgent GlobalType = "User-Agent"
)

// Params are an operation's parameters.
type Params []Param

// Required reports whether any of the parameters is required.
func (ps Params) Required() bool {
	for _, p := range ps {
		if p.Required {
			return true
		}
	}

	return false
}

// Param represents a path or query parameter.
type Param struct {
	GlobalType GlobalType `json:"globalType,omitzero"`
	VarName    string     `json:"varName,omitzero"`
	EnvName    string     `json:"envName,omitzero"`
	GoName     string     `json:"goName,omitzero"`
	FieldName  string     `json:"fieldName,omitzero"`
	JSONName   string     `json:"jsonName,omitzero"`
	Type       string     `json:"type,omitzero"`
	Required   bool       `json:"required,omitzero"`
	// ParseExpr parses the string it takes as %s: into Type alone if ParseErrFree, else into a value and an error, the
	// value then converted by ParseConv.
	ParseExpr string `json:"parseExpr,omitzero"`
	// ParseConv converts what ParseExpr parsed, which it takes as %s, into Type, where that is not what it parsed.
	ParseConv    string `json:"parseConv,omitzero"`
	ParseErrFree bool   `json:"parseErrFree,omitzero"`
	IsEnum       bool   `json:"isEnum,omitzero"`
	// BaseType is the underlying Go type a generated Type was declared
	// from -- e.g. "string" for an enum's Type "Status", or for any other
	// named component built from a plain scalar. Set whenever Type came
	// from a $ref, since a generated name carries no zero-value or
	// formatting behavior of its own, unlike a builtin: NotZero and
	// FormatExpr switch on this instead, when set.
	BaseType string `json:"baseType,omitzero"`
	// IsUnix is true when Type is "time.Time" or "civil.Date" but the OpenAPI schema itself is an integer (format:
	// date-time or date), see [integerGoType], or a string of unix seconds (format: date-time-s), which a parameter
	// writes alike. FormatExpr needs this to know whether to encode the param back into an integer instead of a string.
	IsUnix bool `json:"isUnix,omitzero"`
	// IsDateBasic is true when Type is "civil.Date" but the schema is a string of format date-basic, such as
	// "20260320", which FormatExpr writes and ParseExpr reads.
	IsDateBasic bool `json:"isDateBasic,omitzero"`
	// IsUnixMilli is true when Type is "time.Time" but the schema is an integer of format date-time-ms, or a string of
	// one, which FormatExpr writes and ParseExpr reads as unix milliseconds.
	IsUnixMilli bool `json:"isUnixMilli,omitzero"`
	// AllowSlashes is set for a path parameter marked x-allow-slashes, a path of its own, as pkg.go.dev's
	// /package/{path} takes golang.org/x/time/rate: its slashes stay slashes, where any other path parameter's are
	// escaped, as OpenAPI requires.
	AllowSlashes bool   `json:"allowSlashes,omitzero"`
	Description  string `json:"description,omitzero"`
	// Item is one element of an array parameter, with v as its variable.
	Item *Param `json:"item,omitzero"`
	// Props are the members of an object parameter, each with the struct's field as its variable.
	Props Params `json:"props,omitempty"`
	// Pointer is set for a query or header parameter, or a member of an object one, whose field is a pointer, nil when
	// it is not sent: its zero value is one to send, see [zeroIsAValue]. Type is what it points to.
	Pointer bool `json:"pointer,omitzero"`
	// File marks a member of a multipart/form-data body of format binary: an io.Reader, sent as a file part of what it
	// reads.
	File bool `json:"file,omitzero"`
	// MapValue is one value of a map parameter, with v as its variable.
	MapValue *Param `json:"mapValue,omitzero"`
	// Delimiter joins the values of an array, or the names and values of an object, sent as the one value of a query
	// parameter: "," for form, "%20" for spaceDelimited and "|" for pipeDelimited, as OpenAPI 3.0 writes it, since a
	// pipe within a value is escaped as %7C. Empty when each is sent on its own: an array's under the parameter's
	// name, an object's under its own.
	Delimiter string `json:"delimiter,omitzero"`
	// DeepObject sends each member of an object under the parameter's name with the member's in brackets.
	DeepObject bool `json:"deepObject,omitzero"`
	// AllowReserved leaves the characters RFC 3986 reserves as they are in the query instead of escaping them, but for
	// &, # and +, which would end the parameter, the query or stand for a space.
	AllowReserved bool   `json:"allowReserved,omitzero"`
	Value         string `json:"value,omitzero"`   // the Go string literal of the one value the parameter can take
	In            string `json:"in,omitzero"`      // where a fixed parameter goes: path, query or header
	Example       string `json:"example,omitzero"` // hardcoded example for tests
}

// FieldType is the type of the parameter's field in the params struct.
func (p Param) FieldType() string {
	if p.Pointer {
		return "*" + p.Type
	}

	return p.Type
}

// ZeroVal returns the Go zero-value literal for the parameter.
func (p Param) ZeroVal() string {
	switch cmp.Or(p.BaseType, p.Type) {
	case "string", "types.Email":
		return `""`
	case "bool":
		return "false"
	case "int", "int32", "int64", "uint", "uint32", "uint64", "float32", "float64", "time.Duration":
		return "0"
	case "uuid.UUID":
		return "uuid.Nil()"
	case "url.URL":
		return "url.URL{}"
	case "time.Time":
		return "time.Time{}"
	case "civil.Date":
		return "civil.Date{}"
	case "net.IP":
		return "nil"
	default:
		return `""`
	}
}

// APIKey is the global parameter holding the API key, or nil if there is none.
func (doc Document) APIKey() *Param {
	return doc.getGlobal(GlobalAPIKey)
}

// APIUser is the global parameter X-Api-User, the user an API key belongs to, or nil if there is none.
func (doc Document) APIUser() *Param {
	return doc.getGlobal(GlobalAPIUser)
}

// UserAgentEnv is the environment variable the client reads its required User-Agent from, or "" where none is required.
func (doc Document) UserAgentEnv() string {
	if doc.UserAgentParam == nil {
		return ""
	}

	return doc.UserAgentParam.EnvName
}

// UserAgentExample is the Go literal of an agent the generated tests send, the parameter's example where it has one.
func (doc Document) UserAgentExample() string {
	if doc.UserAgentParam == nil || doc.UserAgentParam.Example == "" {
		return `"Test test@example.com"`
	}

	return doc.UserAgentParam.Example
}

// Client is the global parameter X-Client, or nil if there is none.
func (doc Document) Client() *Param {
	return doc.getGlobal(GlobalClient)
}

func (doc Document) getGlobal(tp GlobalType) *Param {
	if i := slices.IndexFunc(doc.GlobalParams, func(p Param) bool {
		return p.GlobalType == tp
	}); i > -1 {
		p := doc.GlobalParams[i]
		return &p
	}

	return nil
}

// GoType is a resolved Go type reference.
type GoType struct {
	Name          string `json:"name,omitzero"`
	IsPointer     bool   `json:"isPointer,omitzero"`
	IsSlice       bool   `json:"isSlice,omitzero"`
	IsArrayOfSize int    `json:"isArrayOfSize,omitzero"`
	// IsNilable is true for a map, or a $ref to a named component schema
	// that is itself array- or map-kind (e.g. "type TimeEntries
	// []TimeEntry"): Name is already a nilable Go type on its own, so
	// Nilable returns it unchanged instead of adding a pointer.
	IsNilable bool `json:"isNilable,omitzero"`
}

// String returns the Go type expression.
func (t GoType) String() string {
	switch {
	case t.IsPointer:
		return "*" + t.Name
	case t.IsSlice:
		return "[]" + t.Name
	case t.IsArrayOfSize > 0:
		return fmt.Sprintf("[%d]%s", t.IsArrayOfSize, t.Name)
	default:
		return t.Name
	}
}

// Nilable is the type of a value that may be absent: a pointer to it, unless it is a slice, an array or nilable by
// itself.
func (t GoType) Nilable() string {
	switch {
	case t.IsSlice:
		return "[]" + t.Name
	case t.IsArrayOfSize > 0:
		return fmt.Sprintf("[%d]%s", t.IsArrayOfSize, t.Name)
	case t.IsNilable:
		return t.Name
	default:
		return "*" + t.Name
	}
}

// NilByItself reports whether Nilable is the type itself, a slice or a nilable type, not a pointer to it.
func (t GoType) NilByItself() bool {
	return t.IsSlice || t.IsNilable
}

// ZeroValue returns the Go zero-value literal for the type.
func (t GoType) ZeroValue() string {
	if t.IsPointer || t.IsSlice || t.IsArrayOfSize > 0 {
		return "nil"
	}

	switch t.Name {
	case "string":
		return `""`
	case "bool":
		return "false"
	case "int", "int32", "int64", "uint", "uint32", "uint64", "float32", "float64":
		return "0"
	case "uuid.UUID":
		return "uuid.Nil()"
	default:
		return t.Name + "{}"
	}
}

// Responses are the responses an operation declares.
type Responses []Response

// HasDefault reports whether one of the responses is the default, which matches any status code the others do not.
func (rs Responses) HasDefault() bool {
	return slices.ContainsFunc(rs, func(r Response) bool { return r.StatusCode == "default" })
}

// InMatchOrder is the responses in the order a status code is matched against them: an exact code takes precedence
// over the range it is in, so the ranges come after the codes.
func (rs Responses) InMatchOrder() Responses {
	out := slices.Clone(rs)
	slices.SortStableFunc(out, func(a, b Response) int {
		switch {
		case a.IsRange == b.IsRange:
			return 0
		case a.IsRange:
			return 1
		default:
			return -1
		}
	})

	return out
}

// HasRange reports whether a response is for a range of codes, as 2XX, which a switch on the code alone cannot match.
func (rs Responses) HasRange() bool {
	return slices.ContainsFunc(rs, func(r Response) bool { return r.IsRange })
}

// Response represents one expected HTTP response from an operation.
type Response struct {
	StatusCode string `json:"statusCode,omitzero"`
	GoConstant string `json:"goConstant,omitzero"`
	// IsRange is true for a range of codes, as 2XX, whose GoConstant is the first code in it.
	IsRange     bool    `json:"isRange,omitzero"`
	Description string  `json:"description,omitzero"`
	ContentType string  `json:"contentType,omitzero"`
	GoType      *GoType `json:"goType,omitempty"`
	IsSuccess   bool    `json:"isSuccess,omitzero"`
	// IsRawBytes is true when ContentType has no JSON media type declared for
	// it, so GoType is a raw []byte read directly from the response body
	// rather than something to json.Unmarshal into.
	IsRawBytes bool `json:"isRawBytes,omitzero"`
	// IsStream is true for a success response whose media type is not text, such as a zip, a PDF or an image: GoType
	// is io.ReadCloser, the response body itself, which the caller reads and closes.
	IsStream bool `json:"isStream,omitzero"`
	// IsXML is true when ContentType is XML and no JSON is declared: GoType is decoded with encoding/xml.
	IsXML bool `json:"isXML,omitzero"`
	// IsJSONLD is true when ContentType is an HTML page whose schema is that of the JSON-LD it carries: GoType is
	// decoded from that data.
	IsJSONLD bool `json:"isJSONLD,omitzero"`
	// HTMLSources are set when ContentType is an HTML page whose schema is that of values it carries, as its media
	// type's x-html names them: GoType is decoded from them, each the member of its name.
	HTMLSources []HTMLSource `json:"htmlSources,omitempty"`
	// BodyDescription is what the specification says beside the reference to the body's schema, of this response
	// alone, as a merged schema's description that differed from another's.
	BodyDescription string `json:"bodyDescription,omitzero"`
	// Answer is set for a success that comes in more than one content type: GoType is its struct, of a field for each.
	Answer *Answer `json:"answer,omitempty"`
}

// JSONLDSuccess reports whether the operation's success is an HTML page whose JSON-LD the client decodes, see
// [Response.IsJSONLD].
func (op Operation) JSONLDSuccess() bool {
	for _, r := range op.Responses {
		if r.IsSuccess {
			return r.IsJSONLD
		}
	}

	return false
}

// HTMLSuccess are the sources of the values of the HTML page that is the operation's success, if it is one, see
// [Response.HTMLSources].
func (op Operation) HTMLSuccess() []HTMLSource {
	for _, r := range op.Responses {
		if r.IsSuccess {
			return r.HTMLSources
		}
	}

	return nil
}

// SuccessDescription is what the specification says beside the reference to the schema of the body the operation
// returns, if anything.
func (op Operation) SuccessDescription() string {
	for _, r := range op.Responses {
		if r.IsSuccess && r.BodyDescription != "" {
			return r.BodyDescription
		}
	}

	return ""
}

// IsJSON reports whether the response's media type is a JSON one, whose body the client decodes.
func (r Response) IsJSON() bool {
	return r.ContentType != "" && !r.IsRawBytes && !r.IsStream && !r.IsXML && !r.IsJSONLD && r.HTMLSources == nil
}

// ReqBody is the IR representation of an operation request body.
type ReqBody struct {
	TypeName    string `json:"typeName,omitzero"`
	ContentType string `json:"contentType,omitzero"`
	Required    bool   `json:"required,omitzero"`
	// Description is what the specification says beside the reference to the body's schema, of this operation's
	// body alone, which the type's own description, shared by every operation, cannot say.
	Description string `json:"description,omitzero"`
	// Form is the members of a multipart/form-data body, each a part of its own, in the order the schema lists them,
	// with the body's field as their variable; nil for any other body.
	Form Params `json:"form,omitempty"`
	// Raw is set for a body sent as it is, of the type io.Reader, nil for an optional one left out.
	Raw bool `json:"raw,omitzero"`
	// ChooseFrom are the media types of a raw body of several, or a range of them, of which the caller gives the one
	// it sends, as the argument TypeArg.
	ChooseFrom []string `json:"chooseFrom,omitempty"`
	TypeArg    string   `json:"typeArg,omitzero"`
}

// Auth is the credentials the document's security schemes ask for; a scheme it does not declare is the zero value.
type Auth struct {
	Bearer Bearer `json:"bearer,omitzero"`
	Basic  Basic  `json:"basic,omitzero"`
	APIKey APIKey `json:"apiKey,omitzero"`
	// Others are the other apiKey schemes' keys, which a call sends only where they are set: as a session cookie,
	// unless every requirement of the document's security lists it too, which makes it Required.
	Others []APIKey `json:"others,omitzero"`
	// Default is the scheme operations use unless they name their own, so the client requires its credential.
	Default AuthScheme `json:"default,omitzero"`
	// Optional is set if the document's security lists the empty requirement, so that the client requires none.
	Optional bool `json:"optional,omitzero"`
	// Beside is the scheme every requirement of the document's security lists beside an API key, so the client
	// requires its credential too.
	Beside AuthScheme `json:"beside,omitzero"`
}

// Requires reports whether the client requires the credential of scheme s, so that no operation has to check it.
func (a Auth) Requires(s AuthScheme) bool {
	switch {
	case a.Optional:
		return false
	case s == a.Beside:
		return true
	case s != AuthAPIKey && a.Bearer.Name != "" && a.Basic.UsernameEnvName != "":
		return false // it requires either
	default:
		return s == a.Default
	}
}

// AuthScheme names the credential an operation sends: in its Authorization header, or an API key where its scheme
// says.
type AuthScheme string

// The schemes an operation can authenticate with.
const (
	AuthBearer AuthScheme = "bearer"
	AuthBasic  AuthScheme = "basic"
	AuthAPIKey AuthScheme = "apiKey"
)

// Bearer is a bearer token, read from the environment variable Name.
type Bearer struct {
	Name string `json:"name,omitzero"`
}

// Basic is HTTP basic authentication, its username and password read from the environment variables named.
type Basic struct {
	UsernameEnvName string `json:"usernameEnvName,omitzero"`
	PasswordEnvName string `json:"passwordEnvName,omitzero"`
}

// APIKey is an API key a security scheme of type apiKey declares: sent in the header, the query parameter or the
// cookie In says, named Name, and read from the environment variable EnvName.
type APIKey struct {
	In      string `json:"in,omitzero"`
	Name    string `json:"name,omitzero"`
	EnvName string `json:"envName,omitzero"`
	// Default is the key the client sends where neither the environment nor an option gives one, as the scheme's
	// x-default says: a key that is no secret, such as LeetCode's CSRF token for a call without a session, so a
	// caller need not set one.
	Default string `json:"default,omitzero"`
	// Prefix is written before the key in its header, as the scheme's x-prefix says, as GetResponse's "api-key ".
	Prefix string `json:"prefix,omitzero"`
	// Field is another key's client field, as session, and Option the [ClientOption] that sets it, as WithSession.
	Field  string `json:"field,omitzero"`
	Option string `json:"option,omitzero"`
	// Required is set for another key every requirement of the document's security lists beside the API key, as
	// Geniuslink's secret, so that NewClient fails without it.
	Required bool `json:"required,omitzero"`
}

// BaseURLExpr returns the Go expression for the URL an operation builds its
// request path on: the client's, or serverURL with the server the operation or
// its path item names. The latter stays overridable -- WithBaseURL has to reach
// every operation, or a caller cannot point the client at a test server.
func (op Operation) BaseURLExpr() string {
	if op.BaseURL == nil {
		return "c.baseURL"
	}

	return fmt.Sprintf("c.serverURL(&url.URL{Scheme: %q, Host: %q, Path: %q})",
		op.BaseURL.Scheme, op.BaseURL.Host, cmp.Or(op.BaseURL.Path, "/"))
}

// HasTagged reports whether a generated type is a [Tagged] struct, needing the helpers that check one.
func (doc Document) HasTagged() bool {
	return slices.ContainsFunc(doc.Schemas, func(s Schema) bool { return s.Tagged != nil })
}

// EncodesItself reports whether the type has a MarshalJSONTo method of its own.
func (s Schema) EncodesItself() bool {
	return s.Tagged != nil || s.AllOfUnion != nil || s.Unimplemented != ""
}

// Scoped is a member a type writes and reads itself, by jsonutil's Go expressions that do it.
type Scoped struct {
	Marshaler   string `json:"marshaler"`
	Unmarshaler string `json:"unmarshaler"`
}

// HasScoped reports whether a type writes and reads a member itself, see [Schema.Scoped].
func (doc Document) HasScoped() bool {
	return slices.ContainsFunc(doc.Schemas, func(s Schema) bool { return len(s.Scoped) > 0 })
}

// HasReadOnly reports whether a type has fields a request leaves out.
func (doc Document) HasReadOnly() bool {
	return slices.ContainsFunc(doc.Schemas, func(s Schema) bool { return len(s.ReadOnly) > 0 })
}

// EncodesRequests reports whether a request body is encoded with options of its own, see jsonOptsRequest.
func (doc Document) EncodesRequests() bool {
	return doc.HasReadOnly() || len(doc.RequestEnums) > 0
}

// HasWriteOnly reports whether a type has fields a response leaves out.
func (doc Document) HasWriteOnly() bool {
	return slices.ContainsFunc(doc.Schemas, func(s Schema) bool { return len(s.WriteOnly) > 0 })
}

// NeedsJSONHelpers reports whether a generated type decodes its alternatives itself, needing the JSON helpers.
func (doc Document) NeedsJSONHelpers() bool {
	return slices.ContainsFunc(doc.Schemas, func(s Schema) bool {
		return s.Kind == SchemaKindUnion || s.AllOfUnion != nil && s.Unimplemented == "" || s.MemberDecoder || s.Tagged != nil
	})
}

// FakeBasePath is the path of the base URL without its trailing slash, under which a fake's server answers.
func (doc Document) FakeBasePath() string {
	return strings.TrimSuffix(doc.BaseURL.Path, "/")
}

// ServiceName is the name of the interface of the operations a server implements: Service, unless the API has a type
// of that name, as Render's services are, then the first of Server and API that is free.
func (doc *Document) ServiceName() string {
	taken := map[string]bool{}
	for _, s := range doc.Schemas {
		taken[s.Name] = true
	}

	for _, name := range []string{"Service", "Server", "API"} {
		if !taken[name] {
			return name
		}
	}

	return "ServiceInterface"
}
