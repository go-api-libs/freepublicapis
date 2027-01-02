package ir

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"go/token"
	"go/types"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/MarkRosemaker/cassette"
	goname "github.com/MarkRosemaker/codegen/name"
	"github.com/MarkRosemaker/openapi"
	"github.com/ettle/strcase"
)

// FromOperation converts an openapi operation to its IR representation.
// pathItemParams are the parameters defined at the path item level and are merged
// with (and can be overridden by) operation-level parameters.
func FromOperation(
	rawPath openapi.Path,
	pathItemParams openapi.ParameterList,
	method string,
	op *openapi.Operation,
	globalParams paramMap,
) (*Operation, error) {
	if op.OperationID == "" {
		return nil, errors.New("operationId is required")
	}

	name := goname.Pascal(op.OperationID)

	// Merge path-item parameters with operation parameters (operation overrides on conflict).
	merged := mergeParams(pathItemParams, op.Parameters)

	// a key with a query, as /query?function=OVERVIEW, is one of the operations at its path, told apart by that query
	pathKey, fixedQuery, err := splitPathKey(rawPath)
	if err != nil {
		return nil, err
	}

	parsedPath := pathKey.Parse()

	responses, successReturn, rawBytesSuccess, streamSuccess, xmlSuccess, emptySuccess, err := fromResponses(op.Responses, name)
	if err != nil {
		return nil, fmt.Errorf("responses: %w", err)
	}

	// Resolve each parameter and index by name for path arg computation.
	var pathParams, queryParams, headerParams, fixedParams []Param

	pathParamByName := make(map[string]Param, len(merged))

	for _, pRef := range merged {
		p := pRef.Value
		if _, ok := globalParams[p]; ok || isIgnoredParam(p) && !responses.chosenBy(p) {
			continue
		}

		param, err := fromParam(p, "")
		if err != nil {
			return nil, fmt.Errorf("param %q: %w", p.Name, err)
		}

		// A description on the $ref itself overrides the referenced
		// component's own, per the Reference Object spec. Applied here
		// rather than onto p.Description: p is the shared component value,
		// so writing through it would leak this operation's override into
		// every other reference to the same component.
		ref := cmp.Or(pRef.Ref, &openapi.Reference{})
		param.Description = cmp.Or(ref.Description, param.Description)

		if p.In == openapi.ParameterLocationPath { // a query parameter may have the same name
			pathParamByName[p.Name] = param
		}

		if param.Value != "" {
			param.In = string(p.In)
			fixedParams = append(fixedParams, param)

			continue
		}

		switch p.In {
		case openapi.ParameterLocationPath:
			pathParams = append(pathParams, param)
		case openapi.ParameterLocationQuery:
			queryParams = append(queryParams, param)
		case openapi.ParameterLocationHeader:
			headerParams = append(headerParams, param)
		default:
		}
	}

	for _, name := range slices.Sorted(maps.Keys(fixedQuery)) {
		if !slices.ContainsFunc(fixedParams, func(p Param) bool { return p.In == "query" && p.JSONName == name }) {
			fixedParams = append(fixedParams, Param{JSONName: name, Type: "string", Required: true, Value: strconv.Quote(fixedQuery.Get(name)), In: "query"})
		}
	}

	joinArgs := buildJoinPathArgs(parsedPath, pathParamByName)

	hasParams := len(pathParams)+len(queryParams)+len(headerParams) > 0

	var paramStructName string
	if len(queryParams)+len(headerParams) > 0 {
		paramStructName = name + "Params"
	}

	var reqBody *ReqBody
	if op.RequestBody != nil && op.RequestBody.Value != nil {
		var err error

		reqBody, err = fromRequestBody(op.RequestBody.Value)
		if err != nil {
			return nil, fmt.Errorf("requestBody: %w", err)
		}

		if reqBody != nil && reqBody.ChooseType() {
			reqBody.TypeArg = "contentType"
			if slices.ContainsFunc(pathParams, func(p Param) bool { return p.GoName == reqBody.TypeArg }) {
				reqBody.TypeArg = "bodyContentType"
			}
		}
	}

	pagination, err := readPaginationExt(op.Extensions)
	if err != nil {
		return nil, err
	}

	timeout, err := readTimeoutExt(op.Extensions)
	if err != nil {
		return nil, err
	}

	if err := checkSegments(string(pathKey)); err != nil {
		return nil, err
	}

	return &Operation{
		Name:            name,
		Description:     op.Description,
		Summary:         op.Summary,
		Method:          strings.ToUpper(method),
		PathTemplate:    string(pathKey),
		PathQuery:       fixedQuery.Encode(),
		JoinPathArgs:    joinArgs,
		PathParams:      pathParams,
		QueryParams:     queryParams,
		HeaderParams:    headerParams,
		FixedParams:     fixedParams,
		HasParams:       hasParams,
		ParamStructName: paramStructName,
		RequestBody:     reqBody,
		Responses:       responses,
		TimeoutMS:       timeout.Milliseconds(),
		SuccessReturn:   successReturn,
		Deprecated:      op.Deprecated,
		RawBytesSuccess: rawBytesSuccess,
		StreamSuccess:   streamSuccess,
		XMLSuccess:      xmlSuccess,
		EmptySuccess:    emptySuccess,
		pagination:      pagination,
		linkHeader:      declaresLink(op.Responses),
	}, nil
}

