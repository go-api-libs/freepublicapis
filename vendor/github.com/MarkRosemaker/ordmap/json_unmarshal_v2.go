package ordmap

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"reflect"

	"github.com/MarkRosemaker/errpath"
)

var _ json.UnmarshalerFrom = (*OrderedMap[string, any])(nil)

// UnmarshalJSONFrom unmarshals the key-value pairs in order and sets the indices.
func (om *OrderedMap[K, V]) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	return UnmarshalJSONFrom(om, dec, setIndex)
}

var errNull = errors.New("null cannot keep its place in the order")

// UnmarshalJSONFrom is a helper function to unmarshal an ordered map setting the indices in order. It replaces what
// the map holds; null gives a nil map. Where the values are pointers, a null among them is an error, as there is
// nothing to set its index on.
func UnmarshalJSONFrom[M ~map[K]R, K comparable, R any](
	m *M, dec *jsontext.Decoder,
	setIndex func(R, int) R,
) error {
	tkn, err := dec.ReadToken()
	if err != nil {
		return err
	}

	if tkn.Kind() == jsontext.KindNull {
		*m = nil

		return nil
	}

	if tkn.Kind() != '{' {
		return fmt.Errorf("expected {, got %s", tkn.Kind())
	}

	// create the map
	*m = M{}

	i := 1 // start at 1 to avoid confusion with zero values

	for {
		// check if we reached the end of the object
		if dec.PeekKind() == '}' {
			_, err := dec.ReadToken() // consume '}', should not fail
			return err
		}

		var key K
		if err := json.UnmarshalDecode(dec, &key, dec.Options()); err != nil {
			return err
		}

		var v R
		if err := json.UnmarshalDecode(dec, &v, dec.Options()); err != nil {
			return &errpath.ErrKey{Key: fmt.Sprint(key), Err: err}
		}

		if isNilPointer(&v) {
			return &errpath.ErrKey{Key: fmt.Sprint(key), Err: errNull}
		}

		// set the variable in the map with the proper index
		(*m)[key] = setIndex(v, i)
		i++
	}
}

func isNilPointer[V any](v *V) bool {
	e := reflect.ValueOf(v).Elem()
	return e.Kind() == reflect.Pointer && e.IsNil()
}
