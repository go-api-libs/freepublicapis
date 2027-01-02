package ir

import (
	"cmp"
	"net/url"
	"slices"
	"strings"
)

// FakeCall is an operation the generated test of a fake calls, and the arguments it calls it with after its context.
type FakeCall struct {
	Operation
	Args string
	// Answerable is whether a fake can answer the call with success, and AnswerValue the value it answers with where
	// there is one: a success the server encodes as JSON, or none.
	Answerable  bool
	AnswerValue string
}

// FakeCalls are the operations a client can call against a fake that implements none of them, each with arguments
// the server reads as a call: a sample of each parameter, so that the path routes and the server parses each, and a
// body it decodes. An operation with a required parameter no sample can be given for is left out, as the server
// refuses the call without one before the fake is asked.
func (doc Document) FakeCalls() []FakeCall {
	var calls []FakeCall

	for _, op := range doc.Operations {
		params, ok := doc.fakeParams(op)
		if !ok {
			continue
		}

		var args []string

		for _, p := range op.PathParams {
			lit, found := doc.sampleLiteral(p.Type)
			if !found {
				ok = false
				break
			}

			args = append(args, lit)
		}

		if !ok {
			continue
		}

		if params != "" {
			args = append(args, params)
		}

		if op.RequestBody != nil {
			if !op.RequestBody.Required || op.RequestBody.Raw {
				args = append(args, strings.TrimPrefix(doc.BodyArg(op), ", "))
			} else {
				// a body the server decodes as it was sent: a union in it set to an alternative it tells apart
				lit, found := doc.valueLiteral(op.RequestBody.TypeName, map[string]bool{})
				if !found {
					continue
				}

				if lit == "" {
					lit = doc.MinimalLiteral(op.RequestBody.TypeName)
				}

				args = append(args, lit)
			}
		}

		call := FakeCall{Operation: op}
		call.AnswerValue, call.Answerable = doc.fakeAnswer(op)
		if len(args) > 0 {
			call.Args = ", " + strings.Join(args, ", ")
		}

		calls = append(calls, call)
	}

	return calls
}

// FakeAnswered are the calls a fake answers with success, see [FakeCall.Answerable].
func (doc Document) FakeAnswered() []FakeCall {
	return slices.DeleteFunc(doc.FakeCalls(), func(c FakeCall) bool { return !c.Answerable })
}

// fakeAnswer is the value a fake answers op with: one of its success, which the server encodes and the client
// decodes, or "" where it has none. ok is false where the success is not JSON, or no value of it can be built, or
// the specification documents none: the server then answers 200 OK, which the client takes for no success.
func (doc Document) fakeAnswer(op Operation) (string, bool) {
	if op.Answer() != nil || op.StreamSuccess || op.RawBytesSuccess || op.XMLSuccess || op.JSONLDSuccess() ||
		len(op.HTMLSuccess()) > 0 || !slices.ContainsFunc(op.Responses, func(r Response) bool { return r.IsSuccess }) {
		return "", false
	}

	t := op.SuccessReturn
	if t == nil {
		return "", true
	}

	switch {
	case t.IsSlice || t.IsArrayOfSize > 0:
		return t.Nilable() + "{}", true
	case t.IsNilable:
		return "nil", true
	}

	lit, ok := doc.valueLiteral(t.Name, map[string]bool{})
	if !ok {
		return "", false
	}

	if lit == "" {
		if sample, ok := doc.sampleLiteral(t.Name); ok {
			return "new(" + sample + ")", true
		}

		return "new(" + t.Name + ")", true
	}

	return "new(" + lit + ")", true
}

// fakeParams is the params argument of a call of op with a sample of every parameter it can be given one for: the
// params struct, or a pointer to it where it is optional, or "" where op takes none. ok is false where a required
// parameter can be given none.
func (doc Document) fakeParams(op Operation) (string, bool) {
	params := op.ParamsInStruct()
	if len(params) == 0 {
		return "", true
	}

	var parts []literalPart

	for _, p := range params {
		if p.Value != "" || p.GlobalType != "" {
			continue // the client sends what it holds
		}

		lit, ok := doc.sampleLiteral(p.Type)
		if !ok && p.BaseType != "" {
			if base, found := doc.sampleLiteral(p.BaseType); found {
				lit, ok = p.Type+"("+base+")", true
			}
		}

		if !ok {
			if p.Required {
				return "", false
			}

			continue
		}

		parts = append(parts, literalPart{p.FieldName, p.fieldLiteral(lit)})
	}

	lit := renderLiteral(op.ParamStructName, parts)
	if !params.Required() {
		lit = "&" + lit
	}

	return lit, true
}

