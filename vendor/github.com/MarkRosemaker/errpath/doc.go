/*
Package errpath builds error messages that say where in a data structure the problem is.
It is for code that checks nested data, such as a JSON or YAML file: each level adds its
own step, and the message shows the whole path:

	foo.bar["baz"].qux[3].quux ("corge") is invalid

# The path

[ErrField], [ErrIndex] and [ErrKey] are the steps: a field, an index of a slice and a key
of a map. Each wraps the error that occurred there, and unwraps to it:

	err := &errpath.ErrField{Field: "qux", Err: &errpath.ErrIndex{Index: 3, Err: err}}

# What is wrong

[ErrRequired] and [ErrInvalid] stand at the end of the path: a required value is missing,
or a value is invalid. Any other error can stand there too, and is written after a colon.

# Several errors

Errors joined with [errors.Join] are written on a line each, with the whole path.
*/
package errpath
