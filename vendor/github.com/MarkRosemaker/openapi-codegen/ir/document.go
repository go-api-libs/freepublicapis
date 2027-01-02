package ir

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"

	"github.com/MarkRosemaker/openapi"
	compress "github.com/MarkRosemaker/openapi-compress"
	flatten "github.com/MarkRosemaker/openapi-flatten"
	"github.com/MarkRosemaker/ordmap"
	"github.com/ettle/strcase"
)

// FromDocument converts a fully-loaded and flattened openapi.Document to an IR Document.
// cfg provides the package name and optional user-agent override. In debug mode, nothing the specification leaves
// open decodes into any: see narrowUnspecified.
func FromDocument(doc *openapi.Document, packageName, userAgent string, production, debug bool) (*Document, error) {
	refusal, err := refusalSchema(doc)
	if err != nil {
		return nil, err
	}

	clearable, err := rootFlag(doc, ExtensionClearable)
	if err != nil {
		return nil, err
	}

	if err := flatten.Document(doc, flatten.Config{MarkOrigin: true}); err != nil {
		return nil, fmt.Errorf("flatten: %w", err)
	}

	if err := compress.Document(doc, compress.Config{}); err != nil {
		return nil, fmt.Errorf("compress: %w", err)
	}

	if err := exportComponentNames(doc); err != nil {
		return nil, fmt.Errorf("export names: %w", err)
	}

	refusalName, err := refusalGoName(doc, refusal)
	if err != nil {
		return nil, err
	}

	if debug {
		narrowUnspecified(doc)
	}

	// sort the components and responses
	// (but not the paths since it may be good to keep them in the order they were added)
	doc.Components.SortMaps()

	for _, path := range doc.Paths {
		for _, op := range path.Operations {
			op.Responses.Sort()
		}
	}

	baseURL, err := parseBaseURL(doc)
	if err != nil {
		return nil, fmt.Errorf("servers: %w", err)
	}

	otherServers, err := parseOtherServers(doc)
	if err != nil {
		return nil, fmt.Errorf("servers: %w", err)
	}

	if userAgent == "" && doc.Info != nil {
		userAgent = doc.Info.Title
	}

	uses, err := countSchemaUses(doc)
	if err != nil {
		return nil, err
	}

	schemas, err := fromComponentSchemas(doc.Components.Schemas, uses)
	if err != nil {
		return nil, fmt.Errorf("components.schemas: %w", err)
	}

	auth, schemes := fromSecurity(doc.Components.SecuritySchemes, doc.Security, doc.Info.Title)
	auth.Default = defaultAuth(doc.Security, schemes, auth)
	auth.Optional = slices.ContainsFunc(doc.Security, func(r openapi.SecurityRequirement) bool { return len(r) == 0 })

	if beside, required := besideKey(doc.Security, schemes); required {
		auth.Beside = beside
	}

	globalParamsMap, err := getGlobalParams(doc.Paths, doc.Info.Title)
	if err != nil {
		return nil, fmt.Errorf("getting global parameters: %w", err)
	}

	operations, err := fromPaths(doc.Paths, doc.Security, auth.Default, schemes, globalParamsMap)
	if err != nil {
		return nil, fmt.Errorf("paths: %w", err)
	}

	markXMLTags(doc, schemas)
	readFormFiles(operations, schemas)
	dropDecodedPointers(schemas, operations)

	if clearable {
		clearFields(schemas, operations)
	}

	answers, err := collectAnswers(operations, schemas)
	if err != nil {
		return nil, fmt.Errorf("paths: %w", err)
	}

	if err := paginate(operations, schemas, auth); err != nil {
		return nil, fmt.Errorf("paths: %w", err)
	}

	if debug {
		markUnknownEnums(schemas, operations)
	}

	hasURL, hasDuration, hasDate, hasDateTimeOrInt := needsSpecialImports(schemas, operations)

	encodings, err := markEncodings(schemas)
	if err != nil {
		return nil, fmt.Errorf("components.schemas: %w", err)
	}

	var userAgentParam *Param

	globalParams := make(Params, 0, len(globalParamsMap))
	for _, p := range globalParamsMap.ByIndex() {
		// the User-Agent is sent with every request already, from the client's own field, which a required one fills
		if p.GlobalType == GlobalUserAgent {
			userAgentParam = &p
			continue
		}

		// an API key a security scheme declares is the client's, sent where the scheme says, not a header parameter
		// besides it, so a client never has two
		if p.GlobalType == GlobalAPIKey && auth.APIKey.Name != "" {
			continue
		}

		globalParams = append(globalParams, p)
	}

	slices.SortFunc(globalParams, func(a, b Param) int {
		return strings.Compare(a.JSONName, b.JSONName)
	})

	title := ""
	if doc.Info != nil {
		title = strings.TrimSpace(doc.Info.Title)
	}

	if title == "" || title == "API" {
		title = strcase.ToCase(packageName, strcase.TitleCase, ' ') + " API"
	}

	return &Document{
		Title:          title,
		Debug:          debug,
		Refusal:        refusalName,
		Production:     production,
		PackageName:    packageName,
		BaseURL:        baseURL,
		OtherServers:   otherServers,
		UserAgent:      userAgent,
		UserAgentParam: userAgentParam,
		Schemas:        schemas,
		RequestEnums:   requestEnums(schemas, operations),
		Operations:     operations,
		Answers:        answers,
		GlobalParams:   globalParams,
		Auth:           auth,
		HasURLFields:   hasURL,
		// a duration of seconds is a duration's own form, written by a marshaler of every duration the others leave
		HasDurationFields: hasEncoding(encodings, "time.Duration", "") ||
			hasDuration && len(encodings["time.Duration"]) == 0,
		HasDurationMilliFields: encodings["time.Duration"][encodingMilli].all,
		DurationMilliMembers:   encodings["time.Duration"][encodingMilli].members,
		HasDateFields:          hasDate,
		HasDateTimeOrIntFields: hasDateTimeOrInt,
		HasStringOrNumberFields: slices.ContainsFunc(schemas, func(s Schema) bool {
			return slices.ContainsFunc(s.Fields, func(f Field) bool { return f.IsStringOrNumber })
		}),
		HasUnixTimeFields:          encodings["time.Time"][encodingUnix].all,
		HasUnixDateFields:          encodings["civil.Date"][encodingUnix].all,
		UnixTimeMembers:            encodings["time.Time"][encodingUnix].members,
		UnixDateMembers:            encodings["civil.Date"][encodingUnix].members,
		HasBasicDateFields:         encodings["civil.Date"][encodingBasic].all,
		BasicDateMembers:           encodings["civil.Date"][encodingBasic].members,
		HasUnixMilliTimeFields:     encodings["time.Time"][encodingMilli].all,
		UnixMilliTimeMembers:       encodings["time.Time"][encodingMilli].members,
		HasUnixTextTimeFields:      encodings["time.Time"][encodingUnixText].all,
		UnixTextTimeMembers:        encodings["time.Time"][encodingUnixText].members,
		HasUnixMilliTextTimeFields: encodings["time.Time"][encodingMilliText].all,
		UnixMilliTextTimeMembers:   encodings["time.Time"][encodingMilliText].members,
		HasStringDateFields:        hasEncoding(encodings, "civil.Date", ""),
		// a date-time that may be an integer is read by an unmarshaler of every time.Time, which comes first
		HasStringTimeFields: hasEncoding(encodings, "time.Time", "") && !hasDateTimeOrInt,
		HasServerOverrides: slices.ContainsFunc(operations, func(op Operation) bool {
			return op.BaseURL != nil
		}),
	}, nil
}

