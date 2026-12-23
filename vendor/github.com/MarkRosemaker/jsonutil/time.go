package jsonutil

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strconv"
	"time"
)

// TimeMarshalIntUnix is a custom marshaler for time.Time, marshaling them as integers representing unix time.
func TimeMarshalIntUnix(enc *jsontext.Encoder, t time.Time) error {
	if t.IsZero() {
		return enc.WriteToken(jsontext.Int(0))
	}

	return enc.WriteToken(jsontext.Int(t.Unix()))
}

// TimeUnmarshalIntUnix is a custom unmarshaler for time.Time, unmarshaling them from integers and assuming they represent unix time.
func TimeUnmarshalIntUnix(dec *jsontext.Decoder, d *time.Time) error {
	var seconds int64
	if err := json.UnmarshalDecode(dec, &seconds); err != nil {
		return err
	}

	if seconds == 0 {
		*d = time.Time{}
	} else {
		*d = time.Unix(seconds, 0)
	}

	return nil
}

// TimeMarshalIntUnixFor returns a marshaler for time.Time that writes, as [TimeMarshalIntUnix] does, the times held by
// an object member of one of the names given, or by an array such a member holds; see [DateMarshalIntUnixFor].
func TimeMarshalIntUnixFor(names ...string) func(*jsontext.Encoder, time.Time) error {
	set := nameSet(names)

	return func(enc *jsontext.Encoder, t time.Time) error {
		if !set[memberName(enc.StackPointer())] {
			return errors.ErrUnsupported
		}

		return TimeMarshalIntUnix(enc, t)
	}
}

// TimeUnmarshalIntUnixFor returns an unmarshaler for time.Time that reads, as [TimeUnmarshalIntUnix] does, the times
// held by an object member of one of the names given, or by an array such a member holds; see
// [DateMarshalIntUnixFor].
func TimeUnmarshalIntUnixFor(names ...string) func(*jsontext.Decoder, *time.Time) error {
	set := nameSet(names)

	return func(dec *jsontext.Decoder, t *time.Time) error {
		if !set[memberName(dec.StackPointer())] {
			return errors.ErrUnsupported
		}

		return TimeUnmarshalIntUnix(dec, t)
	}
}

// TimeMarshalIntUnixMilli is a custom marshaler for time.Time, marshaling them as integers representing unix time in
// milliseconds.
func TimeMarshalIntUnixMilli(enc *jsontext.Encoder, t time.Time) error {
	if t.IsZero() {
		return enc.WriteToken(jsontext.Int(0))
	}

	return enc.WriteToken(jsontext.Int(t.UnixMilli()))
}

// TimeUnmarshalIntUnixMilli is a custom unmarshaler for time.Time, unmarshaling them from integers representing unix
// time in milliseconds.
func TimeUnmarshalIntUnixMilli(dec *jsontext.Decoder, d *time.Time) error {
	var ms int64
	if err := json.UnmarshalDecode(dec, &ms); err != nil {
		return err
	}

	if ms == 0 {
		*d = time.Time{}
	} else {
		*d = time.UnixMilli(ms)
	}

	return nil
}

// TimeMarshalIntUnixMilliFor returns a marshaler for time.Time that writes, as [TimeMarshalIntUnixMilli] does, the times
// held by an object member of one of the names given, or by an array such a member holds; see [DateMarshalIntUnixFor].
func TimeMarshalIntUnixMilliFor(names ...string) func(*jsontext.Encoder, time.Time) error {
	set := nameSet(names)

	return func(enc *jsontext.Encoder, t time.Time) error {
		if !set[memberName(enc.StackPointer())] {
			return errors.ErrUnsupported
		}

		return TimeMarshalIntUnixMilli(enc, t)
	}
}

// TimeUnmarshalIntUnixMilliFor returns an unmarshaler for time.Time that reads, as [TimeUnmarshalIntUnixMilli] does, the
// times held by an object member of one of the names given, or by an array such a member holds; see
// [DateMarshalIntUnixFor].
func TimeUnmarshalIntUnixMilliFor(names ...string) func(*jsontext.Decoder, *time.Time) error {
	set := nameSet(names)

	return func(dec *jsontext.Decoder, t *time.Time) error {
		if !set[memberName(dec.StackPointer())] {
			return errors.ErrUnsupported
		}

		return TimeUnmarshalIntUnixMilli(dec, t)
	}
}

