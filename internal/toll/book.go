package toll

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// Book is everything the owner keeps: the trucks and their tags, trips,
// plazas and the fees the owner has entered for them, every statement line
// imported, the dispute history and the e-notices. It is saved as one JSON file.
type Book struct {
	Fleet    string     `json:"fleet"`
	Settings Settings   `json:"settings"`
	Vehicles []Vehicle  `json:"vehicles"`
	Trips    []Trip     `json:"trips"`
	Plazas   []Plaza    `json:"plazas"`
	Txns     []Txn      `json:"txns"`
	Events   []Event    `json:"events"`
	Notices  []Notice   `json:"notices"`
	Imports  []Imported `json:"imports"`
}

// Settings are the owner's own values. None of them is a published rule
// except the two percentages, which come from params.go and are shown with
// their source.
type Settings struct {
	DuplicateMinutes int   `json:"duplicateMinutes"`
	ReversalDays     int   `json:"reversalDays"`
	Tolerance        Money `json:"tolerance"`   // paise either side of a fee still read as that fee
	DisputeDays      int   `json:"disputeDays"` // 0: not set, the issuer's limit is unknown
	UPIPercent       int64 `json:"upiPercent"`
	ENoticePercent   int64 `json:"enoticePercent"`
}

// Vehicle is one truck. Class is the fee category as the owner's plaza fee
// table names it; TagClass, if set, is the class code the issuer prints on the
// statement for this tag.
type Vehicle struct {
	Reg      string   `json:"reg"`
	Tags     []string `json:"tags"`
	Class    string   `json:"class"`
	TagClass string   `json:"tagClass,omitempty"`
	Note     string   `json:"note,omitempty"`
}

// ID is the folded registration number.
func (v Vehicle) ID() string { return Key(v.Reg) }

// Trip is one run of one truck between two times. Route optionally lists the
// plazas the trip should cross.
type Trip struct {
	ID      string    `json:"id"`
	Vehicle string    `json:"vehicle"` // Vehicle.ID
	From    time.Time `json:"from"`
	To      time.Time `json:"to"`
	Route   []string  `json:"route,omitempty"`
	Note    string    `json:"note,omitempty"`
}

// Plaza is one toll plaza and the fees the owner has entered for it.
type Plaza struct {
	Name    string   `json:"name"`
	Aliases []string `json:"aliases,omitempty"`
	Fees    []Fee    `json:"fees"`
}

// ID is the folded plaza name.
func (p Plaza) ID() string { return PlazaKey(p.Name) }

// Fee is one single-journey fee for one class at one plaza from a date. The
// owner types it from the fee board or the NHAI fee page and says where from;
// Verified stays false until the owner says they checked it.
type Fee struct {
	Class    string    `json:"class"`
	From     time.Time `json:"from"`
	Amount   Money     `json:"amount"`
	Source   string    `json:"source"`
	Verified bool      `json:"verified"`
}

// Imported records one statement import.
type Imported struct {
	Batch   int       `json:"batch"`
	At      time.Time `json:"at"`
	File    string    `json:"file"`
	Read    int       `json:"read"`
	Added   int       `json:"added"`
	Already int       `json:"already"`
	Removed bool      `json:"removed,omitempty"`
}

// New is an empty book with the default settings.
func New() *Book {
	b := &Book{}
	b.Normalise()
	return b
}

// Normalise fills defaults and nil slices after loading.
func (b *Book) Normalise() {
	s := &b.Settings
	if s.DuplicateMinutes <= 0 {
		s.DuplicateMinutes = DefaultDuplicateWindow
	}
	if s.ReversalDays <= 0 {
		s.ReversalDays = DefaultReversalDays
	}
	if s.UPIPercent <= 0 {
		s.UPIPercent = DefaultUPIPercent
	}
	if s.ENoticePercent <= 0 {
		s.ENoticePercent = DefaultENoticePercent
	}
	if b.Vehicles == nil {
		b.Vehicles = []Vehicle{}
	}
	if b.Trips == nil {
		b.Trips = []Trip{}
	}
	if b.Plazas == nil {
		b.Plazas = []Plaza{}
	}
	if b.Txns == nil {
		b.Txns = []Txn{}
	}
	if b.Events == nil {
		b.Events = []Event{}
	}
	if b.Notices == nil {
		b.Notices = []Notice{}
	}
	if b.Imports == nil {
		b.Imports = []Imported{}
	}
}

// ValidateSettings refuses values that would make the checks meaningless.
func ValidateSettings(s Settings) error {
	switch {
	case s.DuplicateMinutes < 1 || s.DuplicateMinutes > 24*60:
		return errors.New("the duplicate window must be between 1 minute and 24 hours")
	case s.ReversalDays < 1 || s.ReversalDays > 400:
		return errors.New("the refund look-ahead must be between 1 and 400 days")
	case s.Tolerance < 0 || s.Tolerance > 1000:
		return errors.New("the fee tolerance must be between ₹0 and ₹10: a wider one would read a wrong-class charge as correct")
	case s.DisputeDays < 0 || s.DisputeDays > 400:
		return errors.New("the dispute time limit must be blank or between 1 and 400 days")
	case s.UPIPercent < 100 || s.UPIPercent > 500 || s.ENoticePercent < 100 || s.ENoticePercent > 500:
		return errors.New("a multiple of the fee must be between 100% and 500%")
	}
	return nil
}

