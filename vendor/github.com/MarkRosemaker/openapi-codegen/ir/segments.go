package ir

import (
	"fmt"
	"strings"
)

// PartialSegment is a path segment that holds a parameter and literal text beside it, as {symbol}.json or v{major}.
// An [http.ServeMux] takes a wildcard only as a whole segment, so the server matches the segment as Wildcard and
// reads the parameter back from it: the text between Prefix and Suffix.
type PartialSegment struct {
	Wildcard string
	Param    string
	Prefix   string
	Suffix   string
}

// PartialSegments are the path's segments that hold a parameter beside literal text.
func (op Operation) PartialSegments() []PartialSegment {
	var out []PartialSegment

	for seg := range strings.SplitSeq(op.PathTemplate, "/") {
		open, closing := strings.Index(seg, "{"), strings.LastIndex(seg, "}")
		if open < 0 || closing < 0 || open == 0 && closing == len(seg)-1 {
			continue // no parameter, or one that is the whole segment
		}

		param := seg[open+1 : closing]
		out = append(out, PartialSegment{
			Wildcard: wildcardName(param) + "_segment",
			Param:    param,
			Prefix:   seg[:open],
			Suffix:   seg[closing+1:],
		})
	}

	return out
}

// wildcardName is name as a wildcard of an [http.ServeMux] may be named: letters, digits and underscores.
func wildcardName(name string) string {
	return strings.Map(func(r rune) rune {
		if r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' {
			return r
		}

		return '_'
	}, name)
}

// checkSegments fails for a path segment that holds more than one parameter, as {from}-{to}: where one ends and the
// next begins cannot be told in general, so the server could not read them back.
func checkSegments(path string) error {
	for seg := range strings.SplitSeq(path, "/") {
		if strings.Count(seg, "{") > 1 {
			return fmt.Errorf("path %s: segment %q holds more than one parameter, which a server cannot tell apart", path, seg)
		}
	}

	return nil
}

// wholeSegments is path with each segment that holds a parameter beside literal text matched whole, as a wildcard of
// its own: see [PartialSegment].
func (op Operation) wholeSegments(path string) string {
	for _, s := range op.PartialSegments() {
		path = strings.Replace(path, s.Prefix+"{"+s.Param+"}"+s.Suffix, "{"+s.Wildcard+"}", 1)
	}

	return path
}
