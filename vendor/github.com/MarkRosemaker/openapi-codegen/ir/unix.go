package ir

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// encodings are how a time.Time or civil.Date may be written other than as its type does it: as an integer of unix
// time, for a time as one of unix milliseconds or as a string of either, or, for a date, in ISO 8601's basic form, such
// as "20260320".
const (
	encodingUnix      = "integer"
	encodingBasic     = "basic-form"
	encodingMilli     = "integer-ms"
	encodingUnixText  = "string of unix seconds"
	encodingMilliText = "string of unix milliseconds"
)

// otherEncodings are the encodings other than a type's own, in the order the document's options take them.
var otherEncodings = []string{encodingUnix, encodingMilli, encodingBasic, encodingUnixText, encodingMilliText}

// encodingMode is how a document's values of one Go type in one encoding are written and read.
type encodingMode struct {
	// all is set when every value of the type is in it: a marshaler for the type writes them all.
	all bool
	// members are, where others are not, the names of the object members holding the values in it.
	members []string
}

// fieldEncoding is the encoding of f's time.Time or civil.Date, or "" for the type's own.
func fieldEncoding(f Field) string {
	switch {
	case f.IsUnixText && f.IsUnixMilli:
		return encodingMilliText
	case f.IsUnixText:
		return encodingUnixText
	case f.IsUnixMilli:
		return encodingMilli
	case f.IsUnix:
		return encodingUnix
	case f.IsDateBasic:
		return encodingBasic
	default:
		return ""
	}
}

// hasEncoding reports whether some value of the Go type is in the encoding, "" for the type's own.
func hasEncoding(modes map[string]map[string]encodingMode, goType, enc string) bool {
	_, ok := modes[goType][enc]
	return ok
}

// markEncodings decides, for time.Time and civil.Date, how the values written other than as their type does it are
// written and read: all of them by one marshaler, where they are the only ones, or else by the names of the members
// holding them. It returns, by Go type, the mode of each encoding there is, "" for the type's own where any value is in
// it.
func markEncodings(schemas []Schema) (map[string]map[string]encodingMode, error) {
	modes := map[string]map[string]encodingMode{}

	for _, goType := range []string{"time.Time", "civil.Date", "time.Duration"} {
		names := map[string]map[string]bool{} // by encoding, "" for the type's own
		position := map[string]string{}       // by encoding, a tuple's field, which no member name reaches

		for _, s := range schemas {
			for _, f := range s.Fields {
				if f.Embedded || !containsType(f.Type, goType) || f.IsDateTimeOrInt {
					// a date-time or an integer reads either: it is written as the others are, or as a string
					continue
				}

				enc := fieldEncoding(f)

				switch {
				case enc != "" && s.Kind == SchemaKindTuple:
					position[enc] = s.Name + "." + f.Name
				case enc != "" && strings.Contains(f.Type, "map["):
					return nil, fmt.Errorf("%s.%s: a map of %s %s is not supported", s.Name, f.Name, enc, goType)
				default:
					if names[enc] == nil {
						names[enc] = map[string]bool{}
					}

					names[enc][f.JSONName] = true
				}
			}
		}

		if err := scopeAmbiguous(schemas, goType, names); err != nil {
			return nil, err
		}

		var encs []string

		for _, enc := range otherEncodings {
			if len(names[enc]) > 0 || position[enc] != "" {
				encs = append(encs, enc)
			}
		}

		modes[goType] = map[string]encodingMode{}

		if len(names[""]) > 0 {
			modes[goType][""] = encodingMode{}
		}

		if len(encs) == 0 {
			continue
		}

		if len(encs) == 1 && len(names[""]) == 0 {
			modes[goType][encs[0]] = encodingMode{all: true}
			continue
		}

		for _, enc := range encs {
			if p := position[enc]; p != "" {
				return nil, fmt.Errorf("%s: a %s %s among other forms is not supported in a tuple, which has no member names", p, enc, goType)
			}

			for name := range names[enc] {
				for other := range names {
					if other != enc && names[other][name] {
						return nil, fmt.Errorf("member %q holds a %s %s in one schema and another form in another, which its name cannot tell apart", name, enc, goType)
					}
				}

				if strings.Trim(name, "0123456789") == "" {
					return nil, fmt.Errorf("member %q: a %s %s among other forms needs a name that is no number", name, enc, goType)
				}
			}

			modes[goType][enc] = encodingMode{members: slices.Sorted(maps.Keys(names[enc]))}
		}
	}

	return modes, nil
}

