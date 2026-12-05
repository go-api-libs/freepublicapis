package nextflight

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"strings"
)

// Source is where on a page a value is, and the name it goes by: one of JSONLD, Member and Props is set.
type Source struct {
	// Name is the name of the value, a member of the JSON object of the values a page carries.
	Name string
	// JSONLD is the page's JSON-LD, an array of the items its <script type="application/ld+json"> elements hold.
	JSONLD bool
	// Member is the value of the first member of this name in the payload, see [Payload.Member].
	Member string
	// Props are the props of the first element of the client component the payload imports by this name, see
	// [Payload.Props].
	Props string
}

// Decode reads the page r once and decodes the values sources name into v with opts, as a JSON object of a member for
// each, by its name. A value the page lacks, such as a profile's current story when there is none, is left out of the
// object.
func Decode(r io.Reader, v any, sources []Source, opts ...json.Options) error {
	var items [][]byte

	var readOpts []Option

	for _, src := range sources {
		if src.JSONLD {
			readOpts = append(readOpts, WithJSONLD(func(dec *jsontext.Decoder) error {
				item, err := dec.ReadValue()
				items = append(items, bytes.Clone(item))

				return err
			}))

			break
		}
	}

	p, err := Read(r, readOpts...)
	if err != nil {
		return err
	}

	var obj bytes.Buffer

	enc := jsontext.NewEncoder(&obj)
	if err := enc.WriteToken(jsontext.BeginObject); err != nil {
		return err
	}

	for _, src := range sources {
		val, ok, err := src.find(p, items)
		if err != nil {
			return fmt.Errorf("%s: %w", src.Name, err)
		}

		if !ok {
			continue
		}

		if err := enc.WriteToken(jsontext.String(src.Name)); err != nil {
			return err
		}

		if err := enc.WriteValue(val); err != nil {
			return fmt.Errorf("%s: %w", src.Name, err)
		}
	}

	if err := enc.WriteToken(jsontext.EndObject); err != nil {
		return err
	}

	return json.Unmarshal(obj.Bytes(), v, opts...)
}

// find is the value the source names in p, or in the items of the page's JSON-LD.
func (src Source) find(p *Payload, items [][]byte) (jsontext.Value, bool, error) {
	switch {
	case src.JSONLD:
		if len(items) == 0 {
			return nil, false, nil
		}

		return append(append(jsontext.Value{'['}, bytes.Join(items, []byte{','})...), ']'), true, nil
	case src.Member != "":
		return p.Member(src.Member)
	case src.Props != "":
		return p.Props(src.Props)
	default:
		return nil, false, errors.New("names no place on the page")
	}
}

// Encode writes a page that carries the values of v that sources name, each where its source says: a JSON-LD element,
// or rows of a flight payload that hold the member, or render the client component with the props. It is the inverse
// of [Decode], for a server or a test to write a page a client reads. v is encoded with opts as a JSON object, of a
// member for each value; a value it leaves out is not on the page.
func Encode(w io.Writer, v any, sources []Source, opts ...json.Options) error {
	b, err := json.Marshal(v, opts...)
	if err != nil {
		return err
	}

	values := map[string]jsontext.Value{}

	dec := jsontext.NewDecoder(bytes.NewReader(b))
	if tkn, err := dec.ReadToken(); err != nil {
		return err
	} else if tkn.Kind() != '{' {
		return fmt.Errorf("got %s, want an object", tkn.Kind())
	}

	for dec.PeekKind() != '}' {
		tkn, err := dec.ReadToken()
		if err != nil {
			return err
		}

		name := tkn.String() // before the next read, which may reuse its buffer

		val, err := dec.ReadValue()
		if err != nil {
			return err
		}

		values[name] = bytes.Clone(val)
	}

	var page, payload bytes.Buffer

	page.WriteString("<!DOCTYPE html><html><head>")

	id := 0

	for _, src := range sources {
		val, ok := values[src.Name]
		if !ok {
			continue
		}

		switch {
		case src.JSONLD:
			if err := writeJSONLD(&page, val); err != nil {
				return fmt.Errorf("%s: %w", src.Name, err)
			}
		case src.Member != "":
			escaped, err := escape(val)
			if err != nil {
				return fmt.Errorf("%s: %w", src.Name, err)
			}

			id++
			fmt.Fprintf(&payload, "%x:{%s:%s}\n", id, quote(src.Member), escaped)
		case src.Props != "":
			escaped, err := escape(val)
			if err != nil {
				return fmt.Errorf("%s: %w", src.Name, err)
			}

			id += 2
			fmt.Fprintf(&payload, "%x:I[0,[],%s]\n%x:[\"$\",\"$L%x\",null,%s]\n", id-1, quote(src.Props), id, id-1, escaped)
		default:
			return fmt.Errorf("%s: names no place on the page", src.Name)
		}
	}

	page.WriteString("</head><body>")

	if payload.Len() > 0 {
		// escaped for HTML, so that nothing in it can end the script early
		chunk, err := json.Marshal([]any{1, payload.String()}, jsontext.EscapeForHTML(true))
		if err != nil {
			return err
		}

		fmt.Fprintf(&page, "<script>%s%s)</script>", push, chunk)
	}

	page.WriteString("</body></html>")

	_, err = w.Write(page.Bytes())

	return err
}

// writeJSONLD writes a JSON-LD element of the items of the JSON array v.
func writeJSONLD(page *bytes.Buffer, v jsontext.Value) error {
	var buf bytes.Buffer

	enc := jsontext.NewEncoder(&buf, jsontext.EscapeForHTML(true))
	if err := enc.WriteValue(v); err != nil {
		return err
	}

	page.WriteString(`<script type="application/ld+json">`)
	page.Write(bytes.TrimSpace(buf.Bytes()))
	page.WriteString(`</script>`)

	return nil
}

// escape is v with each string that starts with $ escaped as the payload escapes it, $$, so that it is not read as a
// reference.
func escape(v jsontext.Value) ([]byte, error) {
	var buf bytes.Buffer

	dec := jsontext.NewDecoder(bytes.NewReader(v))
	enc := jsontext.NewEncoder(&buf)

	for {
		tkn, err := dec.ReadToken()
		if errors.Is(err, io.EOF) {
			return bytes.TrimSpace(buf.Bytes()), nil
		} else if err != nil {
			return nil, err
		}

		if tkn.Kind() == '"' && strings.HasPrefix(tkn.String(), "$") {
			// a member's name is not read as a reference
			if kind, n := dec.StackIndex(dec.StackDepth()); kind != '{' || n%2 == 0 {
				tkn = jsontext.String("$" + tkn.String())
			}
		}

		if err := enc.WriteToken(tkn); err != nil {
			return nil, err
		}
	}
}

// quote is s as a JSON string, its invalid UTF-8 replaced.
func quote(s string) string {
	b, _ := jsontext.AppendQuote(nil, s) // only invalid UTF-8 errs, which it replaces all the same

	return string(b)
}
