package api

import (
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"strconv"
	"time"
)

// RetryAfter is how long the API asked to wait before the next request, by the Retry-After header of the response err
// carries, as with 429 Too Many Requests or 503 Service Unavailable: in seconds, or until a date. ok is false where
// err carries no response or the response asks nothing. What to do about it is the caller's: the client does not
// retry.
func RetryAfter(err error) (d time.Duration, ok bool) {
	e, found := errors.AsType[*Error](err)
	if !found || e.Response == nil {
		return 0, false
	}

	return retryAfter(e.Response.Header.Get("Retry-After"), time.Now())
}

// retryAfter reads the value of a Retry-After header at the time now.
func retryAfter(v string, now time.Time) (time.Duration, bool) {
	if v == "" {
		return 0, false
	}

	if secs, err := strconv.Atoi(v); err == nil {
		return time.Duration(max(secs, 0)) * time.Second, true
	}

	at, err := http.ParseTime(v)
	if err != nil {
		return 0, false
	}

	return max(at.Sub(now), 0), true
}

// NotSent reports whether the request of a call that failed with err certainly never reached the API: the host was
// not found, the connection could not be made, or the TLS handshake failed. Such a request is safe to send again,
// whatever it does. Any other failure may have come after the API acted on it, so NotSent is false for it.
func NotSent(err error) bool {
	if _, ok := errors.AsType[*net.DNSError](err); ok {
		return true
	}

	if opErr, ok := errors.AsType[*net.OpError](err); ok && opErr.Op == "dial" {
		return true
	}

	if _, ok := errors.AsType[*tls.CertificateVerificationError](err); ok {
		return true
	}

	_, ok := errors.AsType[tls.RecordHeaderError](err)

	return ok
}
