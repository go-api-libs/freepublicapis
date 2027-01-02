package enrich

import (
	"encoding/base64"
	"encoding/json/jsontext"
	"fmt"
	"maps"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/MarkRosemaker/cassette"
	"github.com/MarkRosemaker/errpath"
	"github.com/MarkRosemaker/openapi"
	merge "github.com/MarkRosemaker/openapi-merge"
)

const (
	schemeNameBearer = "bearerAuth"
	schemeNameBasic  = "BasicAuth"
)

func analyzeInteraction(doc *openapi.Document, ia *cassette.Interaction) error {
	reqURL := new(ia.Request.URL)

	// 1. Initialize doc.Servers[0] from the first request if empty.
	// Use scheme+host only; path prefixes (e.g. versioning) are the caller's responsibility.
	if len(doc.Servers) == 0 {
		doc.Servers = openapi.Servers{{URL: reqURL.Scheme + "://" + reqURL.Host}}
	}

	// 2. Determine the effective server base URL for this request.
	// When the host matches the document-level server the request is at home.
	// When it differs, the path item will carry its own servers entry so clients
	// know which host to reach that path on.
	defaultURL, err := url.Parse(doc.Servers[0].URL)
	if err != nil {
		return fmt.Errorf("parsing server URL: %w", err)
	}

	reqServerURL := doc.Servers[0].URL
	altHost := reqURL.Host != defaultURL.Host
	if altHost {
		reqServerURL = reqURL.Scheme + "://" + reqURL.Host
	}

	// 3. Find or create the path item.
	matchedPath, pi := findPathItem(doc, reqURL)
	if pi == nil {
		// Detect ID-like segments and replace with {param} placeholders, unless the key copies a template's.
		if _, fixed := splitPath(matchedPath); len(fixed) == 0 {
			matchedPath = newParametricPath(string(matchedPath))
		}

		// Delete "/" placeholder if it exists and we're adding a real path.
		if matchedPath != "/" {
			delete(doc.Paths, "/")
		}

		pi = &openapi.PathItem{}

		if doc.Paths == nil {
			doc.Paths = openapi.Paths{}
		}

		doc.Paths.Set(matchedPath, pi)
	}

	// Declare each parameter of the path's template the path does not declare yet: one detected in a new path, or
	// one in a template written by hand, as /@{user} for /@jeremstar, which codegen refuses undeclared.
	// The original (concrete) relative path gives each its schema.
	addPathParams(pi, matchedPath, pathSegments(relativePath(reqURL, reqServerURL)))

	// Stamp a path-level servers entry when the host differs from the document
	// server, so clients know where to send requests for this specific path,
	// unless one the path declares already holds the request.
	if altHost && !slices.ContainsFunc(pi.Servers, func(s openapi.Server) bool { return underServer(reqURL, s.URL) }) {
		pi.Servers = append(pi.Servers, openapi.Server{URL: reqServerURL})
	}

	// 4. Find or create the operation for this HTTP method.
	op, created := getOrCreateOperation(pi, ia.Request.Method)

	// 5. Process query parameters.
	apiKeys, err := processQueryParams(doc, pi, op, reqURL, matchedPath)
	if err != nil {
		return fmt.Errorf("query params: %w", err)
	}

	// 6. Process request headers.
	var contentType string
	if err := processRequestHeaders(doc, pi.Parameters, op, created, ia.Request.Headers, apiKeys, &contentType); err != nil {
		return fmt.Errorf("request headers: %w", err)
	}

	// 7. Process request body.
	switch {
	case len(ia.Request.Body) > 0 && isJSONMediaType(contentType):
		if err := processRequestBody(op, ia.Request.Body, contentType); err != nil {
			return fmt.Errorf("request body: %w", err)
		}
	case contentType != "" && !cassette.IsText(contentType) && (ia.Request.BodyOmitted || len(ia.Request.Body) > 0):
		addBinaryRequestBody(op, contentType)
	}

	// 8. Infer operation ID if not already set.
	if op.OperationID == "" {
		op.OperationID = inferOperationID(ia.Request.Method, matchedPath)
	}

	// 9. Process response, unless it is a refusal in place of the data, which says nothing of the data.
	if isRefusal(refusalSchema(doc), &ia.Response) {
		return nil
	}

	if err := processResponse(op, &ia.Response); err != nil {
		return &errpath.ErrField{Field: "response", Err: err}
	}

	return nil
}

