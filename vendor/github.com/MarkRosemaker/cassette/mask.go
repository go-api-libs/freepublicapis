package cassette

import (
	"bytes"
	"encoding/json/jsontext"
	"net/url"
	"regexp"
	"strings"
	"unicode"
)

// masker configures which recorded values [Interactions.Mask] redacts.
//
// Redaction is shape-preserving: a masked e-mail address is replaced by another
// e-mail address, a masked UUID by another UUID, a masked number by a number.
// Schemas inferred from a masked recording therefore keep the types and formats
// they would have had from the original, so masking a cassette does not change
// the specification it produces — only the examples in it.
//
// The placeholders describe one fictional person: John Doe, johndoe,
// john.doe@example.com. A reader who meets one of them recognises the rest.
type masker struct {
	// HeaderKeys are header names whose values are redacted, in requests and
	// responses alike. Matching is case-insensitive.
	HeaderKeys []string

	// BodyKeys are JSON object keys whose values are redacted wherever they
	// occur in a request or response body. Matching is case-insensitive and
	// exact: "id" does not match "ownerId". When a matching key holds an object
	// or an array, the whole subtree below it is redacted.
	BodyKeys []string

	// IDKeys are keys holding identifiers, redacted only when the value looks
	// machine-generated: a UUID, or a run of at least 16 characters that has no
	// separators and contains a digit.
	//
	// Use this for keys far too common to redact outright. "id" holding an
	// account UUID or a numeric account ID is caught, while "id" holding a
	// structural name — Notion labels its title property "title" — is left alone.
	IDKeys []string

	// NameKeys are keys holding a person's name, replaced with "John Doe" when
	// the value actually reads as one: two to four capitalised words of letters.
	//
	// The shape check matters as much as the key. Recorded data is full of
	// capitalised phrases that are not people — company names, taxonomy labels,
	// page titles — and replacing those would corrupt the fixture while
	// protecting nobody.
	NameKeys []string

	// UsernameKeys are keys holding a handle, replaced with "johndoe" in the
	// same case as the original: "friedamuster" becomes "johndoe",
	// "FriedaMuster" becomes "JohnDoe", "@friedamuster" becomes "@johndoe".
	//
	// Casing is preserved because an API often stores the same handle several
	// ways — Habitica keeps both username and lowerCaseUsername — and a
	// replacement that flattened them would make the fixture describe something
	// the API never returns.
	UsernameKeys []string

	// Values are literal strings redacted wherever they occur in a header, a
	// body or the URL, whatever key holds them. Use this for identifiers that
	// live under keys too
	// generic to redact wholesale — an account UUID appearing under "id",
	// "ownerId" and "value" is caught by listing the UUID here, whereas listing
	// those keys in BodyKeys would destroy unrelated data.
	//
	// Prefer the key-based fields where they suffice: a value listed here has to
	// be written down somewhere, and a masker configured in tracked source would
	// publish the very string it is meant to hide.
	Values []string

	// KeepEmails leaves e-mail addresses in place. By default any string that is
	// an e-mail address is redacted wherever it occurs, whatever key holds it,
	// because an address is personal data no matter where it was recorded and
	// the key holding it is often too generic to list.
	KeepEmails bool
}

func (m masker) rules() rules {
	return rules{
		headers:   lowerSet(m.HeaderKeys),
		keys:      lowerSet(m.BodyKeys),
		ids:       lowerSet(m.IDKeys),
		names:     lowerSet(m.NameKeys),
		usernames: lowerSet(m.UsernameKeys),
		values:    m.Values,
		emails:    !m.KeepEmails,
	}
}