// parseBaseURL extracts scheme, host, and path from the first server URL.
func parseBaseURL(doc *openapi.Document) (URLParts, error) {
	if len(doc.Servers) == 0 {
		return URLParts{Scheme: "https"}, nil
	}

	return parseServer(doc.Servers[0].URL)
}

// parseOtherServers extracts scheme, host, and path from each server URL after the first.
func parseOtherServers(doc *openapi.Document) ([]URLParts, error) {
	if len(doc.Servers) < 2 {
		return nil, nil
	}

	others := make([]URLParts, 0, len(doc.Servers)-1)

	for _, s := range doc.Servers[1:] {
		parts, err := parseServer(s.URL)
		if err != nil {
			return nil, err
		}

		others = append(others, parts)
	}

	return others, nil
}

func parseServer(raw string) (URLParts, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return URLParts{}, fmt.Errorf("parse %q: %w", raw, err)
	}

	return URLParts{
		Scheme: u.Scheme,
		Host:   u.Host,
		Path:   strings.TrimSuffix(u.Path, "/"),
	}, nil
}

// fromPaths iterates all path items and operations, converting each to ir.Operation.
func fromPaths(paths openapi.Paths, docSecurity openapi.SecurityRequirements, defaultAuth AuthScheme, schemes map[openapi.SecuritySchemeName]AuthScheme, globalParams paramMap) ([]Operation, error) {
	var ops []Operation
	for path, item := range paths.ByIndex() {
		for method, op := range item.Operations {
			// A path item or an operation may name its own server: SEC serves one
			// path from www.sec.gov and the rest from data.sec.gov. Without this
			// the client sends every request to the document's server.
			servers := op.Servers
			if len(servers) == 0 {
				servers = item.Servers
			}

			var override *URLParts
			if len(servers) > 0 {
				parts, err := parseServer(servers[0].URL)
				if err != nil {
					return nil, fmt.Errorf("%s %s: %w", method, path, err)
				}

				override = &parts
			}

			irOp, err := FromOperation(path, item.Parameters, method, op, globalParams)
			if err != nil {
				return nil, fmt.Errorf("%s %s: %w", method, path, err)
			}

			irOp.BaseURL = override
			irOp.Auth = defaultAuth
			irOp.AuthOptional = optionalAuth(docSecurity)
			irOp.Beside, irOp.BesideRequired = besideKey(docSecurity, schemes)

			if op.Security != nil {
				irOp.Auth = requiredAuth(op.Security, schemes)
				irOp.AuthOptional = optionalAuth(op.Security)
				irOp.Beside, irOp.BesideRequired = besideKey(op.Security, schemes)
			}

			ops = append(ops, *irOp)
		}
	}

	return ops, nil
}