// getOrCreateOperation returns the existing operation for the given method
// or creates a new one and attaches it.
func getOrCreateOperation(pi *openapi.PathItem, method string) (op *openapi.Operation, created bool) {
	for m, op := range pi.Operations {
		if strings.EqualFold(m, method) {
			return op, false
		}
	}

	op = &openapi.Operation{}
	pi.SetOperation(method, op)

	return op, true
}

// processQueryParams adds the query parameters of reqURL to op, but for the ones path fixes and the API keys, which it returns.
func processQueryParams(doc *openapi.Document, pi *openapi.PathItem, op *openapi.Operation, reqURL *url.URL, path openapi.Path) ([]openapi.SecuritySchemeName, error) {
	var apiKeys []openapi.SecuritySchemeName

	_, fixed := splitPath(path)

	query := reqURL.Query()
	for _, name := range slices.Sorted(maps.Keys(query)) {
		if fixed.Has(name) {
			continue
		}

		if scheme, ok := apiKeyScheme(doc, openapi.SecuritySchemeInQuery, name); ok {
			apiKeys = append(apiKeys, scheme)
			continue
		}

		values := query[name]
		value := strings.Join(values, ",")

		var (
			schema       *openapi.Schema
			explodeFalse bool
		)

		if strings.Contains(value, ",") {
			// Comma-separated → non-exploded array; given more than once, as RANGE=a&RANGE=b → exploded array
			items, err := commaListSchema(value)
			if err != nil {
				return nil, fmt.Errorf("param %q: %w", name, err)
			}

			schema = &openapi.Schema{
				Type:  openapi.TypeArray,
				Items: items,
			}
			explodeFalse = len(values) == 1
		} else {
			switch value {
			case "true", "false":
				schema = &openapi.Schema{
					Type:    openapi.TypeBoolean,
					Example: jsontext.Value(value),
				}
			default:
				var err error

				schema, err = querySchema(value)
				if err != nil {
					return nil, fmt.Errorf("param %q: %w", name, err)
				}
			}
		}

		incoming := &openapi.Parameter{
			Name:   name,
			In:     openapi.ParameterLocationQuery,
			Schema: schema,
		}
		if explodeFalse {
			incoming.Explode = new(false)
		}

		if err := addParam(doc, pi.Parameters, op, incoming, value); err != nil {
			return nil, fmt.Errorf("merging param %q: %w", name, err)
		}
	}

	return apiKeys, nil
}

// processRequestHeaders reads the request headers h into op; created says op has only just been added, so the
// document's security says nothing yet about what it requires. apiKeys are the apiKey schemes the query carried a
// credential for.
func processRequestHeaders(doc *openapi.Document, piParams openapi.ParameterList, op *openapi.Operation, created bool, h http.Header, apiKeys []openapi.SecuritySchemeName, contentType *string) error {
	for _, c := range (&http.Request{Header: h}).Cookies() {
		if scheme, ok := apiKeyScheme(doc, openapi.SecuritySchemeInCookie, c.Name); ok {
			apiKeys = append(apiKeys, scheme)
		}
	}

	for _, key := range slices.Sorted(maps.Keys(h)) {
		if scheme, ok := apiKeyScheme(doc, openapi.SecuritySchemeInHeader, key); ok {
			apiKeys = append(apiKeys, scheme)
		}
	}

	// the credentials one request carried are one requirement, as Geniuslink's key and secret, or Simkl's key and token
	carried := openapi.SecurityRequirement{}
	for _, scheme := range apiKeys {
		carried[scheme] = []string{}
	}

	auth := h.Get("Authorization")

	scheme, ok, err := authScheme(doc, auth)
	if err != nil {
		return fmt.Errorf("header %q: %s: %w", "Authorization", auth, err)
	}

	if ok {
		carried[scheme] = []string{}
	}

	switch {
	case len(carried) > 0:
		requireAuth(doc, op, created, carried)
	case auth == "":
		allowAnonymous(doc, op, created)
	}

	for _, key := range slices.Sorted(maps.Keys(h)) {
		if _, ok := apiKeyScheme(doc, openapi.SecuritySchemeInHeader, key); ok {
			continue
		}

		// assume all keys are stored in canonical form
		if canonical := http.CanonicalHeaderKey(key); canonical != key {
			return fmt.Errorf("header %q: not in canonical form (%q)", key, canonical)
		}

		val := h.Get(key)

		switch key {
		case "Content-Type":
			mt, _, err := mime.ParseMediaType(val)
			if err != nil {
				return fmt.Errorf("parsing media type %q: %w", val, err)
			}

			*contentType = mt
		case "Authorization", "User-Agent", "Referer", "Cookie":
			// a credential, read above, or ignored
		default:
			if isCustomHeader(key) {
				if err := processCustomHeader(doc, piParams, op, key, val); err != nil {
					return fmt.Errorf("header %q: %w", key, err)
				}
			}

			// Standard headers we don't model are silently skipped.
		}
	}

	return nil
}

