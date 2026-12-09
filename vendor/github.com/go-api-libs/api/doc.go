// Package api holds what the API libraries of go-api-libs share: the errors their clients return, which wrap the
// HTTP response so that errors.Is and errors.As can tell an unexpected status code or content type, a body that
// failed to decode and a custom error the API returned apart, and the lenient decoding a client in debug mode falls
// back to.
package api
