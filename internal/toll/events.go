package toll

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// Status is where the owner has taken a line.
type Status string

const (
	StatusOpen      Status = "open"      // found, nothing done yet
	StatusDismissed Status = "dismissed" // the owner says the charge is right
	StatusNotOurs   Status = "not-ours"  // the owner says the truck was not there
	StatusRaised    Status = "raised"    // the owner says they raised it with the issuer
	StatusRefunded  Status = "refunded"  // the owner says the issuer refunded it
	StatusRejected  Status = "rejected"  // the owner says the issuer refused it
)

// Open is true while the money is still being chased.
func (s Status) Open() bool { return s == StatusOpen || s == StatusNotOurs || s == StatusRaised }

// Event is one step the owner took on one line. Events are only ever
// appended: the history of what was raised, when and under which complaint
// number stays readable, and the status is the last event.
type Event struct {
	Seq      int       `json:"seq"`
	Txn      string    `json:"txn"`
	Kind     string    `json:"kind"` // dismiss, not-ours, raised, refunded, rejected, reopen
	On       time.Time `json:"on"`   // the day the owner says it happened
	Ref      string    `json:"ref,omitempty"`
	Note     string    `json:"note,omitempty"`
	Recorded time.Time `json:"recorded"` // when it was typed in
	// What the claim was when it was raised, so a fee corrected later cannot
	// silently change what was asked for.
	Claimed  Money  `json:"claimed,omitempty"`
	Expected Money  `json:"expected,omitempty"`
	Reason   string `json:"reason,omitempty"`
}

var eventStatus = map[string]Status{
	"dismiss": StatusDismissed, "not-ours": StatusNotOurs, "raised": StatusRaised,
	"refunded": StatusRefunded, "rejected": StatusRejected, "reopen": StatusOpen,
}

// allowed is which status each step may follow.
var allowed = map[string][]Status{
	"dismiss":  {StatusOpen, StatusNotOurs},
	"not-ours": {StatusOpen},
	"raised":   {StatusOpen, StatusNotOurs},
	"refunded": {StatusRaised},
	"rejected": {StatusRaised},
	"reopen":   {StatusDismissed, StatusRejected, StatusNotOurs},
}

func applyEvents(rows []Row, byKey map[string]int, events []Event) {
	for i := range rows {
		rows[i].Status = StatusOpen
	}
	for _, e := range events {
		i, ok := byKey[e.Txn]
		if !ok {
			continue
		}
		r := &rows[i]
		r.Status = eventStatus[e.Kind]
		on := e.On.Format("2 Jan 2006")
		switch e.Kind {
		case "raised":
			r.RaisedRef = e.Ref
			r.StatusNote = fmt.Sprintf("Raised on %s, complaint %s, for %s", on, orDash(e.Ref), e.Claimed)
		case "dismiss":
			r.StatusNote = "Set aside on " + on + ": " + e.Note
		case "not-ours":
			r.StatusNote = "Marked on " + on + " as a truck that was not there: " + e.Note
		case "refunded":
			r.StatusNote = "Marked refunded on " + on + " (your word: check the credit appears on a statement)"
		case "rejected":
			r.StatusNote = "Issuer refused on " + on + ": " + e.Note
		case "reopen":
			r.StatusNote, r.RaisedRef = "Reopened on "+on, ""
		}
	}
}

func orDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "—"
	}
	return s
}

// AddEvent records one step on one line, after checking it makes sense now.
// It is judged against a fresh analysis, so a draft claim (a fee not yet
// checked) cannot be raised and a line cannot be refunded before it is raised.
func (b *Book) AddEvent(e Event, now time.Time) (Event, error) {
	_, ok := eventStatus[e.Kind]
	if !ok {
		return Event{}, fmt.Errorf("%q is not a step this tool records", e.Kind)
	}
	a := Analyse(b, now)
	var row *Row
	for i := range a.Rows {
		if a.Rows[i].Key == e.Txn {
			row = &a.Rows[i]
		}
	}
	if row == nil {
		return Event{}, errors.New("no such statement line")
	}
	if row.Kind != KindToll {
		return Event{}, errors.New("only a toll deduction can be disputed")
	}
	if e.On.IsZero() {
		return Event{}, errors.New("say on which day this happened")
	}
	if day(e.On).After(day(now)) {
		return Event{}, fmt.Errorf("%s is in the future", e.On.Format("2 Jan 2006"))
	}
	if day(e.On).Before(day(row.At)) {
		return Event{}, fmt.Errorf("%s is before the deduction itself (%s)", e.On.Format("2 Jan 2006"), row.When)
	}
	e.Ref, e.Note = strings.TrimSpace(e.Ref), strings.TrimSpace(e.Note)
	okFrom := false
	for _, s := range allowed[e.Kind] {
		okFrom = okFrom || s == row.Status
	}
	if !okFrom {
		return Event{}, fmt.Errorf("this line is %s: it cannot be marked %s now", row.Status, e.Kind)
	}
	switch e.Kind {
	case "dismiss", "not-ours", "rejected":
		if e.Note == "" {
			return Event{}, errors.New("write a short reason: it is the only record of why")
		}
	case "raised":
		if row.Net <= 0 {
			return Event{}, errors.New("nothing is owed back on this line")
		}
		if row.Draft {
			return Event{}, fmt.Errorf("this claim is a draft: %s. Check the fee and mark it checked on the Plazas tab first", row.DraftW)
		}
		if e.Ref == "" {
			return Event{}, errors.New("type the complaint or ticket number the issuer gave you")
		}
		e.Claimed, e.Expected, e.Reason = row.Net, row.Expected, row.Reason
	}
	e.Seq = len(b.Events) + 1
	e.Recorded = now
	e.On = day(e.On)
	b.Events = append(b.Events, e)
	return e, nil
}