// scopedFuncs are the names of jsonutil's functions that write and read a value of a Go type in an encoding, held by
// an object member of the names given.
var scopedFuncs = map[string]map[string][2]string{
	"time.Time": {
		encodingUnix:      {"TimeMarshalIntUnixFor", "TimeUnmarshalIntUnixFor"},
		encodingMilli:     {"TimeMarshalIntUnixMilliFor", "TimeUnmarshalIntUnixMilliFor"},
		encodingUnixText:  {"TimeMarshalStringUnixFor", "TimeUnmarshalStringUnixFor"},
		encodingMilliText: {"TimeMarshalStringUnixMilliFor", "TimeUnmarshalStringUnixMilliFor"},
	},
	"civil.Date": {
		encodingUnix:  {"DateMarshalIntUnixFor", "DateUnmarshalIntUnixFor"},
		encodingBasic: {"DateMarshalBasicFor", "DateUnmarshalBasicFor"},
	},
	"time.Duration": {
		encodingMilli: {"DurationMarshalIntMilliFor", "DurationUnmarshalIntMilliFor"},
	},
}

// scopeAmbiguous takes out of names, by encoding, each member name that holds the Go type in an encoding of its own in
// one schema and in another form in another, which the document's options cannot tell apart, as ibkr's timestamp,
// unix seconds in a ledger entry and milliseconds in a summary value. Each schema holding it in an encoding of its own
// writes and reads it so itself instead: see [Schema.Scoped]. The type's own form stays in names, so that no marshaler
// of every value claims it.
func scopeAmbiguous(schemas []Schema, goType string, names map[string]map[string]bool) error {
	for _, enc := range otherEncodings {
		for _, name := range slices.Sorted(maps.Keys(names[enc])) {
			ambiguous := false

			for other := range names {
				ambiguous = ambiguous || other != enc && names[other][name]
			}

			if !ambiguous {
				continue
			}

			funcs, ok := scopedFuncs[goType][enc]
			if !ok {
				return fmt.Errorf("member %q holds a %s %s in one schema and another form in another, which its name cannot tell apart", name, enc, goType)
			}

			for i := range schemas {
				s := &schemas[i]
				if !holds(*s, goType, enc, name) {
					continue
				}

				if err := canScope(schemas, *s, goType, enc, name); err != nil {
					return err
				}

				s.Scoped = append(s.Scoped, Scoped{
					Marshaler:   fmt.Sprintf("jsonutil.%s(%q)", funcs[0], name),
					Unmarshaler: fmt.Sprintf("jsonutil.%s(%q)", funcs[1], name),
				})
			}

			delete(names[enc], name)
		}
	}

	return nil
}

// holds reports whether s has a member of the name holding the Go type in the encoding.
func holds(s Schema, goType, enc, name string) bool {
	return slices.ContainsFunc(s.Fields, func(f Field) bool {
		return !f.Embedded && f.JSONName == name && containsType(f.Type, goType) && !f.IsDateTimeOrInt &&
			fieldEncoding(f) == enc
	})
}

// canScope reports why s cannot write and read its member of the name in the encoding itself, if it cannot: it
// writes itself already, leaves members out of a request or a response, or holds, however deep, another member of
// the name in another form, which the encoding would claim too.
func canScope(schemas []Schema, s Schema, goType, enc, name string) error {
	switch {
	case s.EncodesItself():
		return fmt.Errorf("%s: member %q holds a %s %s, which other schemas hold in another form, in a type that encodes itself", s.Name, name, enc, goType)
	case len(s.ReadOnly) > 0 || len(s.WriteOnly) > 0:
		return fmt.Errorf("%s: member %q holds a %s %s, which other schemas hold in another form, in a type with read-only or write-only members", s.Name, name, enc, goType)
	}

	byName := map[string]Schema{}
	for _, o := range schemas {
		byName[o.Name] = o
	}

	seen := map[string]bool{s.Name: true}
	queue := []Schema{s}

	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]

		for _, f := range cur.Fields {
			if cur.Name != s.Name && f.JSONName == name && containsType(f.Type, goType) && fieldEncoding(f) != enc {
				return fmt.Errorf("%s: member %q holds a %s %s, and %s within it holds one in another form", s.Name, name, enc, goType, cur.Name)
			}

			for _, ident := range reIdent.FindAllString(f.Type, -1) {
				if o, ok := byName[ident]; ok && !seen[ident] {
					seen[ident] = true

					queue = append(queue, o)
				}
			}
		}
	}

	return nil
}

// reIdent matches the names in a Go type expression, as Entry in map[string][]*Entry.
var reIdent = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_]*`)