// isIgnoredParam reports whether p is a header the specification says to ignore: the request's Accept, Content-Type
// and Authorization are the client's to set, from the responses, the request body and the security scheme.
//
// An Accept that chooses between the media types of an answer is the caller's all the same, see [Responses.chosenBy].
//
// See https://spec.openapis.org/oas/v3.1.0#parameter-object
func isIgnoredParam(p *openapi.Parameter) bool {
	if p.In != openapi.ParameterLocationHeader {
		return false
	}

	switch http.CanonicalHeaderKey(p.Name) {
	case "Accept", "Content-Type", "Authorization":
		return true
	default:
		return false
	}
}

// mergeParams merges path-item params with operation params; operation wins on (name, in) collision.
func mergeParams(pathItem, operation openapi.ParameterList) openapi.ParameterList {
	if len(pathItem) == 0 {
		return operation
	}

	overrides := make(map[string]bool, len(operation))
	for _, pRef := range operation {
		overrides[string(pRef.Value.In)+":"+pRef.Value.Name] = true
	}

	result := make(openapi.ParameterList, 0, len(pathItem)+len(operation))
	for _, pRef := range pathItem {
		if !overrides[string(pRef.Value.In)+":"+pRef.Value.Name] {
			result = append(result, pRef)
		}
	}

	return append(result, operation...)
}

// paramSchema is the schema a parameter is sent as. Null is dropped, a union of an array and its items is the array:
// form style writes one value alike. Any other union is a string, the one type that can carry each of its values.
func paramSchema(s *openapi.Schema) *openapi.Schema {
	d := deref(s)
	variants := d.OneOf
	if len(variants) == 0 {
		variants = d.AnyOf
	}

	if d.Type != "" || len(variants) == 0 {
		return s
	}

	// a query string cannot carry null, so only the other alternatives matter
	variants = slices.DeleteFunc(slices.Clone(variants), isNull)
	if len(variants) == 1 {
		return paramSchema(variants[0])
	}

	str := &openapi.Schema{Type: openapi.TypeString}

	var array *openapi.Schema
	for _, v := range variants {
		switch deref(v).Type {
		case openapi.TypeString:
		case openapi.TypeArray:
			if array != nil {
				return str
			}

			array = v
		default:
			return str
		}
	}

	if array != nil {
		return array
	}

	return str
}

// setType sets the parameter's Go type, and how to format and parse it, from s.
func (p *Param) setType(s *openapi.Schema) error {
	p.IsEnum = len(deref(s).Enum) > 0

	// SchemaGoType(s), not of deref(s): a $ref resolves to
	// its own generated type name (e.g. a string enum), where reading the
	// resolved value directly would only ever see its underlying builtin.
	tp, err := SchemaGoType(s)
	if err != nil {
		return err
	}

	p.Type = tp.String()

	if s.Ref != nil {
		// Type is a generated name here (an enum or any other named
		// scalar component), not a builtin: NotZero and FormatExpr need
		// the underlying representation it was declared from to know how
		// to compare or format it.
		base, err := SchemaGoType(s.Ref.Value)
		if err != nil {
			return err
		}

		p.BaseType = base.String()
	}

	p.IsUnix = isUnix(p.Type, deref(s))
	p.IsDateBasic = isDateBasic(p.Type, deref(s))
	p.IsUnixMilli = isUnixMilli(p.Type, deref(s))

	if p.BaseType == "" {
		p.ParseExpr, p.ParseConv, p.ParseErrFree = parseExpr(p.Type, p.IsUnix)
		if p.IsDateBasic {
			p.ParseExpr, p.ParseConv, p.ParseErrFree = `time.Parse("20060102", %s)`, "civil.DateOf(%s)", false
		}

		if p.IsUnixMilli {
			p.ParseExpr, p.ParseConv, p.ParseErrFree = "strconv.ParseInt(%s, 10, 64)", "time.UnixMilli(%s)", false
			if p.Type == "time.Duration" {
				p.ParseConv = "time.Duration(%s) * time.Millisecond"
			}
		}

		return nil
	}

	// a generated type is parsed as the type it was declared from, then converted
	p.ParseExpr, p.ParseConv, p.ParseErrFree = parseExpr(p.BaseType, deref(s).Type == openapi.TypeInteger)
	if p.ParseErrFree {
		p.ParseExpr = p.Type + "(" + p.ParseExpr + ")"
	} else {
		p.ParseConv = p.Type + "(" + cmp.Or(p.ParseConv, "%s") + ")"
	}

	return nil
}