// defaultMasker returns the configuration used by [Interactions.Mask]: the
// headers and body keys that carry credentials in most APIs. Besides these, a
// header whose name ends in a word such as Token or Key is masked too, see
// [credentialHeader].
//
// It knows nothing about which identifiers are yours. A recording that carries
// an account ID under a generic key such as "id" needs that key listed in
// IDKeys, or the value itself in Values.
//
// X-Client is not masked: an API such as Habitica uses it to name the tool
// calling it, and a replayed call must send it as recorded.
func defaultMasker() masker {
	return masker{
		HeaderKeys: []string{
			"Authorization", "Proxy-Authorization",
			"Cookie", "Set-Cookie",
			"X-Api-Key", "X-Api-User", "X-Api-Token",
			"X-Auth-Token", "X-Csrf-Token", "X-Csrftoken",
			"X-Rd-Token", "X-Session-Id",
		},
		BodyKeys: []string{
			"access_token", "accessToken",
			"api_key", "apiKey",
			"api_token", "apiToken",
			"auth_token", "authToken",
			"client_secret", "clientSecret",
			"credentials", "hardware_info",
			"id_token", "idToken",
			"mac", "password", "passwd",
			"private_key", "privateKey",
			"refresh_token", "refreshToken",
			"regId", // what sends notifications to a device
			"secret", "session", "sessionId", "session_id",
			"signature", "token", "userId", "user_id", "uuid",
		},
	}
}

// MaskOption makes [AddInteraction] or [Interaction.Mask] redact more than they always do.
type MaskOption func(*masker)

// MaskHeaders makes [AddInteraction] or [Interaction.Mask] redact the values of the headers named, in requests and
// responses alike, as one an API names to carry its key, such as X-Finnhub-Token. Matching is case-insensitive.
func MaskHeaders(names ...string) MaskOption {
	return func(m *masker) { m.HeaderKeys = append(m.HeaderKeys, names...) }
}

// MaskKeys makes [AddInteraction] or [Interaction.Mask] redact the values of the query parameters, form fields and
// body members named, as a query parameter an API names to carry its key. Matching is case-insensitive.
func MaskKeys(names ...string) MaskOption {
	return func(m *masker) { m.BodyKeys = append(m.BodyKeys, names...) }
}

// MaskValues makes [AddInteraction] or [Interaction.Mask] redact the values given wherever they occur in a header, a
// body or the URL, as a session an API carries as a segment of its path, which has no name to mask it by.
func MaskValues(values ...string) MaskOption {
	return func(m *masker) { m.Values = append(m.Values, values...) }
}

// credentialWords are the last words of a header's name that say it carries a credential, as X-Finnhub-Token or
// X-Goog-Api-Key do: such a header is masked whatever an API calls it.
var credentialWords = map[string]bool{
	"token": true, "key": true, "apikey": true, "secret": true,
	"password": true, "passwd": true, "auth": true, "signature": true,
}

// credentialHeader reports whether the header's name ends in a word that says it carries a credential. Query
// parameters are left to the keys a masker lists, since a name such as page_token is a cursor a replay must match.
func credentialHeader(name string) bool {
	words := strings.FieldsFunc(strings.ToLower(name), func(r rune) bool { return r == '-' || r == '_' || r == '.' })

	return len(words) > 0 && credentialWords[words[len(words)-1]]
}

// rules is the compiled form of a [masker]: key sets rather than slices.
type rules struct {
	headers, keys, ids, names, usernames map[string]bool
	values                               []string
	emails                               bool
}

// scope records which kinds of redaction an enclosing key has switched on. It
// travels down the tree, so a matching key redacts everything below it.
type scope struct {
	all, id, name, username bool
}

// maskWith redacts sensitive values in place according to m.
func (ia *Interaction) maskWith(m masker) {
	ia.mask(m.rules())
}

// Mask redacts credentials in place: in headers, in bodies of JSON and forms, in query values, and as the password in a
// URL.
func (ias Interactions) Mask() { ias.maskWith(defaultMasker()) }

// Mask redacts credentials in ia in place, as [Interactions.Mask] does, and what opts name besides: a client masks the
// call it records as soon as it records it, so that whatever writes it later, and however, never writes its key.
func (ia *Interaction) Mask(opts ...MaskOption) {
	m := defaultMasker()
	for _, opt := range opts {
		opt(&m)
	}

	ia.maskWith(m)
}

// maskWith redacts sensitive values in place according to m.
func (ias Interactions) maskWith(m masker) {
	r := m.rules()
	for _, ia := range ias {
		ia.mask(r)
	}
}

