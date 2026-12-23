/*
Package ordmap provides a generic ordered map, which keeps its keys in the
order they were added, primarily for marshalling and unmarshalling with
[encoding/json/v2]: a JSON object that is read and written again keeps the
order of its members.

[OrderedMap] is ready to use. The functions of this package, such as [ByIndex]
and [UnmarshalJSONFrom], let you define ordered maps of your own with little
boilerplate, for a type whose values keep their index themselves.

Every ordered map is a Go map: read, delete and count its entries as in any
other. Add them with Set, and range over ByIndex for the order.
*/
package ordmap

// OrderedMap is a map that keeps the order its entries were added in with [OrderedMap.Set] or read from JSON. The zero
// value is ready to use.
type OrderedMap[K comparable, V any] map[K]Value[V]

// NOTE: For the methods of OrderedMap, see the respective files.