func fromParam(p *openapi.Parameter, apiTitle string) (Param, error) {
	param := Param{
		JSONName:    p.Name,
		Required:    p.Required,
		Description: p.Description,
	}
	if p.Schema == nil {
		return param, errors.New("schema is required")
	}

	// an x-go-name, as on schemas, names the parameter in Go while the request keeps its name; a character no Go name
	// can hold only separates words, as the brackets in GetResponse's query[email], which is QueryEmail
	name := cmp.Or(extGoName(p.Extensions), p.Name)
	words := goname.SpellLeadingDigits(goname.Words(name))

	param.GoName = goname.Ident(strcase.ToGoCamel(words), name)
	if p.In == openapi.ParameterLocationPath {
		param.GoName = pathParamName(words)
	}

	param.AllowSlashes = p.In == openapi.ParameterLocationPath && allowsSlashes(p)

	param.FieldName = goname.Ident(goname.Pascal(words), name)
	if override := extGoName(p.Extensions); token.IsIdentifier(override) && token.IsExported(override) {
		param.FieldName = override // as written, as RGB, which is no initialism Go style knows
	}

	schema := paramSchema(p.Schema)
	switch d := deref(schema); {
	case d.Type == openapi.TypeArray && d.Items != nil:
		item := &Param{VarName: "v"}
		if err := item.setType(paramSchema(d.Items)); err != nil {
			return param, fmt.Errorf("items: %w", err)
		}

		param.Item = item
		param.Type = "[]" + item.Type

		if schema.Ref != nil { // a named array, such as Modules, keeps its name
			tp, err := SchemaGoType(schema)
			if err != nil {
				return param, err
			}

			param.Type = tp.String()
		}
	case d.Type == openapi.TypeObject && p.In == openapi.ParameterLocationQuery:
		if err := param.setObject(schema); err != nil {
			return param, err
		}
	default:
		if err := param.setType(schema); err != nil {
			return param, err
		}
	}

	if p.In == openapi.ParameterLocationQuery {
		param.setStyle(p)
	}

	if p.In == openapi.ParameterLocationQuery || p.In == openapi.ParameterLocationHeader {
		param.Pointer = !p.Required && param.Item == nil && param.Props == nil && param.MapValue == nil &&
			zeroIsAValue(schema, &GoType{Name: param.Type})
	}

	if p.Required {
		switch p.Name {
		// X-Rd-Token is an API token, so it gets the same treatment: a client
		// field, a ClientOption, and a value read from the environment. It
		// shares VarName with X-Api-Key because only one of the two can be
		// rendered -- Document.APIKey returns a single parameter.
		case "X-Api-Key", "X-Rd-Token":
			param.GlobalType = GlobalAPIKey
			param.VarName = "apiKey"
			if apiTitle != "" {
				param.EnvName = strcase.ToSNAKE(apiTitle + "_KEY")
			}
		case "X-Api-User":
			// the user an API key belongs to, as Habitica asks for: a credential too, so the client takes it from
			// the caller, by the environment or WithAPIUser
			param.GlobalType = GlobalAPIUser
			param.VarName = "apiUser"
			param.EnvName = extString(p.Extensions, "x-env-name")

			if param.EnvName == "" && apiTitle != "" {
				param.EnvName = strcase.ToSNAKE(apiTitle + "_USER_ID")
			}
		case "X-Client":
			param.GlobalType = GlobalClient
			param.VarName = "client"
		case "User-Agent":
			// an API that refuses a request whose agent names no contact, as SEC EDGAR does, requires the header: the
			// client takes it from the caller, by the environment or WithUserAgent, and sends it with every request
			param.GlobalType = GlobalUserAgent
			param.VarName = "userAgent"
			param.EnvName = extString(p.Extensions, "x-env-name")

			if param.EnvName == "" && apiTitle != "" {
				param.EnvName = strcase.ToSNAKE(apiTitle + "_USER_AGENT")
			}
		default:
			param.Value = fixedValue(deref(schema))
		}
	}

	if param.VarName == "" {
		if p.In == openapi.ParameterLocationPath {
			param.VarName = param.GoName
		} else {
			param.VarName = "params." + param.FieldName
		}
	}

	for i, prop := range param.Props {
		param.Props[i].VarName = param.VarName + "." + prop.FieldName
	}

	// A nil example renders as the literal "null", which would reach the
	// templates as a bare identifier rather than a Go string.
	if param.GlobalType != "" && deref(p.Schema).Example != nil {
		param.Example = deref(p.Schema).Example.String()
	}

	return param, nil
}

