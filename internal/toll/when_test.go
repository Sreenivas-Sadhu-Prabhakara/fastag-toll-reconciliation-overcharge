package toll

import (
	"testing"
	"time"
)

func TestParseStampDayFirst(t *testing.T) {
	cases := map[string]string{
		"12-04-2026 14:05":       "2026-04-12 14:05",
		"12/04/2026 02:05:33 PM": "2026-04-12 14:05:33",
		"12-Apr-2026 14:05":      "2026-04-12 14:05",
		"12 Apr 2026 9:05 am":    "2026-04-12 09:05",
		"2026-04-12T14:05:00":    "2026-04-12 14:05",
		"2026-04-12 14:05:07":    "2026-04-12 14:05:07",
		"03/04/2026 10:00":       "2026-04-03 10:00", // day first: 3 April, not 4 March
		"12-OCT-2026 14:05":      "2026-10-12 14:05", // review: the T of OCT was read as an ISO separator
	}
	for in, want := range cases {
		got, noTime, err := ParseStamp(in)
		if err != nil || noTime || FormatStamp(got, false) != want {
			t.Errorf("ParseStamp(%q) = %s %v %v; want %s", in, FormatStamp(got, false), noTime, err, want)
		}
	}
	d, noTime, err := ParseStamp("12/04/2026")
	if err != nil || !noTime || FormatStamp(d, true) != "2026-04-12" {
		t.Errorf("date only: %v %v %v", d, noTime, err)
	}
	if _, _, err := ParseStamp("04/13/2026 10:00"); err == nil {
		t.Error("month 13 must be refused, not guessed")
	}
	if !monthFirst("04/13/2026 10:00") || monthFirst("13/04/2026") {
		t.Error("monthFirst detection")
	}
}

func TestParseLocal(t *testing.T) {
	got, err := ParseLocal("2026-04-12T14:05")
	if err != nil || !got.Equal(time.Date(2026, 4, 12, 14, 5, 0, 0, time.UTC)) {
		t.Errorf("%v %v", got, err)
	}
}

func TestKeysAndLookAlikes(t *testing.T) {
	if Key("MH 12-AB 1234") != Key("mh12ab1234") {
		t.Error("Key should fold spaces, case, punctuation")
	}
	if PlazaKey("KHERKI DAULA TOLL PLAZA") != PlazaKey("Toll Plaza - Kherki Daula") {
		t.Error("PlazaKey should drop the toll/plaza words")
	}
	if !lookAlike(Key("MH12AB1234"), Key("MH12AB1243")) {
		t.Error("transposed digits are a look-alike")
	}
	if !lookAlike(PlazaKey("Kherki Daula"), PlazaKey("Kherki Dhaula")) {
		t.Error("one letter apart is a look-alike")
	}
	if lookAlike(PlazaKey("Panipat"), PlazaKey("Karnal")) {
		t.Error("different plazas are not look-alikes")
	}
}
