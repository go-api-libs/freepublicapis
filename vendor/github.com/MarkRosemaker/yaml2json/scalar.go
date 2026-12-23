package yaml2json

import (
	"encoding/json/jsontext"
	"math"
	"math/big"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// convertScalar writes n as the type that package yaml resolves from its text and tag.
func (c *converter) convertScalar(n *yaml.Node) error {
	switch n.ShortTag() {
	case "!!null":
		return c.enc.WriteToken(jsontext.Null)
	case "!!bool":
		if b, err := strconv.ParseBool(n.Value); err == nil {
			return c.enc.WriteToken(jsontext.Bool(b))
		}
	case "!!int", "!!float":
		digits := strings.ReplaceAll(n.Value, "_", "")

		// base 10 first, as base 0 takes a leading zero for an octal number
		for _, base := range []int{10, 0} {
			if i, ok := new(big.Int).SetString(digits, base); ok {
				return c.enc.WriteValue(jsontext.Value(i.String()))
			}
		}

		if f, err := strconv.ParseFloat(digits, 64); err == nil && !math.IsInf(f, 0) && !math.IsNaN(f) {
			return c.enc.WriteToken(jsontext.Float(f))
		}
	}

	return c.enc.WriteToken(jsontext.String(n.Value))
}