// parseExpr is how a server parses a string into a value of the Go type named, as Param.ParseExpr, Param.ParseConv
// and Param.ParseErrFree describe, reading what FormatExpr writes: an integer date-time as a Unix time and a duration
// in whole seconds.
func parseExpr(goType string, unixTime bool) (expr, conv string, errFree bool) {
	switch goType {
	case "string":
		return "%s", "", true
	case "types.Email":
		return "types.Email(%s)", "", true
	case "bool":
		return "strconv.ParseBool(%s)", "", false
	case "int":
		return "strconv.Atoi(%s)", "", false
	case "int32":
		return "strconv.ParseInt(%s, 10, 32)", "int32(%s)", false
	case "int64":
		return "strconv.ParseInt(%s, 10, 64)", "", false
	case "uint":
		return "strconv.ParseUint(%s, 10, 64)", "uint(%s)", false
	case "uint32":
		return "strconv.ParseUint(%s, 10, 32)", "uint32(%s)", false
	case "uint64":
		return "strconv.ParseUint(%s, 10, 64)", "", false
	case "float32":
		return "strconv.ParseFloat(%s, 32)", "float32(%s)", false
	case "float64":
		return "strconv.ParseFloat(%s, 64)", "", false
	case "uuid.UUID":
		return "uuid.Parse(%s)", "", false
	case "url.URL":
		return "url.Parse(%s)", "*%s", false
	case "time.Time":
		if unixTime {
			return "strconv.ParseInt(%s, 10, 64)", "time.Unix(%s, 0)", false
		}

		return "time.Parse(time.RFC3339, %s)", "", false
	case "civil.Date":
		if unixTime {
			return "strconv.ParseInt(%s, 10, 64)", "civil.DateOf(time.Unix(%s, 0).UTC())", false
		}

		return "civil.ParseDate(%s)", "", false
	case "net.IP":
		return "net.ParseIP(%s)", "", true
	case "time.Duration":
		return "strconv.ParseInt(%s, 10, 64)", "time.Duration(%s) * time.Second", false
	default:
		// string-based enum or other cast from string
		return goType + "(%s)", "", true
	}
}

// generatedNames are the identifiers the generated code refers to where a path parameter is in scope: the locals of
// the client's methods and the server's handlers, the packages they use and the client's receiver.
var generatedNames = map[string]bool{
	"api": true, "body": true, "c": true, "civil": true, "cmp": true, "context": true, "ctx": true, "cursor": true,
	"errors": true, "escaped": true, "fmt": true, "http": true, "i": true, "ia": true, "io": true, "iter": true,
	"json": true, "l": true, "maps": true, "msg": true, "mt": true, "net": true, "ok": true, "out": true,
	"paging": true, "params": true, "parts": true, "pr": true, "pw": true, "q": true,
	"r": true, "req": true, "res": true, "rsp": true, "sErr": true, "server": true, "slices": true, "slog": true,
	"strconv": true, "streaming": true, "strings": true, "svc": true, "time": true, "u": true, "url": true,
	"uuid": true, "v": true, "w": true,
}

// pathParamName is the Go identifier of the path parameter named name, which the generated method takes as an
// argument: suffixed where it would collide with a keyword, a predeclared name or one of generatedNames.
func pathParamName(name string) string {
	id := strcase.ToGoCamel(name)
	if generatedNames[id] || token.IsKeyword(id) || types.Universe.Lookup(id) != nil {
		return id + "Param"
	}

	return id
}

// buildJoinPathArgs produces the ordered list of Go expressions for url.JoinPath.
// e.g. "/apis/{id}/items" → [`"apis"`, `strconv.Itoa(id)`, `"items"`]. A path that ends in a slash, as LeetCode's
// /api/problems/{category}/ does, ends in a "/" element, as JoinPath keeps a trailing slash of the last element only.
func buildJoinPathArgs(parsed openapi.ParsedPath, params map[string]Param) []string {
	segments := strings.Split(strings.TrimPrefix(parsed.String(), "/"), "/")
	args := make([]string, 0, len(segments))
	for _, seg := range segments {
		if seg == "" {
			continue
		}

		args = append(args, segmentExpr(seg, params))
	}

	if len(args) > 0 && strings.HasSuffix(parsed.String(), "/") {
		args = append(args, `"/"`)
	}

	return args
}

// segmentExpr returns the Go expression for one path segment, substituting
// every {param} placeholder in it.
//
// A segment is usually a placeholder and nothing else, but it can also carry
// one: sec's /api/xbrl/companyfacts/CIK{cik}.json wraps the parameter in a
// prefix and a suffix. Such a segment used to be quoted whole, leaving the
// braces in the request path.
func segmentExpr(seg string, params map[string]Param) string {
	var parts []string

	for {
		open := strings.IndexByte(seg, '{')
		if open < 0 {
			break
		}

		close := strings.IndexByte(seg[open:], '}')
		if close < 0 {
			break
		}

		close += open

		if open > 0 {
			parts = append(parts, strconv.Quote(seg[:open]))
		}

		name := seg[open+1 : close]
		if p, ok := params[name]; ok {
			// JoinPath takes its elements as escaped path text, so a parameter is escaped, or a slash in it would
			// separate segments and a percent sign start an escape
			parts = append(parts, p.PathExpr())
		} else {
			parts = append(parts, strconv.Quote(name))
		}

		seg = seg[close+1:]
	}

	if seg != "" || len(parts) == 0 {
		parts = append(parts, strconv.Quote(seg))
	}

	return strings.Join(parts, " + ")
}