// BadRequest is a request the server refuses for a parameter it cannot parse: its method and target, the path with
// the base path's and its query.
type BadRequest struct {
	Name   string // what is wrong: the operation and the parameter
	Method string
	Target string
	Header string // the header parameter sent "x", if it is one
}

// urlSample is a value of a parameter of goType as it is written in a URL, where the server parses it as valid.
func urlSample(goType string) (string, bool) {
	switch goType {
	case "string":
		return "sample", true
	case "int", "int32", "int64", "uint", "uint32", "uint64":
		return "1", true
	case "float32", "float64":
		return "1.5", true
	case "bool":
		return "true", true
	case "uuid.UUID":
		return "6344e926-01ed-4659-81e8-ea3174a9c351", true
	case "time.Time":
		return "2026-01-02T03:04:05Z", true
	case "civil.Date":
		return "2026-01-02", true
	default:
		return "", false
	}
}

// parsed reports whether the server parses a parameter of goType, so that a value it cannot read is refused.
func parsed(goType string) bool {
	_, ok := urlSample(goType)
	return ok && goType != "string"
}

// urlType is the type a value of p is parsed as from a URL.
func urlType(p Param) string { return cmp.Or(p.BaseType, p.Type) }

// fakeSamples are, by name, a value the server parses as valid of each of op's path parameters and each required query
// parameter the client does not set itself. ok is false where one can be given none.
func fakeSamples(op Operation) (map[string]string, bool) {
	samples := map[string]string{}

	for _, p := range op.PathParams {
		s, ok := urlSample(urlType(p))
		if !ok {
			return nil, false
		}

		samples[p.JSONName] = s
	}

	for _, p := range op.QueryParams {
		if !p.Required || p.Value != "" {
			continue
		}

		s, ok := urlSample(urlType(p))
		if !ok {
			return nil, false
		}

		samples[p.JSONName] = s
	}

	return samples, true
}

// fakeTarget is the target of a request of op, with the base path: samples in place of its parameters, "x" in place
// of the one named bad, and the query op fixes.
func (doc Document) fakeTarget(op Operation, samples map[string]string, bad string) string {
	path := op.PathTemplate
	for _, p := range op.PathParams {
		v := samples[p.JSONName]
		if p.JSONName == bad {
			v = "x"
		}

		path = strings.ReplaceAll(path, "{"+p.JSONName+"}", v)
	}

	var query []string

	for _, p := range op.QueryParams {
		switch {
		case p.JSONName == bad:
			query = append(query, url.QueryEscape(p.JSONName)+"=x")
		case p.Required && p.Value == "":
			query = append(query, url.QueryEscape(p.JSONName)+"="+url.QueryEscape(samples[p.JSONName]))
		}
	}

	// as the client does, the fixed query is sent too: it tells apart operations at one path
	if q := op.FixedQuery(); q != "" {
		query = append(query, q)
	}

	path = doc.FakeBasePath() + path
	if len(query) > 0 {
		path += "?" + strings.Join(query, "&")
	}

	return path
}

// FakeBadRequests are, for each parameter the server parses, a request with "x" in its place, or in its header and a valid sample in
// every other: the server must refuse it with 400 Bad Request. An operation with a parameter no sample can be given
// for is left out.
func (doc Document) FakeBadRequests() []BadRequest {
	var out []BadRequest

	for _, op := range doc.Operations {
		samples, ok := fakeSamples(op)
		if !ok {
			continue
		}

		for _, p := range append(slices.Clone(op.PathParams), op.QueryParams...) {
			if p.Value != "" || len(p.Props) > 0 || p.MapValue != nil || !parsed(urlType(p)) {
				continue
			}

			out = append(out, BadRequest{
				Name: op.Name + "/" + p.JSONName, Method: op.Method, Target: doc.fakeTarget(op, samples, p.JSONName),
			})
		}

		for _, p := range op.HeaderParams {
			if p.Value != "" || !parsed(urlType(p)) {
				continue
			}

			out = append(out, BadRequest{
				Name: op.Name + "/" + p.JSONName, Method: op.Method, Target: doc.fakeTarget(op, samples, ""), Header: p.JSONName,
			})
		}
	}

	return out
}

// FakeFailure is the operation a fake answers with an error in the test of how the server writes one, and the target
// of a request the server passes on to it.
type FakeFailure struct {
	FakeCall
	Target string
}

// FakeFailing is the first operation a request reaches the fake with when it carries a sample of each path and
// required query parameter, and no header or body; nil where there is none.
func (doc Document) FakeFailing() *FakeFailure {
	for _, c := range doc.FakeCalls() {
		if len(c.HeaderParams) > 0 || c.RequestBody != nil {
			continue
		}

		if samples, ok := fakeSamples(c.Operation); ok {
			return &FakeFailure{FakeCall: c, Target: doc.fakeTarget(c.Operation, samples, "")}
		}
	}

	return nil
}