func (ia *Interaction) mask(r rules) {
	// before the headers are masked, in case an option names Content-Type
	ia.Request.Body = maskBodyOf(ia.Request.Body, ia.Request.Headers.Get("Content-Type"), r)
	ia.Response.Body = maskBodyOf(ia.Response.Body, ia.Response.Headers.Get("Content-Type"), r)

	maskHeaders(ia.Request.Headers, r)
	maskHeaders(ia.Response.Headers, r)

	if password, ok := ia.Request.URL.User.Password(); ok {
		ia.Request.URL.User = url.UserPassword(ia.Request.URL.User.Username(), maskString(password))
	}

	ia.Request.URL.RawQuery = maskParams(ia.Request.URL.RawQuery, r, false)

	if masked := replaceLiterals(ia.Request.URL.Path, r.values); masked != ia.Request.URL.Path {
		ia.Request.URL.Path, ia.Request.URL.RawPath = masked, ""
		// the asterisks of a masked value need no escaping, and read better without
		ia.Request.URL.RawPath = strings.ReplaceAll(ia.Request.URL.EscapedPath(), "%2A", "*")
	}
}

func lowerSet(keys []string) map[string]bool {
	set := make(map[string]bool, len(keys))
	for _, k := range keys {
		set[strings.ToLower(k)] = true
	}

	return set
}

func maskHeaders(h map[string][]string, r rules) {
	for k, vals := range h {
		masked := make([]string, len(vals))
		for i, v := range vals {
			switch {
			case !r.headers[strings.ToLower(k)] && !credentialHeader(k):
				masked[i] = replaceLiterals(v, r.values)
			case strings.HasSuffix(strings.ToLower(k), "authorization"):
				masked[i] = maskAuthorization(v)
			default:
				masked[i] = maskString(v)
			}
		}

		h[k] = masked
	}
}

// maskParams masks what raw, a URL's query or a form, holds as name=value&…, as [maskToken] does the members of a JSON
// body; every other parameter is kept as it was written. An e-mail address is masked in a form alone, as it is in any
// other body.
func maskParams(raw string, r rules, form bool) string {
	if raw == "" {
		return raw
	}

	params := strings.Split(raw, "&")
	for i, param := range params {
		name, value, ok := strings.Cut(param, "=")
		if !ok {
			continue
		}

		if unescaped, err := url.QueryUnescape(value); err == nil {
			value = unescaped
		}

		masked := replaceLiterals(value, r.values)
		if r.keys[strings.ToLower(queryName(param))] || form && r.emails && reEmail.MatchString(value) {
			masked = maskString(value)
		}

		if masked != value {
			// the asterisks of a masked value need no escaping, and read better without
			params[i] = name + "=" + strings.ReplaceAll(url.QueryEscape(masked), "%2A", "*")
		}
	}

	return strings.Join(params, "&")
}

// maskBodyOf rewrites b, sent with contentType, according to r.
func maskBodyOf(b Body, contentType string, r rules) Body {
	if len(b) > 0 && isForm(contentType) {
		return Body(maskParams(string(b), r, true))
	}

	return maskBody(b, r)
}

// maskBody rewrites b according to r. In a body that is not valid JSON, which
// has no keys to go by, the values r gives are redacted and nothing else:
// masking must never corrupt a recording.
func maskBody(b Body, r rules) Body {
	if len(bytes.TrimSpace(b)) == 0 {
		return b
	}

	// A body that only begins with a JSON value, as a CSV whose first field is quoted, "Symbol","Description",…, is
	// not JSON: reading its first value alone would keep that and drop the rest.
	if !jsontext.Value(b).IsValid() {
		return Body(replaceLiterals(string(b), r.values))
	}

	buf := &bytes.Buffer{}
	dec := jsontext.NewDecoder(bytes.NewReader(b))
	enc := jsontext.NewEncoder(buf)

	if err := maskValue(dec, enc, r, scope{}); err != nil {
		return b
	}

	// The encoder terminates the value with a newline; the original body has no
	// such terminator, and adding one would show up as a diff in every recording.
	return Body(bytes.TrimRight(buf.Bytes(), "\n"))
}

