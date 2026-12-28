package toll

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// Kind is what a statement line is, worked out from its direction, plaza and
// description.
type Kind string

const (
	KindToll     Kind = "toll"     // a deduction at a plaza
	KindOther    Kind = "other"    // a deduction that is not a toll: tag fee, parking, …
	KindReversal Kind = "reversal" // money back for a deduction
	KindRecharge Kind = "recharge" // money put on the tag
	KindCredit   Kind = "credit"   // money in that is neither: cashback, …
)

func kindOf(t Txn) Kind {
	text := Key(t.Narration)
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(text, w) {
				return true
			}
		}
		return false
	}
	if t.Dir == Debit {
		if PlazaKey(t.Plaza) != "" || has("TOLL") {
			return KindToll
		}
		return KindOther
	}
	switch {
	case has("REVERS", "REFUND", "CHARGEBACK", "DISPUTE"):
		return KindReversal
	case has("RECHARGE", "TOPUP", "LOADMONEY", "ADDMONEY", "LOAD"):
		return KindRecharge
	case PlazaKey(t.Plaza) != "":
		return KindReversal // money back at a plaza is a refund of a toll
	case has("CASHBACK"):
		return KindCredit
	}
	return KindCredit
}

// Verdict is how a toll deduction compares with the fee on file.
type Verdict string

const (
	VOK         Verdict = "ok"           // the fee for the truck's class
	VWrongClass Verdict = "wrong-class"  // the fee for a different, dearer class
	VUPIRate    Verdict = "upi-rate"     // 1.25 times the fee: the rate without a working FASTag
	VENotice    Verdict = "enotice-rate" // 2 times: the unpaid-toll e-notice amount
	VOver       Verdict = "over"         // more than the fee, matching nothing on file
	VBelow      Verdict = "below"        // less than the fee: a return-journey or concession charge
	VNoFee      Verdict = "not-checked"  // there is nothing on file to check it against
)

// Flag is one finding on one line. Level "claim" means money to dispute,
// "check" means the owner must look, "info" is context.
type Flag struct {
	Code  string `json:"code"`
	Level string `json:"level"`
	Text  string `json:"text"`
}

// Row is one statement line with everything worked out about it.
type Row struct {
	Txn
	When string `json:"when"`
	Kind Kind   `json:"kind"`

	VehicleID  string   `json:"vehicleId"`
	VehicleReg string   `json:"vehicleReg"`
	VehicleAka []string `json:"vehicleLookAlikes,omitempty"`
	TripID     string   `json:"tripId"`
	PlazaID    string   `json:"plazaId"`
	PlazaName  string   `json:"plazaName"`
	PlazaAka   []string `json:"plazaLookAlikes,omitempty"`

	Verdict     Verdict `json:"verdict,omitempty"`
	Expected    Money   `json:"expected"`
	HasExpected bool    `json:"hasExpected"`
	FeeClass    string  `json:"feeClass,omitempty"`
	FeeSource   string  `json:"feeSource,omitempty"`
	FeeVerified bool    `json:"feeVerified"`

	DuplicateOf string   `json:"duplicateOf,omitempty"`
	ReversedBy  []string `json:"reversedBy,omitempty"`
	Reversed    Money    `json:"reversed"`
	ReversalOf  string   `json:"reversalOf,omitempty"`

	Flags  []Flag `json:"flags"`
	Claim  Money  `json:"claim"` // the excess, before any refund
	Net    Money  `json:"net"`   // what is still owed back
	Reason string `json:"reason,omitempty"`
	Draft  bool   `json:"draft"`
	DraftW string `json:"draftWhy,omitempty"`

	Status     Status `json:"status"`
	StatusNote string `json:"statusNote,omitempty"`
	RaisedRef  string `json:"raisedRef,omitempty"`
	DaysOld    int    `json:"daysOld"`
	DaysLeft   *int   `json:"daysLeft,omitempty"` // only when the owner set a dispute limit
}

func (r *Row) flag(code, level, format string, args ...any) {
	r.Flags = append(r.Flags, Flag{code, level, fmt.Sprintf(format, args...)})
}

// Analysis is the whole book worked out as of one moment.
type Analysis struct {
	Rows   []Row  `json:"rows"`
	Counts Counts `json:"counts"`
}