// authScheme is the name of the document's security scheme for v, the value of an Authorization header, if it is one
// we model.
func authScheme(doc *openapi.Document, v string) (openapi.SecuritySchemeName, bool, error) {
	var scheme, schemeName string

	switch {
	case strings.HasPrefix(v, "Bearer "):
		scheme = openapi.SecuritySchemeBearer
		schemeName = schemeNameBearer
	case strings.HasPrefix(v, "Basic "):
		scheme = openapi.SecuritySchemeBasic
		schemeName = schemeNameBasic

		// Validate it is either masked or actually base64
		encoded := strings.TrimPrefix(v, "Basic ")
		if encoded != strings.Repeat("*", len(encoded)) {
			if _, err := base64.StdEncoding.DecodeString(encoded); err != nil {
				return "", false, fmt.Errorf("invalid basic auth: %w", err)
			}
		}
	default:
		return "", false, nil
	}

	return httpScheme(doc, schemeName, scheme), true, nil
}

func processCustomHeader(doc *openapi.Document, piParams openapi.ParameterList, op *openapi.Operation, name, value string) error {
	schema, err := scalarSchema(value)
	if err != nil {
		return err
	}

	return addParam(doc, piParams, op, &openapi.Parameter{
		Name:     name,
		In:       openapi.ParameterLocationHeader,
		Required: true,
		Schema:   schema,
	}, value)
}

func processRequestBody(op *openapi.Operation, body []byte, contentType string) error {
	schema, err := newSchemaFromJSON(body)
	if err != nil {
		return err
	}

	mr := openapi.MediaRange(contentType)
	if op.RequestBody == nil {
		op.RequestBody = &openapi.RequestBodyRef{Value: &openapi.RequestBody{
			Required: true,
			Content:  openapi.Content{},
		}}
		op.RequestBody.Value.Content.Set(mr, &openapi.MediaType{
			Schema: schema,
		})

		return nil
	}

	rb := op.RequestBody.Value
	if existing, ok := rb.Content[mr]; ok {
		if existing.Schema != nil {
			if err := merge.Schema(deref(existing.Schema), schema, false); err != nil {
				return err
			}

			return growEnums(deref(existing.Schema), body)
		}

		existing.Schema = schema

		return nil
	}

	rb.Content.Set(mr, &openapi.MediaType{Schema: schema})

	return nil
}

func processResponse(op *openapi.Operation, resp *cassette.Response) error {
	sc := openapi.StatusCode(strconv.Itoa(resp.StatusCode))

	var known *openapi.Response
	if existing, ok := op.Responses[sc]; ok {
		known = existing.Value
	}

	incoming, data, err := buildResponse(resp, known)
	if err != nil {
		return fmt.Errorf("building response: %w", err)
	}

	if op.Responses == nil {
		op.Responses = openapi.OperationResponses{} //nolint:exhaustive
	}

	existing, ok := op.Responses[sc]
	if !ok {
		def, hasDefault := op.Responses[openapi.StatusCodeDefault]
		if !hasDefault || resp.StatusCode < http.StatusBadRequest || !fitsResponse(def.Value, resp) {
			op.Responses.Set(sc, &openapi.ResponseRef{Value: incoming})
			return nil
		}

		// the default response, which stands for every status the operation does not declare, holds it already
		existing = def
	}

	if err := merge.Response(existing.Value, incoming); err != nil {
		return err
	}

	for _, mt := range existing.Value.Content {
		if mt.Schema == nil {
			continue
		}

		if err := growEnums(deref(mt.Schema), data); err != nil {
			return &errpath.ErrField{Field: "content", Err: err}
		}
	}

	return nil
}

