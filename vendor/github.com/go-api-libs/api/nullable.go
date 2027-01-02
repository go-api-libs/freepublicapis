package api

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
)

// Nullable is a member of a JSON object that is left out, null or a T. Its zero value is left out, by omitzero.
type Nullable[T any] struct {
	value     T
	set, null bool
}

// NotNull is a member that is v, sent even where v is its type's zero value.
func NotNull[T any](v T) Nullable[T] { return Nullable[T]{value: v, set: true} }

// Null is a member that is null, as clears it in a PATCH request.
func Null[T any]() Nullable[T] { return Nullable[T]{set: true, null: true} }

// Get returns the value, and whether there is one: the zero value and false where n is null or left out.
func (n Nullable[T]) Get() (T, bool) { return n.value, n.set && !n.null }

// Value returns the value, the zero value where n is null or left out.
func (n Nullable[T]) Value() T { return n.value }

// Ptr returns a pointer to a copy of the value, nil where n is null or left out.
func (n Nullable[T]) Ptr() *T {
	if !n.set || n.null {
		return nil
	}

	return &n.value
}

// IsNull reports whether n is null, and not merely left out.
func (n Nullable[T]) IsNull() bool { return n.null }

// IsZero reports whether n is left out.
func (n Nullable[T]) IsZero() bool { return !n.set }

// MarshalJSONTo implements [json.MarshalerTo]. A member left out that is encoded all the same is null.
func (n Nullable[T]) MarshalJSONTo(enc *jsontext.Encoder) error {
	if !n.set || n.null {
		return enc.WriteToken(jsontext.Null)
	}

	return json.MarshalEncode(enc, &n.value)
}

// UnmarshalJSONFrom implements [json.UnmarshalerFrom].
func (n *Nullable[T]) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	*n = Nullable[T]{set: true}

	if dec.PeekKind() == jsontext.KindNull {
		n.null = true

		_, err := dec.ReadToken()

		return err
	}

	return json.UnmarshalDecode(dec, &n.value)
}
