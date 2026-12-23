package errpath

import (
	"errors"
	"fmt"
	"strings"
)

// A pathWriter allows us to continue a chain of errors.
// Instead of "info: name is required", we can have "info.name is required".
type pathWriter interface{ writePath(*strings.Builder) }

// a joined error is the result of calling `errors.Join()` or similar error joiner.
type joinedErr interface{ Unwrap() []error }

// writePath writes err after the path in b and returns the whole message.
func writePath(b *strings.Builder, err error) string {
	writeLine(b, 0, err)
	return b.String()
}

// writeLine writes err after the path that starts at start in b.
func writeLine(b *strings.Builder, start int, err error) {
	// check if the error is a pathWriter
	if w, ok := err.(pathWriter); ok {
		// write the element of the path concerning this error
		w.writePath(b)
		// continue writing the path of the underlying error
		writeLine(b, start, errors.Unwrap(err))

		return
	}

	// check if we have a collection of errors
	if joined, ok := err.(joinedErr); ok {
		// multiple errors, print them as separate lines
		// but with the same prefix up until here
		prefix := b.String()[start:]
		for i, e := range joined.Unwrap() {
			if i != 0 {
				b.WriteByte('\n')
				start = b.Len()
				b.WriteString(prefix)
			}

			writeLine(b, start, e)
		}

		return
	}

	// we end the path and write the error that we don't know yet
	if err != nil {
		fmt.Fprintf(b, ": %v", err)
	}
}