// NotZero returns the Go boolean expression that is true when param is not the zero value.
func (p Param) NotZero() string {
	switch {
	case p.Pointer:
		return p.VarName + " != nil"
	case p.Item != nil, p.MapValue != nil:
		return "len(" + p.VarName + ") > 0"
	}

	// A generated Type (BaseType set) carries no zero-value semantics of
	// its own: switch on the type it was declared from instead.
	// Comparisons against an untyped constant ("", 0) work directly on
	// the named type, no conversion needed.
	tp := p.Type
	if p.BaseType != "" {
		tp = p.BaseType
	}

	switch tp {
	case "string":
		return p.VarName + ` != ""`
	case "types.Email":
		return p.VarName + ` != ""`
	case "bool":
		return p.VarName
	case "uuid.UUID":
		return p.VarName + " != uuid.Nil()"
	case "net.IP":
		return p.VarName + " != nil"
	case "url.URL":
		return p.VarName + `.Host != ""`
	case "time.Time":
		return "!" + p.VarName + ".IsZero()"
	case "civil.Date":
		return p.VarName + " != (civil.Date{})"
	case "time.Duration":
		return p.VarName + " != 0"
	case "io.Reader":
		return p.VarName + " != nil"
	default:
		// int, int32, int64, uint*, float32, float64
		return p.VarName + " != 0"
	}
}

// FormatExpr returns the Go expression that converts the param to a string for URL encoding.
func (p Param) FormatExpr() string {
	if p.Value != "" {
		return p.Value
	}

	if p.GlobalType != "" {
		return "c." + p.VarName
	}

	// A generated Type (BaseType set) has none of the methods or
	// conversions below: convert to the type it was declared from first.
	// That conversion is always legal, since it targets the generated
	// type's own underlying type.
	tp, v := p.Type, p.VarName
	if p.Pointer {
		v = "*" + v
	}

	uncasted := v
	if p.BaseType != "" {
		tp = p.BaseType
		v = tp + "(" + v + ")"
	}

	switch tp {
	case "string":
		return v
	case "types.Email":
		return "string(" + uncasted + ")"
	case "bool":
		return "strconv.FormatBool(" + v + ")"
	case "int":
		return "strconv.Itoa(" + v + ")"
	case "int32":
		return "strconv.FormatInt(int64(" + uncasted + "), 10)"
	case "int64":
		return "strconv.FormatInt(" + v + ", 10)"
	case "uint":
		return "strconv.FormatUint(uint64(" + uncasted + "), 10)"
	case "uint32":
		return "strconv.FormatUint(uint64(" + uncasted + "), 10)"
	case "uint64":
		return "strconv.FormatUint(" + v + ", 10)"
	case "float32":
		return "strconv.FormatFloat(float64(" + uncasted + "), 'f', -1, 32)"
	case "float64":
		return "strconv.FormatFloat(" + v + ", 'f', -1, 64)"
	case "uuid.UUID":
		return v + ".String()"
	case "url.URL":
		return v + ".String()"
	case "time.Time":
		if p.IsUnix {
			return "strconv.Itoa(int(" + v + ".Unix()))"
		}

		if p.IsUnixMilli {
			return "strconv.FormatInt(" + v + ".UnixMilli(), 10)"
		}

		return v + ".Format(time.RFC3339)"
	case "civil.Date":
		if p.IsUnix {
			return "strconv.FormatInt(" + v + ".In(time.UTC).Unix(), 10)"
		}

		if p.IsDateBasic {
			return v + `.In(time.UTC).Format("20060102")`
		}

		return v + ".String()"
	case "net.IP":
		return v + ".String()"
	case "time.Duration":
		if p.IsUnixMilli {
			return "strconv.FormatInt(" + v + ".Milliseconds(), 10)"
		}

		return "strconv.FormatInt(int64(" + v + "/time.Second), 10)"
	default:
		return "fmt.Sprint(" + v + ")"
	}
}

