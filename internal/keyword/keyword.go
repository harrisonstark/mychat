package keyword

import (
	"strings"
	"unicode"
)

// Hit reports whether text matches word.
// inside counts the keyword inside a longer word. fuzzy counts one edit,
// including a swapped pair. loose is true when the hit is only from fuzzy.
func Hit(text, word string, inside, fuzzy bool) (ok bool, loose bool) {
	if text == "" || word == "" {
		return false, false
	}
	cleaned := stripInvisible(text)
	needle := strings.ToLower(word)
	exact := false
	if inside {
		exact = strings.Contains(strings.ToLower(cleaned), needle)
	}
	var token []rune
	near := false
	flush := func() {
		if len(token) == 0 {
			return
		}
		got := strings.ToLower(string(token))
		token = token[:0]
		if !inside && got == needle {
			exact = true
		}
		if fuzzy && oneEdit(got, needle) {
			near = true
		}
	}
	for _, r := range cleaned {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			token = append(token, r)
			continue
		}
		flush()
	}
	flush()
	if !exact && !near {
		return false, false
	}
	return true, !exact
}

func stripInvisible(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\u200b' || r == '\u200c' || r == '\u200d' || r == '\ufeff' {
			return -1
		}
		return r
	}, s)
}

func oneEdit(a, b string) bool {
	if a == b {
		return true
	}
	ar, br := []rune(a), []rune(b)
	if arLen, brLen := len(ar), len(br); arLen-brLen > 1 || brLen-arLen > 1 {
		return false
	}
	return damerau(ar, br) <= 1
}

func damerau(a, b []rune) int {
	la, lb := len(a), len(b)
	prev2 := make([]int, lb+1)
	prev := make([]int, lb+1)
	cur := make([]int, lb+1)
	for j := 0; j <= lb; j++ {
		prev[j] = j
	}
	for i := 1; i <= la; i++ {
		cur[0] = i
		for j := 1; j <= lb; j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			best := prev[j] + 1
			if n := cur[j-1] + 1; n < best {
				best = n
			}
			if n := prev[j-1] + cost; n < best {
				best = n
			}
			if i > 1 && j > 1 && a[i-1] == b[j-2] && a[i-2] == b[j-1] {
				if n := prev2[j-2] + 1; n < best {
					best = n
				}
			}
			cur[j] = best
		}
		prev2, prev, cur = prev, cur, prev2
	}
	return prev[lb]
}
