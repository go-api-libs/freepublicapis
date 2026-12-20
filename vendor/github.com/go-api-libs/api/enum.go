package api

import (
	"encoding/json/jsontext"
	"errors"
	"fmt"
)

// ErrUnknownEnumValue is returned when a request body holds a value of an enum the specification does not list, before
// the request is sent.
var ErrUnknownEnumValue = errors.New("unknown enum value")

// KnownEnum is a marshaler, for [encoding/json/v2.MarshalToFunc], that fails on a value its enum does not list. A generated
// client encodes a request body with it for each enum type, so that an API never sees a value it does not know. A
// response is encoded and decoded without it, so that a value an API adds still reaches the caller.
//
// It writes no value itself: for one its enum lists, it returns [errors.ErrUnsupported], which tells the encoder to
// write the value as it would without KnownEnum. That is no error to the caller. Writing the value here instead would
// call KnownEnum again, as the encoder's options still hold it.
func KnownEnum[T interface{ Valid() bool }](_ *jsontext.Encoder, v T) error {
	if v.Valid() {
		return errors.ErrUnsupported // write it as usual
	}

	return fmt.Errorf("%w: %v", ErrUnknownEnumValue, v)
}