// TimeMarshalStringUnix is a custom marshaler for time.Time, writing it as a string of unix seconds, such as
// "1795464914", and the zero time as "0".
func TimeMarshalStringUnix(enc *jsontext.Encoder, t time.Time) error {
	return marshalStringUnix(enc, t, time.Time.Unix)
}

// TimeUnmarshalStringUnix is a custom unmarshaler for time.Time, reading it from a string of unix seconds, such as
// "1795464914". "0" and the empty string are the zero time.
func TimeUnmarshalStringUnix(dec *jsontext.Decoder, t *time.Time) error {
	return unmarshalStringUnix(dec, t, func(n int64) time.Time { return time.Unix(n, 0) })
}

// TimeMarshalStringUnixFor returns a marshaler for time.Time that writes, as [TimeMarshalStringUnix] does, the times
// held by an object member of one of the names given, or by an array such a member holds; see
// [DateMarshalIntUnixFor].
func TimeMarshalStringUnixFor(names ...string) func(*jsontext.Encoder, time.Time) error {
	return marshalFor(names, TimeMarshalStringUnix)
}

// TimeUnmarshalStringUnixFor returns an unmarshaler for time.Time that reads, as [TimeUnmarshalStringUnix] does, the
// times held by an object member of one of the names given, or by an array such a member holds; see
// [DateMarshalIntUnixFor].
func TimeUnmarshalStringUnixFor(names ...string) func(*jsontext.Decoder, *time.Time) error {
	return unmarshalFor(names, TimeUnmarshalStringUnix)
}

// TimeMarshalStringUnixMilli is a custom marshaler for time.Time, writing it as a string of unix milliseconds, such as
// "1795464914123", and the zero time as "0".
func TimeMarshalStringUnixMilli(enc *jsontext.Encoder, t time.Time) error {
	return marshalStringUnix(enc, t, time.Time.UnixMilli)
}

// TimeUnmarshalStringUnixMilli is a custom unmarshaler for time.Time, reading it from a string of unix milliseconds,
// such as "1795464914123". "0" and the empty string are the zero time.
func TimeUnmarshalStringUnixMilli(dec *jsontext.Decoder, t *time.Time) error {
	return unmarshalStringUnix(dec, t, time.UnixMilli)
}

// TimeMarshalStringUnixMilliFor returns a marshaler for time.Time that writes, as [TimeMarshalStringUnixMilli] does,
// the times held by an object member of one of the names given, or by an array such a member holds; see
// [DateMarshalIntUnixFor].
func TimeMarshalStringUnixMilliFor(names ...string) func(*jsontext.Encoder, time.Time) error {
	return marshalFor(names, TimeMarshalStringUnixMilli)
}

// TimeUnmarshalStringUnixMilliFor returns an unmarshaler for time.Time that reads, as [TimeUnmarshalStringUnixMilli]
// does, the times held by an object member of one of the names given, or by an array such a member holds; see
// [DateMarshalIntUnixFor].
func TimeUnmarshalStringUnixMilliFor(names ...string) func(*jsontext.Decoder, *time.Time) error {
	return unmarshalFor(names, TimeUnmarshalStringUnixMilli)
}

// marshalStringUnix writes t as a string of the integer unit gives of it, and the zero time as "0".
func marshalStringUnix(enc *jsontext.Encoder, t time.Time, unit func(time.Time) int64) error {
	if t.IsZero() {
		return enc.WriteToken(jsontext.String("0"))
	}

	return enc.WriteToken(jsontext.String(strconv.FormatInt(unit(t), 10)))
}

// unmarshalStringUnix reads t from a string of an integer, the time from gives of it; "0" and the empty string are the
// zero time.
func unmarshalStringUnix(dec *jsontext.Decoder, t *time.Time, from func(int64) time.Time) error {
	var s string
	if err := json.UnmarshalDecode(dec, &s); err != nil {
		return err
	}

	if s == "" || s == "0" {
		*t = time.Time{}
		return nil
	}

	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return fmt.Errorf("unix time %q: %w", s, err)
	}

	*t = from(n)

	return nil
}

// marshalFor is marshal for the values held by an object member of one of names, or by an array such a member holds,
// and no other.
func marshalFor[T any](names []string, marshal func(*jsontext.Encoder, T) error) func(*jsontext.Encoder, T) error {
	set := nameSet(names)

	return func(enc *jsontext.Encoder, v T) error {
		if !set[memberName(enc.StackPointer())] {
			return errors.ErrUnsupported
		}

		return marshal(enc, v)
	}
}

