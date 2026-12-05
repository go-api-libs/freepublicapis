package jsonutil

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"time"
)

// DurationMarshalIntSeconds is a custom marshaler for time.Duration, marshaling them as integers representing seconds.
func DurationMarshalIntSeconds(enc *jsontext.Encoder, d time.Duration) error {
	return enc.WriteToken(jsontext.Int(int64(d / time.Second)))
}

// DurationUnmarshalIntSeconds is a custom unmarshaler for time.Duration, unmarshaling them from integers and assuming they represent seconds.
func DurationUnmarshalIntSeconds(dec *jsontext.Decoder, d *time.Duration) error {
	var seconds int64
	if err := json.UnmarshalDecode(dec, &seconds); err != nil {
		return err
	}

	*d = time.Duration(seconds) * time.Second

	return nil
}

// DurationMarshalIntMilli is a custom marshaler for time.Duration, marshaling them as integers representing
// milliseconds.
func DurationMarshalIntMilli(enc *jsontext.Encoder, d time.Duration) error {
	return enc.WriteToken(jsontext.Int(d.Milliseconds()))
}

// DurationUnmarshalIntMilli is a custom unmarshaler for time.Duration, unmarshaling them from integers and assuming
// they represent milliseconds.
func DurationUnmarshalIntMilli(dec *jsontext.Decoder, d *time.Duration) error {
	var ms int64
	if err := json.UnmarshalDecode(dec, &ms); err != nil {
		return err
	}

	*d = time.Duration(ms) * time.Millisecond

	return nil
}

// DurationMarshalIntMilliFor returns a marshaler for time.Duration that writes, as [DurationMarshalIntMilli] does, the
// durations held by an object member of one of the names given, or by an array such a member holds; see
// [DateMarshalIntUnixFor].
func DurationMarshalIntMilliFor(names ...string) func(*jsontext.Encoder, time.Duration) error {
	set := nameSet(names)

	return func(enc *jsontext.Encoder, d time.Duration) error {
		if !set[memberName(enc.StackPointer())] {
			return errors.ErrUnsupported
		}

		return DurationMarshalIntMilli(enc, d)
	}
}

// DurationUnmarshalIntMilliFor returns an unmarshaler for time.Duration that reads, as [DurationUnmarshalIntMilli]
// does, the durations held by an object member of one of the names given, or by an array such a member holds; see
// [DateMarshalIntUnixFor].
func DurationUnmarshalIntMilliFor(names ...string) func(*jsontext.Decoder, *time.Duration) error {
	set := nameSet(names)

	return func(dec *jsontext.Decoder, d *time.Duration) error {
		if !set[memberName(dec.StackPointer())] {
			return errors.ErrUnsupported
		}

		return DurationUnmarshalIntMilli(dec, d)
	}
}

// DurationMarshalString encodes a time.Duration as a JSON string
// using the canonical units format (e.g. "1h30m", "500ms").
func DurationMarshalString(enc *jsontext.Encoder, d time.Duration) error {
	return enc.WriteToken(jsontext.String(d.String()))
}

// DurationUnmarshalString decodes a JSON string into a time.Duration
// by parsing it with time.ParseDuration.
func DurationUnmarshalString(dec *jsontext.Decoder, d *time.Duration) error {
	var s string
	if err := json.UnmarshalDecode(dec, &s); err != nil {
		return err
	}

	parsed, err := time.ParseDuration(s)
	if err != nil {
		return err
	}

	*d = parsed

	return nil
}
