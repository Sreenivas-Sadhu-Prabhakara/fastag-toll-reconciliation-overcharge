package toll

import (
	"strings"
	"testing"
	"time"
)

func TestDisputeLifecycle(t *testing.T) {
	b := fleet(t)
	load(t, b, "a.csv", jan)
	key := rowByRef(t, Analyse(b, testNow), "T2").Key
	day := testNow.Add(-24 * time.Hour)
	if _, err := b.AddEvent(Event{Txn: key, Kind: "refunded", On: day}, testNow); err == nil {
		t.Fatal("cannot be refunded before it is raised")
	}
	if _, err := b.AddEvent(Event{Txn: key, Kind: "raised", On: day}, testNow); err == nil {
		t.Fatal("raising needs the complaint number")
	}
	if _, err := b.AddEvent(Event{Txn: key, Kind: "raised", On: testNow.Add(48 * time.Hour), Ref: "C1"}, testNow); err == nil {
		t.Fatal("future date refused")
	}
	if _, err := b.AddEvent(Event{Txn: key, Kind: "raised", On: dayOf("2026-04-01"), Ref: "C1"}, testNow); err == nil {
		t.Fatal("a date before the deduction is refused")
	}
	e, err := b.AddEvent(Event{Txn: key, Kind: "raised", On: day, Ref: "C1"}, testNow)
	must(t, err)
	if e.Claimed != 30000 || e.Recorded != testNow {
		t.Fatalf("snapshot %+v", e)
	}
	r := rowByRef(t, Analyse(b, testNow), "T2")
	if r.Status != StatusRaised || !strings.Contains(r.StatusNote, "C1") {
		t.Fatalf("%+v", r)
	}
	_, err = b.AddEvent(Event{Txn: key, Kind: "refunded", On: day}, testNow)
	must(t, err)
	a := Analyse(b, testNow)
	if a.Counts.Claims != 0 || len(Notes(a)) != 0 {
		t.Fatal("a refunded line leaves the notes")
	}
	if len(b.Events) != 2 {
		t.Fatal("events are appended, never replaced")
	}
}

func TestNotOursClaimsTheWholeToll(t *testing.T) {
	b := fleet(t)
	load(t, b, "a.csv", "12-04-2026 10:00,MH12AB1234,,Gamma,G1,Toll,250.00,\n")
	key := rowByRef(t, Analyse(b, testNow), "G1").Key
	if _, err := b.AddEvent(Event{Txn: key, Kind: "not-ours", On: testNow}, testNow); err == nil {
		t.Fatal("a reason is required")
	}
	_, err := b.AddEvent(Event{Txn: key, Kind: "not-ours", On: testNow, Note: "truck was in Pune yard, GPS log"}, testNow)
	must(t, err)
	r := rowByRef(t, Analyse(b, testNow), "G1")
	if r.Net != 25000 || r.Status != StatusNotOurs {
		t.Fatalf("%+v", r)
	}
	if n := Notes(Analyse(b, testNow)); len(n) != 1 || n[0].Known || n[0].Plaza != "Gamma" {
		t.Fatalf("note under the printed plaza name: %+v", n)
	}
}

// Risk 15: a fee corrected after raising does not change what was asked for.
func TestRaisedClaimKeepsItsSnapshot(t *testing.T) {
	b := fleet(t)
	load(t, b, "a.csv", "12-04-2026 10:00,MH12AB1234,,Alpha,W1,Toll,470.00,\n")
	key := rowByRef(t, Analyse(b, testNow), "W1").Key
	_, err := b.AddEvent(Event{Txn: key, Kind: "raised", On: testNow, Ref: "C9"}, testNow)
	must(t, err)
	p := b.Plazas[0]
	p.Fees[0].Amount = 47000 // the owner now says the 2 axle fee was 470
	must(t, b.PutPlaza(p))
	r := rowByRef(t, Analyse(b, testNow), "W1")
	if r.Verdict != VOK || !strings.Contains(r.StatusNote, "₹170.00") {
		t.Fatalf("the raised amount must still read ₹170 while today's verdict changes: %+v", r)
	}
}

func TestDisputeWindowYouSet(t *testing.T) {
	b := fleet(t)
	load(t, b, "a.csv", jan)
	if r := rowByRef(t, Analyse(b, testNow), "T2"); r.DaysLeft != nil {
		t.Fatal("no limit shown when none is set")
	}
	b.Settings.DisputeDays = 30
	r := rowByRef(t, Analyse(b, testNow), "T2") // 12 Apr to 20 May = 38 days
	if r.DaysLeft == nil || *r.DaysLeft != -8 || !hasFlag(r, "window-passed") {
		t.Fatalf("%+v", r.DaysLeft)
	}
}

func TestSettingsValidation(t *testing.T) {
	s := New().Settings
	must(t, ValidateSettings(s))
	s.Tolerance = 5000
	if ValidateSettings(s) == nil {
		t.Fatal("a ₹50 tolerance would hide wrong-class charges")
	}
}

func TestMasterDataRefusals(t *testing.T) {
	b := fleet(t)
	if err := b.PutVehicle(Vehicle{Reg: "KA01", Class: "2 axle", Tags: []string{"34161FA820328E400000A001"}}); err == nil {
		t.Fatal("one tag on two trucks")
	}
	if err := b.PutPlaza(Plaza{Name: "Gamma", Aliases: []string{"Beta TP NH48"}}); err == nil {
		t.Fatal("an alias already naming another plaza")
	}
	if err := b.PutPlaza(Plaza{Name: "Gamma", Fees: []Fee{{Class: "2 axle", Amount: 100}}}); err == nil {
		t.Fatal("a fee with no from-date")
	}
	if err := b.PutTrip(Trip{ID: "x", Vehicle: "MH12AB1234", From: at("2026-04-02 10:00"), To: at("2026-04-01 10:00")}); err == nil {
		t.Fatal("a trip ending before it starts")
	}
}