// maskValue copies one JSON value from dec to enc, redacting according to r and
// whatever sc an enclosing key has already switched on.
func maskValue(dec *jsontext.Decoder, enc *jsontext.Encoder, r rules, sc scope) error {
	switch dec.PeekKind() {
	case '{':
		if _, err := dec.ReadToken(); err != nil {
			return err
		}

		if err := enc.WriteToken(jsontext.BeginObject); err != nil {
			return err
		}

		for dec.PeekKind() != '}' {
			key, err := dec.ReadToken()
			if err != nil {
				return err
			}

			name := key.String()
			if err := enc.WriteToken(jsontext.String(name)); err != nil {
				return err
			}

			k := strings.ToLower(name)
			if err := maskValue(dec, enc, r, scope{
				all:      sc.all || r.keys[k],
				id:       sc.id || r.ids[k],
				name:     sc.name || r.names[k],
				username: sc.username || r.usernames[k],
			}); err != nil {
				return err
			}
		}

		if _, err := dec.ReadToken(); err != nil {
			return err
		}

		return enc.WriteToken(jsontext.EndObject)
	case '[':
		if _, err := dec.ReadToken(); err != nil {
			return err
		}

		if err := enc.WriteToken(jsontext.BeginArray); err != nil {
			return err
		}

		for dec.PeekKind() != ']' {
			if err := maskValue(dec, enc, r, sc); err != nil {
				return err
			}
		}

		if _, err := dec.ReadToken(); err != nil {
			return err
		}

		return enc.WriteToken(jsontext.EndArray)
	default:
		tok, err := dec.ReadToken()
		if err != nil {
			return err
		}

		return enc.WriteToken(maskToken(tok, r, sc))
	}
}

func maskToken(tok jsontext.Token, r rules, sc scope) jsontext.Token {
	switch tok.Kind() {
	case jsontext.KindString:
		s := tok.String()

		switch {
		case sc.all:
			return jsontext.String(maskString(s))

		// An identifier key only redacts values that look machine-generated, so
		// that a structural name sitting under the same key survives.
		case sc.id && looksLikeID(s):
			return jsontext.String(maskString(s))

		case sc.name && looksLikePersonName(s):
			return jsontext.String(maskedName)

		case sc.username && s != "":
			return jsontext.String(maskUsername(s))

		// An e-mail address is personal data wherever it turns up, including
		// under a key too generic to list in BodyKeys.
		case r.emails && reEmail.MatchString(s):
			return jsontext.String(maskedEmail)
		}

		return jsontext.String(replaceLiterals(s, r.values))
	case jsontext.KindNumber:
		if sc.all {
			// A masked number stays a number, so the inferred type is unchanged.
			return jsontext.Int(0)
		}
	default:
	}

	return tok.Clone()
}

// rePersonName matches two to four capitalised words of letters, allowing the
// apostrophes and hyphens that occur in real names.
var rePersonName = regexp.MustCompile(
	`^[A-Z][a-z]+(?:['\-][A-Z]?[a-z]+)*(?: [A-Z][a-z]+(?:['\-][A-Z]?[a-z]+)*){1,3}$`,
)

// looksLikePersonName reports whether s reads as a person's name rather than a
// capitalised phrase such as a company or a label. It is intentionally strict:
// a word like "APIs", with capitals past the first letter, disqualifies the
// whole string.
func looksLikePersonName(s string) bool { return rePersonName.MatchString(s) }

// reOpaqueID matches a run with no separators or spaces, the usual shape of a
// generated identifier.
var reOpaqueID = regexp.MustCompile(`^[0-9A-Za-z_-]{16,}$`)

// looksLikeID reports whether s has the shape of a machine-generated
// identifier rather than a human-chosen name.
func looksLikeID(s string) bool {
	if reUUID.MatchString(s) || reHexUUID.MatchString(s) {
		return true
	}

	// Require a digit: an all-letter run of this length reads as prose, not as
	// an identifier worth redacting.
	return reOpaqueID.MatchString(s) && strings.ContainsAny(s, "0123456789")
}

