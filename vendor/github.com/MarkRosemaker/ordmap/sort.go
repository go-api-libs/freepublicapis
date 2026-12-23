package ordmap

import (
	"cmp"
	"maps"
	"slices"
)

// Sort sorts the map by key using a custom comparison function, such as [cmp.Compare], and sets the indices
// accordingly.
func (om OrderedMap[K, V]) Sort(compare func(K, K) int) {
	SortFunc(om, setIndex, compare)
}

// Sort is a helper function to sort a map by key and set the indices accordingly.
func Sort[M ~map[K]V, K cmp.Ordered, V any](m M, setIndex func(V, int) V) {
	doSort(m, setIndex, slices.Sort)
}

// SortFunc is a helper function to sort a map by key using a custom comparison function and set the indices
// accordingly. Keys that compare as equal end up in any order.
func SortFunc[M ~map[K]V, K comparable, V any](m M, setIndex func(V, int) V, compare func(K, K) int) {
	doSort(m, setIndex, func(keys []K) { slices.SortFunc(keys, compare) })
}

func doSort[M ~map[K]V, K comparable, V any](m M, setIndex func(V, int) V, sortKeys func([]K)) {
	keys := slices.AppendSeq(make([]K, 0, len(m)), maps.Keys(m))
	sortKeys(keys)

	for i, key := range keys {
		m[key] = setIndex(m[key], i+1)
	}
}
