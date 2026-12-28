package toll

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

// Times in this package are Indian wall-clock times held in a time.Time whose
// location is UTC. A statement prints "12-04-2026 14:05" with no zone, the toll
// was in India, and India has one zone, so nothing is converted anywhere: the
// UTC label only makes arithmetic and sorting exact.

var ist = time.FixedZone("IST", 5*3600+1800)

// Now is the current Indian wall-clock time, taken at the moment it is asked
// for, whatever zone the machine is set to.
func Now() time.Time {
	n := time.Now().In(ist)
	return time.Date(n.Year(), n.Month(), n.Day(), n.Hour(), n.Minute(), n.Second(), 0, time.UTC)
}

// FormatStamp is "2026-04-12 14:05", or the date alone when the time is not known.
func FormatStamp(t time.Time, noTime bool) string {
	if t.IsZero() {
		return ""
	}
	if noTime {
		return t.Format("2006-01-02")
	}
	if t.Second() != 0 {
		return t.Format("2006-01-02 15:04:05")
	}
	return t.Format("2006-01-02 15:04")
}

var dateLayouts = []string{
	"2006-01-02", "02-01-2006", "02/01/2006", "02.01.2006", "2-1-2006", "2/1/2006",
	"02-Jan-2006", "02-Jan-06", "2-Jan-2006", "02 Jan 2006", "2 Jan 2006", "02/Jan/2006", "Jan 2, 2006", "02-01-06", "02/01/06",
}

// isoT is the T of "2026-04-12T14:05" only, so the T in "12-OCT-2026" stays.
var isoT = regexp.MustCompile(`(\d)T(\d)`)

var timeLayouts = []string{"15:04:05", "15:04", "03:04:05 PM", "3:04:05 PM", "03:04 PM", "3:04 PM", "03:04:05PM", "3:04PM", "15:04:05.000"}

// ParseStamp reads a statement date, with or without a time: day first, as
// Indian statements print it. noTime reports a date with no time of day.
func ParseStamp(raw string) (t time.Time, noTime bool, err error) {
	s := strings.Join(strings.Fields(isoT.ReplaceAllString(strings.TrimSpace(raw), "$1 $2")), " ")
	s = strings.TrimSuffix(strings.TrimSuffix(s, " IST"), "Z")
	if s == "" {
		return time.Time{}, false, fmt.Errorf("no date")
	}
	up := strings.ToUpper(s)
	for _, dl := range dateLayouts {
		if d, err := time.Parse(dl, s); err == nil {
			return d, true, nil
		}
		for _, tl := range timeLayouts {
			if d, err := time.Parse(dl+" "+tl, up); err == nil {
				return d, false, nil
			}
			if d, err := time.Parse(dl+" "+tl, s); err == nil {
				return d, false, nil
			}
		}
	}
	return time.Time{}, false, fmt.Errorf("%q is not a date this tool can read (it reads day first: 12-04-2026 14:05)", raw)
}

// monthFirst reports whether raw reads as a month-first date such as
// 04/13/2026, which day-first reading refuses.
func monthFirst(raw string) bool {
	s := strings.Fields(strings.TrimSpace(raw))
	if len(s) == 0 {
		return false
	}
	for _, l := range []string{"01/02/2006", "1/2/2006", "01-02-2006", "1-2-2006", "01/02/06"} {
		if _, err := time.Parse(l, s[0]); err == nil {
			return true
		}
	}
	return false
}

// ParseDay reads a form date "2026-04-12".
func ParseDay(raw string) (time.Time, error) {
	d, err := time.Parse("2006-01-02", strings.TrimSpace(raw))
	if err != nil {
		return time.Time{}, fmt.Errorf("%q is not a date (YYYY-MM-DD)", raw)
	}
	return d, nil
}

// ParseLocal reads a form date-time "2026-04-12T14:05" (what a
// datetime-local input sends) or "2026-04-12 14:05".
func ParseLocal(raw string) (time.Time, error) {
	s := strings.Replace(strings.TrimSpace(raw), "T", " ", 1)
	for _, l := range []string{"2006-01-02 15:04", "2006-01-02 15:04:05"} {
		if t, err := time.Parse(l, s); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("%q is not a date and time (YYYY-MM-DD HH:MM)", raw)
}

func day(t time.Time) time.Time { return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC) }