// maskUsername replaces a handle with "johndoe", matching the case of the
// original and keeping a leading "@".
func maskUsername(s string) string {
	at := ""
	if rest, ok := strings.CutPrefix(s, "@"); ok {
		at, s = "@", rest
	}

	if s == "" {
		return at
	}

	hasLower := strings.ContainsFunc(s, unicode.IsLower)

	switch {
	case !hasLower && strings.ContainsFunc(s, unicode.IsUpper):
		return at + maskedUsernameUpper
	case unicode.IsUpper(rune(s[0])):
		return at + maskedUsernameTitle
	default:
		return at + maskedUsername
	}
}

// replaceLiterals masks any of values occurring in s, whatever key holds it.
func replaceLiterals(s string, values []string) string {
	for _, v := range values {
		if v != "" && strings.Contains(s, v) {
			s = strings.ReplaceAll(s, v, maskString(v))
		}
	}

	return s
}

var (
	reEmail = regexp.MustCompile(`^[\w.+-]+@[\w-]+\.[\w.]{2,}$`)
	reUUID  = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	// A UUID is also valid without its separators, and is recognised as one when
	// a format is inferred, so it has to keep that shape when masked.
	reHexUUID = regexp.MustCompile(`^[0-9a-fA-F]{32}$`)
	reMAC     = regexp.MustCompile(`^(?:[0-9a-fA-F]{2}:){5}[0-9a-fA-F]{2}$`)
)

// The placeholders, all describing the same fictional person.
const (
	maskedEmail         = "john.doe@example.com"
	maskedName          = "John Doe"
	maskedUsername      = "johndoe"
	maskedUsernameTitle = "JohnDoe"
	maskedUsernameUpper = "JOHNDOE"
	maskedUUID          = "00000000-0000-0000-0000-000000000000"
	maskedHexUUID       = "00000000000000000000000000000000"
	maskedMAC           = "00:00:00:00:00:00"
)

// RedactsBodyKey reports whether [Interactions.Mask] redacts values held by key.
//
// A masked string announces itself — the zero UUID and the asterisk run are
// recognisable by [IsMasked] — but a masked number does not: a redacted count
// becomes 0, which is indistinguishable from a genuine 0. The key is the only
// remaining signal, so callers documenting a masked recording can ask about it
// directly rather than guessing from the value.
func RedactsBodyKey(key string) bool {
	return lowerSet(defaultMasker().BodyKeys)[strings.ToLower(key)]
}

// IsMasked reports whether s is a placeholder produced by masking.
//
// Such a value carries no information a reader does not already have: the
// inferred format says "uuid" far more usefully than an example of
// "00000000-0000-0000-0000-000000000000" does. Callers building documentation
// from a masked recording can use this to leave the example out entirely.
func IsMasked(s string) bool {
	switch strings.TrimPrefix(s, "@") {
	case maskedEmail, maskedName, maskedUUID, maskedHexUUID, maskedMAC,
		maskedUsername, maskedUsernameTitle, maskedUsernameUpper:
		return true
	}

	// A run of asterisks, optionally still carrying its scheme.
	if _, credentials, ok := strings.Cut(s, " "); ok {
		s = credentials
	}

	return s != "" && strings.Trim(s, "*") == ""
}

// maskAuthorization masks the credentials of an Authorization header and keeps its scheme, whichever it is, as
// DeepL's "DeepL-Auth-Key": a replayed request is matched by it.
func maskAuthorization(s string) string {
	scheme, credentials, ok := strings.Cut(s, " ")
	if !ok || scheme == "" || credentials == "" {
		return maskString(s)
	}

	return scheme + " " + strings.Repeat("*", len(credentials))
}

// maskString replaces s with a value of the same shape, so that a format
// inferred from the masked recording matches the one inferred from the original.
func maskString(s string) string {
	const (
		bearer = "Bearer "
		basic  = "Basic "
	)

	switch {
	case s == "":
		return s
	case reEmail.MatchString(s):
		return maskedEmail
	case reUUID.MatchString(s):
		return maskedUUID
	case reHexUUID.MatchString(s):
		return maskedHexUUID
	case reMAC.MatchString(s):
		return maskedMAC
	case strings.HasPrefix(s, bearer):
		return bearer + strings.Repeat("*", len(s)-len(bearer))
	case strings.HasPrefix(s, basic):
		return basic + strings.Repeat("*", len(s)-len(basic))
	default:
		return strings.Repeat("*", len(s))
	}
}
