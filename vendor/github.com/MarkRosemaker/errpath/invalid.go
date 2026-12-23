package errpath

import (
	"fmt"
	"reflect"
	"strings"
)

var _ pathWriter = (*ErrInvalid[string])(nil)

// ErrInvalid signals that a value is invalid.
type ErrInvalid[T any] struct {
	// The value that is invalid.
	Value T
	// An optional message that explains the error.
	Message string
	// An optional list of valid values.
	Enum []T
}

// Error returns helpful information about the invalid field and how to fix it.
// Without a previous error path, it simply calls it "a value".
// It makes sense to wrap `ErrInvalid` in another error such as `ErrField` so the user knows that the field is invalid.
func (e *ErrInvalid[_]) Error() string {
	b := &strings.Builder{}
	b.WriteString("a value")
	e.writePath(b)
	return b.String()
}

// writePath appends information to the path so that the user knows why the value is invalid.
func (e *ErrInvalid[T]) writePath(b *strings.Builder) {
	if !isEmpty(e.Value) {
		fmt.Fprintf(b, " (%s)", stringify(e.Value))
	}

	b.WriteString(" is invalid")

	if e.Message != "" {
		b.WriteString(": ")
		b.WriteString(e.Message)
	}

	if len(e.Enum) == 0 {
		return
	}

	b.WriteString(", must be one of: ")

	enums := make([]string, len(e.Enum))
	for i, v := range e.Enum {
		enums[i] = stringify(v)
	}

	b.WriteString(strings.Join(enums, ", "))
}

// isEmpty reports whether val is nil or a zero value that says nothing, unlike false and 0.
func isEmpty(val any) bool {
	v := reflect.ValueOf(val)
	return !v.IsValid() || !isBoolOrNumber(v.Kind()) && v.IsZero()
}

func stringify(val any) string {
	if isBoolOrNumber(reflect.ValueOf(val).Kind()) {
		return fmt.Sprint(val)
	}

	return fmt.Sprintf("%#v", val)
}

func isBoolOrNumber(k reflect.Kind) bool {
	return k >= reflect.Bool && k <= reflect.Complex128
}