// Merge adds a parsed statement to the book without counting any line twice.
// Lines are matched by fingerprint as a multiset: if the book already holds a
// line n times and this file holds it m times, max(0, m-n) copies are added.
// Overlapping statements, or the same statement imported twice, add nothing;
// a genuine double deduction printed twice in one file is kept twice.
func (b *Book) Merge(p Parsed, file string, now time.Time) Imported {
	have := map[string]int{}
	used := map[string]bool{}
	for _, t := range b.Txns {
		fp, _, _ := strings.Cut(t.Key, "#")
		have[fp]++
		used[t.Key] = true
	}
	seen := map[string]int{}
	rec := Imported{Batch: len(b.Imports) + 1, At: now, File: file, Read: len(p.Txns)}
	for _, t := range p.Txns {
		fp := fingerprint(t)
		seen[fp]++
		if seen[fp] <= have[fp] {
			rec.Already++
			continue
		}
		n := seen[fp]
		for used[fmt.Sprintf("%s#%d", fp, n)] {
			n++ // an occurrence number left behind by a removed import
		}
		t.Key = fmt.Sprintf("%s#%d", fp, n)
		used[t.Key] = true
		t.Imported, t.Batch = now, rec.Batch
		b.Txns = append(b.Txns, t)
		rec.Added++
	}
	b.Imports = append(b.Imports, rec)
	return rec
}

// RemoveImport takes out the lines one import added, for a file imported by
// mistake. It refuses while any of those lines carries a dispute step, so no
// record of a complaint can be lost this way.
func (b *Book) RemoveImport(batch int) (int, error) {
	if batch < 1 || batch > len(b.Imports) || b.Imports[batch-1].Removed {
		return 0, errors.New("no such import")
	}
	mine := map[string]bool{}
	for _, t := range b.Txns {
		if t.Batch == batch {
			mine[t.Key] = true
		}
	}
	for _, e := range b.Events {
		if mine[e.Txn] {
			return 0, errors.New("a line from this import has a dispute step recorded: it cannot be removed")
		}
	}
	kept := b.Txns[:0:0]
	for _, t := range b.Txns {
		if !mine[t.Key] {
			kept = append(kept, t)
		}
	}
	b.Txns = kept
	b.Imports[batch-1].Removed = true
	return len(mine), nil
}

// PutVehicle adds or replaces a truck by its registration number.
func (b *Book) PutVehicle(v Vehicle) error {
	v.Reg = strings.ToUpper(strings.Join(strings.Fields(v.Reg), " "))
	v.Class = strings.TrimSpace(v.Class)
	v.TagClass = strings.TrimSpace(v.TagClass)
	if v.ID() == "" {
		return errors.New("a truck needs its registration number")
	}
	if v.Class == "" {
		return errors.New("a truck needs its fee class, named as on your plaza fee table (for example the class on the fee board)")
	}
	var tags []string
	for _, t := range v.Tags {
		if t = strings.TrimSpace(t); Key(t) != "" {
			tags = append(tags, t)
		}
	}
	v.Tags = tags
	for _, other := range b.Vehicles {
		if other.ID() == v.ID() {
			continue
		}
		for _, t := range v.Tags {
			for _, o := range append([]string{other.Reg}, other.Tags...) {
				if Key(o) == Key(t) {
					return fmt.Errorf("tag %s is already on %s: a tag belongs to one truck", t, other.Reg)
				}
			}
		}
	}
	for i := range b.Vehicles {
		if b.Vehicles[i].ID() == v.ID() {
			b.Vehicles[i] = v
			return nil
		}
	}
	b.Vehicles = append(b.Vehicles, v)
	sort.Slice(b.Vehicles, func(i, j int) bool { return b.Vehicles[i].Reg < b.Vehicles[j].Reg })
	return nil
}

// PutTrip adds or replaces a trip by its ID.
func (b *Book) PutTrip(t Trip) error {
	t.ID = strings.TrimSpace(t.ID)
	if t.ID == "" {
		return errors.New("a trip needs a name or LR number")
	}
	t.Vehicle = Key(t.Vehicle)
	found := false
	for _, v := range b.Vehicles {
		found = found || v.ID() == t.Vehicle
	}
	if !found {
		return errors.New("choose the truck this trip ran on")
	}
	if t.From.IsZero() || t.To.IsZero() {
		return errors.New("a trip needs the time it left and the time it ended")
	}
	if t.To.Before(t.From) {
		return fmt.Errorf("the trip ends (%s) before it starts (%s)", FormatStamp(t.To, false), FormatStamp(t.From, false))
	}
	var route []string
	for _, r := range t.Route {
		if r = strings.TrimSpace(r); PlazaKey(r) != "" {
			route = append(route, r)
		}
	}
	t.Route = route
	for i := range b.Trips {
		if Key(b.Trips[i].ID) == Key(t.ID) {
			b.Trips[i] = t
			return nil
		}
	}
	b.Trips = append(b.Trips, t)
	sort.Slice(b.Trips, func(i, j int) bool { return b.Trips[i].From.Before(b.Trips[j].From) })
	return nil
}

