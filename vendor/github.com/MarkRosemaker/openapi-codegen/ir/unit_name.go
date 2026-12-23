package ir

import (
	"strings"
	"unicode"

	goname "github.com/MarkRosemaker/codegen/name"
)

// unitWords end a member name that says the unit of the time or duration it holds, longest first, so that a name
// ending in Milliseconds is not taken for one ending in Seconds.
var unitWords = []struct {
	word  string
	milli bool
}{
	{"milliseconds", true}, {"seconds", false}, {"millis", true}, {"secs", false}, {"sec", false}, {"ms", true},
}

// dropUnits renames each field holding a time.Time or a time.Duration whose member name ends in the unit it is
// written in, as postedAtMs or timeoutSeconds: in Go the type says what the unit said, so the field is PostedAt or
// Timeout. A field named by x-go-name, one whose name says another unit than its format, and one whose name without
// the unit another field of the struct has keep their names.
func dropUnits(fields []Field) {
	taken := make(map[string]bool, len(fields))
	for _, f := range fields {
		taken[f.Name] = true
	}

	for i, f := range fields {
		milli, ok := unitOf(f)
		if !ok || f.Embedded || f.Name != goname.Field(f.JSONName) {
			continue
		}

		rest, ok := withoutUnit(f.JSONName, milli)
		if !ok {
			continue
		}

		if name := goname.Field(rest); name != "" && !taken[name] {
			delete(taken, f.Name)
			taken[name] = true
			fields[i].Name = name
		}
	}
}

// unitOf reports, for a field holding a time.Time or a time.Duration written as a count of a unit, whether that unit
// is milliseconds; ok is false for any other field, as one holding a time in RFC 3339.
func unitOf(f Field) (milli, ok bool) {
	switch strings.TrimLeft(f.Type, "*[]") {
	case "time.Time":
		return f.IsUnixMilli, f.IsUnix || f.IsUnixMilli
	case "time.Duration":
		return f.IsUnixMilli, true
	default:
		return false, false
	}
}

// withoutUnit is name without the word that ends it and says its unit, milliseconds if milli and else seconds, and
// the separator before it, as postedAt of postedAtMs and updated_at of updated_at_ms. ok is false where no such word
// ends it as a word of its own, as in items, or nothing is left.
func withoutUnit(name string, milli bool) (rest string, ok bool) {
	lower := strings.ToLower(name)

	for _, u := range unitWords {
		if !strings.HasSuffix(lower, u.word) {
			continue
		}

		rest = name[:len(name)-len(u.word)]
		if u.milli != milli {
			return "", false
		}

		// the word starts a word of its own: after a separator, or as a capital after a lower-case letter or digit
		start := rune(name[len(rest)])
		trimmed := strings.TrimRight(rest, "_-. ")

		switch {
		case trimmed == "":
			return "", false
		case trimmed != rest, unicode.IsUpper(start) && !unicode.IsUpper(rune(rest[len(rest)-1])):
			return trimmed, true
		default:
			return "", false
		}
	}

	return "", false
}