// PathExpr is the Go expression of the parameter in a path, escaped where its text can hold what a path reads as its
// own: url.URL.JoinPath takes its elements as escaped path text, so a percent sign would make it drop the path, and a
// slash would separate segments, as OpenAPI says a path parameter's never does. All but the characters RFC 3986 leaves
// unreserved are escaped, as clients written in JavaScript do with encodeURIComponent, so that a colon, say, reaches
// the server as a recording of such a client has it. A parameter marked x-allow-slashes, see [Param.AllowSlashes],
// keeps its slashes, and is escaped part by part. A fixed value is escaped as the code is generated; a number, a UUID
// or a date never needs it.
func (p Param) PathExpr() string {
	expr := p.FormatExpr()

	if p.Value != "" {
		if v, err := strconv.Unquote(expr); err == nil {
			if p.AllowSlashes {
				return strconv.Quote(escapePathSegments(v))
			}

			return strconv.Quote(escapePathSegment(v))
		}
	}

	tp := cmp.Or(p.BaseType, p.Type)
	if p.Value == "" && p.GlobalType == "" {
		switch tp {
		case "bool", "int", "int32", "int64", "uint", "uint32", "uint64", "float32", "float64",
			"uuid.UUID", "time.Duration", "civil.Date":
			return expr
		case "time.Time":
			if p.IsUnix || p.IsUnixMilli {
				return expr
			}
		}
	}

	if p.AllowSlashes {
		return "escapePathSegments(" + expr + ")"
	}

	return "escapePathSegment(" + expr + ")"
}

// escapePathSegment is what the generated function of that name makes of s, for a fixed value.
func escapePathSegment(s string) string {
	switch s {
	case ".", "..":
		return strings.ReplaceAll(s, ".", "%2E")
	default:
		return strings.ReplaceAll(url.QueryEscape(s), "+", "%20")
	}
}

// escapePathSegments is what the generated function of that name makes of s, for a fixed value.
func escapePathSegments(s string) string {
	parts := strings.Split(s, "/")
	for i, part := range parts {
		parts[i] = escapePathSegment(part)
	}

	return strings.Join(parts, "/")
}

// allowsSlashes reports whether p is marked x-allow-slashes: true.
func allowsSlashes(p *openapi.Parameter) bool {
	if len(p.Extensions) == 0 {
		return false
	}

	var ext struct {
		AllowSlashes bool `json:"x-allow-slashes"`
	}

	return json.Unmarshal(p.Extensions, &ext) == nil && ext.AllowSlashes
}

// EscapesPathSegment reports whether the generated client escapes a path parameter, with escapePathSegment.
func (doc Document) EscapesPathSegment() bool {
	return doc.EscapesPathSegments() || slices.ContainsFunc(doc.Operations, func(op Operation) bool {
		return slices.ContainsFunc(op.PathParams, func(p Param) bool {
			return strings.Contains(p.PathExpr(), "escapePathSegment")
		})
	})
}

// EscapesPathSegments reports whether a path parameter keeps its slashes, which the generated escapePathSegments
// escapes around.
func (doc Document) EscapesPathSegments() bool {
	return slices.ContainsFunc(doc.Operations, func(op Operation) bool {
		return slices.ContainsFunc(op.PathParams, func(p Param) bool { return p.AllowSlashes })
	})
}

func fromRequestBody(rb *openapi.RequestBody) (*ReqBody, error) {
	if raw := rawBody(rb); raw != nil {
		return raw, nil
	}

	for mr, mt := range rb.Content.ByIndex() {
		if mt.Schema == nil {
			continue
		}

		tp, err := SchemaGoType(mt.Schema)
		if err != nil {
			return nil, err
		}

		body := &ReqBody{
			TypeName:    tp.String(),
			ContentType: string(mr),
			Required:    rb.Required,
			Description: refDescription(mt.Schema),
		}

		if mr == mediaTypeForm {
			if body.Form, err = formMembers(mt.Schema); err != nil {
				return nil, fmt.Errorf("%s: %w", mr, err)
			}
		}

		return body, nil
	}

	return nil, nil
}

