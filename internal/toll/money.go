// Package toll is the pure logic of the FASTag toll reconciler: it reads an
// issuer or bank statement, ties each deduction to a truck and a trip, judges
// it against the plaza fees the owner has entered, finds double deductions and
// refunds, and assembles plaza-wise dispute notes and toll cost per truck.
//
// It does no I/O beyond the readers and writers it is handed.
package toll

import (
	"fmt"
	"strings"
)

// Money is an amount in paise. Statement amounts are read digit by digit into
// this and never pass through a binary float.
type Money int64

// String renders rupees with Indian digit grouping: "₹1,23,456.78".
func (m Money) String() string {
	sign := ""
	v := int64(m)
	if v < 0 {
		sign, v = "-", -v
	}
	return fmt.Sprintf("%s₹%s.%02d", sign, groupIndian(v/100), v%100)
}

// Plain renders "-1234.50": no symbol, no grouping, for CSV files.
func (m Money) Plain() string {
	sign := ""
	v := int64(m)
	if v < 0 {
		sign, v = "-", -v
	}
	return fmt.Sprintf("%s%d.%02d", sign, v/100, v%100)
}

func groupIndian(n int64) string {
	s := fmt.Sprint(n)
	if len(s) <= 3 {
		return s
	}
	head, tail := s[:len(s)-3], s[len(s)-3:]
	var parts []string
	for len(head) > 2 {
		parts = append([]string{head[len(head)-2:]}, parts...)
		head = head[:len(head)-2]
	}
	parts = append([]string{head}, parts...)
	return strings.Join(parts, ",") + "," + tail
}

// Percent scales an amount by pct/100, rounding half away from zero to the
// paisa. 125 gives 1.25 times; 200 gives twice.
func (m Money) Percent(pct int64) Money {
	p := int64(m) * pct
	if p >= 0 {
		return Money((p + 50) / 100)
	}
	return Money((p - 50) / 100)
}

// amountCell is what one amount cell of a statement says.
type amountCell struct {
	value    Money // zero or positive
	negative bool  // written with a minus sign or in brackets
	marker   string
	empty    bool
}

var currencyWords = []string{"RS.", "RS", "INR", "₹"}

// parseAmount reads one statement amount: "1,23,456.78", "₹ 500", "(500.00)",
// "500.00 Dr", "-500". A comma is accepted only as a well-formed thousands
// separator in Indian (1,00,000) or international (100,000) grouping; "1,5",
// "80,50" and "1,00,00" are refused, never read as 15, 8050 or 10000. More than
// two decimals is refused rather than rounded.
func parseAmount(raw string) (amountCell, error) {
	s := strings.ToUpper(strings.TrimSpace(raw))
	if s == "" || s == "-" || s == "--" || s == "NIL" || s == "NA" || s == "N/A" {
		return amountCell{empty: true}, nil
	}
	var cell amountCell
	if strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")") {
		cell.negative = true
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	for _, marker := range []string{"DR", "CR"} {
		switch {
		case strings.HasSuffix(s, marker+"."):
			cell.marker, s = marker, strings.TrimSuffix(s, marker+".")
		case strings.HasSuffix(s, marker):
			cell.marker, s = marker, strings.TrimSuffix(s, marker)
		}
	}
	s = strings.TrimSpace(s)
	for _, word := range currencyWords {
		s = strings.TrimSpace(strings.TrimPrefix(s, word))
	}
	switch {
	case strings.HasPrefix(s, "-"):
		cell.negative, s = true, s[1:]
	case strings.HasSuffix(s, "-"):
		cell.negative, s = true, s[:len(s)-1]
	case strings.HasPrefix(s, "+"):
		s = s[1:]
	}
	s = strings.TrimSpace(s)
	v, err := parseRupees(s)
	if err != nil {
		return amountCell{}, fmt.Errorf("%q: %v", strings.TrimSpace(raw), err)
	}
	cell.value = v
	return cell, nil
}

// ParseRupees reads a rupee amount typed into a form, with the same comma rule
// as a statement cell. It refuses a negative amount.
func ParseRupees(raw string) (Money, error) {
	s := strings.TrimSpace(raw)
	for _, word := range currencyWords {
		s = strings.TrimSpace(strings.TrimPrefix(strings.ToUpper(s), word))
	}
	if strings.HasPrefix(s, "-") {
		return 0, fmt.Errorf("%q is negative: type the amount without a minus sign", raw)
	}
	v, err := parseRupees(s)
	if err != nil {
		return 0, fmt.Errorf("%q: %v", strings.TrimSpace(raw), err)
	}
	return v, nil
}

func parseRupees(s string) (Money, error) {
	if s == "" {
		return 0, fmt.Errorf("no amount")
	}
	whole, frac, hasDot := strings.Cut(s, ".")
	if strings.Contains(frac, ",") || strings.Contains(frac, ".") {
		return 0, fmt.Errorf("is not an amount: a comma or second point after the decimal point")
	}
	if hasDot && frac == "" {
		return 0, fmt.Errorf("is not an amount: nothing after the decimal point")
	}
	if len(frac) > 2 {
		return 0, fmt.Errorf("has more than two decimals: paise are two digits")
	}
	if strings.Contains(whole, ",") {
		if !wellGrouped(whole) {
			return 0, fmt.Errorf("has a comma that is not a thousands separator (use 1,00,000 or 100,000, and a point for paise)")
		}
		whole = strings.ReplaceAll(whole, ",", "")
	}
	if whole == "" {
		whole = "0"
	}
	if len(whole) > 13 {
		return 0, fmt.Errorf("is too large to be an amount")
	}
	var v int64
	for _, r := range whole + (frac + "00")[:2] {
		if r < '0' || r > '9' {
			return 0, fmt.Errorf("is not an amount")
		}
		v = v*10 + int64(r-'0')
	}
	return Money(v), nil
}

// wellGrouped accepts 1,234 · 12,34,567 (Indian) · 1,234,567 (international).
func wellGrouped(s string) bool {
	groups := strings.Split(s, ",")
	first, rest := groups[0], groups[1:]
	if len(first) < 1 || len(first) > 3 || rest[len(rest)-1] == "" || len(rest[len(rest)-1]) != 3 {
		return false
	}
	middle := rest[:len(rest)-1]
	intl, indian := len(first) <= 3, len(first) <= 2
	for _, g := range middle {
		intl = intl && len(g) == 3
		indian = indian && len(g) == 2
	}
	if len(middle) == 0 {
		return true // 1,234 / 12,345 / 123,456: the same value under both
	}
	return intl || indian
}
