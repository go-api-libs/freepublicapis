package codegen

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/MarkRosemaker/cassette"
	"github.com/MarkRosemaker/openapi-codegen/ir"
)

// matchInteractions populates doc.InteractionCalls by matching each interaction
// to a known operation and extracting Go literal argument values.
// Every interaction must match exactly one operation; an error is returned otherwise,
// guaranteeing len(doc.InteractionCalls) == len(interactions) on success.
func matchInteractions(doc *ir.Document, interactions cassette.Interactions) error {
	fillGlobalParamExamples(doc, interactions)

	for _, ia := range interactions {
		if ia.Request.IsScaffold() {
			continue
		}

		call, err := interactionCall(doc, ia)
		if err != nil {
			return err
		}

		call.Client = interactionClient(doc, recordedAt(doc, &ia.Request.URL), optionalKeys(doc.Auth.Others, ia.Request))
		doc.InteractionCalls = append(doc.InteractionCalls, call)
	}

	return nil
}

// interactionCall is the call of the operation ia was made to, with the arguments it was made with.
func interactionCall(doc *ir.Document, ia *cassette.Interaction) (ir.InteractionCall, error) {
	u := &ia.Request.URL

	base := doc.BaseURL.Path
	if server := recordedAt(doc, u); server != nil {
		base = server.Path
	}

	op, pathVals := pickOperation(doc.Operations, ia.Request.Method, u.Path, base, u.Query())
	if op == nil {
		return ir.InteractionCall{}, fmt.Errorf("interaction %s %s: no matching operation found", ia.Request.Method, u)
	}

	call := ir.InteractionCall{
		Op:         op,
		QueryArgs:  queryArgs(op, u),
		HeaderArgs: headerArgs(op.HeaderParams, ia.Request.Headers),
	}

	for _, pp := range op.PathParams {
		call.PathArgs = append(call.PathArgs, goLiteralForType(pp, pathVals[pp.JSONName]))
	}

	switch {
	case op.RequestBody == nil:
	case op.RequestBody.Raw:
		call.BodyLiteral = rawBodyLiteral(op.RequestBody, ia.Request)
	default:
		goType := op.RequestBody.TypeName
		if !op.RequestBody.Required {
			goType = "*" + goType
		}

		var raw any
		if len(ia.Request.Body) > 0 {
			if err := json.Unmarshal(ia.Request.Body, &raw); err != nil {
				return ir.InteractionCall{}, fmt.Errorf("decoding request body for %s: %w", op.Name, err)
			}
		}

		call.BodyLiteral = bodyLiteral(doc, goType, raw)
	}

	setOutcome(&call, op, ia.Response.StatusCode)

	if call.IsSuccess && isRefusal(doc, &ia.Response) {
		call.IsSuccess, call.ErrorType = false, doc.Refusal
	}

	return call, nil
}

// rawBodyLiteral is the argument of a body sent as it is, and of its media type where the caller gives it. The
// recording leaves out what the body held, so another stands in for it.
func rawBodyLiteral(body *ir.ReqBody, req cassette.Request) string {
	lit := "nil"

	switch {
	case len(req.Body) > 0:
		lit = "strings.NewReader(" + strconv.Quote(string(req.Body)) + ")"
	case req.BodyOmitted:
		lit = `strings.NewReader("body")`
	case body.Required:
		lit = "http.NoBody"
	}

	if body.ChooseType() {
		return strconv.Quote(req.Headers.Get("Content-Type")) + ", " + lit
	}

	return lit
}

// isRefusal reports whether resp is the document's refusal in place of the data: a JSON object of its members alone,
// at least one, as the client takes it.
func isRefusal(doc *ir.Document, resp *cassette.Response) bool {
	s := findSchema(doc, doc.Refusal)
	if s == nil {
		return false
	}

	var members map[string]jsontext.Value
	if json.Unmarshal(resp.Body, &members) != nil || len(members) == 0 {
		return false
	}

	for name := range members {
		if !slices.ContainsFunc(s.Fields, func(f ir.Field) bool { return f.JSONName == name }) {
			return false
		}
	}

	return true
}

