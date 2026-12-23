// Package phone parses and formats phone numbers. Numbers are stored in
// E.164 ("+8801711000001").
package phone

import (
	"errors"
	"strings"

	"github.com/nyaruka/phonenumbers"
)

// ErrInvalid means the text is not a valid phone number.
var ErrInvalid = errors.New("phone: not a valid number")

// Region returns the country of an E.164 number ("BD"), or "" if unknown.
// A provider's own number decides the default country for its customers.
func Region(e164 string) string {
	n, err := phonenumbers.Parse(e164, "")
	if err != nil {
		return ""
	}
	return phonenumbers.GetRegionCodeForNumber(n)
}

// Parse turns what a person typed ("01711-000001", "+880 1711 000001") into
// E.164. region is the country assumed when there is no country code.
func Parse(s, region string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > 64 {
		return "", ErrInvalid
	}
	n, err := phonenumbers.Parse(strings.Map(asciiDigit, s), region)
	if err != nil || !phonenumbers.IsValidNumber(n) {
		return "", ErrInvalid
	}
	return phonenumbers.Format(n, phonenumbers.E164), nil
}

// Display formats an E.164 number for reading ("+880 1711-000001").
func Display(e164 string) string {
	n, err := phonenumbers.Parse(e164, "")
	if err != nil {
		return e164
	}
	return phonenumbers.Format(n, phonenumbers.INTERNATIONAL)
}

// asciiDigit turns Bengali, Devanagari, Arabic and Persian digits into 0-9,
// because phone keyboards in those languages type them.
func asciiDigit(r rune) rune {
	for _, zero := range []rune{'০', '०', '٠', '۰'} {
		if r >= zero && r <= zero+9 {
			return '0' + r - zero
		}
	}
	return r
}

// Example is a sample mobile number for a country, as people there write it.
func Example(region string) string {
	n := phonenumbers.GetExampleNumberForType(region, phonenumbers.MOBILE)
	if n == nil {
		return "+880 1711-000001"
	}
	return phonenumbers.Format(n, phonenumbers.NATIONAL)
}
