package ordmap

import (
	"iter"
	"maps"
	"slices"
	"sort"
)

// ByIndexer is an interface for an ordered map that implements an iterator.
type ByIndexer[K comparable, V any] interface {
	// ByIndex returns a sequence of key-value pairs sorted by index.
	ByIndex() iter.Seq2[K, V]
}

// ByIndex is a helper function for an ordered map to implement an iterator. Entries without an index, which were
// assigned to the map directly, come last, in any order. An entry deleted before its turn is left out.
func ByIndex[M ~map[K]V, K comparable, V any](m M, getIndex func(V) int) iter.Seq2[K, V] {
	// get the keys and sort them by index
	keys := slices.AppendSeq(make([]K, 0, len(m)), maps.Keys(m))
	sort.Slice(keys, func(i, j int) bool {
		idxI := getIndex(m[keys[i]])
		idxJ := getIndex(m[keys[j]])

		return idxI != 0 && // if i is not initialized, it should be at the end
			(idxJ == 0 || // if j is not initialized, it should be at the end
				idxI < idxJ) // otherwise, sort by index
	})

	return func(yield func(K, V) bool) {
		for _, k := range keys {
			if v, ok := m[k]; ok && !yield(k, v) {
				return
			}
		}
	}
}

// ByIndex returns a sequence of key-value pairs sorted by index. Entries assigned to the map directly come last, in
// any order. An entry deleted before its turn is left out.
func (om OrderedMap[K, V]) ByIndex() iter.Seq2[K, V] {
	entries := ByIndex(om, getIndex[V])

	return func(yield func(K, V) bool) {
		for k, v := range entries {
			if !yield(k, v.V) {
				return
			}
		}
	}
}
