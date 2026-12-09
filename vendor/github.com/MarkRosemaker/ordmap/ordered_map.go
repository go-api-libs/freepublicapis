// Package ordmap provides a generic ordered map, which keeps its keys in the
// order they were added, primarily for marshalling and unmarshalling with
// JSON v2. Its helper functions let you define ordered maps of your own with
// little boilerplate.
package ordmap

// OrderedMap is a map that can be ordered.
type OrderedMap[K comparable, V any] map[K]Value[V]

// NOTE: For the methods of OrderedMap, see the respective files.