func fromResponses(responses openapi.OperationResponses, opName string) (Responses, *GoType, bool, bool, bool, bool, error) {
	var (
		result          Responses
		successReturn   *GoType
		rawBytesSuccess bool
		streamSuccess   bool
		xmlSuccess      bool
		emptySuccess    bool
	)

	for code, rRef := range responses.ByIndex() {
		r := rRef.Value

		isSuccess := code.IsSuccess()
		goConst := statusCodeToConst(code)

		// A success that comes in more than one content type returns a struct of a field for each.
		if isSuccess {
			answer, err := answerOf(r, rRef.Ref, opName)
			if err != nil {
				return nil, nil, false, false, false, false, fmt.Errorf("response %s: %w", code, err)
			}

			if answer != nil {
				goType := &GoType{Name: answer.Name}

				result = append(result, Response{
					StatusCode:  string(code),
					GoConstant:  goConst,
					IsRange:     isRange(code),
					Description: cmp.Or(cmp.Or(rRef.Ref, &openapi.Reference{}).Description, r.Description),
					GoType:      goType,
					IsSuccess:   true,
					Answer:      answer,
				})

				if successReturn == nil && !emptySuccess {
					successReturn = goType
				}

				continue
			}
		}

		// Prefer a JSON media type; if the response declares content but none
		// of it is JSON (e.g. text/plain), fall back to the first declared
		// media type and treat the body as an opaque byte stream.
		var (
			jsonContentType   string
			jsonSchema        *openapi.Schema
			xmlContentType    string
			xmlSchema         *openapi.Schema
			jsonLDContentType string
			jsonLDSchema      *openapi.Schema
			htmlContentType   string
			htmlSchema        *openapi.Schema
			htmlSources       []HTMLSource
			firstContentType  string
		)
		for mr, mt := range r.Content.ByIndex() {
			if firstContentType == "" {
				firstContentType = string(mr)
			}

			if jsonLDContentType == "" && isJSONLD(mt) {
				jsonLDContentType, jsonLDSchema = string(mr), mt.Schema
			}

			if htmlContentType == "" && mt.Schema != nil {
				sources, err := htmlSourcesOf(mt)
				if err != nil {
					return nil, nil, false, false, false, false, fmt.Errorf("response %s: %s: %w", code, mr, err)
				}

				if sources != nil {
					htmlContentType, htmlSchema, htmlSources = string(mr), mt.Schema, sources
				}
			}

			if xmlContentType == "" && isXMLMediaType(string(mr)) && mt.Schema != nil {
				xmlContentType, xmlSchema = string(mr), mt.Schema
			}

			if isJSONBody(string(mr), mt) {
				jsonContentType = string(mr)
				jsonSchema = mt.Schema
				break
			}
		}

		var (
			goType      *GoType
			contentType string
			isRawBytes  bool
			isStream    bool
			isXML       bool
			isJSONLD    bool
			sources     []HTMLSource
		)

		switch {
		case jsonContentType != "":
			contentType = jsonContentType

			if jsonSchema != nil {
				var err error

				goType, err = SchemaGoType(jsonSchema)
				if err != nil {
					return nil, nil, false, false, false, false, fmt.Errorf("response %s: %w", code, err)
				}
			}
		case xmlContentType != "":
			// a body decoded with encoding/xml into the type its schema says
			var err error

			goType, err = SchemaGoType(xmlSchema)
			if err != nil {
				return nil, nil, false, false, false, false, fmt.Errorf("response %s: %w", code, err)
			}

			contentType, isXML = xmlContentType, true
			jsonSchema = xmlSchema // the body's schema, whatever its encoding
		case htmlContentType != "":
			// an HTML page, decoded into the type its schema says from the values it carries
			var err error

			goType, err = SchemaGoType(htmlSchema)
			if err != nil {
				return nil, nil, false, false, false, false, fmt.Errorf("response %s: %w", code, err)
			}

			contentType, sources = htmlContentType, htmlSources
			jsonSchema = htmlSchema // the data's schema, whatever carries it
		case jsonLDContentType != "":
			// an HTML page, decoded into the type its schema says from the JSON-LD it carries
			var err error

			goType, err = SchemaGoType(jsonLDSchema)
			if err != nil {
				return nil, nil, false, false, false, false, fmt.Errorf("response %s: %w", code, err)
			}

			contentType, isJSONLD = jsonLDContentType, true
			jsonSchema = jsonLDSchema // the data's schema, whatever carries it
		case firstContentType != "" && isSuccess && !cassette.IsText(firstContentType):
			// a zip, a PDF, an image or the like: the body itself, read as it arrives rather than all at once
			contentType = firstContentType
			goType = &GoType{Name: "io.ReadCloser", IsNilable: true}
			isStream = true
		case firstContentType != "":
			contentType = firstContentType
			goType = &GoType{Name: "byte", IsSlice: true}
			isRawBytes = true
		}

		// A description on the $ref itself overrides the referenced
		// response's own, per the Reference Object spec.
		respRef := cmp.Or(rRef.Ref, &openapi.Reference{})

		result = append(result, Response{
			StatusCode:  string(code),
			GoConstant:  goConst,
			IsRange:     isRange(code),
			Description: cmp.Or(respRef.Description, r.Description),
			ContentType: contentType,
			GoType:      goType,
			IsSuccess:   isSuccess,
			IsRawBytes:  isRawBytes,
			IsStream:    isStream,
			IsXML:       isXML,
			IsJSONLD:    isJSONLD,
			HTMLSources: sources,

			BodyDescription: refDescription(jsonSchema),
		})

		// an empty object is still decoded, so anything in it is an error, but there is nothing to return
		if isSuccess && goType != nil && successReturn == nil && !emptySuccess {
			if isEmptyObject(jsonSchema) {
				emptySuccess = true
			} else {
				successReturn = goType
				rawBytesSuccess = isRawBytes
				streamSuccess = isStream
				xmlSuccess = isXML
			}
		}
	}

	return result, successReturn, rawBytesSuccess, streamSuccess, xmlSuccess, emptySuccess, nil
}

func isRange(code openapi.StatusCode) bool {
	_, ok := statusRange(code)
	return ok
}

// statusRange is the first code of a range such as 2XX, and whether code is one.
func statusRange(code openapi.StatusCode) (int, bool) {
	if len(code) != 3 || code[1] != 'X' || code[2] != 'X' || code[0] < '1' || code[0] > '5' {
		return 0, false
	}

	return int(code[0]-'0') * 100, true
}

