// Package money knows how currencies are written. Amounts are stored in the
// currency's smallest unit (30000 = BDT 300).
package money

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// ErrInvalid means the text is not an amount.
var ErrInvalid = errors.New("money: not an amount")

// Digits is how many decimals a currency has.
func Digits(currency string) int {
	switch currency {
	case "BIF", "CLP", "DJF", "GNF", "ISK", "JPY", "KMF", "KRW", "PYG", "RWF", "UGX", "VND", "VUV", "XAF", "XOF", "XPF":
		return 0
	case "BHD", "IQD", "JOD", "KWD", "LYD", "OMR", "TND":
		return 3
	}
	return 2
}

func unit(currency string) int64 {
	u := int64(1)
	for range Digits(currency) {
		u *= 10
	}
	return u
}

// Parse reads "300", "1,200" or "10.50". Empty text and zero are nil: free.
func Parse(s, currency string) (*int64, error) {
	s = strings.ReplaceAll(strings.TrimSpace(s), ",", "")
	if s == "" {
		return nil, nil
	}
	whole, frac, _ := strings.Cut(s, ".")
	digits := Digits(currency)
	if len(whole) > 9 || len(frac) > digits {
		return nil, ErrInvalid
	}
	n, err := strconv.ParseUint("0"+whole+frac+strings.Repeat("0", digits-len(frac)), 10, 62)
	if err != nil {
		return nil, ErrInvalid
	}
	if n == 0 {
		return nil, nil
	}
	v := int64(n)
	return &v, nil
}

// Input writes an amount the way Parse reads it, without the currency.
func Input(minor *int64, currency string) string {
	if minor == nil {
		return ""
	}
	u := unit(currency)
	out := strconv.FormatInt(*minor/u, 10)
	if rest := *minor % u; rest != 0 {
		out += fmt.Sprintf(".%0*d", Digits(currency), rest)
	}
	return out
}
