package ir

import (
	"slices"
	"strconv"
	"strings"
)

// RouteGroup is the operations of one method that the server routes itself, as an [http.ServeMux] cannot: those
// whose patterns it refuses together, as GET /challenges/{challengeId}/members and GET /challenges/groups/{id}, each
// matching a path of the other and neither the more specific, and every operation that shares a path with one of
// them. The server registers one pattern for the method, less specific than any other, and picks the operation.
type RouteGroup struct {
	Method string
	// Routes are the operations, the most specific first: at the first segment where two differ, a literal before a
	// wildcard, and a wildcard before one that takes the rest of the path.
	Routes []Route
}

// RouteRest is the wildcard of the pattern a [RouteGroup] is registered with: the whole path.
const RouteRest = "route_rest"

// Route is an operation of a [RouteGroup] and the segments of its path: a literal, a wildcard in braces, or a
// wildcard that takes the rest of the path, as {path...}.
type Route struct {
	Operation string
	Segments  []string
}

// SegmentsLiteral is the segments as a Go literal.
func (r Route) SegmentsLiteral() string {
	quoted := make([]string, len(r.Segments))
	for i, s := range r.Segments {
		quoted[i] = strconv.Quote(s)
	}

	return "[]string{" + strings.Join(quoted, ", ") + "}"
}

// routeSegments are the segments of op's pattern, or nil where it ends in a slash: that pattern, {$}, is left to the
// mux.
func routeSegments(op Operation) []string {
	pattern := op.ServePattern()
	if strings.HasSuffix(pattern, "{$}") {
		return nil
	}

	return strings.Split(strings.Trim(pattern, "/"), "/")
}

func isWildcard(s string) bool { return strings.HasPrefix(s, "{") }

func isRest(s string) bool { return strings.HasSuffix(s, "...}") }

// conflict reports whether an [http.ServeMux] refuses patterns a and b together: they match a path in common, and
// each has a literal where the other has a wildcard.
func conflict(a, b []string) bool {
	if len(a) != len(b) || slices.ContainsFunc(a, isRest) || slices.ContainsFunc(b, isRest) {
		return false
	}

	aMore, bMore := false, false

	for i := range a {
		switch wa, wb := isWildcard(a[i]), isWildcard(b[i]); {
		case !wa && !wb && a[i] != b[i]:
			return false // no path in common
		case !wa && wb:
			aMore = true
		case wa && !wb:
			bMore = true
		}
	}

	return aMore && bMore
}

// overlap reports whether patterns a and b match a path in common.
func overlap(a, b []string) bool {
	for i := 0; ; i++ {
		switch {
		case i < len(a) && isRest(a[i]), i < len(b) && isRest(b[i]):
			return true // the rest of the path matches either way
		case i == len(a) || i == len(b):
			return len(a) == len(b)
		case !isWildcard(a[i]) && !isWildcard(b[i]) && a[i] != b[i]:
			return false
		}
	}
}

// specificity orders segments the most specific first, see [RouteGroup.Routes].
func specificity(a, b Route) int {
	rank := func(s string) int {
		switch {
		case isRest(s):
			return 2
		case isWildcard(s):
			return 1
		default:
			return 0
		}
	}

	for i := 0; i < len(a.Segments) && i < len(b.Segments); i++ {
		if d := rank(a.Segments[i]) - rank(b.Segments[i]); d != 0 {
			return d
		}
	}

	return len(b.Segments) - len(a.Segments)
}

// RouteGroups are the operations the server routes itself, a group for each method, see [RouteGroup].
func (doc Document) RouteGroups() []RouteGroup {
	type node struct {
		op       string
		method   string
		segments []string
	}

	var nodes []node

	for _, op := range doc.Operations {
		if segs := routeSegments(op); segs != nil {
			nodes = append(nodes, node{op.Name, op.Method, segs})
		}
	}

	grouped := make([]bool, len(nodes))

	for i := range nodes {
		for j := i + 1; j < len(nodes); j++ {
			if nodes[i].method == nodes[j].method && conflict(nodes[i].segments, nodes[j].segments) {
				grouped[i], grouped[j] = true, true
			}
		}
	}

	// and every operation that shares a path with a grouped one, so that no other pattern competes for its paths
	for changed := true; changed; {
		changed = false

		for i := range nodes {
			if grouped[i] {
				continue
			}

			for j := range nodes {
				if grouped[j] && nodes[i].method == nodes[j].method && overlap(nodes[i].segments, nodes[j].segments) {
					grouped[i], changed = true, true
					break
				}
			}
		}
	}

	var groups []RouteGroup

	for i, n := range nodes {
		if !grouped[i] {
			continue
		}

		at := slices.IndexFunc(groups, func(g RouteGroup) bool { return g.Method == n.method })
		if at < 0 {
			groups = append(groups, RouteGroup{Method: n.method})
			at = len(groups) - 1
		}

		groups[at].Routes = append(groups[at].Routes, Route{Operation: n.op, Segments: n.segments})
	}

	for i := range groups {
		slices.SortStableFunc(groups[i].Routes, specificity)
	}

	return groups
}

// InRouteGroup reports whether op is registered through a [RouteGroup] rather than on its own.
func (doc Document) InRouteGroup(op string) bool {
	return slices.ContainsFunc(doc.RouteGroups(), func(g RouteGroup) bool {
		return slices.ContainsFunc(g.Routes, func(r Route) bool { return r.Operation == op })
	})
}
