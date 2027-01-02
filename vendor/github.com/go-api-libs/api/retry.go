package api

import (
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"strconv"
	"time"
)

// RetryAfter is how long the API asked to wait before the next request, by the response err carries, as with 429 Too
// Many Requests or 503 Service Unavailable: by its Retry-After header, in seconds or until a date, or else, for an API
// that answers 403 Forbidden or 429 with no call left, as GitHub does, until the Unix time in its X-Ratelimit-Reset
// header. ok is false where err carries no response or the response asks nothing. What to do about it is the caller's:
// the client does not retry.
func RetryAfter(err error) (d time.Duration, ok bool) {
	e, found := errors.AsType[*Error](err)
	if !found || e.Response == nil {
		return 0, false
	}

	return retryAfter(e.Response, time.Now())
}

// retryAfter reads how long rsp, received at the time now, asks to wait.
func retryAfter(rsp *http.Response, now time.Time) (time.Duration, bool) {
	v := rsp.Header.Get("Retry-After")
	if secs, err := strconv.Atoi(v); err == nil {
		return time.Duration(max(secs, 0)) * time.Second, true
	}

	if at, err := http.ParseTime(v); err == nil {
		return max(at.Sub(now), 0), true
	}

	return rateLimitReset(rsp, now)
}

// maxReset is how far from now a rate limit's reset may be to be read as a Unix time in seconds.
const maxReset = 31 * 24 * time.Hour

// rateLimitReset reads how long until the rate limit rsp was refused for resets, where rsp says that no call is left:
// without that, 403 Forbidden is about permission. Other APIs send the seconds left or Unix milliseconds in the same
// header; either is decades or more from now when read as a Unix time in seconds, so neither is mistaken for one.
//
// See https://docs.github.com/rest/using-the-rest-api/rate-limits-for-the-rest-api.
func rateLimitReset(rsp *http.Response, now time.Time) (time.Duration, bool) {
	if rsp.StatusCode != http.StatusForbidden && rsp.StatusCode != http.StatusTooManyRequests ||
		rsp.Header.Get("X-Ratelimit-Remaining") != "0" {
		return 0, false
	}

	secs, err := strconv.ParseInt(rsp.Header.Get("X-Ratelimit-Reset"), 10, 64)
	if err != nil {
		return 0, false
	}

	d := time.Unix(secs, 0).Sub(now)
	if d.Abs() > maxReset {
		return 0, false
	}

	return max(d, 0), true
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
