package ir

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"time"
)

// readTimeoutExt reads the x-timeout of an operation's extensions, a Go duration such as "30s": how long api.js waits
// for the operation's answer before it reports a timeout. Zero where there is none.
func readTimeoutExt(ext jsontext.Value) (time.Duration, error) {
	if len(ext) == 0 {
		return 0, nil
	}

	var all map[string]jsontext.Value
	if err := json.Unmarshal(ext, &all); err != nil {
		return 0, err
	}

	raw, ok := all["x-timeout"]
	if !ok {
		return 0, nil
	}

	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return 0, fmt.Errorf("x-timeout: a duration such as \"30s\": %w", err)
	}

	d, err := time.ParseDuration(s)
	if err != nil {
		return 0, fmt.Errorf("x-timeout: %w", err)
	}

	if d < time.Millisecond {
		return 0, fmt.Errorf("x-timeout: %s is not a timeout", s)
	}

	return d, nil
}