// componentParamRef returns a $ref to the component parameter with the given
// name and location, or nil if the document declares none. Components are
// keyed by an arbitrary name (e.g. "NotionVersionHeader"), not by the
// parameter's own name, so they have to be searched by value.
func componentParamRef(doc *openapi.Document, name string, in openapi.ParameterLocation) *openapi.ParameterRef {
	for key, p := range doc.Components.Parameters.ByIndex() {
		if p.Value != nil && isParam(p.Value, name, in) {
			return &openapi.ParameterRef{
				Value: p.Value,
				Ref:   &openapi.Reference{Identifier: "#/components/parameters/" + key},
			}
		}
	}

	return nil
}

// isParam reports whether p is the parameter name sent in in. A header's name is the same in any case.
//
// See https://spec.openapis.org/oas/v3.1.0#parameter-object.
func isParam(p *openapi.Parameter, name string, in openapi.ParameterLocation) bool {
	return p.In == in && (p.Name == name || in == openapi.ParameterLocationHeader && strings.EqualFold(p.Name, name))
}

// addParam merges incoming into the matching parameter of the path item or
// operation, or else into a matching component parameter, which the
// operation then references; only when neither exists is incoming added
// inline. text is the value as it was sent, which a parameter declared a
// string reads as a string.
func addParam(doc *openapi.Document, piParams openapi.ParameterList, op *openapi.Operation, incoming *openapi.Parameter, text string) error {
	if existing := findParam(piParams, op.Parameters, incoming.Name, incoming.In); existing != nil {
		incoming.Name = existing.Name // as declared

		if existing.Schema == nil {
			return nil // written by hand with content, which one value as text says nothing of
		}

		if err := readAsDeclared(existing.Schema, incoming, text); err != nil {
			return err
		}

		return merge.Parameter(existing, incoming)
	}

	if ref := componentParamRef(doc, incoming.Name, incoming.In); ref != nil {
		op.Parameters = append(op.Parameters, ref)
		incoming.Name = ref.Value.Name // as declared

		if ref.Value.Schema == nil {
			return nil
		}

		if deref(ref.Value.Schema).Type == "" {
			deref(ref.Value.Schema).Type = openapi.TypeString
		}

		if err := readAsDeclared(ref.Value.Schema, incoming, text); err != nil {
			return err
		}

		return merge.Parameter(ref.Value, incoming)
	}

	op.Parameters = append(op.Parameters, &openapi.ParameterRef{Value: incoming})

	return nil
}

// findParam finds a parameter by name and location in a ParameterList.
func findParam(piParams, opParams openapi.ParameterList, name string, in openapi.ParameterLocation) *openapi.Parameter {
	for _, p := range append(opParams, piParams...) {
		if p.Value != nil && isParam(p.Value, name, in) {
			if p.Value.Schema != nil && deref(p.Value.Schema).Type == "" {
				deref(p.Value.Schema).Type = openapi.TypeString
			}

			return p.Value
		}
	}

	return nil
}