// relativePath is path without the base URL's path, which is where the operations' paths start. A path that only
// begins with the same letters, as /v1beta/pets for /v1, stays as it is.
func relativePath(path, base string) string {
	rel, ok := strings.CutPrefix(path, base)

	switch {
	case ok && rel == "":
		return "/"
	case ok && strings.HasPrefix(rel, "/"):
		return rel
	default:
		return path
	}
}

// queryArgs are the literals of the query parameters of op the query of u holds a value for.
func queryArgs(op *ir.Operation, u *url.URL) []ir.InteractionParam {
	q := u.Query()

	var args []ir.InteractionParam

	for _, qp := range op.QueryParams {
		if lit := queryLiteral(op, qp, u.RawQuery, q); lit != "" {
			args = append(args, ir.InteractionParam{FieldName: qp.FieldName, Literal: lit})
		}
	}

	return args
}

// queryLiteral is the literal of the query parameter p as written into the query string raw, decoded as q, or empty
// if it is not there.
func queryLiteral(op *ir.Operation, p ir.Param, raw string, q url.Values) string {
	switch {
	case p.MapValue != nil:
		return mapLiteral(p, mapEntries(op, p, raw, q))
	case p.Props != nil:
		return objectLiteral(p, objectEntries(p, raw, q))
	case p.Item != nil:
		values := q[p.JSONName]
		if p.Delimiter != "" {
			values = queryParts(raw, p.JSONName, p.Delimiter)
		}

		if len(values) == 0 {
			return ""
		}

		return sliceLiteral(p, values)
	case q.Get(p.JSONName) != "":
		return fieldLiteral(p, q.Get(p.JSONName))
	default:
		return ""
	}
}

// objectEntries are the values of the members of the object parameter p, by name, as written into raw, decoded as q.
func objectEntries(p ir.Param, raw string, q url.Values) map[string]string {
	if p.Delimiter != "" {
		return pairs(queryParts(raw, p.JSONName, p.Delimiter))
	}

	entries := map[string]string{}

	for _, m := range p.Props {
		key := m.JSONName
		if p.DeepObject {
			key = p.JSONName + "[" + key + "]"
		}

		if v := q.Get(key); v != "" {
			entries[m.JSONName] = v
		}
	}

	return entries
}

// mapEntries are the entries of the map parameter p of op, as written into raw, decoded as q.
func mapEntries(op *ir.Operation, p ir.Param, raw string, q url.Values) map[string]string {
	if p.Delimiter != "" {
		return pairs(queryParts(raw, p.JSONName, p.Delimiter))
	}

	names, prefixes := op.OtherQueryNames(p)
	entries := map[string]string{}

	for k, vs := range q {
		switch {
		case p.DeepObject:
			name, ok := strings.CutPrefix(k, p.JSONName+"[")
			if name, found := strings.CutSuffix(name, "]"); ok && found {
				entries[name] = vs[0]
			}
		case !slices.Contains(names, k) &&
			!slices.ContainsFunc(prefixes, func(prefix string) bool { return strings.HasPrefix(k, prefix) }):
			entries[k] = vs[0]
		}
	}

	return entries
}

// pairs reads names and values in turn.
func pairs(parts []string) map[string]string {
	entries := make(map[string]string, len(parts)/2)
	for i := 0; i+1 < len(parts); i += 2 {
		entries[parts[i]] = parts[i+1]
	}

	return entries
}

func objectLiteral(p ir.Param, entries map[string]string) string {
	var fields []string

	for _, m := range p.Props {
		v, ok := entries[m.JSONName]
		if !ok {
			continue
		}

		fields = append(fields, m.FieldName+": "+fieldLiteral(m, v))
	}

	if len(fields) == 0 {
		return ""
	}

	return p.Type + "{" + strings.Join(fields, ", ") + "}"
}

// defaultType is the type Go gives lit, an untyped constant, where nothing else decides it; ok is false for a literal
// that has a type of its own.
func defaultType(lit string) (string, bool) {
	switch {
	case lit == "true" || lit == "false":
		return "bool", true
	case strings.HasPrefix(lit, `"`) || strings.HasPrefix(lit, "`"):
		return "string", true
	}

	if _, err := strconv.ParseInt(lit, 10, 64); err == nil {
		return "int", true
	}

	if _, err := strconv.ParseFloat(lit, 64); err == nil {
		return "float64", true
	}

	return "", false
}

