package server

import (
	"fmt"
	"net/http"
)

// Reply is an error a server answers with as it is: its status code, and its body written as JSON. A fake of another
// API returns one to answer as that API does, with that API's own error, which the API's client then decodes.
type Reply struct {
	// Code is the HTTP status code.
	Code int
	// Body is written as JSON, nothing where nil.
	Body any
}

// Error implements the error interface.
func (r *Reply) Error() string { return fmt.Sprintf("%d %s", r.Code, http.StatusText(r.Code)) }
