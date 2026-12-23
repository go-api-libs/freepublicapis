package yaml2json

import (
	"errors"
	"fmt"

	"gopkg.in/yaml.v3"
)

// entry is an entry of a mapping. merged says that the mapping has it from another one, through the merge key.
type entry struct {
	key, value *yaml.Node
	merged     bool
}

func isMerge(key *yaml.Node) bool { return key.Kind == yaml.ScalarNode && key.ShortTag() == "!!merge" }

// entries returns the entries of the mapping n, with those of the mappings it merges in place of the merge key. The
// entries of n itself win over merged ones, and those of a mapping merged earlier over those of a later one.
func (c *converter) entries(n *yaml.Node) ([]entry, error) {
	if len(n.Content)%2 != 0 {
		return nil, errors.New("unbalanced mapping node")
	}

	entries := make([]entry, 0, len(n.Content)/2)
	merges := false

	for i := 0; i < len(n.Content); i += 2 {
		key := n.Content[i]
		if key.Kind == yaml.AliasNode {
			key = key.Alias
		}

		merges = merges || isMerge(key)
		entries = append(entries, entry{key: key, value: n.Content[i+1]})
	}

	if !merges {
		return entries, nil
	}

	taken := make(map[string]bool, len(entries))
	for _, e := range entries {
		taken[e.key.Value] = !isMerge(e.key)
	}

	all := make([]entry, 0, len(entries))

	for _, e := range entries {
		if !isMerge(e.key) {
			all = append(all, e)

			continue
		}

		merged, err := c.mergedEntries(e.value)
		if err != nil {
			return nil, err
		}

		for _, m := range merged {
			if !taken[m.key.Value] {
				taken[m.key.Value] = true

				all = append(all, m)
			}
		}
	}

	return all, nil
}

// mergedEntries returns the entries of n, the value of a merge key: a mapping, or a sequence of them.
func (c *converter) mergedEntries(n *yaml.Node) (merged []entry, err error) {
	switch n.Kind {
	case yaml.MappingNode:
		merged, err = c.entries(n)
		for i := range merged {
			merged[i].merged = true
		}

		return merged, err
	case yaml.SequenceNode:
		for _, el := range n.Content {
			m, err := c.mergedEntries(el)
			if err != nil {
				return nil, err
			}

			merged = append(merged, m...)
		}

		return merged, nil
	case yaml.AliasNode:
		err = c.inAlias(n, func() error {
			merged, err = c.mergedEntries(n.Alias)
			return err
		})

		return merged, err
	default:
		return nil, fmt.Errorf("line %d: the merge key << needs a mapping or a sequence of mappings", n.Line)
	}
}
