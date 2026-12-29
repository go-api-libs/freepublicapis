package enrich

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/MarkRosemaker/openapi"
)

// The unix seconds and milliseconds of 2000-01-01 and 2100-01-01: an integer between them, under a name that says it
// is a time, is one in seconds or milliseconds. The two ranges are far apart, so neither is taken for the other.
const (
	secFrom = 946684800
	secTo   = 4102444800
	msFrom  = secFrom * 1000
	msTo    = secTo * 1000

	secondsPerDay = 24 * 60 * 60
)

// timeWords end the name of a property that holds a point in time.
var timeWords = []string{"at", "date", "time", "timestamp", "ts"}

// pointWords say a point in time whatever unit follows them, as unix_ms. "time" does not, as a name such as
// compute_time_seconds or responseTimeMs holds a duration.
var pointWords = []string{"at", "date", "timestamp", "ts", "unix"}

// msWords and secWords end the name of a property that holds milliseconds and seconds.
var (
	msWords  = []string{"ms", "millis", "milliseconds"}
	secWords = []string{"sec", "secs", "seconds"}
)

// unixTimeFormat is the format of an integer v, the value of the property key: date-time-ms where it is a point in
// time in milliseconds, duration-ms where it is milliseconds but no point in time, date-time where it is a point in
// time in seconds, date where its name ends in Date and it is the midnight a day starts at, or else "". A name that says
// its unit and a point in time is believed whatever its value, as a date before 1970 is negative:
// firstTradeDateMilliseconds is a date-time-ms, gmtOffsetMilliseconds a duration-ms. Where it says only "time" before
// its unit, which may be a duration, as compute_time_seconds or responseTimeMs, the value must be a point from 2000 to
// 2100 for it to be one. One that only says it is a time, as postedAt or regularMarketTime, must also hold a value
// from 2000 to 2100, in milliseconds or in seconds, which tells which it is.
func unixTimeFormat(key, v string) openapi.Format {
	words := nameWords(key)
	if len(words) == 0 {
		return ""
	}

	last, rest := words[len(words)-1], words[:len(words)-1]
	isPoint := slices.ContainsFunc(rest, func(w string) bool { return slices.Contains(pointWords, w) })
	isTime := slices.Contains(rest, "time")
	n, err := strconv.ParseInt(v, 10, 64)

	switch {
	case slices.Contains(msWords, last) && (isPoint || isTime && err == nil && msFrom <= n && n < msTo):
		return openapi.FormatDateTimeMs
	case slices.Contains(msWords, last):
		return openapi.FormatDurationMs
	case slices.Contains(secWords, last) && (isPoint || isTime && err == nil && secFrom <= n && n < secTo):
		return openapi.FormatDateTime
	case !slices.Contains(timeWords, last):
		return ""
	}

	switch {
	case err != nil:
		return ""
	case msFrom <= n && n < msTo:
		return openapi.FormatDateTimeMs
	case secFrom <= n && n < secTo && last == "date" && n%secondsPerDay == 0:
		return openapi.FormatDate // a day, as Yahoo Finance's dividendDate, at its midnight
	case secFrom <= n && n < secTo:
		return openapi.FormatDateTime
	default:
		return ""
	}
}

// unixTextFormat is the format of a string of digits, example, the value of the property key, by the rules
// [unixTimeFormat] has for the integer: date-time-s where it is a point in time in seconds, date-time-ms where it is
// one in milliseconds, or else "", since a duration or a day as text has no format. Anything but an integer as text,
// such as an empty string, is no time, whatever the name says.
func unixTextFormat(key string, example jsontext.Value) openapi.Format {
	var s string
	if err := json.Unmarshal(example, &s); err != nil {
		return ""
	}

	if _, err := strconv.ParseInt(s, 10, 64); err != nil {
		return ""
	}

	switch unixTimeFormat(key, s) {
	case openapi.FormatDateTime:
		return openapi.FormatDateTimeS
	case openapi.FormatDateTimeMs:
		return openapi.FormatDateTimeMs
	default:
		return ""
	}
}

// nameWords are the words of a property name, lower-cased: split at what is no letter or digit and before a capital
// that follows a lower-case letter or starts a word after an initialism, as created, at, ms of createdAtMs and gmt,
// offset of GMTOffset.
func nameWords(name string) []string {
	var (
		words []string
		cur   []rune
	)

	runes := []rune(name)
	flush := func() {
		if len(cur) > 0 {
			words = append(words, strings.ToLower(string(cur)))
			cur = cur[:0]
		}
	}

	for i, r := range runes {
		switch {
		case !unicode.IsLetter(r) && !unicode.IsDigit(r):
			flush()
			continue
		case unicode.IsUpper(r) && i > 0 && (unicode.IsLower(runes[i-1]) ||
			unicode.IsUpper(runes[i-1]) && i+1 < len(runes) && unicode.IsLower(runes[i+1])):
			flush()
		}

		cur = append(cur, r)
	}

	flush()

	return words
}