// newLiteral is a pointer to lit, a literal of goType: new(3) is an *int, whatever the field's type, so a float64 takes
// 3.0 and any other type a conversion.
func newLiteral(goType, lit string) string {
	switch def, ok := defaultType(lit); {
	case !ok || def == goType:
		return fmt.Sprintf("new(%s)", lit)
	case def == "int" && goType == "float64":
		return fmt.Sprintf("new(%s.0)", lit)
	default:
		return fmt.Sprintf("new(%s(%s))", goType, lit)
	}
}

// fieldLiteral is the literal of value as the field of p takes it: a pointer to it where that is one.
func fieldLiteral(p ir.Param, value string) string {
	lit := goLiteralForType(p, value)
	if p.Pointer {
		return newLiteral(p.Type, lit)
	}

	return lit
}

func mapLiteral(p ir.Param, entries map[string]string) string {
	if len(entries) == 0 {
		return ""
	}

	elems := make([]string, 0, len(entries))
	for _, k := range slices.Sorted(maps.Keys(entries)) {
		elems = append(elems, fmt.Sprintf("%q: %s", k, goLiteralForType(*p.MapValue, entries[k])))
	}

	return p.Type + "{" + strings.Join(elems, ", ") + "}"
}

// queryParts returns the parts of the value of the query parameter name in the query string raw, split at sep before
// each is unescaped, as the generated server's queryParts does.
func queryParts(raw, name, sep string) []string {
	for pair := range strings.SplitSeq(raw, "&") {
		k, v, _ := strings.Cut(pair, "=")
		if k, err := url.QueryUnescape(k); err != nil || k != name || v == "" {
			continue
		}

		parts := strings.Split(v, sep)
		for i, p := range parts {
			if u, err := url.QueryUnescape(p); err == nil {
				parts[i] = u
			}
		}

		return parts
	}

	return nil
}

// headerArgs are the literals of the header parameters h holds a value for.
func headerArgs(params ir.Params, h http.Header) []ir.InteractionParam {
	var args []ir.InteractionParam

	for _, hp := range params {
		if val := h.Get(hp.JSONName); val != "" {
			args = append(args, ir.InteractionParam{FieldName: hp.FieldName, Literal: fieldLiteral(hp, val)})
		}
	}

	return args
}

// setOutcome sets whether the call succeeded, and if not, the type of the error it returns, from the status recorded.
func setOutcome(call *ir.InteractionCall, op *ir.Operation, status int) {
	r := findResponse(op, status)
	if r == nil {
		// No declared response for this exact status code: fall back to the
		// HTTP convention so the generated assertion at least checks err==nil
		// vs err!=nil correctly, without asserting a specific error type.
		call.IsSuccess = status >= 200 && status < 300
		return
	}

	call.IsSuccess = r.IsSuccess

	switch {
	case r.IsSuccess:
	case r.IsRawBytes:
		// Nothing was decoded, so there is no generated type to match
		// on: the client hands the body back as an api.ErrorBody.
		call.ErrorType = "api.ErrorBody"
	case r.GoType != nil:
		call.ErrorType = r.GoType.String()
	}
}

// fillGlobalParamExamples gives every global parameter the specification has no
// example for the value that was recorded for it, so that the client default and
// the test environment agree with the cassette they are replayed against.
//
// The specification is not a reliable source here: an example is only present
// when the recorded value survived masking, so credentials tend to be exactly
// the parameters missing one. A credential the specification does have an example
// for takes the recorded value all the same, as that is the one, masked, that a
// replayed request must send.
func fillGlobalParamExamples(doc *ir.Document, interactions cassette.Interactions) {
	for i := range doc.GlobalParams {
		p := &doc.GlobalParams[i]
		if p.Example != "" && p.GlobalType != ir.GlobalAPIKey && p.GlobalType != ir.GlobalAPIUser {
			continue
		}

		for _, ia := range interactions {
			if val := ia.Request.Headers.Get(p.JSONName); val != "" {
				p.Example = strconv.Quote(val)
				break
			}
		}
	}
}

// findResponse returns the operation's declared response matching statusCode,
// or nil if the operation has no response entry for that exact numeric code.
func findResponse(op *ir.Operation, statusCode int) *ir.Response {
	for i := range op.Responses {
		r := &op.Responses[i]
		if n, err := strconv.Atoi(r.StatusCode); err == nil && n == statusCode {
			return r
		}
	}

	return nil
}