// Counts summarise the analysis for the overview.
type Counts struct {
	Lines        int   `json:"lines"`
	Tolls        int   `json:"tolls"`
	Claims       int   `json:"claims"`
	ClaimNet     Money `json:"claimNet"`
	Checks       int   `json:"checks"`
	Unmatched    int   `json:"unmatchedVehicle"`
	UnknownPlaza int   `json:"unknownPlaza"`
	NotChecked   int   `json:"notChecked"`
	Draft        int   `json:"draft"`
}

// Analyse works the whole book out afresh from the imported lines and the
// current master data. Nothing it concludes is stored, so the same book gives
// the same answer whatever order the statements were imported in.
func Analyse(b *Book, now time.Time) Analysis {
	vehicles := map[string]int{} // folded reg or tag → index; -1 = two trucks
	for i, v := range b.Vehicles {
		for _, k := range append([]string{v.Reg}, v.Tags...) {
			if old, ok := vehicles[Key(k)]; ok && old != i {
				vehicles[Key(k)] = -1
			} else {
				vehicles[Key(k)] = i
			}
		}
	}
	plazas := map[string]int{}
	for i, p := range b.Plazas {
		for _, n := range append([]string{p.Name}, p.Aliases...) {
			plazas[PlazaKey(n)] = i
		}
	}

	txns := append([]Txn(nil), b.Txns...)
	sort.SliceStable(txns, func(i, j int) bool {
		if !txns[i].At.Equal(txns[j].At) {
			return txns[i].At.Before(txns[j].At)
		}
		return txns[i].Key < txns[j].Key
	})
	rows := make([]Row, len(txns))
	byKey := map[string]int{}
	for i, t := range txns {
		r := Row{Txn: t, When: FormatStamp(t.At, t.NoTime), Kind: kindOf(t), Flags: []Flag{}}
		r.DaysOld = int(day(now).Sub(day(t.At)).Hours() / 24)
		resolveVehicle(&r, b, vehicles)
		resolvePlaza(&r, b, plazas)
		if r.Kind == KindToll {
			resolveTrip(&r, b)
			judgeFee(&r, b)
		}
		rows[i] = r
		byKey[t.Key] = i
	}
	findDuplicates(rows, b.Settings.DuplicateMinutes)
	matchReversals(rows, b.Settings.ReversalDays)
	applyEvents(rows, byKey, b.Events)

	var c Counts
	for i := range rows {
		r := &rows[i]
		finishClaim(r, b.Settings)
		c.Lines++
		if r.Kind == KindToll {
			c.Tolls++
			if r.VehicleID == "" {
				c.Unmatched++
			}
			if r.PlazaID == "" {
				c.UnknownPlaza++
			}
			if r.Verdict == VNoFee {
				c.NotChecked++
			}
		}
		if r.Net > 0 && r.Status.Open() {
			c.Claims++
			c.ClaimNet += r.Net
			if r.Draft {
				c.Draft++
			}
		}
		for _, f := range r.Flags {
			if f.Level == "check" && r.Status == StatusOpen {
				c.Checks++
				break
			}
		}
	}
	return Analysis{Rows: rows, Counts: c}
}

func resolveVehicle(r *Row, b *Book, idx map[string]int) {
	var hits []int
	for _, k := range []string{r.Vehicle, r.Tag} {
		if i, ok := idx[Key(k)]; ok && Key(k) != "" {
			hits = append(hits, i)
		}
	}
	printed := strings.TrimSpace(strings.TrimSpace(r.Vehicle + " " + r.Tag))
	switch {
	case len(hits) == 0:
		if printed == "" {
			if r.Dir == Debit { // a recharge naming no truck is normal; a deduction is not
				r.flag("no-vehicle", "check", "The statement names no truck or tag on this deduction")
			}
			return
		}
		for _, v := range b.Vehicles {
			for _, k := range append([]string{v.Reg}, v.Tags...) {
				for _, p := range []string{r.Vehicle, r.Tag} {
					if lookAlike(Key(p), Key(k)) {
						r.VehicleAka = appendOnce(r.VehicleAka, v.Reg)
					}
				}
			}
		}
		r.flag("unknown-vehicle", "check", "%s is not a truck or tag on your list", printed)
	case hits[0] < 0 || (len(hits) == 2 && hits[0] != hits[1]):
		r.flag("ambiguous-vehicle", "check", "%s matches more than one truck on your list", printed)
	default:
		v := b.Vehicles[hits[0]]
		r.VehicleID, r.VehicleReg = v.ID(), v.Reg
	}
}

