// Package yaml2json converts a parsed YAML node into JSON text, keeping the order of the keys.
package yaml2json

import (
	"bytes"
	"encoding/json/jsontext"
	"fmt"
	"io"

	"gopkg.in/yaml.v3"
)

// maxAliased is how many nodes aliases may add. A few hundred bytes of aliases to aliases could fill the memory.
const maxAliased = 1_000_000

// Convert converts a YAML node, as [yaml.Unmarshal] fills it, to JSON. The error for an empty node is [io.EOF].
//
// Values have the type that package yaml gives them, but for what JSON has no type for: a time, an infinity and the
// value of an unknown tag become a string of their text. Integers keep all of their digits, and a leading zero does
// not make them octal. Keys always become strings of their text. An alias becomes what it stands for, and the merge
// key << the entries it adds. Comments are dropped.
func Convert(n *yaml.Node) (jsontext.Value, error) {
	w := &bytes.Buffer{}

	c := &converter{enc: jsontext.NewEncoder(w), open: map[*yaml.Node]bool{}}
	if err := c.convert(n); err != nil {
		return nil, err
	}

	return jsontext.Value(w.Bytes()), nil
}

type converter struct {
	enc     *jsontext.Encoder
	open    map[*yaml.Node]bool // the anchors whose aliases are being replaced
	depth   int                 // how many aliases the current node is in
	aliased int                 // how many nodes aliases have added
}

func (c *converter) convert(n *yaml.Node) error {
	if c.depth > 0 {
		if c.aliased++; c.aliased > maxAliased {
			return fmt.Errorf("aliases add more than %d values", maxAliased)
		}
	}

	switch n.Kind {
	case yaml.DocumentNode:
		if len(n.Content) != 1 {
			return fmt.Errorf("expected 1 content node, got %d", len(n.Content))
		}

		return c.convert(n.Content[0])
	case yaml.SequenceNode:
		if err := c.enc.WriteToken(jsontext.BeginArray); err != nil {
			return err
		}

		for _, el := range n.Content {
			if err := c.convert(el); err != nil {
				return err
			}
		}

		return c.enc.WriteToken(jsontext.EndArray)
	case yaml.MappingNode:
		return c.convertMapping(n)
	case yaml.ScalarNode:
		return c.convertScalar(n)
	case yaml.AliasNode:
		return c.inAlias(n, func() error { return c.convert(n.Alias) })
	case 0:
		return io.EOF
	default:
		return fmt.Errorf("unsupported node kind: %v", n.Kind)
	}
}

func (c *converter) convertMapping(n *yaml.Node) error {
	entries, err := c.entries(n)
	if err != nil {
		return err
	}

	if err := c.enc.WriteToken(jsontext.BeginObject); err != nil {
		return err
	}

	for _, e := range entries {
		if err := c.convertEntry(e); err != nil {
			return err
		}
	}

	return c.enc.WriteToken(jsontext.EndObject)
}

func (c *converter) convertEntry(e entry) error {
	if key := e.key; key.Kind == yaml.ScalarNode {
		// JSON's keys are strings: one YAML reads as a number or a boolean, such as a response code, is its text
		if err := c.enc.WriteToken(jsontext.String(key.Value)); err != nil {
			return err
		}
	} else if err := c.convert(key); err != nil {
		return err
	}

	if e.merged {
		c.depth++
		defer func() { c.depth-- }()
	}

	return c.convert(e.value)
}

// inAlias calls f, which handles what the alias n stands for, unless n is itself part of that.
func (c *converter) inAlias(n *yaml.Node, f func() error) error {
	if c.open[n.Alias] {
		return fmt.Errorf("line %d: anchor %q contains itself", n.Line, n.Value)
	}

	c.open[n.Alias] = true
	c.depth++

	defer func() {
		delete(c.open, n.Alias)
		c.depth--
	}()

	return f()
}
