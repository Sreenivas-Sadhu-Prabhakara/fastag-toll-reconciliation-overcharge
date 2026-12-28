package toll

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// Notice is a toll e-notice for an unpaid fee, as the owner received it.
type Notice struct {
	ID       int          `json:"id"`
	Vehicle  string       `json:"vehicle"`
	Plaza    string       `json:"plaza"`
	Passed   time.Time    `json:"passed"`   // date and time of passage, as the notice gives it
	Issued   time.Time    `json:"issued"`   // when the notice was issued: every clock runs from here
	Fee      Money        `json:"fee"`      // the applicable user fee the notice states
	Demanded Money        `json:"demanded"` // the amount the notice asks for
	Ref      string       `json:"ref,omitempty"`
	Steps    []NoticeStep `json:"steps"`
	Recorded time.Time    `json:"recorded"`
}

// NoticeStep is something the owner did about a notice: paid it, filed a
// representation, heard the decision, or withdrew an entry made by mistake.
// Steps are only appended.
type NoticeStep struct {
	Kind     string    `json:"kind"` // paid, represented, decided, withdrawn
	At       time.Time `json:"at"`
	Amount   Money     `json:"amount,omitempty"`
	Outcome  string    `json:"outcome,omitempty"` // for decided: upheld (nothing to pay) or refused
	Ref      string    `json:"ref,omitempty"`
	Note     string    `json:"note,omitempty"`
	Recorded time.Time `json:"recorded"`
}

// Clock is a notice with its deadlines worked out as of now.
type Clock struct {
	Notice
	PlainUntil     string `json:"plainUntil"`
	RepresentUntil string `json:"representUntil"`
	VahanAfter     string `json:"vahanAfter"`
	DecideBy       string `json:"decideBy,omitempty"`
	Stage          string `json:"stage"` // plain-fee, double-fee, vahan, represented, lapsed, paid, closed, withdrawn
	DueNow         Money  `json:"dueNow"`
	HoursLeft      int    `json:"hoursLeft"` // to the next deadline; -1 when none is running
	Alerts         []Flag `json:"alerts"`
}

// AddNotice records a new e-notice.
func (b *Book) AddNotice(n Notice, now time.Time) (Notice, error) {
	n.Vehicle, n.Plaza, n.Ref = strings.TrimSpace(n.Vehicle), strings.TrimSpace(n.Plaza), strings.TrimSpace(n.Ref)
	switch {
	case Key(n.Vehicle) == "":
		return Notice{}, errors.New("which truck is the notice for?")
	case n.Issued.IsZero():
		return Notice{}, errors.New("type when the notice was issued: the 72-hour and 15-day clocks run from then")
	case n.Issued.After(now):
		return Notice{}, errors.New("the issue time is in the future")
	case !n.Passed.IsZero() && n.Passed.After(n.Issued):
		return Notice{}, errors.New("the passage is after the notice was issued")
	case n.Fee <= 0:
		return Notice{}, errors.New("type the applicable fee the notice states")
	}
	n.ID = len(b.Notices) + 1
	n.Steps, n.Recorded = []NoticeStep{}, now
	b.Notices = append(b.Notices, n)
	return n, nil
}

// AddNoticeStep appends one step to a notice.
func (b *Book) AddNoticeStep(id int, s NoticeStep, now time.Time) error {
	if id < 1 || id > len(b.Notices) {
		return errors.New("no such notice")
	}
	n := &b.Notices[id-1]
	c := ClockOf(*n, b.Settings, now)
	if c.Stage == "paid" || c.Stage == "withdrawn" || c.Stage == "closed" {
		return fmt.Errorf("this notice is %s already", c.Stage)
	}
	if s.At.IsZero() || s.At.After(now) {
		return errors.New("say when it happened (not in the future)")
	}
	if s.At.Before(n.Issued) {
		return errors.New("that is before the notice was issued")
	}
	switch s.Kind {
	case "paid":
		if s.Amount <= 0 {
			return errors.New("type the amount paid")
		}
	case "represented":
		for _, x := range n.Steps {
			if x.Kind == "represented" {
				return errors.New("a representation is already recorded")
			}
		}
	case "decided":
		if c.DecideBy == "" {
			return errors.New("record the representation first")
		}
		if s.Outcome != "upheld" && s.Outcome != "refused" {
			return errors.New("say whether the representation was upheld or refused")
		}
	case "withdrawn":
		if strings.TrimSpace(s.Note) == "" {
			return errors.New("say why this entry is withdrawn")
		}
	default:
		return fmt.Errorf("%q is not a step on a notice", s.Kind)
	}
	s.Recorded = now
	n.Steps = append(n.Steps, s)
	return nil
}