// fromSecurity reads the security schemes. Bearer.Name is the environment
// variable the generated client reads the token from, and everything the
// client emits for bearer auth hangs off it being set. Basic's two env
// vars work the same way, one for the username and one for the password.
//
// A scheme's name field only means anything for type apiKey, where it names
// the header, so an http scheme usually leaves it empty. Falling back
// to the title matches how an API key parameter gets its own variable.
//
// Of several apiKey schemes, the first by name that every requirement of
// security lists is the API key. The others are keys of their own: required
// where every requirement lists them too, as a key's secret, and else optional,
// as a session cookie that only a logged-in user has.
func fromSecurity(schemes openapi.SecuritySchemes, security openapi.SecurityRequirements, apiTitle string) (Auth, map[openapi.SecuritySchemeName]AuthScheme) {
	s := Auth{}
	byName := map[openapi.SecuritySchemeName]AuthScheme{}
	keys := map[openapi.SecuritySchemeName]APIKey{}

	for name, sec := range schemes {
		v := sec.Value
		if v.Type == openapi.SecuritySchemeTypeAPIKey {
			byName[name] = AuthAPIKey
			// the scheme's own name for its variable, where the title's would mislead, as LEET_CODE_API_KEY for a CSRF token
			keys[name] = APIKey{
				In: string(v.In), Name: v.Name, Default: extString(v.Extensions, "x-default"),
				EnvName: extString(v.Extensions, "x-env-name"), Prefix: extString(v.Extensions, "x-prefix"),
			}

			continue
		}

		switch v.Scheme {
		case openapi.SecuritySchemeBearer:
			byName[name] = AuthBearer

			name := v.Name
			if name == "" && apiTitle != "" {
				name = strcase.ToSNAKE(apiTitle + "_TOKEN")
			}

			s.Bearer = Bearer{Name: name}
		case openapi.SecuritySchemeBasic:
			byName[name] = AuthBasic

			if apiTitle != "" {
				s.Basic = Basic{
					UsernameEnvName: strcase.ToSNAKE(apiTitle + "_USERNAME"),
					PasswordEnvName: strcase.ToSNAKE(apiTitle + "_PASSWORD"),
				}
			}
		}
	}

	primary := primaryKey(keys, security)

	for _, name := range slices.Sorted(maps.Keys(keys)) {
		k := keys[name]

		if name == primary {
			if k.EnvName == "" && apiTitle != "" {
				k.EnvName = strcase.ToSNAKE(apiTitle + "_KEY")
			}

			s.APIKey = k

			continue
		}

		k.Field, k.Option = strcase.ToCamel(string(name)), "With"+strcase.ToPascal(string(name))
		k.Required = everyRequirementLists(security, name)
		if k.EnvName == "" && apiTitle != "" {
			k.EnvName = strcase.ToSNAKE(apiTitle + "_" + string(name))
		}

		s.Others = append(s.Others, k)
	}

	return s, byName
}

