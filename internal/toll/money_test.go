package toll

import "testing"

func TestParseAmountGrouping(t *testing.T) {
	good := map[string]Money{
		"1,00,000":     10000000,
		"100,000":      10000000,
		"1,23,456.78":  12345678,
		"1,234,567.5":  123456750,
		"12,345":       1234500,
		"₹ 335.00":     33500,
		"Rs. 1,045":    104500,
		"INR 90":       9000,
		".5":           50,
		"0":            0,
		"(240.00)":     24000,
		"240.00 Dr":    24000,
		"240.00 CR.":   24000,
		"-240":         24000,
		"240-":         24000,
		"10,00,00,000": 10000000000,
	}
	for in, want := range good {
		got, err := parseAmount(in)
		if err != nil || got.value != want {
			t.Errorf("parseAmount(%q) = %v, %v; want %v", in, got.value, err, want)
		}
	}
	for _, in := range []string{"1,5", "80,50", "1,00,00", "12,3456", "1,2345,678", "1,000,00", "335,50", "1.234,56", "12.345", "abc", "3.", "1,,000", ",500"} {
		if got, err := parseAmount(in); err == nil {
			t.Errorf("parseAmount(%q) = %v; want refusal", in, got.value)
		}
	}
}

func TestParseAmountSignsAndMarkers(t *testing.T) {
	c, _ := parseAmount("(240.00)")
	if !c.negative {
		t.Error("brackets should read as negative")
	}
	c, _ = parseAmount("240.00 Dr")
	if c.marker != "DR" {
		t.Errorf("marker = %q", c.marker)
	}
	c, _ = parseAmount("--")
	if !c.empty {
		t.Error("-- should be empty")
	}
}

func TestParseRupeesRefusesNegative(t *testing.T) {
	if _, err := ParseRupees("-50"); err == nil {
		t.Error("a negative fee must be refused")
	}
	if v, err := ParseRupees("1,045.50"); err != nil || v != 104550 {
		t.Errorf("got %v %v", v, err)
	}
}

func TestMoneyFormatAndPercent(t *testing.T) {
	if s := Money(12345678).String(); s != "₹1,23,456.78" {
		t.Errorf("String = %s", s)
	}
	if s := Money(-5).String(); s != "-₹0.05" {
		t.Errorf("String = %s", s)
	}
	if s := Money(33500).Plain(); s != "335.00" {
		t.Errorf("Plain = %s", s)
	}
	// 1.25 x ₹135 = ₹168.75 exactly; 1.25 x 0.03 = 0.0375 rounds half-up to 0.04
	if v := Money(13500).Percent(125); v != 16875 {
		t.Errorf("1.25x = %v", v)
	}
	if v := Money(3).Percent(125); v != 4 {
		t.Errorf("rounding = %v", v)
	}
	if v := Money(33500).Percent(200); v != 67000 {
		t.Errorf("2x = %v", v)
	}
}