// ClockOf works out where a notice stands at now: what is due, by when, and
// what happens next. Rule 14 of the 2026 amendment, as the NHAI press release
// of 18 March 2026 describes it: twice the fee, only the fee if paid within 72
// hours of issue; a representation within 72 hours, to be disposed of within
// five days or the claim lapses; unpaid beyond 15 days with no representation
// pending, recorded in VAHAN.
func ClockOf(n Notice, s Settings, now time.Time) Clock {
	plain := n.Issued.Add(ENoticePlainFeeHours * time.Hour)
	represent := n.Issued.Add(ENoticeRepresentHours * time.Hour)
	vahan := n.Issued.Add(ENoticeVahanAfterDays * 24 * time.Hour)
	double := n.Fee.Percent(s.ENoticePercent)
	c := Clock{Notice: n, PlainUntil: FormatStamp(plain, false), RepresentUntil: FormatStamp(represent, false),
		VahanAfter: FormatStamp(vahan, false), HoursLeft: -1, Alerts: []Flag{}}
	alert := func(level, format string, args ...any) {
		c.Alerts = append(c.Alerts, Flag{Level: level, Text: fmt.Sprintf(format, args...)})
	}
	if n.Demanded > 0 && n.Demanded != double && n.Demanded != n.Fee {
		alert("check", "The notice asks for %s; %d%% of the fee it states (%s) is %s. Check the fee you typed, or question the notice", n.Demanded, s.ENoticePercent, n.Fee, double)
	}
	var paid, represented, decided, withdrawn *NoticeStep
	var paidTotal Money
	for i := range n.Steps {
		st := &n.Steps[i]
		switch st.Kind {
		case "paid":
			paid = st
			paidTotal += st.Amount
		case "represented":
			represented = st
		case "decided":
			decided = st
		case "withdrawn":
			withdrawn = st
		}
	}
	hours := func(until time.Time) int { return int(until.Sub(now).Hours()) }
	owe := func(m Money) Money { return max(0, m-paidTotal) } // what is left after every payment recorded
	paidDue := n.Fee
	if paid != nil && paid.At.After(plain) {
		paidDue = double
	}
	switch {
	case withdrawn != nil:
		c.Stage = "withdrawn"
		alert("info", "Withdrawn: %s", withdrawn.Note)
		return c
	case paid != nil && paidTotal >= paidDue:
		c.Stage = "paid"
		alert("info", "Paid %s by %s; due at that time was %s", paidTotal, FormatStamp(paid.At, false), paidDue)
		if paidTotal > paidDue {
			alert("check", "Paid %s more than was due at that time", paidTotal-paidDue)
		}
		return c
	case decided != nil && decided.Outcome == "upheld":
		c.Stage = "closed"
		alert("info", "Representation upheld on %s: nothing to pay", FormatStamp(decided.At, false))
		return c
	}
	if paid != nil {
		// A short payment does not clear the notice: the rest still runs to VAHAN.
		alert("check", "Paid %s by %s, but %s was due then: %s is still unpaid and the notice stays open", paidTotal, FormatStamp(paid.At, false), paidDue, paidDue-paidTotal)
	}
	if represented != nil && decided == nil {
		by := represented.At.Add(ENoticeDisposeDays * 24 * time.Hour)
		c.DecideBy = FormatStamp(by, false)
		if represented.At.After(represent) {
			alert("check", "The representation was filed %s, after the 72-hour window closed at %s", FormatStamp(represented.At, false), c.RepresentUntil)
		}
		if now.After(by) {
			c.Stage = "lapsed"
			alert("info", "No decision within five days of your representation (counted by this tool from the day you filed it): the press release says the claim then lapses. Keep the portal receipt")
			return c
		}
		c.Stage, c.HoursLeft = "represented", hours(by)
		c.DueNow = 0
		alert("info", "Representation pending: to be disposed of by %s. While it is pending the notice is not recorded in VAHAN", c.DecideBy)
		return c
	}
	if represented != nil && decided != nil {
		by := represented.At.Add(ENoticeDisposeDays * 24 * time.Hour)
		c.DecideBy = FormatStamp(by, false)
		alert("info", "Representation refused on %s", FormatStamp(decided.At, false))
	}
	switch {
	case !now.After(plain):
		c.Stage, c.DueNow, c.HoursLeft = "plain-fee", owe(n.Fee), hours(plain)
		alert("claim", "Pay %s (the plain fee) by %s — %d hours left — or file a representation by then. After that %s is due", owe(n.Fee), c.PlainUntil, c.HoursLeft, owe(double))
	case !now.After(vahan):
		c.Stage, c.DueNow, c.HoursLeft = "double-fee", owe(double), hours(vahan)
		alert("claim", "72 hours have passed: %s is now due. Unpaid beyond %s it is recorded in VAHAN", owe(double), c.VahanAfter)
	default:
		c.Stage, c.DueNow = "vahan", owe(double)
		alert("claim", "Unpaid beyond 15 days: recorded in VAHAN. Unpaid toll now blocks a national permit, fitness renewal and the no-objection certificate (CMV (Second Amendment) Rules 2026, from press reports)")
	}
	return c
}

// Clocks works every notice out, and cross-checks each against the
// statement: a toll already deducted for the same truck at the same plaza
// around the time of passage means the notice may be for a fee already paid.
func Clocks(b *Book, a Analysis, now time.Time) []Clock {
	out := []Clock{}
	for _, n := range b.Notices {
		c := ClockOf(n, b.Settings, now)
		if !n.Passed.IsZero() {
			for _, r := range a.Rows {
				if r.Kind != KindToll || r.Status == StatusDismissed {
					continue
				}
				veh := Key(n.Vehicle) == Key(r.Vehicle) || Key(n.Vehicle) == Key(r.Tag) || Key(n.Vehicle) == r.VehicleID
				pl := PlazaKey(n.Plaza) != "" && (PlazaKey(n.Plaza) == PlazaKey(r.Plaza) || PlazaKey(n.Plaza) == PlazaKey(r.PlazaName))
				gap := r.At.Sub(n.Passed)
				near := gap <= 2*time.Hour && gap >= -2*time.Hour
				if r.NoTime {
					near = day(r.At).Equal(day(n.Passed))
				}
				if veh && pl && near {
					c.Alerts = append(c.Alerts, Flag{Code: "already-deducted", Level: "check",
						Text: fmt.Sprintf("Your statement shows %s deducted for this truck at this plaza on %s: the notice may be for a toll already paid. File a representation within 72 hours of issue with that statement line", r.Amount, r.When)})
				}
			}
		}
		out = append(out, c)
	}
	return out
}
