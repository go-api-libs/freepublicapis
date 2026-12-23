// Package json2yaml converts JSON text into a YAML node, keeping the order of the keys.
package json2yaml

import (
	"bytes"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode"

	"gopkg.in/yaml.v3"
)

// Convert converts a JSON value to a YAML node, which [yaml.Marshal] writes as YAML. The error for an empty input is
// [io.EOF].
//
// Every value keeps its type: a string that YAML would read as something else, such as "true" or "1.10", is written in
// quotes. Text of several lines is written as a block, or in quotes where YAML could not read the block back. Numbers
// are written as they are in the JSON.
func Convert(b jsontext.Value) (*yaml.Node, error) {
	dec := jsontext.NewDecoder(bytes.NewReader(b))

	n, err := convert(dec)
	if err != nil {
		return nil, err
	}

	if tkn, err := dec.ReadToken(); err == nil {
		return nil, fmt.Errorf("expected EOF, got %s", tkn.Kind())
	} else if !errors.Is(err, io.EOF) {
		return nil, err
	}

	return n, nil
}

func convert(dec *jsontext.Decoder) (*yaml.Node, error) {
	tkn, err := dec.ReadToken()
	if err != nil {
		return nil, err
	}

	switch tkn.Kind() {
	case jsontext.KindBeginObject:
		// the names and values of an object take turns, as the keys and values of a mapping node do
		return convertAll(dec, &yaml.Node{Kind: yaml.MappingNode}, jsontext.KindEndObject)
	case jsontext.KindBeginArray:
		return convertAll(dec, &yaml.Node{Kind: yaml.SequenceNode}, jsontext.KindEndArray)
	case jsontext.KindString:
		return stringNode(tkn.String()), nil
	default: // a number, a boolean or null, which YAML writes as JSON does
		return &yaml.Node{Kind: yaml.ScalarNode, Value: tkn.String()}, nil
	}
}

// convertAll adds all values up to the end of an object or array to n.
func convertAll(dec *jsontext.Decoder, n *yaml.Node, end jsontext.Kind) (*yaml.Node, error) {
	for dec.PeekKind() != end {
		el, err := convert(dec)
		if err != nil {
			return nil, err
		}

		n.Content = append(n.Content, el)
	}

	_, err := dec.ReadToken() // the end

	return n, err
}

// stringNode returns a node for s, tagged so that yaml quotes it if it would read back as another type.
func stringNode(s string) *yaml.Node {
	n := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: s}

	// yaml writes a block it cannot read back where the first line of several is empty or indented, and does not
	// quote a key that would read back as the merge key
	if strings.Contains(s, "\n") && strings.TrimLeftFunc(s, unicode.IsSpace) != s || s == "<<" {
		n.Style = yaml.DoubleQuotedStyle
	}

	return n
}
