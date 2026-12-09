// Package apitest holds what the tests openapi-codegen generates need, as net/http/httptest holds what tests of HTTP
// need: servers that answer as told, the replay of recorded interactions, and the checks of what a client decoded
// and of a type's round trip. It is generated tests', not an API of its own, and changes as the generator needs.
package apitest

import (
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

// NewServer is a server that answers every request with status and a JSON content type, but no body, and closes when
// the test ends.
func NewServer(tb testing.TB, status int) *httptest.Server {
	tb.Helper()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
	}))
	tb.Cleanup(srv.Close)

	return srv
}

// BodyServer is the base URL of a server that answers every request with status, contentType and body, and closes
// when the test ends.
func BodyServer(tb testing.TB, status int, contentType string, body []byte) *url.URL {
	tb.Helper()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", contentType)
		w.WriteHeader(status)
		_, _ = w.Write(body)
	}))
	tb.Cleanup(srv.Close)

	u, err := url.Parse(srv.URL)
	if err != nil {
		tb.Fatal(err)
	}

	return u
}

// RoundTripFunc is a function that is an [http.RoundTripper].
type RoundTripFunc func(*http.Request) (*http.Response, error)

// RoundTrip implements [http.RoundTripper].
func (f RoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// unknownMember is a member no type declares.
const (
	unknownMemberName = `"not_a_member_of_any_type"`
	unknownMember     = unknownMemberName + `: true`
)

// WithUnknownMember is v as JSON, encoded as opts say, with a member no type declares added to it.
func WithUnknownMember(tb testing.TB, v any, opts json.Options) []byte {
	tb.Helper()

	b, err := json.Marshal(v, opts)
	if err != nil {
		tb.Fatal(err)
	}

	if string(b) == "{}" {
		return []byte("{" + unknownMember + "}")
	}

	return append([]byte("{"+unknownMember+", "), b[1:]...)
}

// MustDecode decodes data, recorded JSON, into a T as opts say: a value a test builds from a recording it has no
// literal for.
func MustDecode[T any](tb testing.TB, data string, opts json.Options) T {
	tb.Helper()

	var v T
	if err := json.Unmarshal([]byte(data), &v, opts); err != nil {
		tb.Fatalf("decoding %s: %v", data, err)
	}

	return v
}

// RoundTrip encodes in and decodes it strictly into a new value, both as opts say. set must report that the new value
// holds the variant in did, and it must encode as in did. Where in encodes as an object, decoding it with a member no
// type declares must fail, or keep the member, as a type of additional properties does: a strict decoder drops
// nothing.
func RoundTrip[T any](tb testing.TB, in T, set func(T) bool, opts json.Options) {
	tb.Helper()

	raw, err := json.Marshal(&in, opts)
	if err != nil {
		tb.Fatal(err)
	}

	var got T
	if err := json.Unmarshal(raw, &got, opts); err != nil {
		tb.Fatalf("%s: %v", raw, err)
	}

	if !set(got) {
		tb.Fatalf("%s decoded as another variant: %+v", raw, got)
	}

	again, err := json.Marshal(&got, opts)
	if err != nil {
		tb.Fatal(err)
	}

	if string(again) != string(raw) {
		tb.Errorf("encoded %s, then %s", raw, again)
	}

	// a member no type declares is refused, or kept by a type that keeps what it does not declare: never dropped
	if len(raw) == 0 || raw[0] != '{' {
		return
	}

	extra := WithUnknownMember(tb, &got, opts)

	var with T
	if err := json.Unmarshal(extra, &with, opts); err != nil {
		return
	}

	kept, err := json.Marshal(&with, opts)
	if err != nil {
		tb.Fatal(err)
	}

	if !strings.Contains(string(kept), unknownMemberName) {
		tb.Errorf("%s decoded, dropping the member no type declares: %s", extra, kept)
	}
}

// Null checks the zero T, a union holding no alternative, encodes as null, and null decodes as a T holding none, as
// opts say.
func Null[T any](tb testing.TB, opts json.Options) {
	tb.Helper()

	var zero T

	raw, err := json.Marshal(&zero, opts)
	if err != nil {
		tb.Fatal(err)
	}

	if string(raw) != "null" {
		tb.Errorf("the zero %T encoded as %s, want null", zero, raw)
	}

	var got T
	if err := json.Unmarshal([]byte("null"), &got, opts); err != nil {
		tb.Errorf("null: %v", err)
	} else if !reflect.ValueOf(got).IsZero() {
		tb.Errorf("null decoded as %+v", got)
	}
}