// pickOperation returns the operation whose method and path template best
// match the path, which starts with that of the operation's server, else with base. An exact segment-count match beats a trailing-wildcard one,
// so /tasks/{taskId}/score/up wins over /tasks/{taskId} for
// /tasks/abc/score/up; among matches of the same kind, more literal segments
// win, as with net/http's ServeMux, so /things/running beats /things/{thingID}
// for /things/running. The path template breaks any remaining tie. An operation whose path key fixes a query, as
// /query?function=OVERVIEW, matches only a request that carries it, and beats one that fixes less of it.
func pickOperation(ops []ir.Operation, method, path, base string, query url.Values) (*ir.Operation, map[string]string) {
	var (
		bestOp      *ir.Operation
		bestVals    map[string]string
		bestExact   bool
		bestLiteral int
		bestFixed   int
	)
	for i := range ops {
		op := &ops[i]
		if op.Method != method {
			continue
		}

		fixed, _ := url.ParseQuery(op.PathQuery)
		if !carries(query, fixed) {
			continue
		}

		opBase := base
		if op.BaseURL != nil {
			opBase = op.BaseURL.Path
		}

		vals, ok, exact := matchPathTemplate(op.PathTemplate, relativePath(path, opBase))
		if !ok {
			continue
		}

		literal := literalSegments(op.PathTemplate)

		better := bestOp == nil
		switch {
		case better:
		case len(fixed) != bestFixed:
			better = len(fixed) > bestFixed
		case exact != bestExact:
			better = exact
		case literal != bestLiteral:
			better = literal > bestLiteral
		default:
			better = op.PathTemplate < bestOp.PathTemplate
		}

		if better {
			bestOp, bestVals, bestExact, bestLiteral, bestFixed = op, vals, exact, literal, len(fixed)
		}
	}

	return bestOp, bestVals
}

// carries reports whether query holds each parameter of fixed with its values.
func carries(query, fixed url.Values) bool {
	for name, values := range fixed {
		if !slices.Equal(query[name], values) {
			return false
		}
	}

	return true
}

// literalSegments counts the segments of a path template with no parameter in
// them.
func literalSegments(template string) int {
	n := 0
	for seg := range strings.SplitSeq(template, "/") {
		if !strings.Contains(seg, "{") {
			n++
		}
	}

	return n
}

// matchPathTemplate matches a URL path against an operation path template,
// returning the extracted parameter values keyed by parameter name.
// Template segments may be full-segment ({name}) or mid-segment (CIK{name}.json).
// A trailing pure {param} segment acts as a wildcard that consumes all remaining
// path segments joined by "/", enabling multi-segment captures like {path} in
// /package/{path} matching /package/github.com/user/repo. The third return
// value reports whether the match was segment-for-segment exact; callers should
// prefer an exact match over a wildcard one.
func matchPathTemplate(template, path string) (params map[string]string, matched, exact bool) {
	// a trailing slash tells no two operations apart, so neither side's counts
	tParts := strings.Split(strings.TrimSuffix(template, "/"), "/")
	pParts := strings.Split(strings.TrimSuffix(path, "/"), "/")

	if len(tParts) > len(pParts) {
		return nil, false, false
	}

	params = make(map[string]string)
	for i, tp := range tParts {
		// Last template segment that is a pure {param} and there are extra path
		// segments: consume all remaining segments as one slash-joined value.
		if i == len(tParts)-1 &&
			strings.HasPrefix(tp, "{") &&
			strings.HasSuffix(tp, "}") &&
			strings.Count(tp, "{") == 1 &&
			len(pParts) > i+1 {
			params[tp[1:len(tp)-1]] = strings.Join(pParts[i:], "/")
			return params, true, false
		}

		if !extractSegmentParam(tp, pParts[i], params) {
			return nil, false, false
		}
	}

	sameLen := len(tParts) == len(pParts)

	return params, sameLen, sameLen
}