// readAsDeclared reads the value sent as text the way the declared schema
// says, where the text does not contradict it. Any text is a string, so a
// parameter declared a string takes digits, true or a comma list as one; an
// array declared of strings takes any items, one alone too. A parameter or an
// item declared a number takes 48.870 as one, whatever its format. Text a
// declared integer cannot hold, such as abc, is left to fail the merge.
func readAsDeclared(declared *openapi.Schema, incoming *openapi.Parameter, text string) error {
	got := incoming.Schema
	want := deref(declared)

	switch {
	case want.Type == openapi.TypeString && got.Type != openapi.TypeString:
		s, err := newSchemaFromJSON(quote(text))
		if err != nil {
			return err
		}

		incoming.Schema = s
		incoming.Explode = nil // a comma list read as one string
	case want.Type == openapi.TypeArray && want.Items != nil && deref(want.Items).Type == openapi.TypeString &&
		got.Type == openapi.TypeArray && got.Items != nil && deref(got.Items).Type != openapi.TypeString:
		got.Items = &openapi.Schema{Type: openapi.TypeString}
	case want.Type == openapi.TypeArray && want.Items != nil && deref(want.Items).Type == openapi.TypeString &&
		got.Type != openapi.TypeArray:
		incoming.Schema = &openapi.Schema{Type: openapi.TypeString} // the one item sent
	case isNumeric(want) && isNumberText(text) && got.Type != openapi.TypeInteger:
		incoming.Schema = numberLike(want)
	case want.Type == openapi.TypeArray && want.Items != nil && isNumeric(deref(want.Items)) &&
		!slices.ContainsFunc(strings.Split(text, ","), func(s string) bool { return !isNumberText(strings.TrimSpace(s)) }):
		if got.Type != openapi.TypeArray {
			got = &openapi.Schema{Type: openapi.TypeArray, Items: got}
			incoming.Schema = got
		}

		if deref(got.Items).Type != openapi.TypeInteger {
			got.Items = numberLike(deref(want.Items))
		}
	}

	return nil
}

// isNumeric reports whether s is declared a number or an integer.
func isNumeric(s *openapi.Schema) bool {
	return s.Type == openapi.TypeNumber || s.Type == openapi.TypeInteger
}

// numberLike is a number of the format of declared, if that is a number: one value as text says nothing of the format.
func numberLike(declared *openapi.Schema) *openapi.Schema {
	s := &openapi.Schema{Type: openapi.TypeNumber}
	if declared.Type == openapi.TypeNumber {
		s.Format = declared.Format
	}

	return s
}

// isNumberText reports whether value is a number as JSON writes one, such as 48.870 or -5.
func isNumberText(value string) bool {
	v := jsontext.Value(value)
	return v.IsValid() && v.Kind() == '0'
}

// querySchema infers a schema from a single value of a query: a decimal, such as a latitude, is a number where it is
// written the one way a number is written back, so 1.10, which may be a version, is text. In a header, a decimal is
// more often a version, so [scalarSchema] takes it for text.
func querySchema(value string) (*openapi.Schema, error) {
	if f, err := strconv.ParseFloat(value, 64); err == nil && strings.Contains(value, ".") &&
		strconv.FormatFloat(f, 'f', -1, 64) == value {
		return &openapi.Schema{Type: openapi.TypeNumber, Format: openapi.FormatDouble}, nil
	}

	return scalarSchema(value)
}

// scalarSchema infers a schema from a single string value.
func scalarSchema(value string) (*openapi.Schema, error) {
	if isIntegerText(value) {
		return &openapi.Schema{Type: openapi.TypeInteger}, nil
	}

	return newSchemaFromJSON(quote(value))
}

// isIntegerText reports whether value is an integer written the one way an
// integer is written back: no sign but a minus, no leading zero. A sent
// "+966551234567" or "01001234567" keeps what an integer would lose, so it
// is text.
func isIntegerText(value string) bool {
	n, err := strconv.Atoi(value)

	return err == nil && strconv.Itoa(n) == value
}

// commaListSchema infers the item schema from a comma-separated string.
func commaListSchema(value string) (*openapi.Schema, error) {
	parts := strings.Split(value, ",")

	var itemSchema *openapi.Schema
	for _, part := range parts {
		s, err := querySchema(strings.TrimSpace(part))
		if err != nil {
			return nil, err
		}

		if itemSchema == nil {
			itemSchema = s
		} else {
			if err := merge.Schema(itemSchema, s, false); err != nil {
				return nil, err
			}
		}
	}

	return itemSchema, nil
}

// standardRequestHeaders is the set of request headers that are not captured
// as parameters — they are either handled specially or not meaningful to model.
var standardRequestHeaders = map[string]struct{}{
	"Accept":              {},
	"Accept-Charset":      {},
	"Accept-Encoding":     {},
	"Accept-Language":     {},
	"Cache-Control":       {},
	"Connection":          {},
	"Host":                {},
	"If-Match":            {},
	"If-Modified-Since":   {},
	"If-None-Match":       {},
	"If-Unmodified-Since": {},
	"Origin":              {},
	"Pragma":              {},
	"Range":               {},
	"Te":                  {},
	"Transfer-Encoding":   {},
	"Upgrade":             {},
}

