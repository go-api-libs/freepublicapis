// Package yaml2json converts a parsed YAML node into JSON text.
package yaml2json

import (
	"bytes"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"strconv"

	"gopkg.in/yaml.v3"
)

// Convert converts a YAML node to a JSON.
func Convert(n *yaml.Node) (jsontext.Value, error) {
	w := &bytes.Buffer{}
	if err := encodeToJSON(jsontext.NewEncoder(w), n); err != nil {
		return nil, err
	}

	return jsontext.Value(w.Bytes()), nil
}

func encodeToJSON(enc *jsontext.Encoder, n *yaml.Node) error {
	switch n.Kind {
	case yaml.DocumentNode:
		if len(n.Content) != 1 {
			return fmt.Errorf("expected 1 content node, got %d", len(n.Content))
		}

		return encodeToJSON(enc, n.Content[0])
	case yaml.SequenceNode:
		if err := enc.WriteToken(jsontext.BeginArray); err != nil {
			return err
		}

		for _, c := range n.Content {
			if err := encodeToJSON(enc, c); err != nil {
				return err
			}
		}

		return enc.WriteToken(jsontext.EndArray)
	case yaml.MappingNode:
		l := len(n.Content)
		if l%2 != 0 {
			return errors.New("unbalanced mapping node")
		}

		if err := enc.WriteToken(jsontext.BeginObject); err != nil {
			return err
		}

		for i := 0; i < l; i += 2 {
			if err := encodeKey(enc, n.Content[i]); err != nil {
				return err
			}

			if err := encodeToJSON(enc, n.Content[i+1]); err != nil {
				return err
			}
		}

		return enc.WriteToken(jsontext.EndObject)
	case yaml.ScalarNode:
		if n.Style == 0 {
			switch n.Value {
			case "null":
				return enc.WriteToken(jsontext.Null)
			case "true":
				return enc.WriteToken(jsontext.True)
			case "false":
				return enc.WriteToken(jsontext.False)
			}

			if n, err := strconv.ParseInt(n.Value, 10, 64); err == nil {
				return enc.WriteToken(jsontext.Int(n))
			}

			if n, err := strconv.ParseFloat(n.Value, 64); err == nil {
				return enc.WriteToken(jsontext.Float(n))
			}
		}

		return enc.WriteToken(jsontext.String(n.Value))
	case yaml.AliasNode:
		return encodeToJSON(enc, n.Alias)
	case 0:
		return io.EOF
	default:
		return fmt.Errorf("unsupported node kind: %v", n.Kind)
	}
}

// encodeKey writes a mapping's key, which JSON holds only as a string: a key YAML reads as a number or a boolean,
// such as an unquoted response code, is written as the text it is.
func encodeKey(enc *jsontext.Encoder, n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		return enc.WriteToken(jsontext.String(n.Value))
	}

	return encodeToJSON(enc, n)
}
