// Package nextflight reads the data a Next.js page is rendered from: the React Server Components payload, or "flight",
// that the App Router streams into the page in inline scripts, self.__next_f.push([1,"<chunk>"]). Such a page carries
// far more than it shows, such as a profile's current story, which its JSON-LD leaves out.
//
// The payload is a sequence of rows, each a JSON value, the name of a client component, or text. Rows refer to each
// other by strings such as "$1f", and their ids change from page to page, so [Payload] finds a value by what it holds:
// by a member's name ([Payload.Member]) or by the client component it is passed to ([Payload.Props]). It returns the
// value with its references resolved, as plain JSON to decode.
package nextflight

import (
	"bytes"
	"encoding/base64"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/go-api-libs/api/jsonld"
	"golang.org/x/net/html"
)

// push starts each script that adds a chunk of the payload to the page.
const push = "self.__next_f.push("

// Payload is the flight data of a page, in rows.
type Payload struct {
	// ids are the ids of the rows, in the order they came.
	ids  []string
	rows map[string]row
}

// row is one row of the payload: its tag, 0 for JSON, and what it holds.
type row struct {
	tag  byte
	data []byte
}

// Option is an option of [Read].
type Option func(*reader)

// WithJSONLD makes [Read] call f for each item of the page's JSON-LD as it reads the page, as [jsonld.Each] does, so a
// page read once gives both.
func WithJSONLD(f func(dec *jsontext.Decoder) error, opts ...jsontext.Options) Option {
	return func(r *reader) { r.jsonLD, r.jsonLDOpts = f, opts }
}

type reader struct {
	jsonLD     func(dec *jsontext.Decoder) error
	jsonLDOpts []jsontext.Options
}

// Read reads the page r as it arrives, token by token, and returns the payload its scripts push. It holds the payload,
// whose rows refer to each other, but not the rest of the page. A page without one gives an empty payload.
func Read(r io.Reader, opts ...Option) (*Payload, error) {
	var rd reader
	for _, opt := range opts {
		opt(&rd)
	}

	var data []byte

	z := html.NewTokenizer(r)

	for ld := 0; ; {
		switch z.Next() {
		case html.ErrorToken:
			if !errors.Is(z.Err(), io.EOF) {
				return nil, z.Err()
			}

			return parse(data)
		case html.StartTagToken:
			isLD, isScript := scriptType(z)
			if !isScript {
				continue
			}

			// what the script holds, one text token, or none for an empty element
			var content []byte
			if z.Next() == html.TextToken {
				content = z.Text()
			}

			switch {
			case isLD && rd.jsonLD != nil:
				if err := jsonld.Items(content, rd.jsonLD, rd.jsonLDOpts...); err != nil {
					return nil, fmt.Errorf("JSON-LD element %d: %w", ld, err)
				}

				ld++
			case !isLD:
				var err error
				if data, err = appendChunks(data, content); err != nil {
					return nil, err
				}
			}
		case html.TextToken, html.EndTagToken, html.SelfClosingTagToken, html.CommentToken, html.DoctypeToken:
			// the rest of the page, which holds no data
		}
	}
}

// scriptType reports whether the start tag z holds is a script, and whether it is one of JSON-LD.
func scriptType(z *html.Tokenizer) (isJSONLD, isScript bool) {
	name, hasAttr := z.TagName()
	if string(name) != "script" {
		return false, false
	}

	for hasAttr {
		var key, value []byte

		key, value, hasAttr = z.TagAttr()
		if string(key) == "type" {
			isJSONLD = strings.EqualFold(strings.TrimSpace(string(value)), "application/ld+json")
		}
	}

	return isJSONLD, true
}