// primaryKey is the first apiKey scheme by name that every requirement of security lists, or else the first by name.
func primaryKey(keys map[openapi.SecuritySchemeName]APIKey, security openapi.SecurityRequirements) openapi.SecuritySchemeName {
	names := slices.Sorted(maps.Keys(keys))

	for _, name := range names {
		if everyRequirementLists(security, name) {
			return name
		}
	}

	if len(names) == 0 {
		return ""
	}

	return names[0]
}

// everyRequirementLists reports whether every requirement of security lists the scheme name, but the empty one,
// which only makes credentials optional: the requirements are alternatives, and a requirement needs every scheme it
// lists.
func everyRequirementLists(security openapi.SecurityRequirements, name openapi.SecuritySchemeName) bool {
	return len(security) > 0 && !slices.ContainsFunc(security, func(r openapi.SecurityRequirement) bool {
		_, ok := r[name]

		return len(r) > 0 && !ok
	})
}

// extString is the string the extension name of ext holds, or "".
func extString(ext openapi.Extensions, name string) string {
	if len(ext) == 0 {
		return ""
	}

	var v map[string]jsontext.Value
	if json.Unmarshal(ext, &v) != nil {
		return ""
	}

	var s string
	if json.Unmarshal(v[name], &s) != nil {
		return ""
	}

	return s
}

// defaultAuth is the scheme the document's security requires, or without any, the one scheme it defines.
func defaultAuth(security openapi.SecurityRequirements, schemes map[openapi.SecuritySchemeName]AuthScheme, auth Auth) AuthScheme {
	switch {
	case security != nil:
		return requiredAuth(security, schemes)
	case auth.Bearer.Name != "":
		return AuthBearer
	case auth.Basic.UsernameEnvName != "":
		return AuthBasic
	case auth.APIKey.Name != "":
		return AuthAPIKey
	default:
		return ""
	}
}

// optionalAuth reports whether security lets a call go without credentials beside requiring some: it lists the empty
// requirement among others.
func optionalAuth(security openapi.SecurityRequirements) bool {
	return len(security) > 1 && slices.ContainsFunc(security, func(r openapi.SecurityRequirement) bool { return len(r) == 0 })
}