func resolvePlaza(r *Row, b *Book, idx map[string]int) {
	if PlazaKey(r.Plaza) == "" {
		if r.Kind == KindToll {
			r.flag("no-plaza", "check", "The statement names no plaza on this deduction")
		}
		return
	}
	if i, ok := idx[PlazaKey(r.Plaza)]; ok {
		r.PlazaID, r.PlazaName = b.Plazas[i].ID(), b.Plazas[i].Name
		return
	}
	for _, p := range b.Plazas {
		for _, n := range append([]string{p.Name}, p.Aliases...) {
			if lookAlike(PlazaKey(r.Plaza), PlazaKey(n)) {
				r.PlazaAka = appendOnce(r.PlazaAka, p.Name)
			}
		}
	}
	if r.Kind == KindToll {
		r.flag("unknown-plaza", "check", "%s is not a plaza on your list: if your trucks never use it, this may be a tag misread", r.Plaza)
	}
}

func resolveTrip(r *Row, b *Book) {
	if r.VehicleID == "" {
		return
	}
	var hits []Trip
	any := false
	for _, t := range b.Trips {
		if t.Vehicle != r.VehicleID {
			continue
		}
		any = true
		from, to := t.From, t.To
		if r.NoTime {
			from, to = day(from), day(to)
		}
		if !r.At.Before(from) && !r.At.After(to) {
			hits = append(hits, t)
		}
	}
	switch {
	case len(hits) == 1:
		r.TripID = hits[0].ID
		if len(hits[0].Route) > 0 && r.PlazaKeyKnown() {
			on := false
			for _, p := range hits[0].Route {
				on = on || PlazaKey(p) == PlazaKey(r.PlazaName) || PlazaKey(p) == PlazaKey(r.Plaza)
			}
			if !on {
				r.flag("off-route", "check", "%s is not on the route of trip %s", r.Plaza, hits[0].ID)
			}
		}
	case len(hits) > 1:
		var ids []string
		for _, t := range hits {
			ids = append(ids, t.ID)
		}
		r.flag("ambiguous-trip", "check", "Trips %s overlap at this time: correct their times so the toll belongs to one", strings.Join(ids, ", "))
	case any:
		r.flag("no-trip", "check", "%s was on no trip at this time: check whether the truck really passed this plaza", r.VehicleReg)
	default:
		r.flag("no-trips", "info", "No trips entered for %s, so this toll is costed to the truck only", r.VehicleReg)
	}
}

// PlazaKeyKnown reports whether the line names a plaza at all.
func (r *Row) PlazaKeyKnown() bool { return PlazaKey(r.Plaza) != "" }

func judgeFee(r *Row, b *Book) {
	r.Verdict = VNoFee
	if r.VehicleID == "" || r.PlazaID == "" {
		r.flag("not-checked", "info", "Fee not checked: the truck or the plaza is not on your list")
		return
	}
	var v Vehicle
	for _, x := range b.Vehicles {
		if x.ID() == r.VehicleID {
			v = x
		}
	}
	if v.TagClass != "" && r.Class != "" && Key(v.TagClass) != Key(r.Class) {
		r.flag("tag-class", "check", "The statement prints class %s; this truck's tag should be %s", r.Class, v.TagClass)
	}
	var p Plaza
	for _, x := range b.Plazas {
		if x.ID() == r.PlazaID {
			p = x
		}
	}
	fee, ok := p.feeOn(v.Class, r.At)
	if !ok {
		r.flag("not-checked", "info", "Fee not checked: no %s fee at %s in effect on %s is on your fee table", v.Class, p.Name, r.At.Format("2 Jan 2006"))
		return
	}
	r.Expected, r.HasExpected, r.FeeClass, r.FeeSource, r.FeeVerified = fee.Amount, true, fee.Class, fee.Source, fee.Verified
	tol := b.Settings.Tolerance
	near := func(a, want Money) bool { d := a - want; return d <= tol && d >= -tol }
	c := r.Amount
	if near(c, fee.Amount) {
		r.Verdict = VOK
		return
	}
	var dearer []string
	for _, other := range p.classesOn(r.At) {
		if Key(other.Class) != Key(v.Class) && other.Amount > fee.Amount && near(c, other.Amount) {
			dearer = append(dearer, other.Class)
		}
	}
	upi, enotice := near(c, fee.Amount.Percent(b.Settings.UPIPercent)), near(c, fee.Amount.Percent(b.Settings.ENoticePercent))
	switch {
	case len(dearer) > 0:
		r.Verdict = VWrongClass
		r.flag("wrong-class", "claim", "Charged %s, the %s fee; this truck is %s, fee %s", c, strings.Join(dearer, " / "), v.Class, fee.Amount)
	case upi:
		r.Verdict = VUPIRate
		r.flag("upi-rate", "claim", "Charged %s, %d%% of the %s fee %s: the rate for a vehicle without a working FASTag", c, b.Settings.UPIPercent, v.Class, fee.Amount)
	case enotice:
		r.Verdict = VENotice
		r.flag("enotice-rate", "claim", "Charged %s, %d%% of the %s fee %s: the e-notice amount for an unpaid toll. If this was not an e-notice you chose to pay late, it is an overcharge", c, b.Settings.ENoticePercent, v.Class, fee.Amount)
	case c > fee.Amount:
		r.Verdict = VOver
		r.flag("over", "claim", "Charged %s; the %s fee on file is %s, and the charge matches no other class on file", c, v.Class, fee.Amount)
	default:
		r.Verdict = VBelow
		r.flag("below", "info", "Charged %s, less than the %s fee %s: likely a return-journey or concession charge, not an overcharge", c, v.Class, fee.Amount)
	}
	if r.Verdict != VBelow {
		r.Claim = c - fee.Amount
		r.Reason = "charged more than the fee for the truck's class"
		if r.Verdict == VWrongClass {
			r.Reason = "charged the fee of a higher vehicle class"
		}
	}
	if !fee.Verified {
		r.Draft = true
		r.DraftW = fmt.Sprintf("The %s fee at %s is not marked checked", v.Class, p.Name)
	}
}

