package ir

import (
	"slices"
	"strconv"
	"strings"
)

// RouteGroup is operations whose patterns an [http.ServeMux] refuses to hold together: each matches a path the other
// does, and neither is the more specific, as GET /challenges/{challengeId}/members and GET /challenges/groups/{id}.
// The server registers one pattern for them all and picks the operation itself.
type RouteGroup struct {
	Method string
	// Pattern matches every path of the group's operations: a wildcard wherever they differ.
	Pattern string
	// Routes are the operations, the most specific first: the one with a literal segment where the others have a
	// wildcard, leftmost first, is tried before them.
	Routes []Route
}

// Route is an operation of a [RouteGroup] and the segments of its path: a literal, or a wildcard in braces.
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

// routeSegments are the segments of op's pattern, or nil where it is not of plain segments alone: one that keeps its
// slashes or ends in one is left to the mux.
func routeSegments(op Operation) []string {
	pattern := op.ServePattern()
	if strings.Contains(pattern, "...}") || strings.HasSuffix(pattern, "{$}") {
		return nil
	}

	return strings.Split(strings.Trim(pattern, "/"), "/")
}

func isWildcard(s string) bool { return strings.HasPrefix(s, "{") }

// conflict reports whether an [http.ServeMux] refuses patterns a and b together: they match a path in common, and
// each has a literal where the other has a wildcard.
func conflict(a, b []string) bool {
	if len(a) != len(b) {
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

// RouteGroups are the groups of operations whose patterns conflict, see [RouteGroup].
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

	// group by conflict, transitively
	group := make([]int, len(nodes))
	for i := range group {
		group[i] = i
	}

	var find func(int) int

	find = func(i int) int {
		if group[i] != i {
			group[i] = find(group[i])
		}

		return group[i]
	}

	for i := range nodes {
		for j := i + 1; j < len(nodes); j++ {
			if nodes[i].method == nodes[j].method && conflict(nodes[i].segments, nodes[j].segments) {
				group[find(i)] = find(j)
			}
		}
	}

	members := map[int][]node{}

	var roots []int

	for i := range nodes {
		r := find(i)
		if len(members[r]) == 0 {
			roots = append(roots, r)
		}

		members[r] = append(members[r], nodes[i])
	}

	var groups []RouteGroup

	for _, r := range roots {
		ns := members[r]
		if len(ns) < 2 {
			continue
		}

		// a wildcard wherever the operations differ, named after its place
		general := slices.Clone(ns[0].segments)
		for i := range general {
			for _, n := range ns[1:] {
				if n.segments[i] != general[i] {
					general[i] = "{s" + strconv.Itoa(i) + "}"
					break
				}
			}
		}

		g := RouteGroup{Method: ns[0].method, Pattern: "/" + strings.Join(general, "/")}
		for _, n := range ns {
			g.Routes = append(g.Routes, Route{Operation: n.op, Segments: n.segments})
		}

		// the most specific first: a literal before a wildcard at the first place they differ
		slices.SortStableFunc(g.Routes, func(a, b Route) int {
			for i := range a.Segments {
				if wa, wb := isWildcard(a.Segments[i]), isWildcard(b.Segments[i]); wa != wb {
					if wb {
						return -1
					}

					return 1
				}
			}

			return 0
		})

		groups = append(groups, g)
	}

	return groups
}

// InRouteGroup reports whether op is registered through a [RouteGroup] rather than on its own.
func (doc Document) InRouteGroup(op string) bool {
	return slices.ContainsFunc(doc.RouteGroups(), func(g RouteGroup) bool {
		return slices.ContainsFunc(g.Routes, func(r Route) bool { return r.Operation == op })
	})
}