// unmarshalFor is unmarshal for the values held by an object member of one of names, or by an array such a member
// holds, and no other.
func unmarshalFor[T any](names []string, unmarshal func(*jsontext.Decoder, *T) error) func(*jsontext.Decoder, *T) error {
	set := nameSet(names)

	return func(dec *jsontext.Decoder, v *T) error {
		if !set[memberName(dec.StackPointer())] {
			return errors.ErrUnsupported
		}

		return unmarshal(dec, v)
	}
}

// timeAltLayout is a fallback layout for time strings that don't conform to RFC3339.
const timeAltLayout = "Mon Jan 2 2006 15:04:05 MST-0700"

// TimeUnmarshalStringOrIntUnix unmarshals a time.Time from either an RFC3339 or
// timeAltLayout string, or an integer representing unix seconds or, from 10^11 on, unix milliseconds (see
// [unixSecondsOrMilli]), as a number or as a string of digits, such as "1797644481". Null and the empty string decode
// as the zero time.
func TimeUnmarshalStringOrIntUnix(dec *jsontext.Decoder, d *time.Time) error {
	return timeUnmarshalStringOrIntUnix([]string{time.RFC3339, timeAltLayout})(dec, d)
}

// timeUnmarshalStringOrIntUnix returns a custom unmarshaler for time.Time that unmarshals
// from either an integer representing unix seconds or milliseconds or a string, tried against each of the
// given layouts (see time.Parse) in order until one succeeds. Nulls decode as the zero time.
func timeUnmarshalStringOrIntUnix(layouts []string) func(dec *jsontext.Decoder, d *time.Time) error {
	return func(dec *jsontext.Decoder, d *time.Time) error {
		tkn, err := dec.ReadToken()
		if err != nil {
			return err
		}

		switch tkn.Kind() {
		case jsontext.KindNumber:
			n, err := tkn.Int()
			if err != nil {
				return err
			}

			*d = unixSecondsOrMilli(n)
		case jsontext.KindString:
			s := tkn.String()
			if s == "" {
				*d = time.Time{}
				return nil
			}

			// unix time written as text, as some APIs send it where others send the number
			if n, err := strconv.ParseInt(s, 10, 64); err == nil {
				*d = unixSecondsOrMilli(n)
				return nil
			}

			var errs error
			for _, layout := range layouts {
				t, err := time.Parse(layout, s)
				if err == nil {
					*d = t
					return nil
				}

				errs = errors.Join(errs, err)
			}

			return fmt.Errorf("could not parse %q using any of the given layouts: %w", s, errs)
		case jsontext.KindNull: // ok, nothing to do
		default:
			return fmt.Errorf("unknown token kind %s", tkn.Kind())
		}

		return nil
	}
}

// unixMilliFrom is where an integer stops being unix seconds and becomes unix milliseconds: 10^11 seconds is in the
// year 5138, while 10^11 milliseconds is in March 1973, so an API sending either is read right for any time since.
const unixMilliFrom = 1e11

// unixSecondsOrMilli returns the time n holds: unix seconds, or unix milliseconds where n is that large (see
// unixMilliFrom), as APIs written in JavaScript tend to send. Zero is the zero time.
func unixSecondsOrMilli(n int64) time.Time {
	switch {
	case n == 0:
		return time.Time{}
	case n >= unixMilliFrom || n <= -unixMilliFrom:
		return time.UnixMilli(n)
	default:
		return time.Unix(n, 0)
	}
}

// TimeUnmarshalEmptyAsZero is a custom unmarshaler for time.Time that reads an empty string as the zero time, as an
// API that leaves a time out may send, and anything else as time.Time itself does.
func TimeUnmarshalEmptyAsZero(dec *jsontext.Decoder, t *time.Time) error {
	return unmarshalEmptyAsZero(dec, t)
}

// unmarshalEmptyAsZero reads an empty string as v's zero value, and anything else as v's own type does.
func unmarshalEmptyAsZero[T any](dec *jsontext.Decoder, v *T) error {
	val, err := dec.ReadValue()
	if err != nil {
		return err
	}

	if string(val) == `""` {
		*v = *new(T)

		return nil
	}

	return json.Unmarshal(val, v)
}
