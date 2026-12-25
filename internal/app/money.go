package app

import (
	"errors"
	"math"
	"math/big"
	"regexp"
	"strings"
	"unicode/utf8"
)

// Amounts are whole numbers, never floating point:
//
//	price   millionths of a currency unit for one million tokens
//	rate    millionths: how much of the workspace currency one unit of the price currency is worth
//	cost    billionths of a currency unit
//
// The cost of a call is worked out exactly and rounded up once, to the next billionth.
const (
	pricePlaces = 6
	ratePlaces  = 6
	costPlaces  = 9
	one         = int64(1_000_000_000) // one currency unit as a cost
)

var currencyRe = regexp.MustCompile(`^[A-Z]{3}$`)

// parseDec reads a plain decimal number such as 0.15 as a whole number of its last place.
func parseDec(s string, places int) (int64, error) {
	bad := errors.New("write a plain number such as 0.15, with a point and without spaces or commas")
	s = strings.TrimSpace(s)
	whole, frac, _ := strings.Cut(s, ".")
	if s == "" || s == "." || len(whole) > 9 {
		return 0, bad
	}
	for _, r := range whole + frac {
		if r < '0' || r > '9' {
			return 0, bad
		}
	}
	frac = strings.TrimRight(frac, "0")
	if len(frac) > places {
		return 0, errors.New("use at most " + itoa(int64(places)) + " places after the point")
	}
	n := int64(0)
	for _, r := range whole + frac + strings.Repeat("0", places-len(frac)) {
		n = n*10 + int64(r-'0')
	}
	return n, nil
}

// dec writes a whole number of its last place as a decimal number, without needless zeros but with at least low places.
func dec(n int64, places, low int) string {
	sign := ""
	if n < 0 {
		sign, n = "-", -n
	}
	s := itoa(n)
	for len(s) <= places {
		s = "0" + s
	}
	w, f := s[:len(s)-places], strings.TrimRight(s[len(s)-places:], "0")
	for len(f) < low {
		f += "0"
	}
	if f == "" {
		return sign + w
	}
	return sign + w + "." + f
}

// amount shows a cost with two places, or more when it is small. Half and more is rounded up.
func amount(n int64, cur string) string {
	keep := 2
	switch {
	case n == 0:
	case n < one/1000:
		keep = 6
	case n < one:
		keep = 4
	}
	step := int64(math.Pow10(costPlaces - keep))
	if n > 0 && n < step {
		return "under " + dec(step, costPlaces, keep) + " " + cur
	}
	return group(dec((n+step/2)/step*step, costPlaces, 2)) + " " + cur
}

func group(s string) string {
	w, f, ok := strings.Cut(s, ".")
	for i := len(w) - 3; i > 0 && w[i-1] != '-'; i -= 3 {
		w = w[:i] + "," + w[i:]
	}
	if ok {
		return w + "." + f
	}
	return w
}

// costOf returns the cost in the price currency and in the workspace currency.
func costOf(in, out, inPrice, outPrice, rate int64) (own, book int64) {
	b := func(n int64) *big.Int { return big.NewInt(n) }
	up := func(n *big.Int, by int64) int64 {
		q, r := new(big.Int).QuoRem(n, b(by), new(big.Int))
		if r.Sign() > 0 {
			q.Add(q, b(1))
		}
		if !q.IsInt64() || q.Int64() > math.MaxInt64/1000 {
			return math.MaxInt64 / 1000
		}
		return q.Int64()
	}
	pico := new(big.Int).Add(new(big.Int).Mul(b(in), b(inPrice)), new(big.Int).Mul(b(out), b(outPrice)))
	// the second amount is worked out from the exact value as well, so nothing is rounded twice
	return up(pico, 1000), up(new(big.Int).Mul(pico, b(rate)), 1_000_000_000)
}

// guess estimates the tokens of a text when the service reports nothing.
func guess(s string) int64 {
	ascii, other := 0, 0
	for _, r := range s {
		if r < utf8.RuneSelf {
			ascii++
		} else {
			other++
		}
	}
	return int64((ascii+3)/4 + other)
}

// most is the largest number of tokens a text can have: a token stands for at least one byte.
func most(s string) int64 { return int64(len(s)) }
