package jsonutil

import (
	"encoding/json/v2"
	"os"
)

// WriteFile marshals data and writes it to the JSON file name, creating the file or replacing what it holds. If data
// cannot be marshaled, the file stays as it was.
func WriteFile[T any](name string, data T, opts ...json.Options) error {
	b, err := json.Marshal(data, opts...)
	if err != nil {
		return err
	}

	return os.WriteFile(name, b, 0o666)
}