// extractSegmentParam matches one template segment against one path segment,
// populating out with any extracted parameter values. Returns false on mismatch.
func extractSegmentParam(tmpl, value string, out map[string]string) bool {
	if !strings.Contains(tmpl, "{") {
		return tmpl == value
	}

	// Simple case: entire segment is {name}
	if strings.HasPrefix(tmpl, "{") && strings.HasSuffix(tmpl, "}") && strings.Count(tmpl, "{") == 1 {
		out[tmpl[1:len(tmpl)-1]] = value
		return true
	}

	// Mid-segment case: e.g. "CIK{name}.json"
	start := strings.Index(tmpl, "{")
	end := strings.Index(tmpl, "}")
	if start < 0 || end <= start {
		return tmpl == value
	}

	prefix := tmpl[:start]
	suffix := tmpl[end+1:]
	name := tmpl[start+1 : end]

	if len(value) < len(prefix)+len(suffix) || !strings.HasPrefix(value, prefix) || !strings.HasSuffix(value, suffix) {
		return false
	}

	extracted := value[len(prefix):]
	if len(suffix) > 0 {
		extracted = extracted[:len(extracted)-len(suffix)]
	}

	out[name] = extracted

	return true
}

// sliceLiteral is a Go literal of an array parameter holding values.
func sliceLiteral(p ir.Param, values []string) string {
	elems := make([]string, len(values))
	for i, v := range values {
		elems[i] = goLiteralForType(*p.Item, v)
	}

	return p.Type + "{" + strings.Join(elems, ", ") + "}"
}

// goLiteralForType returns a Go literal expression for value given a path,
// query, or header param, mirroring ir.Param.FormatExpr, which performs the
// same conversion in the other direction when the client builds the request.
func goLiteralForType(p ir.Param, value string) string {
	// a generated type takes the literal of the type it was declared from
	switch cmp.Or(p.BaseType, p.Type) {
	case "int", "int32", "int64", "uint", "uint32", "uint64", "float32", "float64", "bool":
		return value
	case "time.Duration":
		if p.IsUnixMilli {
			return value + " * time.Millisecond"
		}

		return value + " * time.Second"
	case "net.IP":
		return fmt.Sprintf("net.ParseIP(%q)", value)
	case "url.URL":
		if u, err := url.Parse(value); err == nil {
			return urlLiteral(u)
		}
	case "uuid.UUID":
		return fmt.Sprintf("uuid.MustParse(%q)", value)
	case "time.Time":
		// IsUnix: FormatExpr encoded the param as v.Unix(), so the
		// recorded value is a Unix timestamp, not an RFC 3339 string.
		if p.IsUnix {
			return fmt.Sprintf("time.Unix(%s, 0)", value)
		}

		if p.IsUnixMilli {
			return fmt.Sprintf("time.UnixMilli(%s)", value)
		}

		if t, err := time.Parse(time.RFC3339Nano, value); err == nil {
			return timeLiteral(t)
		}
	case "civil.Date":
		if p.IsUnix {
			if sec, err := strconv.ParseInt(value, 10, 64); err == nil {
				value = time.Unix(sec, 0).UTC().Format(time.DateOnly)
			}
		}

		if d, err := time.Parse(time.DateOnly, value); err == nil {
			return fmt.Sprintf("civil.Date{Year: %d, Month: %d, Day: %d}", d.Year(), d.Month(), d.Day())
		}
	}

	return fmt.Sprintf("%q", value)
}

// urlLiteral is a Go literal of u.
func urlLiteral(u *url.URL) string {
	var fields []string

	for _, f := range []struct{ name, value string }{
		{"Scheme", u.Scheme},
		{"Opaque", u.Opaque},
		{"Host", u.Host},
		{"Path", u.Path},
		{"RawQuery", u.RawQuery},
		{"Fragment", u.Fragment},
	} {
		if f.value != "" {
			fields = append(fields, fmt.Sprintf("%s: %q", f.name, f.value))
		}
	}

	return "url.URL{" + strings.Join(fields, ", ") + "}"
}

// timeLiteral is a Go expression for t that keeps its offset, so it formats back to what was recorded.
func timeLiteral(t time.Time) string {
	loc := "time.UTC"
	if _, offset := t.Zone(); offset != 0 {
		loc = fmt.Sprintf("time.FixedZone(\"\", %d)", offset)
	}

	return fmt.Sprintf("time.Date(%d, %d, %d, %d, %d, %d, %d, %s)",
		t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), loc)
}

