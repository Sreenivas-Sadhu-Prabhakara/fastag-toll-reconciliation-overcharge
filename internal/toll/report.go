package toll

import (
	"encoding/csv"
	"io"
	"sort"
	"strconv"
	"strings"
)

// DisputeNote is every open claim at one plaza, for one complaint to the
// issuer. Its layout is this tool's own working layout: no form is prescribed
// that the tool knows of.
type DisputeNote struct {
	Plaza    string   `json:"plaza"`
	Known    bool     `json:"known"`
	Rows     []Row    `json:"rows"`
	Total    Money    `json:"total"`
	Draft    bool     `json:"draft"`
	DraftWhy []string `json:"draftWhy"`
	ToRaise  int      `json:"toRaise"`
	Raised   int      `json:"raised"`
}

// Notes groups the open claims by plaza.
func Notes(a Analysis) []DisputeNote {
	by := map[string]*DisputeNote{}
	var order []string
	for _, r := range a.Rows {
		if r.Kind != KindToll || r.Net <= 0 || !r.Status.Open() {
			continue
		}
		name, known := r.PlazaName, true
		if name == "" {
			name, known = strings.TrimSpace(r.Plaza), false
			if name == "" {
				name = "(no plaza on the statement)"
			}
		}
		k := PlazaKey(name)
		n, ok := by[k]
		if !ok {
			n = &DisputeNote{Plaza: name, Known: known, DraftWhy: []string{}}
			by[k] = n
			order = append(order, k)
		}
		n.Rows = append(n.Rows, r)
		n.Total += r.Net
		if r.Status == StatusRaised {
			n.Raised++
		} else {
			n.ToRaise++
		}
		if r.Draft {
			n.Draft = true
			n.DraftWhy = appendOnce(n.DraftWhy, r.DraftW)
		}
	}
	sort.Slice(order, func(i, j int) bool { return by[order[i]].Plaza < by[order[j]].Plaza })
	out := []DisputeNote{}
	for _, k := range order {
		out = append(out, *by[k])
	}
	return out
}

// CostLine is toll spent by one truck in one month, or on one trip.
type CostLine struct {
	Month     string `json:"month,omitempty"`
	Vehicle   string `json:"vehicle"`
	Matched   bool   `json:"matched"`
	Trip      string `json:"trip,omitempty"`
	TripSpan  string `json:"tripSpan,omitempty"`
	Tolls     int    `json:"tolls"`
	Charged   Money  `json:"charged"`
	Refunded  Money  `json:"refunded"`
	Net       Money  `json:"net"`
	Disputed  Money  `json:"disputed"` // still being claimed back: not yet money in hand
	OtherDebt Money  `json:"other"`    // deductions that are not toll
}

// Cost is toll cost per truck per month and per trip.
type Cost struct {
	ByTruck  []CostLine `json:"byTruck"`
	ByTrip   []CostLine `json:"byTrip"`
	Credits  []CostLine `json:"unmatchedCredits"` // refunds tied to no deduction, by month
	Total    CostLine   `json:"total"`
	Recharge Money      `json:"recharged"`
}