// Declares reports whether one of the responses is for the status code, alone or in a range, or the default.
func (rs Responses) Declares(code int) bool {
	return slices.ContainsFunc(rs, func(r Response) bool {
		lo, ok := statusRange(openapi.StatusCode(r.StatusCode))

		return r.StatusCode == "default" || r.StatusCode == strconv.Itoa(code) || ok && lo == code/100*100
	})
}

// Condition is the Go condition the status code of a response of r's code meets, as rsp.StatusCode == http.StatusOK
// or, for a range, rsp.StatusCode >= 200 && rsp.StatusCode < 300. It is empty for the default.
func (r Response) Condition() string {
	code := openapi.StatusCode(r.StatusCode)
	if code == openapi.StatusCodeDefault {
		return ""
	}

	if lo, ok := statusRange(code); ok {
		return fmt.Sprintf("rsp.StatusCode >= %d && rsp.StatusCode < %d", lo, lo+100)
	}

	return "rsp.StatusCode == " + r.GoConstant
}

// statusCodeToConst converts an OpenAPI status code to its net/http constant name.
func statusCodeToConst(code openapi.StatusCode) string {
	if code == openapi.StatusCodeDefault {
		return "default"
	}

	// a range, as 2XX, is written as the first code in it, which the server answers with
	if lo, ok := statusRange(code); ok {
		return statusCodeToConst(openapi.StatusCode(strconv.Itoa(lo)))
	}

	n, err := strconv.Atoi(string(code))
	if err != nil {
		return string(code)
	}

	switch text := http.StatusText(n); n {
	case http.StatusNonAuthoritativeInfo:
		return "http.StatusNonAuthoritativeInfo"
	case http.StatusMultiStatus:
		return "http.StatusMultiStatus"
	case http.StatusTeapot:
		return "http.StatusTeapot"
	default:
		if text == "" {
			return string(code)
		}

		// "No Content" → "NoContent" → "http.StatusNoContent"
		return "http.Status" + strings.ReplaceAll(text, " ", "")
	}
}

// fixedValue is the Go string literal of the one value s allows: its const, else the only value of its enum. It is
// empty if s allows more than one.
func fixedValue(s *openapi.Schema) string {
	var v jsontext.Value

	switch {
	case len(s.Const) > 0:
		v = s.Const
	case len(s.Enum) == 1:
		v = s.Enum[0]
	default:
		return ""
	}

	var str string
	if err := json.Unmarshal(v, &str); err == nil {
		return strconv.Quote(str)
	}

	return strconv.Quote(string(v)) // a number or a boolean is sent as it is written
}

// isEmptyObject reports whether s is an object that holds no member at all.
func isEmptyObject(s *openapi.Schema) bool {
	s = deref(s)

	return s != nil && s.Type == openapi.TypeObject && len(s.Properties) == 0 && mapValues(s) == nil &&
		len(s.AllOf) == 0 && len(s.OneOf) == 0 && len(s.AnyOf) == 0
}

// refDescription is what the specification says beside s, a reference to a schema, of where it is used: "" for a
// schema of its own, whose description its type says.
func refDescription(s *openapi.Schema) string {
	if s == nil || s.Ref == nil {
		return ""
	}

	return s.Description
}

// isJSONLD reports whether mt is an HTML page with the schema of the JSON-LD it carries, as openapi-enrich marks one
// x-json-ld.
func isJSONLD(mt *openapi.MediaType) bool {
	if mt.Schema == nil || len(mt.Extensions) == 0 {
		return false
	}

	var ext struct {
		JSONLD bool `json:"x-json-ld"`
	}

	return json.Unmarshal(mt.Extensions, &ext) == nil && ext.JSONLD
}

// isXMLMediaType reports whether mediaType is XML: text/xml, application/xml or one ending in +xml.
func isXMLMediaType(mediaType string) bool {
	return mediaType == "text/xml" || mediaType == "application/xml" || strings.HasSuffix(mediaType, "+xml")
}

// splitPathKey splits a path key into its path and the query it fixes: /query?function=OVERVIEW is the path /query,
// with function always OVERVIEW, for an API that tells its operations at one path apart by a query parameter.
func splitPathKey(key openapi.Path) (openapi.Path, url.Values, error) {
	path, rawQuery, ok := strings.Cut(string(key), "?")
	if !ok {
		return key, nil, nil
	}

	fixed, err := url.ParseQuery(rawQuery)
	if err != nil {
		return "", nil, fmt.Errorf("path %s: query: %w", key, err)
	}

	for name, values := range fixed {
		if len(values) != 1 {
			return "", nil, fmt.Errorf("path %s: query parameter %q is fixed to %d values, not one", key, name, len(values))
		}
	}

	return openapi.Path(path), fixed, nil
}