func groupKey(r Row) string {
	v := r.VehicleID
	if v == "" {
		v = "?" + Key(r.Vehicle) + "/" + Key(r.Tag)
	}
	p := r.PlazaID
	if p == "" {
		p = "?" + PlazaKey(r.Plaza)
	}
	return v + "|" + p
}

// findDuplicates flags a toll deduction for the same truck at the same plaza
// within the window after the previous one. rows are in time order.
func findDuplicates(rows []Row, minutes int) {
	window := time.Duration(minutes) * time.Minute
	last := map[string]int{}
	anchor := map[string]int{}
	lastDay := map[string]int{}
	for i := range rows {
		r := &rows[i]
		if r.Kind != KindToll || (Key(r.Vehicle) == "" && Key(r.Tag) == "") || PlazaKey(r.Plaza) == "" {
			continue
		}
		g := groupKey(*r)
		dayKey := g + "|" + r.At.Format("20060102")
		if r.NoTime {
			if j, ok := lastDay[dayKey]; ok {
				r.flag("same-day", "check", "A second deduction at this plaza on the same day as %s; the statement gives no time, so the tool cannot tell a double deduction from a second trip", rows[j].When)
			}
			lastDay[dayKey] = i
			continue
		}
		if j, ok := last[g]; ok && r.At.Sub(rows[j].At) <= window && !givenBack(rows, j, i) {
			a := anchor[g]
			r.DuplicateOf = rows[a].Key
			note := ""
			if r.Amount != rows[j].Amount {
				note = fmt.Sprintf(" (amounts differ: %s then %s)", rows[j].Amount, r.Amount)
			}
			r.flag("duplicate", "claim", "Deducted again %s after %s at the same plaza%s", minutesText(r.At.Sub(rows[j].At)), rows[j].When, note)
			r.Claim, r.Reason, r.Draft, r.DraftW = r.Amount, "deducted twice at the same plaza within minutes", false, ""
		} else {
			anchor[g] = i
		}
		last[g] = i
		lastDay[dayKey] = i
	}
}

// givenBack reports whether a refund of the whole of deduction j, for the same
// truck at the same plaza (or naming no plaza), lies between j and the later
// deduction i: a plaza that reverses its own charge and charges again (often
// at the right class) has charged once, not twice.
func givenBack(rows []Row, j, i int) bool {
	d := rows[j]
	for k := j + 1; k < i; k++ {
		c := rows[k]
		if c.Kind == KindReversal && c.Amount == d.Amount && sameVehicle(c, d) &&
			(PlazaKey(c.Plaza) == "" || PlazaKey(c.Plaza) == PlazaKey(d.Plaza) || (c.PlazaID != "" && c.PlazaID == d.PlazaID)) {
			return true
		}
	}
	return false
}