// bodyLiteral returns a Go expression of type goType for the JSON value v (as
// decoded by json.Unmarshal into `any`: map[string]any, []any, string,
// float64, bool, or nil).
//
// It reproduces v as a composite literal wherever it recognizes the shape --
// a struct, an enum member, a slice, a pointer, or a plain scalar -- so the
// generated test reads like a value a person wrote, not a blob to decode.
// Anything it doesn't recognize (maps, unions, oneOf/anyOf, or a mismatch
// between v and what goType expects) falls back to decoding v's own compact
// JSON into goType at test time via apitest.MustDecode, which is always correct
// even where a literal is not worth hand-rolling.
func bodyLiteral(doc *ir.Document, goType string, v any) string {
	if inner, ok := strings.CutPrefix(goType, "api.Nullable["); ok {
		if inner = strings.TrimSuffix(inner, "]"); v == nil {
			return "api.Null[" + inner + "]()"
		}

		return "api.NotNull[" + inner + "](" + bodyLiteral(doc, inner, v) + ")"
	}

	switch {
	case v == nil:
		if strings.HasPrefix(goType, "*") {
			return "nil"
		}
		// A required value with nothing recorded for it: fall through to the
		// zero-value composite literal below rather than emit invalid Go.

	case strings.HasPrefix(goType, "*"):
		return newLiteral(goType[1:], bodyLiteral(doc, goType[1:], v))

	case strings.HasPrefix(goType, "[]"):
		arr, ok := v.([]any)
		if !ok {
			break
		}

		elems := make([]string, len(arr))
		for i, e := range arr {
			elems[i] = bodyLiteral(doc, goType[2:], e)
		}

		return fmt.Sprintf("%s{%s}", goType, strings.Join(elems, ", "))
	}

	if s := findSchema(doc, goType); s != nil {
		switch s.Kind {
		case ir.SchemaKindStruct, ir.SchemaKindAllOf:
			obj, isObj := v.(map[string]any)
			hasEmbedded := slices.ContainsFunc(s.Fields, func(f ir.Field) bool { return f.Embedded })

			// A non-object value where an object was expected, or a schema
			// with an allOf-embedded field (Field.Name is empty there, so it
			// has no JSON key of its own to look values up by): not worth
			// hand-rolling, fall through to the fallback below instead.
			if isObj && !hasEmbedded {
				var fields []string
				for _, f := range s.Fields {
					val, ok := obj[f.JSONName]
					if !ok {
						continue // absent optional field: leave it at its zero value
					}

					if f.IsUnixMilli || f.IsUnixText {
						val = unixAsTime(val, f.IsUnixMilli)
					}

					fields = append(fields, fmt.Sprintf("%s: %s", f.Name, bodyLiteral(doc, f.Type, val)))
				}

				if len(fields) == 0 {
					return goType + "{}"
				}

				return fmt.Sprintf("%s{\n%s,\n}", goType, strings.Join(fields, ",\n"))
			}

		case ir.SchemaKindEnum:
			if lit, ok := enumLiteral(s, v); ok {
				return lit
			}
		case ir.SchemaKindAlias:
			// a named scalar takes the scalar's literal, converted unless it is an alias
			if lit, ok := scalarLiteral(s.Type, v); ok {
				if s.IsTypeAlias {
					return lit
				}

				return fmt.Sprintf("%s(%s)", goType, lit)
			}
		default:
		}

		// SchemaKindMap, SchemaKindUnion, an alias of no scalar, or an enum value
		// that didn't match any declared member: not worth hand-rolling.
	}

	if lit, ok := scalarLiteral(goType, v); ok {
		return lit
	}

	return fmt.Sprintf("apitest.MustDecode[%s](t, %s, jsonOpts)", goType, fallbackJSON(v))
}

// findSchema returns doc's named component schema for goType, or nil if
// goType isn't the bare name of one (a built-in type, or a pointer/slice
// expression already stripped by the caller).
func findSchema(doc *ir.Document, goType string) *ir.Schema {
	for i := range doc.Schemas {
		if doc.Schemas[i].Name == goType {
			return &doc.Schemas[i]
		}
	}

	return nil
}

