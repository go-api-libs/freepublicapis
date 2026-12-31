package types

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"strings"
)

// How long an address and its local part, the one before the @, may be. RFC 5321, section 4.5.3.1, allows a path 256
// characters, two of which are the angle brackets around the address.
const (
	maxEmailLen     = 254
	maxLocalPartLen = 64
)

// label is a part of a domain name between dots, of up to 63 characters.
const label = `[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?`

var (
	// reLocalPart is Local-part in RFC 5321, section 4.1.2: a Dot-string of what RFC 5322 calls atext, or a Quoted-string.
	reLocalPart = regexp.MustCompile("^(?:[a-zA-Z0-9!#$%&'*+/=?^_`{|}~-]+(?:\\.[a-zA-Z0-9!#$%&'*+/=?^_`{|}~-]+)*" +
		`|"(?:[ !#-\[\]-~]|\\[ -~])*")$`)
	// reDomain is Domain in the same section, of at least two labels, as section 2.3.5 wants it fully qualified.
	reDomain = regexp.MustCompile(`^` + label + `(?:\.` + label + `)+$`)
)

// ErrInvalidEmail is returned when an email is invalid.
var ErrInvalidEmail = errors.New("invalid email")

// Email is a string that represents an email address.
type Email string

// Validate checks that the email is an address mail can be sent to, a Mailbox as RFC 5321 defines it, and nothing
// else: no name, angle brackets, comment or white space around it, which RFC 5322 allows in the header of a message.
func (e Email) Validate() error {
	local, domain, _ := strings.CutLast(string(e), "@")
	if len(e) > maxEmailLen || len(local) > maxLocalPartLen ||
		!reLocalPart.MatchString(local) || !isDomain(domain) && !isAddressLiteral(domain) {
		return fmt.Errorf("%w: %q", ErrInvalidEmail, e)
	}

	return nil
}

// isDomain reports whether s is a fully qualified domain name. One that ends in a number is an IP address, which only
// an address literal may hold.
func isDomain(s string) bool {
	_, last, _ := strings.CutLast(s, ".")

	return reDomain.MatchString(s) && strings.Trim(last, "0123456789") != ""
}

// isAddressLiteral reports whether s is an IP address in square brackets, as in RFC 5321, section 4.1.3.
func isAddressLiteral(s string) bool {
	s, opened := strings.CutPrefix(s, "[")
	s, closed := strings.CutSuffix(s, "]")

	const tag = "IPv6:"

	isIPv6 := len(s) > len(tag) && strings.EqualFold(s[:len(tag)], tag)
	if isIPv6 {
		s = s[len(tag):]
	}

	ip, err := netip.ParseAddr(s)

	return opened && closed && err == nil && ip.Is4() != isIPv6 && ip.Zone() == ""
}

var _ json.UnmarshalerFrom = (*Email)(nil)

// UnmarshalJSONFrom implements [json.UnmarshalerFrom]. An empty string leaves e as it is; any other must be a valid
// email address.
func (e *Email) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	s := ""
	if err := json.UnmarshalDecode(dec, &s); err != nil {
		return err
	}

	if s == "" {
		return nil // no email
	}

	*e = Email(s)

	return e.Validate()
}