// PutPlaza adds or replaces a plaza by its folded name, with its fees.
func (b *Book) PutPlaza(p Plaza) error {
	p.Name = strings.TrimSpace(p.Name)
	if p.ID() == "" {
		return errors.New("a plaza needs a name")
	}
	var aliases []string
	for _, a := range p.Aliases {
		if a = strings.TrimSpace(a); PlazaKey(a) != "" && PlazaKey(a) != p.ID() {
			aliases = append(aliases, a)
		}
	}
	p.Aliases = aliases
	seen := map[string]bool{}
	for i, f := range p.Fees {
		f.Class, f.Source = strings.TrimSpace(f.Class), strings.TrimSpace(f.Source)
		if Key(f.Class) == "" {
			return fmt.Errorf("fee %d has no class", i+1)
		}
		if f.From.IsZero() {
			return fmt.Errorf("the %s fee needs the date it applies from (fees change every year)", f.Class)
		}
		if f.Amount <= 0 {
			return fmt.Errorf("the %s fee must be more than zero", f.Class)
		}
		k := Key(f.Class) + f.From.Format("20060102")
		if seen[k] {
			return fmt.Errorf("two %s fees from %s", f.Class, f.From.Format("2006-01-02"))
		}
		seen[k] = true
		p.Fees[i] = f
	}
	for _, other := range b.Plazas {
		if other.ID() == p.ID() {
			continue
		}
		for _, n := range append([]string{p.Name}, p.Aliases...) {
			for _, o := range append([]string{other.Name}, other.Aliases...) {
				if PlazaKey(n) == PlazaKey(o) {
					return fmt.Errorf("%q already names the plaza %s", n, other.Name)
				}
			}
		}
	}
	for i := range b.Plazas {
		if b.Plazas[i].ID() == p.ID() {
			b.Plazas[i] = p
			return nil
		}
	}
	b.Plazas = append(b.Plazas, p)
	sort.Slice(b.Plazas, func(i, j int) bool { return b.Plazas[i].Name < b.Plazas[j].Name })
	return nil
}

// feeOn is the fee for class at plaza in effect on day, if one was entered.
func (p Plaza) feeOn(class string, on time.Time) (Fee, bool) {
	var best Fee
	ok := false
	for _, f := range p.Fees {
		if Key(f.Class) == Key(class) && !f.From.After(day(on)) && (!ok || f.From.After(best.From)) {
			best, ok = f, true
		}
	}
	return best, ok
}

// classesOn is every class with a fee in effect on day, one fee each.
func (p Plaza) classesOn(on time.Time) []Fee {
	var out []Fee
	seen := map[string]bool{}
	for _, f := range p.Fees {
		if seen[Key(f.Class)] {
			continue
		}
		if g, ok := p.feeOn(f.Class, on); ok {
			seen[Key(f.Class)] = true
			out = append(out, g)
		}
	}
	return out
}

// RemoveVehicle takes a truck off the list. Its tolls stay on the statement
// and show again as not matched to a truck; its trips go with it.
func (b *Book) RemoveVehicle(reg string) error {
	for i, v := range b.Vehicles {
		if v.ID() == Key(reg) {
			b.Vehicles = append(b.Vehicles[:i], b.Vehicles[i+1:]...)
			kept := b.Trips[:0:0]
			for _, t := range b.Trips {
				if t.Vehicle != Key(reg) {
					kept = append(kept, t)
				}
			}
			b.Trips = kept
			return nil
		}
	}
	return fmt.Errorf("%s is not on the list", reg)
}

// RemoveTrip takes a trip off the list; its tolls stay on the truck.
func (b *Book) RemoveTrip(id string) error {
	for i, t := range b.Trips {
		if Key(t.ID) == Key(id) {
			b.Trips = append(b.Trips[:i], b.Trips[i+1:]...)
			return nil
		}
	}
	return fmt.Errorf("no trip %s", id)
}

// RemovePlaza takes a plaza and its fees off the list; its tolls show again
// as at an unknown plaza.
func (b *Book) RemovePlaza(name string) error {
	for i, p := range b.Plazas {
		if p.ID() == PlazaKey(name) {
			b.Plazas = append(b.Plazas[:i], b.Plazas[i+1:]...)
			return nil
		}
	}
	return fmt.Errorf("no plaza %s", name)
}