// requiredAuth is the scheme of the first requirement of security that lists one the client supports: the API key where
// it lists one, as what goes in the Authorization header can be sent beside it, see besideKey.
func requiredAuth(security openapi.SecurityRequirements, schemes map[openapi.SecuritySchemeName]AuthScheme) AuthScheme {
	for _, req := range security {
		var first AuthScheme

		for _, name := range slices.Sorted(maps.Keys(req)) {
			a := schemes[name]
			if a == AuthAPIKey {
				return a
			}

			first = cmp.Or(first, a)
		}

		if first != "" {
			return first
		}
	}

	return ""
}

// besideKey is the bearer token or basic auth a requirement of security lists beside an API key, or "", and whether
// every requirement does, so that a call without it is refused. It is "" where the API key is not what the operation
// sends, see requiredAuth.
func besideKey(security openapi.SecurityRequirements, schemes map[openapi.SecuritySchemeName]AuthScheme) (beside AuthScheme, required bool) {
	if requiredAuth(security, schemes) != AuthAPIKey {
		return "", false
	}

	required = true

	for _, req := range security {
		var key bool

		var other AuthScheme

		for _, name := range slices.Sorted(maps.Keys(req)) {
			if a := schemes[name]; a == AuthAPIKey {
				key = true
			} else {
				other = cmp.Or(other, a)
			}
		}

		if !key || other == "" {
			required = false
			continue
		}

		beside = cmp.Or(beside, other)
	}

	return beside, required && beside != ""
}

type paramMap = ordmap.OrderedMap[*openapi.Parameter, Param]

func getGlobalParams(paths openapi.Paths, apiTitle string) (paramMap, error) {
	params := paramMap{}

	for _, pi := range paths {
		for _, pRef := range pi.Parameters {
			p := pRef.Value
			if isIgnoredParam(p) {
				continue
			}

			param, err := fromParam(p, apiTitle)
			if err != nil {
				return nil, err
			}

			// A description on the $ref itself overrides the referenced
			// component's own, per the Reference Object spec.
			ref := cmp.Or(pRef.Ref, &openapi.Reference{})
			param.Description = cmp.Or(ref.Description, param.Description)

			if param.GlobalType != "" {
				params.Set(p, param)
			}
		}
	}

	for p := range params {
		if !isInAll(paths, p) {
			delete(params, p)
		}
	}

	return params, nil
}

func isInAll(paths openapi.Paths, p *openapi.Parameter) bool {
	for _, pi := range paths {
		if !slices.ContainsFunc(pi.Parameters, func(param *openapi.ParameterRef) bool {
			return param.Value == p
		}) {
			return false
		}
	}

	return true
}

// needsSpecialImports scans schemas and operation types for url.URL, time.Duration, civil.Date, and any
// date-time-or-integer oneOf fields.
func needsSpecialImports(schemas []Schema, ops []Operation) (hasURL, hasDuration, hasDate, hasDateTimeOrInt bool) {
	check := func(goType string) {
		if containsType(goType, "url.URL") {
			hasURL = true
		}

		if containsType(goType, "time.Duration") {
			hasDuration = true
		}

		if containsType(goType, "civil.Date") {
			hasDate = true
		}
	}

	for _, s := range schemas {
		for _, f := range s.Fields {
			check(f.Type)

			if f.IsDateTimeOrInt {
				hasDateTimeOrInt = true
			}
		}
	}

	for _, op := range ops {
		for _, p := range op.PathParams {
			check(p.Type)
		}

		for _, p := range op.QueryParams {
			check(p.Type)
		}

		if op.SuccessReturn != nil {
			check(op.SuccessReturn.Name)
		}
	}

	return hasURL, hasDuration, hasDate, hasDateTimeOrInt
}

func containsType(goType, needle string) bool {
	return goType == needle || strings.Contains(goType, needle)
}