// addPathParams adds Required path Parameter definitions to pi for each
// detected parameter name. The schema is inferred from the concrete segment value.
func addPathParams(pi *openapi.PathItem, p openapi.Path, reqSegments []string) {
	base, _ := splitPath(p)

	pp := parsePath(base)
	for i, el := range pp {
		if !el.isParam || declaresPathParam(pi, el.name) {
			continue
		}

		// Look up the concrete segment value from the original request segments.
		var schema *openapi.Schema
		if i < len(reqSegments) {
			if isIntegerText(reqSegments[i]) {
				schema = &openapi.Schema{Type: openapi.TypeInteger}
			} else {
				schema = &openapi.Schema{Type: openapi.TypeString}
			}
		} else {
			schema = &openapi.Schema{Type: openapi.TypeString}
		}

		pi.Parameters = append(pi.Parameters, &openapi.ParameterRef{
			Value: &openapi.Parameter{
				Name:     el.name,
				In:       openapi.ParameterLocationPath,
				Required: true,
				Schema:   schema,
			},
		})
	}
}

// declaresPathParam reports whether pi, or an operation of it, declares the path parameter name.
func declaresPathParam(pi *openapi.PathItem, name string) bool {
	declares := func(params openapi.ParameterList) bool {
		return slices.ContainsFunc(params, func(p *openapi.ParameterRef) bool {
			return p.Value != nil && p.Value.In == openapi.ParameterLocationPath && p.Value.Name == name
		})
	}

	if declares(pi.Parameters) {
		return true
	}

	for _, op := range pi.Operations {
		if declares(op.Parameters) {
			return true
		}
	}

	return false
}

// isCustomHeader reports whether a canonical header name should be captured
// as a parameter — X-* vendor headers or any unknown non-standard header.
func isCustomHeader(key string) bool {
	if strings.HasPrefix(key, "X-") {
		return true
	}

	_, isStd := standardRequestHeaders[key]

	return !isStd
}

// addBinaryRequestBody gives op a request body of the media type contentType that is not text, such as a file
// upload, if it has none of that type yet: a string of bytes, as the recording does not keep it.
func addBinaryRequestBody(op *openapi.Operation, contentType string) {
	if op.RequestBody == nil {
		op.RequestBody = &openapi.RequestBodyRef{Value: &openapi.RequestBody{Required: true, Content: openapi.Content{}}}
	}

	rb := op.RequestBody.Value
	if rb == nil {
		return
	}

	if _, ok := rb.Content[openapi.MediaRange(contentType)]; ok {
		return
	}

	if rb.Content == nil {
		rb.Content = openapi.Content{}
	}

	rb.Content.Set(openapi.MediaRange(contentType), &openapi.MediaType{Schema: binarySchema()})
}

// binarySchema is the schema of a body that is not text: a string of bytes.
func binarySchema() *openapi.Schema {
	return &openapi.Schema{Type: openapi.TypeString, Format: openapi.FormatBinary}
}

// httpScheme is the name of the document's HTTP security scheme for scheme, as "bearer", adding one by name if it has
// none: a spec that declares its bearer scheme as HTTPBearer keeps that one name for it.
func httpScheme(doc *openapi.Document, name, scheme string) openapi.SecuritySchemeName {
	for n, s := range doc.Components.SecuritySchemes.ByIndex() {
		if s != nil && s.Value != nil && s.Value.Type == openapi.SecuritySchemeTypeHTTP &&
			strings.EqualFold(s.Value.Scheme, scheme) {
			return n
		}
	}

	if doc.Components.SecuritySchemes == nil {
		doc.Components.SecuritySchemes = openapi.SecuritySchemes{}
	}

	doc.Components.SecuritySchemes.Set(openapi.SecuritySchemeName(name), &openapi.SecuritySchemeRef{
		Value: &openapi.SecurityScheme{Type: openapi.SecuritySchemeTypeHTTP, Scheme: scheme},
	})

	return openapi.SecuritySchemeName(name)
}