// appendChunks appends to data the chunks of the payload that script pushes: the text of a chunk of type 1, the bytes
// of one of type 3, which holds them in base64. It ignores the start of the stream, [0], and other types.
func appendChunks(data, script []byte) ([]byte, error) {
	for {
		i := bytes.Index(script, []byte(push))
		if i < 0 {
			return data, nil
		}

		dec := jsontext.NewDecoder(bytes.NewReader(script[i+len(push):]))

		var chunk []jsontext.Value
		if err := unmarshalArray(dec, &chunk); err != nil {
			return nil, fmt.Errorf("pushed chunk: %w", err)
		}

		script = script[i+len(push)+int(dec.InputOffset()):]

		if len(chunk) != 2 {
			continue
		}

		var s string
		if err := unmarshalString(chunk[1], &s); err != nil {
			return nil, fmt.Errorf("pushed chunk: %w", err)
		}

		switch string(chunk[0]) {
		case "1":
			data = append(data, s...)
		case "3":
			b, err := base64.StdEncoding.DecodeString(s)
			if err != nil {
				return nil, fmt.Errorf("pushed binary chunk: %w", err)
			}

			data = append(data, b...)
		}
	}
}

// unmarshalArray reads the elements of the JSON array dec holds next.
func unmarshalArray(dec *jsontext.Decoder, elems *[]jsontext.Value) error {
	if tkn, err := dec.ReadToken(); err != nil {
		return err
	} else if tkn.Kind() != '[' {
		return fmt.Errorf("got %s, want an array", tkn.Kind())
	}

	for dec.PeekKind() != ']' {
		v, err := dec.ReadValue()
		if err != nil {
			return err
		}

		*elems = append(*elems, bytes.Clone(v))
	}

	_, err := dec.ReadToken()

	return err
}

// unmarshalString decodes the JSON string v.
func unmarshalString(v jsontext.Value, s *string) error {
	tkn, err := jsontext.NewDecoder(bytes.NewReader(v)).ReadToken()
	if err != nil {
		return err
	}

	if tkn.Kind() != '"' {
		return fmt.Errorf("got %s, want a string", tkn.Kind())
	}

	*s = tkn.String()

	return nil
}

// lengthPrefixed are the tags of rows that hold a number of bytes given in hex before a comma, rather than ending with a
// newline: text, and the binary rows of typed arrays.
const lengthPrefixed = "TAOoUSsLlGgMmVb"

// parse splits data into its rows, "<hex id>:<row>".
func parse(data []byte) (*Payload, error) {
	p := &Payload{rows: map[string]row{}}

	for len(data) > 0 {
		colon := bytes.IndexByte(data, ':')
		// hints, such as of a stylesheet to preload, come without an id
		if colon < 0 || colon > 0 && !isHex(data[:colon]) {
			return nil, fmt.Errorf("row %d: no id", len(p.ids))
		}

		id := string(data[:colon])
		data = data[colon+1:]

		var r row

		switch {
		case len(data) > 0 && strings.IndexByte(lengthPrefixed, data[0]) >= 0:
			comma := bytes.IndexByte(data, ',')
			if comma < 2 || !isHex(data[1:comma]) {
				return nil, fmt.Errorf("row %s: no length", id)
			}

			var n int
			if _, err := fmt.Sscanf(string(data[1:comma]), "%x", &n); err != nil {
				return nil, fmt.Errorf("row %s: length: %w", id, err)
			}

			if len(data) < comma+1+n {
				return nil, fmt.Errorf("row %s: %d bytes, only %d left", id, n, len(data)-comma-1)
			}

			r = row{tag: data[0], data: data[comma+1 : comma+1+n]}
			data = data[comma+1+n:]
		default:
			end := bytes.IndexByte(data, '\n')
			if end < 0 {
				end = len(data)
			}

			r = row{data: data[:end]}
			if end > 0 && 'A' <= data[0] && data[0] <= 'Z' {
				r = row{tag: data[0], data: data[1:end]}
			}

			data = data[min(end+1, len(data)):]
		}

		if id == "" {
			continue
		}

		if _, ok := p.rows[id]; !ok {
			p.ids = append(p.ids, id)
		}

		p.rows[id] = r
	}

	return p, nil
}

func isHex(b []byte) bool {
	for _, c := range b {
		if !('0' <= c && c <= '9' || 'a' <= c && c <= 'f' || 'A' <= c && c <= 'F') {
			return false
		}
	}

	return len(b) > 0
}
