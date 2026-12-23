package enrich

import (
	"maps"
	"net/url"
	"slices"
	"strings"

	"github.com/MarkRosemaker/openapi"
)

// splitPath splits a path key into its path and the query parameters it fixes: /query?function=OVERVIEW is
// the path /query with function fixed to OVERVIEW, for an API that tells its operations apart by a parameter.
func splitPath(p openapi.Path) (string, url.Values) {
	base, rawQuery, ok := strings.Cut(string(p), "?")
	if !ok {
		return base, nil
	}

	fixed, err := url.ParseQuery(rawQuery)
	if err != nil {
		return base, nil
	}

	return base, fixed
}

// queryFit says how a request's query fits the query parameters a path key fixes.
type queryFit int

const (
	queryCarries queryFit = iota // every fixed parameter, with its value
	queryOther                   // every fixed parameter, one at least with another value
	queryLacks                   // not every fixed parameter
)

// carriesQuery reports how query fits the fixed query parameters of a path key.
func carriesQuery(query, fixed url.Values) queryFit {
	fit := queryCarries

	for _, name := range slices.Sorted(maps.Keys(fixed)) {
		got, ok := query[name]
		if !ok {
			return queryLacks
		}

		if !slices.Equal(got, fixed[name]) {
			fit = queryOther
		}
	}

	return fit
}