// enumLiteral returns the Go constant for the enum member of s matching v,
// formatted the same way ir.formatEnumValue derived each member's display
// form from the spec, so the comparison lines up exactly.
func enumLiteral(s *ir.Schema, v any) (string, bool) {
	var display string
	switch s.Type {
	case "string":
		str, ok := v.(string)
		if !ok {
			return "", false
		}

		display = str
	case "bool":
		b, ok := v.(bool)
		if !ok {
			return "", false
		}

		display = strconv.FormatBool(b)
	default: // int-family or float-family
		f, ok := v.(float64)
		if !ok {
			return "", false
		}

		if strings.HasPrefix(s.Type, "float") {
			display = strconv.FormatFloat(f, 'g', -1, 64)
		} else {
			display = strconv.FormatInt(int64(f), 10)
		}
	}

	for _, ev := range s.EnumValues {
		if ev.Value == display {
			return ev.GoName, true
		}
	}

	return "", false
}

// scalarLiteral returns a Go literal for v as a built-in or well-known
// wrapper type, or ok=false when goType isn't one it knows how to express
// directly.
func scalarLiteral(goType string, v any) (string, bool) {
	switch goType {
	case "string":
		s, ok := v.(string)
		if !ok {
			return "", false
		}

		return fmt.Sprintf("%q", s), true

	case "bool":
		b, ok := v.(bool)
		if !ok {
			return "", false
		}

		return strconv.FormatBool(b), true

	case "int", "int8", "int16", "int32", "int64", "uint", "uint8", "uint16", "uint32", "uint64":
		f, ok := v.(float64)
		if !ok {
			return "", false
		}
		// An untyped integer constant assigns directly to any of these
		// field types, so no conversion is needed regardless of goType.
		return strconv.FormatInt(int64(f), 10), true

	case "float32", "float64":
		f, ok := v.(float64)
		if str, isStr := v.(string); isStr { // a number sent as a string, see ir.Field.IsStringOrNumber
			var err error

			f, err = strconv.ParseFloat(str, 64)
			ok = err == nil
		}

		if !ok {
			return "", false
		}

		return strconv.FormatFloat(f, 'g', -1, 64), true

	case "uuid.UUID":
		s, ok := v.(string)
		if !ok {
			return "", false
		}

		return fmt.Sprintf("uuid.MustParse(%q)", s), true

	case "time.Time":
		switch v := v.(type) {
		case float64: // an integer of unix time
			return fmt.Sprintf("time.Unix(%d, 0)", int64(v)), true
		case string:
			if t, err := time.Parse(time.RFC3339Nano, v); err == nil {
				return timeLiteral(t), true
			}
		}

		return "", false

	case "civil.Date":
		var d time.Time

		switch v := v.(type) {
		case float64: // an integer of unix time
			d = time.Unix(int64(v), 0).UTC()
		case string:
			var err error
			if d, err = time.Parse(time.DateOnly, v); err != nil {
				if d, err = time.Parse("20060102", v); err != nil { // ISO 8601's basic form, see ir.Field.IsDateBasic
					return "", false
				}
			}
		default:
			return "", false
		}

		return fmt.Sprintf("civil.Date{Year: %d, Month: %d, Day: %d}", d.Year(), d.Month(), d.Day()), true

	default:
		return "", false
	}
}

// fallbackJSON returns v's compact JSON encoding as a quoted Go string
// literal, for embedding in an apitest.MustDecode call. Object members are sorted
// by name: v holds maps, so that generating twice writes the same code.
func fallbackJSON(v any) string {
	data, err := json.Marshal(v, json.Deterministic(true))
	if err != nil {
		// v was itself decoded from JSON moments ago, so re-encoding it
		// cannot fail; this is unreachable in practice.
		return fmt.Sprintf("%q", "null")
	}

	return fmt.Sprintf("%q", string(data))
}

