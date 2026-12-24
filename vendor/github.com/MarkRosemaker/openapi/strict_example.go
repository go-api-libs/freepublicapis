package openapi

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"math"
	"reflect"
	"slices"
	"unicode/utf8"

	"github.com/MarkRosemaker/errpath"
)

// strictExamples reports an example the schema itself would reject: one outside its enum, other than its const, out of
// its bounds, of a length it does not allow or not matching its pattern. Validate only checks that it is of the
// schema's kind.
func (s *Schema) strictExamples() error {
	if s.Example != nil {
		if msg := s.rejects(s.Example); msg != "" {
			return &errpath.ErrField{Field: "example", Err: &errpath.ErrInvalid[any]{Value: jsonDisplayValue(s.Example), Message: msg}}
		}
	}

	for i, v := range s.Examples {
		if msg := s.rejects(v); msg != "" {
			return &errpath.ErrField{Field: "examples", Err: &errpath.ErrIndex{
				Index: i, Err: &errpath.ErrInvalid[any]{Value: jsonDisplayValue(v), Message: msg},
			}}
		}
	}

	return nil
}

// rejects says why the schema rejects v by its enum, const, bounds, length or pattern, or is "" where it does not.
func (s *Schema) rejects(v jsontext.Value) string {
	var x any
	if err := json.Unmarshal(v, &x); err != nil {
		return ""
	}

	if len(s.Enum) > 0 && !slices.ContainsFunc(s.Enum, func(e jsontext.Value) bool { return sameJSON(e, x) }) {
		return "must be one of the enum's values"
	}

	if s.Const != nil && !sameJSON(s.Const, x) {
		return fmt.Sprintf("must be the const %s", s.Const)
	}

	switch x := x.(type) {
	case float64:
		return s.rejectsNumber(x)
	case string:
		return s.rejectsString(x)
	default:
		return ""
	}
}

func (s *Schema) rejectsNumber(n float64) string {
	switch {
	case s.Min != nil && n < *s.Min:
		return fmt.Sprintf("must be at least %v", *s.Min)
	case s.Max != nil && n > *s.Max:
		return fmt.Sprintf("must be at most %v", *s.Max)
	case s.ExclusiveMin != nil && n <= *s.ExclusiveMin:
		return fmt.Sprintf("must be greater than %v", *s.ExclusiveMin)
	case s.ExclusiveMax != nil && n >= *s.ExclusiveMax:
		return fmt.Sprintf("must be less than %v", *s.ExclusiveMax)
	case s.MultipleOf != nil && *s.MultipleOf > 0 && math.Remainder(n, *s.MultipleOf) != 0:
		return fmt.Sprintf("must be a multiple of %v", *s.MultipleOf)
	default:
		return ""
	}
}

func (s *Schema) rejectsString(str string) string {
	n := uint(utf8.RuneCountInString(str))

	switch {
	case n < s.MinLength:
		return fmt.Sprintf("must be at least %d characters long", s.MinLength)
	case s.MaxLength != nil && n > *s.MaxLength:
		return fmt.Sprintf("must be at most %d characters long", *s.MaxLength)
	case s.Pattern != nil && !s.Pattern.MatchString(str):
		return fmt.Sprintf("must match the pattern %q", s.Pattern)
	default:
		return ""
	}
}

// sameJSON reports whether the JSON value a holds x, decoded from JSON, so that 1 and 1.0 are the same number and
// members in any order the same object.
func sameJSON(a jsontext.Value, x any) bool {
	var y any
	if err := json.Unmarshal(a, &y); err != nil {
		return false
	}

	return reflect.DeepEqual(x, y)
}
