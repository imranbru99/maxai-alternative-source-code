package app

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// Bit is a part of a text that is the same in both answers, or not.
type Bit struct {
	Text string
	Same bool
}

// cutWords splits a text into words and the characters between them.
func cutWords(s string) []string {
	out, cur, kind := []string{}, []rune{}, 0
	for _, r := range s {
		k := 3
		if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) {
			k = 1
		} else if unicode.IsSpace(r) {
			k = 2
		}
		if len(cur) > 0 && (k != kind || k == 3) {
			out, cur = append(out, string(cur)), nil
		}
		cur, kind = append(cur, r), k
	}
	if len(cur) > 0 {
		out = append(out, string(cur))
	}
	return out
}

const cells = 12_000_000 // memory for one comparison

// compare marks what two answers have in common. Passages of fewer than three words in common count as different,
// because single words such as "the" say nothing, unless they are a whole line in both answers, such as a greeting.
func compare(a, b string) (left, right []Bit) {
	x, y := cutWords(a), cutWords(b)
	if len(x)*len(y) > cells { // very long answers are compared from the start as far as the memory goes
		n := 3400
		x, y = join(x, n), join(y, n)
	}
	n, m := len(x), len(y)
	w := m + 1
	t := make([]uint16, (n+1)*w)
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if x[i] == y[j] {
				t[i*w+j] = t[(i+1)*w+j+1] + 1
			} else {
				t[i*w+j] = max(t[(i+1)*w+j], t[i*w+j+1])
			}
		}
	}
	sx, sy := make([]bool, n), make([]bool, m)
	for i, j := 0, 0; i < n && j < m; {
		if x[i] == y[j] {
			i0, words := i, 0
			for i < n && j < m && x[i] == y[j] {
				if r := []rune(x[i])[0]; unicode.IsLetter(r) || unicode.IsDigit(r) {
					words++
				}
				i, j = i+1, j+1
			}
			if words > 2 || i0 == 0 && i == n && j == m {
				for k := range i - i0 {
					sx[i0+k], sy[j-1-k] = true, true
				}
				continue
			}
			for p := i0; p < i; { // whole lines
				q := p
				for q < i && !strings.Contains(x[q], "\n") {
					q++
				}
				if off := j - i; q > p && edge(x, p-1) && edge(x, q) && edge(y, p+off-1) && edge(y, q+off) {
					for k := p; k < q; k++ {
						sx[k], sy[k+off] = true, true
					}
				}
				p = q + 1
			}
		} else if t[(i+1)*w+j] >= t[i*w+j+1] {
			i++
		} else {
			j++
		}
	}
	return bits(x, sx), bits(y, sy)
}

// edge says whether a line ends at this place.
func edge(x []string, i int) bool { return i < 0 || i >= len(x) || strings.Contains(x[i], "\n") }

// join keeps the first n parts and puts the rest into one.
func join(x []string, n int) []string {
	if len(x) <= n {
		return x
	}
	return append(slices.Clone(x[:n]), strings.Join(x[n:], ""))
}

func bits(x []string, same []bool) []Bit {
	out := []Bit{}
	for i, s := range x {
		if k := len(out) - 1; k >= 0 && out[k].Same == same[i] {
			out[k].Text += s
		} else {
			out = append(out, Bit{s, same[i]})
		}
	}
	return out
}

var numberRe = regexp.MustCompile(`\d+(?:[.,:]\d+)*%?`)

// onlyNumbers lists the numbers that appear in one answer and not in the other.
func onlyNumbers(a, b string) (left, right []string) {
	x, y := numberRe.FindAllString(plain(a), -1), numberRe.FindAllString(plain(b), -1)
	only := func(p, q []string) []string {
		out := []string{}
		for _, n := range p {
			if !slices.Contains(q, n) && !slices.Contains(out, n) && len(out) < 40 {
				out = append(out, n)
			}
		}
		return out
	}
	return only(x, y), only(y, x)
}
