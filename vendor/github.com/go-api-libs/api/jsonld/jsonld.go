// Package jsonld reads the JSON-LD a web page carries for search engines: the linked data in its
// <script type="application/ld+json"> elements, such as a profile page's schema.org Person. It reads the page as it
// arrives with the HTML tokenizer of golang.org/x/net/html, and holds no more of it than the element it decodes.
package jsonld

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"strings"

	"golang.org/x/net/html"
)

// Each reads the page r as it arrives, token by token, and calls f with a decoder positioned at each item of its
// JSON-LD, in page order: what an element holds, or each item of an element that holds an array. f decodes exactly
// that one value from the decoder, which reads no further than the element. Each fails on an element that holds what
// is not JSON, and with the first error f returns.
func Each(r io.Reader, f func(dec *jsontext.Decoder) error, opts ...jsontext.Options) error {
	z := html.NewTokenizer(r)

	for i := 0; ; {
		switch z.Next() {
		case html.ErrorToken:
			if errors.Is(z.Err(), io.EOF) {
				return nil
			}

			return z.Err()
		case html.StartTagToken:
			if !isJSONLD(z) {
				continue
			}

			// what the element holds, one text token, or none for an empty element
			var content []byte
			if z.Next() == html.TextToken {
				content = z.Text()
			}

			if err := Items(content, f, opts...); err != nil {
				return fmt.Errorf("JSON-LD element %d: %w", i, err)
			}

			i++
		case html.TextToken, html.EndTagToken, html.SelfClosingTagToken, html.CommentToken, html.DoctypeToken:
			// the rest of the page, which holds no JSON-LD
		}
	}
}

// DecodeAll appends each item of the JSON-LD of the page r to s, decoded as its element type with opts, see [Each].
func DecodeAll[S ~[]E, E any](r io.Reader, s *S, opts ...json.Options) error {
	return Each(r, func(dec *jsontext.Decoder) error {
		var item E
		if err := json.UnmarshalDecode(dec, &item, opts...); err != nil {
			return err
		}

		*s = append(*s, item)

		return nil
	}, opts...)
}

// Items calls f with a decoder positioned at each item of the JSON-LD content, what a <script
// type="application/ld+json"> element holds: the one value, or each item of an array. See [Each].
func Items(content []byte, f func(dec *jsontext.Decoder) error, opts ...jsontext.Options) error {
	return eachItem(jsontext.NewDecoder(bytes.NewReader(content), opts...), f)
}

// eachItem calls f for the one value dec holds, or for each item of it if it is an array, and fails on anything after
// it.
func eachItem(dec *jsontext.Decoder, f func(*jsontext.Decoder) error) error {
	switch dec.PeekKind() {
	case 0: // nothing, or not JSON: the decoder says which
		_, err := dec.ReadToken()
		if errors.Is(err, io.EOF) {
			return errors.New("empty")
		}

		return err
	case '[':
		if _, err := dec.ReadToken(); err != nil {
			return err
		}

		for dec.PeekKind() != ']' {
			if err := f(dec); err != nil {
				return err
			}
		}

		if _, err := dec.ReadToken(); err != nil {
			return err
		}
	default:
		if err := f(dec); err != nil {
			return err
		}
	}

	switch _, err := dec.ReadToken(); {
	case errors.Is(err, io.EOF):
		return nil
	case err != nil:
		return fmt.Errorf("after the JSON value: %w", err)
	default:
		return errors.New("more than one JSON value")
	}
}

// isJSONLD reports whether the start tag z holds is a script of the type application/ld+json.
func isJSONLD(z *html.Tokenizer) bool {
	name, hasAttr := z.TagName()
	if string(name) != "script" {
		return false
	}

	for hasAttr {
		var key, value []byte

		key, value, hasAttr = z.TagAttr()
		if string(key) == "type" {
			return strings.EqualFold(strings.TrimSpace(string(value)), "application/ld+json")
		}
	}

	return false
}
