package toll

import (
	"strings"
	"unicode"
)

// Key folds a name for matching: case, spaces and punctuation removed, so
// "MH 12-AB 1234" and "mh12ab1234" are one truck.
func Key(s string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// plazaNoise are words statements add around a plaza name in no fixed order:
// "KHERKI DAULA TOLL PLAZA", "Toll Plaza - Kherki Daula", "TP Kherki Daula".
var plazaNoise = map[string]bool{"TOLL": true, "PLAZA": true, "TP": true, "FEE": true, "TOLLPLAZA": true, "NH": false}

// PlazaKey folds a plaza name: Key, after dropping the words statements wrap
// around it.
func PlazaKey(s string) string {
	words := strings.FieldsFunc(strings.ToUpper(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	var kept []string
	for _, w := range words {
		if !plazaNoise[w] {
			kept = append(kept, w)
		}
	}
	return strings.Join(kept, "")
}

// lookAlike is true when two folded names differ by one or two letters, the
// typing slip that silently makes two plazas or two trucks out of one.
func lookAlike(a, b string) bool {
	if a == b || a == "" || b == "" {
		return false
	}
	if len(a) >= 4 && len(b) >= 4 && (strings.Contains(a, b) || strings.Contains(b, a)) {
		return true
	}
	limit := 2
	if len(a) < 6 || len(b) < 6 {
		limit = 1
	}
	return editDistance(a, b) <= limit
}

func editDistance(a, b string) int {
	// optimal string alignment: a swap of two neighbouring letters counts as one slip
	ra, rb := []rune(a), []rune(b)
	d := make([][]int, len(ra)+1)
	for i := range d {
		d[i] = make([]int, len(rb)+1)
		d[i][0] = i
	}
	for j := range d[0] {
		d[0][j] = j
	}
	for i := 1; i <= len(ra); i++ {
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			d[i][j] = min(d[i-1][j]+1, d[i][j-1]+1, d[i-1][j-1]+cost)
			if i > 1 && j > 1 && ra[i-1] == rb[j-2] && ra[i-2] == rb[j-1] {
				d[i][j] = min(d[i][j], d[i-2][j-2]+1)
			}
		}
	}
	return d[len(ra)][len(rb)]
}