func minutesText(d time.Duration) string {
	m := int(d.Minutes())
	if m < 1 {
		return fmt.Sprintf("%d seconds", int(d.Seconds()))
	}
	if m == 1 {
		return "1 minute"
	}
	return fmt.Sprintf("%d minutes", m)
}

// matchReversals ties each refund credit to the deduction it gives back. A
// credit that names a deduction's reference is matched to it; otherwise it is
// matched to an earlier deduction for the same truck (and plaza, when the credit
// names one) whose full amount, or whose excess, it equals — preferring a
// deduction already flagged as money owed, latest first. rows are in time order.
func matchReversals(rows []Row, days int) {
	look := time.Duration(days) * 24 * time.Hour
	for i := range rows {
		cr := &rows[i]
		if cr.Kind != KindReversal {
			continue
		}
		best := -1
		bestScore := -1
		for j := i - 1; j >= 0; j-- {
			d := &rows[j]
			if d.Kind != KindToll || cr.At.Sub(d.At) > look {
				continue
			}
			left := d.Amount - d.Reversed
			if left <= 0 {
				continue
			}
			refHit := Key(d.Ref) != "" && strings.Contains(Key(cr.Narration+" "+cr.Ref), Key(d.Ref)) && Key(d.Ref) != Key(cr.Ref)
			if !refHit {
				if (Key(cr.Vehicle) != "" || Key(cr.Tag) != "") && sameVehicle(*cr, *d) == false {
					continue
				}
				if PlazaKey(cr.Plaza) != "" && PlazaKey(cr.Plaza) != PlazaKey(d.Plaza) && !(cr.PlazaID != "" && cr.PlazaID == d.PlazaID) {
					continue
				}
				if Key(cr.Vehicle) == "" && Key(cr.Tag) == "" && PlazaKey(cr.Plaza) == "" {
					continue // a bare credit could belong to anything
				}
			}
			full := cr.Amount == left
			partial := d.Claim > 0 && cr.Amount == d.Claim-d.Reversed && d.Claim < d.Amount
			if !refHit && !full && !partial {
				continue
			}
			score := 0
			switch {
			case refHit:
				score = 3
			case d.Claim > 0:
				score = 2
			default:
				score = 1
			}
			if score > bestScore {
				best, bestScore = j, score
			}
		}
		if best < 0 {
			cr.flag("unmatched-credit", "info", "This refund matches no deduction on file: it may be for a statement you have not imported")
			continue
		}
		d := &rows[best]
		amt := min(cr.Amount, d.Amount-d.Reversed)
		d.Reversed += amt
		d.ReversedBy = append(d.ReversedBy, cr.Key)
		cr.ReversalOf = d.Key
		cr.flag("reversal", "info", "Gives back %s of the deduction of %s on %s", amt, d.Amount, d.When)
	}
}

func sameVehicle(a, b Row) bool {
	if a.VehicleID != "" && b.VehicleID != "" {
		return a.VehicleID == b.VehicleID
	}
	for _, x := range []string{a.Vehicle, a.Tag} {
		for _, y := range []string{b.Vehicle, b.Tag} {
			if Key(x) != "" && Key(x) == Key(y) {
				return true
			}
		}
	}
	return false
}

// finishClaim settles what is still owed back on one line once refunds and
// the owner's own decisions are known, and the dispute clock.
func finishClaim(r *Row, s Settings) {
	if r.Kind != KindToll {
		return
	}
	if r.Status == StatusNotOurs && r.Claim < r.Amount {
		r.Claim, r.Reason, r.Draft, r.DraftW = r.Amount, "the owner says the truck did not pass this plaza at this time", false, ""
	}
	r.Net = max(0, r.Claim-r.Reversed)
	if r.Claim > 0 && r.Reversed > 0 {
		if r.Net == 0 {
			r.flag("already-refunded", "info", "Already refunded on the statement (%s): nothing left to dispute", r.Reversed)
		} else {
			r.flag("part-refunded", "info", "Part refunded on the statement (%s); %s still owed", r.Reversed, r.Net)
		}
	}
	if s.DisputeDays > 0 && r.Net > 0 && r.Status.Open() {
		left := s.DisputeDays - r.DaysOld
		r.DaysLeft = &left
		if left < 0 {
			r.flag("window-passed", "check", "Older than the %d-day dispute limit you set: the issuer may refuse it", s.DisputeDays)
		}
	}
}

func appendOnce(list []string, s string) []string {
	for _, x := range list {
		if x == s {
			return list
		}
	}
	return append(list, s)
}
