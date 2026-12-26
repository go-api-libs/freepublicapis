package nextflight

import (
	"bytes"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// maxDepth is how deep references may lead into each other, which only a cycle exceeds.
const maxDepth = 64

var errCycle = errors.New("references lead more than 64 deep: a cycle")

// Member is the value of the first member called name in the payload, in the order of its rows and, within a row,
// depth first, with its references resolved; ok is false if no object has such a member.
func (p *Payload) Member(name string) (v jsontext.Value, ok bool, err error) {
	for _, id := range p.ids {
		r := p.rows[id]
		if r.tag != 0 {
			continue
		}

		if v, ok, err = findMember(r.data, name); err != nil {
			return nil, false, fmt.Errorf("row %s: %w", id, err)
		} else if ok {
			v, err = p.resolve(v, 0)
			return v, err == nil, err
		}
	}

	return nil, false, nil
}

// Props are the props of the first element of the client component the payload imports as name, a React element
// ["$", "$L<row of the import>", key, props], with their references resolved; ok is false if the payload imports no
// such component, or renders it nowhere.
func (p *Payload) Props(component string) (v jsontext.Value, ok bool, err error) {
	for _, id := range p.ids {
		r := p.rows[id]
		if r.tag != 'I' {
			continue
		}

		var imp []jsontext.Value
		if err := unmarshalArray(jsontext.NewDecoder(bytes.NewReader(r.data)), &imp); err != nil {
			return nil, false, fmt.Errorf("row %s: import: %w", id, err)
		}

		var name string
		if len(imp) == 0 || unmarshalString(imp[len(imp)-1], &name) != nil || name != component {
			continue
		}

		for _, elemID := range p.ids {
			e := p.rows[elemID]
			if e.tag != 0 {
				continue
			}

			if v, ok, err = findElement(e.data, "$L"+id); err != nil {
				return nil, false, fmt.Errorf("row %s: %w", elemID, err)
			} else if ok {
				v, err = p.resolve(v, 0)
				return v, err == nil, err
			}
		}
	}

	return nil, false, nil
}

// findMember is the value of the first member called name in the JSON value data, depth first.
func findMember(data []byte, name string) (jsontext.Value, bool, error) {
	dec := jsontext.NewDecoder(bytes.NewReader(data))

	for {
		tkn, err := dec.ReadToken()
		if errors.Is(err, io.EOF) {
			return nil, false, nil
		} else if err != nil {
			return nil, false, err
		}

		if tkn.Kind() != '"' {
			continue
		}

		// a member's name leaves its object with an odd number of names and values read
		if kind, n := dec.StackIndex(dec.StackDepth()); kind == '{' && n%2 == 1 && tkn.String() == name {
			v, err := dec.ReadValue()
			return bytes.Clone(v), err == nil, err
		}
	}
}

// findElement is the props of the first React element of the type typ in the JSON value data, depth first.
func findElement(data []byte, typ string) (jsontext.Value, bool, error) {
	dec := jsontext.NewDecoder(bytes.NewReader(data))

	// elements are the depths of the arrays read so far whose first element is "$", which makes them React elements
	elements := map[int]bool{}

	for {
		tkn, err := dec.ReadToken()
		if errors.Is(err, io.EOF) {
			return nil, false, nil
		} else if err != nil {
			return nil, false, err
		}

		depth := dec.StackDepth()

		if tkn.Kind() == '[' {
			delete(elements, depth)
			continue
		}

		if tkn.Kind() != '"' {
			continue
		}

		kind, n := dec.StackIndex(depth)
		if kind != '[' {
			continue
		}

		switch {
		case n == 1 && tkn.String() == "$":
			elements[depth] = true
		case n == 2 && elements[depth] && tkn.String() == typ:
			if _, err := dec.ReadValue(); err != nil { // the key
				return nil, false, err
			}

			v, err := dec.ReadValue()

			return bytes.Clone(v), err == nil, err
		}
	}
}

// resolve is v with each reference in it replaced by what it refers to; depth is how many references led to v.
func (p *Payload) resolve(v jsontext.Value, depth int) (jsontext.Value, error) {
	if depth > maxDepth {
		return nil, errCycle
	}

	var buf bytes.Buffer

	enc := jsontext.NewEncoder(&buf)
	if err := p.write(enc, v, depth); err != nil {
		return nil, err
	}

	return bytes.TrimSpace(buf.Bytes()), nil
}

// write writes v to enc with each reference in it replaced by what it refers to.
func (p *Payload) write(enc *jsontext.Encoder, v jsontext.Value, depth int) error {
	switch v.Kind() {
	case '{':
		dec := jsontext.NewDecoder(bytes.NewReader(v))
		if _, err := dec.ReadToken(); err != nil {
			return err
		}

		if err := enc.WriteToken(jsontext.BeginObject); err != nil {
			return err
		}

		for dec.PeekKind() != '}' {
			name, err := dec.ReadToken()
			if err != nil {
				return err
			}

			k := name.String() // before the next read, which may reuse its buffer

			if err := enc.WriteToken(name); err != nil {
				return err
			}

			val, err := dec.ReadValue()
			if err != nil {
				return err
			}

			if err := p.write(enc, val, depth); err != nil {
				return fmt.Errorf("%s: %w", k, err)
			}
		}

		return enc.WriteToken(jsontext.EndObject)
	case '[':
		var elems []jsontext.Value
		if err := unmarshalArray(jsontext.NewDecoder(bytes.NewReader(v)), &elems); err != nil {
			return err
		}

		if err := enc.WriteToken(jsontext.BeginArray); err != nil {
			return err
		}

		// a React element's marker and type are not references
		verbatim := 0
		if isElement(elems) {
			verbatim = 2
		}

		for i, e := range elems {
			if i < verbatim {
				if err := enc.WriteValue(e); err != nil {
					return err
				}

				continue
			}

			if err := p.write(enc, e, depth); err != nil {
				return fmt.Errorf("%d: %w", i, err)
			}
		}

		return enc.WriteToken(jsontext.EndArray)
	case '"':
		var s string
		if err := unmarshalString(v, &s); err != nil {
			return err
		}

		if !strings.HasPrefix(s, "$") {
			return enc.WriteValue(v)
		}

		resolved, err := p.resolveString(s, depth)
		if err != nil {
			return err
		}

		return enc.WriteValue(resolved)
	default:
		return enc.WriteValue(v)
	}
}

// isElement reports whether elems are those of a React element, ["$", type, key, props].
func isElement(elems []jsontext.Value) bool {
	var s string
	return len(elems) == 4 && unmarshalString(elems[0], &s) == nil && s == "$"
}

// resolveString is what the string s, which starts with $, stands for.
func (p *Payload) resolveString(s string, depth int) (jsontext.Value, error) {
	switch {
	case strings.HasPrefix(s, "$$"): // a string that starts with $, escaped
		return jsontext.AppendQuote(nil, s[1:])
	case s == "$undefined":
		return jsontext.Value("null"), nil
	case strings.HasPrefix(s, "$D"): // a date
		return jsontext.AppendQuote(nil, s[2:])
	case strings.HasPrefix(s, "$n"): // a big integer
		if _, err := strconv.ParseInt(s[2:], 10, 64); err != nil {
			return nil, fmt.Errorf("%q: %w", s, err)
		}

		return jsontext.Value(s[2:]), nil
	}

	v, err := p.follow(s, depth)
	if err != nil {
		return nil, err
	}

	if v, err = p.resolve(v, depth+1); err != nil {
		return nil, fmt.Errorf("%q: %w", s, err)
	}

	return v, nil
}

// follow is the value the reference s refers to as the payload holds it, the references in it not resolved; depth is
// how many references led to s.
func (p *Payload) follow(s string, depth int) (jsontext.Value, error) {
	if depth > maxDepth {
		return nil, errCycle
	}

	id, path, _ := strings.Cut(s[1:], ":")
	if !isHex([]byte(id)) {
		return nil, fmt.Errorf("%q: not a reference this package resolves", s)
	}

	r, ok := p.rows[id]
	if !ok {
		return nil, fmt.Errorf("%q: no row %s", s, id)
	}

	switch r.tag {
	case 0:
	case 'T':
		if path != "" {
			return nil, fmt.Errorf("%q: a path into text", s)
		}

		text := r.data
		if bytes.HasPrefix(text, []byte("$")) { // no reference: escaped, as such a string in a JSON row is
			text = append([]byte("$"), text...)
		}

		return jsontext.AppendQuote(nil, text)
	default:
		return nil, fmt.Errorf("%q: row %s is of the tag %c, which holds no value", s, id, r.tag)
	}

	if path == "" {
		return r.data, nil
	}

	v, err := p.navigate(r.data, strings.Split(path, ":"), depth+1)
	if err != nil {
		return nil, fmt.Errorf("%q: %w", s, err)
	}

	return v, nil
}

// navigate is the value in v that the keys and indexes of path lead to, following references on the way; "props", like
// "type" and "key", leads into a React element.
func (p *Payload) navigate(v jsontext.Value, path []string, depth int) (jsontext.Value, error) {
	for _, seg := range path {
		if v.Kind() == '"' {
			var s string
			if err := unmarshalString(v, &s); err != nil {
				return nil, err
			}

			if strings.HasPrefix(s, "$") {
				var err error
				if v, err = p.follow(s, depth); err != nil {
					return nil, err
				}
			}
		}

		switch v.Kind() {
		case '[':
			var elems []jsontext.Value
			if err := unmarshalArray(jsontext.NewDecoder(bytes.NewReader(v)), &elems); err != nil {
				return nil, err
			}

			i, err := strconv.Atoi(seg)
			if isElement(elems) {
				switch seg {
				case "type":
					i, err = 1, nil
				case "key":
					i, err = 2, nil
				case "props":
					i, err = 3, nil
				}
			}

			if err != nil || i < 0 || i >= len(elems) {
				return nil, fmt.Errorf("%s: no such element of an array of %d", seg, len(elems))
			}

			v = elems[i]
		case '{':
			found, ok, err := member(v, seg)
			if err != nil {
				return nil, err
			} else if !ok {
				return nil, fmt.Errorf("%s: no such member", seg)
			}

			v = found
		default:
			return nil, fmt.Errorf("%s: a path into %s", seg, v.Kind())
		}
	}

	return v, nil
}

// member is the value of the member name of the JSON object v.
func member(v jsontext.Value, name string) (jsontext.Value, bool, error) {
	dec := jsontext.NewDecoder(bytes.NewReader(v))
	if _, err := dec.ReadToken(); err != nil {
		return nil, false, err
	}

	for dec.PeekKind() != '}' {
		tkn, err := dec.ReadToken()
		if err != nil {
			return nil, false, err
		}

		k := tkn.String() // before the next read, which may reuse its buffer

		val, err := dec.ReadValue()
		if err != nil {
			return nil, false, err
		}

		if k == name {
			return bytes.Clone(val), true, nil
		}
	}

	return nil, false, nil
}