// unixAsTime is v, unix time in milliseconds if milli, else in seconds, as an integer or a string of one, or an array
// of them, as the time it holds in RFC 3339, which scalarLiteral takes as it is, where it would take an integer as unix
// seconds and a string of one as no time; see ir.Field.IsUnixMilli and ir.Field.IsUnixText.
func unixAsTime(v any, milli bool) any {
	switch v := v.(type) {
	case float64:
		if !milli {
			return v
		}

		return time.UnixMilli(int64(v)).UTC().Format(time.RFC3339Nano)
	case string:
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return v
		}

		if milli {
			return time.UnixMilli(n).UTC().Format(time.RFC3339Nano)
		}

		return time.Unix(n, 0).UTC().Format(time.RFC3339Nano)
	case []any:
		out := make([]any, len(v))
		for i, e := range v {
			out[i] = unixAsTime(e, milli)
		}

		return out
	default:
		return v
	}
}

// optionalKeys are the options of the keys among others a call sends only where they are set, which req carried. A
// recording masks the whole Cookie header, so any Cookie header carries a cookie key, unless it names others.
func optionalKeys(others []ir.APIKey, req cassette.Request) []string {
	var opts []string

	for _, k := range others {
		if k.Required {
			continue
		}

		var carried bool

		switch k.In {
		case "header":
			carried = req.Headers.Get(k.Name) != ""
		case "query":
			carried = req.URL.Query().Has(k.Name)
		case "cookie":
			cookie := req.Headers.Get("Cookie")
			carried = cookie != "" && (strings.Trim(cookie, "*") == "" || strings.Contains(cookie, k.Name+"="))
		}

		if carried {
			opts = append(opts, k.Option)
		}
	}

	return opts
}

// recordedAt is the server besides the first that a call to u was made against, or nil: the one of
// [ir.Document.OtherServers] with u's scheme and host whose path u is below, the longest such path. Any other call
// is taken for one to the first server, whatever its host: a recording may be of a server standing in for it.
func recordedAt(doc *ir.Document, u *url.URL) *ir.URLParts {
	var at *ir.URLParts

	for i := range doc.OtherServers {
		s := &doc.OtherServers[i]
		if s.Scheme != u.Scheme || s.Host != u.Host || !below(u.Path, s.Path) {
			continue
		}

		if at == nil || len(s.Path) > len(at.Path) {
			at = s
		}
	}

	if at != nil && doc.BaseURL.Scheme == u.Scheme && doc.BaseURL.Host == u.Host &&
		below(u.Path, doc.BaseURL.Path) && len(doc.BaseURL.Path) >= len(at.Path) {
		return nil
	}

	return at
}

// below reports whether path is base or a path below it. One that only begins with the same letters, as
// /v1beta/pets for /v1, is not.
func below(path, base string) bool {
	rel, ok := strings.CutPrefix(path, base)

	return ok && (rel == "" || strings.HasPrefix(rel, "/"))
}

// interactionClient is the variable of the client that calls server, nil for the first, and sends the optional keys
// opts set, adding it to doc.
func interactionClient(doc *ir.Document, server *ir.URLParts, opts []string) string {
	if server == nil && len(opts) == 0 {
		return "c"
	}

	var name string
	if server != nil {
		name = "at" + pascal(server.Host)
	}

	if len(opts) > 0 {
		name += "With" + strings.TrimPrefix(strings.Join(opts, ""), "With")
	}

	name = strings.ToLower(name[:1]) + name[1:]

	// two servers of one host differ by a number
	for n, base := 2, name; ; n++ {
		i := slices.IndexFunc(doc.InteractionClients, func(c ir.InteractionClient) bool { return c.Name == name })
		if i < 0 {
			doc.InteractionClients = append(doc.InteractionClients, ir.InteractionClient{Name: name, Server: server, Options: opts})

			return name
		}

		if same(doc.InteractionClients[i].Server, server) {
			return name
		}

		name = base + strconv.Itoa(n)
	}
}

// same reports whether two servers of a client are one: both the first, or the same other.
func same(a, b *ir.URLParts) bool {
	if a == nil || b == nil {
		return a == b
	}

	return *a == *b
}

// pascal is a host as part of a Go name: its letters and digits, each run begun with a capital, as OpenrouterAi for
// openrouter.ai.
func pascal(host string) string {
	var b strings.Builder

	upper := true

	for _, r := range host {
		switch {
		case !unicode.IsLetter(r) && !unicode.IsDigit(r):
			upper = true
		case upper:
			b.WriteRune(unicode.ToUpper(r))

			upper = false
		default:
			b.WriteRune(r)
		}
	}

	return b.String()
}