// Costs adds up toll per truck per month and per trip. A refund counts
// against the deduction it gives back (its truck, month and trip), so a trip's
// cost does not depend on when the bank got round to refunding. A line not tied
// to a truck is kept, under what the statement printed, never dropped.
func Costs(b *Book, a Analysis) Cost {
	truck := map[string]*CostLine{}
	trip := map[string]*CostLine{}
	credits := map[string]*CostLine{}
	var out Cost
	spans := map[string]string{}
	for _, t := range b.Trips {
		spans[t.ID] = FormatStamp(t.From, false) + " to " + FormatStamp(t.To, false)
	}
	label := func(r Row) (string, bool) {
		if r.VehicleReg != "" {
			return r.VehicleReg, true
		}
		p := strings.TrimSpace(r.Vehicle + " " + r.Tag)
		if p == "" {
			p = "no truck on the statement"
		}
		return "Not matched: " + p, false
	}
	add := func(m map[string]*CostLine, key string, seed CostLine, r Row) {
		l, ok := m[key]
		if !ok {
			l = &seed
			m[key] = l
		}
		if r.Kind == KindOther {
			l.OtherDebt += r.Amount
			return
		}
		l.Tolls++
		l.Charged += r.Amount
		l.Refunded += r.Reversed
		l.Net += r.Amount - r.Reversed
		if r.Status.Open() {
			l.Disputed += r.Net
		}
	}
	for _, r := range a.Rows {
		month := r.At.Format("2006-01")
		switch r.Kind {
		case KindRecharge:
			out.Recharge += r.Amount
			continue
		case KindReversal:
			if r.ReversalOf == "" {
				l, ok := credits[month]
				if !ok {
					l = &CostLine{Month: month, Vehicle: "refunds matched to no deduction"}
					credits[month] = l
				}
				l.Refunded += r.Amount
			}
			continue
		case KindCredit:
			continue
		}
		name, matched := label(r)
		add(truck, month+"|"+name, CostLine{Month: month, Vehicle: name, Matched: matched}, r)
		if r.Kind == KindToll {
			tk, tl := r.TripID, r.TripID
			if tk == "" {
				tk, tl = "?"+name, ""
			}
			add(trip, tk, CostLine{Vehicle: name, Matched: matched, Trip: tl, TripSpan: spans[r.TripID]}, r)
			out.Total.Tolls++
			out.Total.Charged += r.Amount
			out.Total.Refunded += r.Reversed
			out.Total.Net += r.Amount - r.Reversed
			if r.Status.Open() {
				out.Total.Disputed += r.Net
			}
		} else {
			out.Total.OtherDebt += r.Amount
		}
	}
	flat := func(m map[string]*CostLine) []CostLine {
		res := []CostLine{}
		for _, l := range m {
			res = append(res, *l)
		}
		sort.Slice(res, func(i, j int) bool {
			x, y := res[i], res[j]
			if x.Month != y.Month {
				return x.Month < y.Month
			}
			if x.Matched != y.Matched {
				return x.Matched
			}
			if x.Vehicle != y.Vehicle {
				return x.Vehicle < y.Vehicle
			}
			return x.Trip < y.Trip
		})
		return res
	}
	out.ByTruck, out.ByTrip, out.Credits = flat(truck), flat(trip), flat(credits)
	return out
}

// WriteRowsCSV writes every analysed line with its findings.
func WriteRowsCSV(w io.Writer, a Analysis) error {
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"when", "kind", "direction", "amount_rupees", "vehicle_printed", "tag_printed", "truck", "trip", "plaza_printed", "plaza", "reference", "verdict", "fee_on_file_rupees", "fee_checked", "claim_rupees", "refunded_rupees", "still_owed_rupees", "status", "findings", "source"})
	for _, r := range a.Rows {
		var findings []string
		for _, f := range r.Flags {
			findings = append(findings, f.Level+": "+f.Text)
		}
		fee := ""
		if r.HasExpected {
			fee = r.Expected.Plain()
		}
		_ = cw.Write([]string{r.When, string(r.Kind), string(r.Dir), r.Amount.Plain(), r.Vehicle, r.Tag, r.VehicleReg, r.TripID, r.Plaza, r.PlazaName, r.Ref, string(r.Verdict), fee, yesNo(r.FeeVerified), r.Claim.Plain(), r.Reversed.Plain(), r.Net.Plain(), string(r.Status), strings.Join(findings, " | "), r.Source})
	}
	cw.Flush()
	return cw.Error()
}

// WriteCostCSV writes toll cost per truck per month, then per trip.
func WriteCostCSV(w io.Writer, c Cost) error {
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"view", "month", "truck", "trip", "tolls", "charged_rupees", "refunded_rupees", "net_rupees", "still_disputed_rupees", "other_charges_rupees"})
	for _, l := range c.ByTruck {
		_ = cw.Write([]string{"truck-month", l.Month, l.Vehicle, "", itoa(l.Tolls), l.Charged.Plain(), l.Refunded.Plain(), l.Net.Plain(), l.Disputed.Plain(), l.OtherDebt.Plain()})
	}
	for _, l := range c.ByTrip {
		trip := l.Trip
		if trip == "" {
			trip = "(on no trip)"
		}
		_ = cw.Write([]string{"trip", "", l.Vehicle, trip, itoa(l.Tolls), l.Charged.Plain(), l.Refunded.Plain(), l.Net.Plain(), l.Disputed.Plain(), ""})
	}
	for _, l := range c.Credits {
		_ = cw.Write([]string{"unmatched-refund", l.Month, "", "", "", "", l.Refunded.Plain(), "", "", ""})
	}
	cw.Flush()
	return cw.Error()
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

func itoa(n int) string { return strconv.Itoa(n) }
