package toll

import (
	"strings"
	"testing"
)

const jan = `12-04-2026 10:00,MH12AB1234,,Alpha Toll Plaza,T1,Toll Deduction,300.00,
12-04-2026 10:06,MH12AB1234,,Alpha Toll Plaza,T2,Toll Deduction,300.00,
12-04-2026 18:00,MH12AB1234,,Beta,T3,Toll Deduction,200.00,
`
const feb = `13-04-2026 09:00,MH12CD5678,,ALPHA TOLL PLAZA,T4,Toll Deduction,470.00,
14-04-2026 09:00,MH12AB1234,,Alpha Toll Plaza,R1,Reversal of T2,,300.00
15-04-2026 08:00,,,,R9,Recharge,,5000.00
`

// Misleading risk 1: importing the same or an overlapping statement again
// must not count a single line twice.
func TestImportTwiceAddsNothing(t *testing.T) {
	b := fleet(t)
	first := load(t, b, "a.csv", jan)
	again := load(t, b, "a.csv", jan)
	overlap := load(t, b, "b.csv", jan+feb)
	if first.Added != 3 || again.Added != 0 || again.Already != 3 || overlap.Added != 3 || overlap.Already != 3 {
		t.Fatalf("first %+v again %+v overlap %+v", first, again, overlap)
	}
	if len(b.Txns) != 6 {
		t.Fatalf("held %d lines, want 6", len(b.Txns))
	}
}

// A genuine double deduction printed twice, identical, in one file is kept
// twice — and importing that file again still adds nothing.
func TestIdenticalLinesInOneFileKept(t *testing.T) {
	b := fleet(t)
	same := "12-04-2026 10:00,MH12AB1234,,Alpha Toll Plaza,,Toll,300.00,\n"
	if got := load(t, b, "x.csv", same+same); got.Added != 2 {
		t.Fatalf("added %d, want 2", got.Added)
	}
	if got := load(t, b, "x.csv", same+same); got.Added != 0 {
		t.Fatalf("re-import added %d", got.Added)
	}
	a := Analyse(b, testNow)
	if a.Counts.Claims != 1 || a.Counts.ClaimNet != 30000 {
		t.Fatalf("counts %+v", a.Counts)
	}
}

// Risk 2: a duplicate the issuer already reversed must not be disputed again;
// one not reversed must be.
func TestDuplicateAndItsRefund(t *testing.T) {
	b := fleet(t)
	load(t, b, "a.csv", jan)
	a := Analyse(b, testNow)
	dup := rowByRef(t, a, "T2")
	if !hasFlag(dup, "duplicate") || dup.Net != 30000 || dup.DuplicateOf != rowByRef(t, a, "T1").Key {
		t.Fatalf("T2 should be a ₹300 duplicate of T1: %+v", dup)
	}
	if hasFlag(rowByRef(t, a, "T1"), "duplicate") || rowByRef(t, a, "T1").Net != 0 {
		t.Fatal("the first deduction is not the duplicate")
	}
	if len(Notes(a)) != 1 {
		t.Fatalf("want one note, got %d", len(Notes(a)))
	}
	load(t, b, "b.csv", feb)
	a = Analyse(b, testNow)
	dup = rowByRef(t, a, "T2")
	if dup.Net != 0 || dup.Reversed != 30000 || !hasFlag(dup, "already-refunded") {
		t.Fatalf("T2 refunded by R1 should owe nothing: %+v", dup)
	}
	if rowByRef(t, a, "R1").ReversalOf != dup.Key {
		t.Fatal("R1 should be tied to T2")
	}
	for _, n := range Notes(a) {
		for _, r := range n.Rows {
			if r.Ref == "T2" {
				t.Fatal("a refunded duplicate is in a dispute note")
			}
		}
	}
}

// A refund that names no reference still goes to the flagged duplicate, not
// the genuine first deduction.
func TestRefundPrefersTheFlaggedLine(t *testing.T) {
	b := fleet(t)
	load(t, b, "a.csv", jan+"13-04-2026 10:00,MH12AB1234,,Alpha Toll Plaza,R2,Refund,,300.00\n")
	a := Analyse(b, testNow)
	if rowByRef(t, a, "T2").Net != 0 || rowByRef(t, a, "T1").Reversed != 0 {
		t.Fatal("the refund should cancel the duplicate T2")
	}
}

// Risk 16: replay order. Statements imported in either order give the same answer.
func TestImportOrderDoesNotMatter(t *testing.T) {
	x, y := fleet(t), fleet(t)
	load(t, x, "a.csv", jan)
	load(t, x, "b.csv", feb)
	load(t, y, "b.csv", feb)
	load(t, y, "a.csv", jan)
	ax, ay := Analyse(x, testNow), Analyse(y, testNow)
	if ax.Counts != ay.Counts {
		t.Fatalf("%+v vs %+v", ax.Counts, ay.Counts)
	}
	for _, ref := range []string{"T1", "T2", "T3", "T4", "R1"} {
		rx, ry := rowByRef(t, ax, ref), rowByRef(t, ay, ref)
		if rx.Net != ry.Net || rx.Verdict != ry.Verdict || rx.Reversed != ry.Reversed {
			t.Fatalf("%s differs: %+v vs %+v", ref, rx, ry)
		}
	}
	if Costs(x, ax).Total != Costs(y, ay).Total {
		t.Fatal("cost differs by import order")
	}
}

// Risk 3: a higher-class fee is caught, with the excess only; a partial
// refund of exactly the excess settles it.
func TestWrongClassAndPartialRefund(t *testing.T) {
	b := fleet(t)
	load(t, b, "a.csv", "12-04-2026 10:00,MH12AB1234,,Alpha Toll Plaza,W1,Toll,470.00,\n")
	r := rowByRef(t, Analyse(b, testNow), "W1")
	if r.Verdict != VWrongClass || r.Claim != 17000 || !strings.Contains(r.Flags[len(r.Flags)-1].Text, "4 to 6 axle") {
		t.Fatalf("want wrong class, claim ₹170: %+v", r)
	}
	load(t, b, "b.csv", "20-04-2026 10:00,MH12AB1234,,Alpha Toll Plaza,W1R,Refund,,170.00\n")
	r = rowByRef(t, Analyse(b, testNow), "W1")
	if r.Net != 0 || r.Reversed != 17000 {
		t.Fatalf("partial refund should settle: %+v", r)
	}
}

// Risk 3: nothing on file must never read as correct.
func TestNoFeeIsNotChecked(t *testing.T) {
	b := fleet(t)
	load(t, b, "a.csv", `12-04-2026 10:00,MH12AB1234,,Gamma Toll Plaza,U1,Toll,999.00,
12-04-2026 11:00,MH12AB1234,,Alpha Toll Plaza,U2,Toll,300.00,
12-03-2025 11:00,MH12AB1234,,Alpha Toll Plaza,U3,Toll,300.00,
12-04-2026 12:00,KA01ZZ0001,,Alpha Toll Plaza,U4,Toll,300.00,
`)
	a := Analyse(b, testNow)
	u1 := rowByRef(t, a, "U1")
	if u1.Verdict != VNoFee || u1.Net != 0 || !hasFlag(u1, "unknown-plaza") {
		t.Fatalf("unknown plaza must be not-checked and flagged: %+v", u1)
	}
	if rowByRef(t, a, "U2").Verdict != VOK {
		t.Fatal("U2 is the right fee")
	}
	if u3 := rowByRef(t, a, "U3"); u3.Verdict != VNoFee {
		t.Fatalf("March 2025 predates every fee on file: %+v", u3.Verdict)
	}
	if u4 := rowByRef(t, a, "U4"); u4.Verdict != VNoFee || !hasFlag(u4, "unknown-vehicle") {
		t.Fatal("an unknown truck cannot be fee-checked")
	}
	if a.Counts.NotChecked != 3 {
		t.Fatalf("not checked = %d", a.Counts.NotChecked)
	}
}

// Fees are taken as in effect on the day of the toll.
func TestFeeEffectiveOnTheDay(t *testing.T) {
	b := fleet(t)
	load(t, b, "a.csv", `31-03-2026 23:59,MH12AB1234,,Alpha Toll Plaza,E1,Toll,285.00,
02-04-2026 09:00,MH12AB1234,,Alpha Toll Plaza,E2,Toll,285.00,
`)
	a := Analyse(b, testNow)
	if rowByRef(t, a, "E1").Verdict != VOK {
		t.Fatal("old fee applies on 31 March")
	}
	if e2 := rowByRef(t, a, "E2"); e2.Verdict != VBelow || e2.Net != 0 {
		t.Fatalf("on 1 April the new fee applies; a lower charge is not an overcharge: %+v", e2)
	}
}

// An unchecked fee makes the claim a draft, and a draft cannot be raised.
func TestUncheckedFeeBlocksRaising(t *testing.T) {
	b := fleet(t)
	p := b.Plazas[0]
	for i := range p.Fees {
		p.Fees[i].Verified = false
	}
	must(t, b.PutPlaza(p))
	load(t, b, "a.csv", "12-04-2026 10:00,MH12AB1234,,Alpha Toll Plaza,D1,Toll,470.00,\n")
	r := rowByRef(t, Analyse(b, testNow), "D1")
	if !r.Draft {
		t.Fatal("claim on an unchecked fee must be a draft")
	}
	if _, err := b.AddEvent(Event{Txn: r.Key, Kind: "raised", On: testNow, Ref: "C1"}, testNow); err == nil || !strings.Contains(err.Error(), "draft") {
		t.Fatalf("raising a draft must be refused: %v", err)
	}
	if n := Notes(Analyse(b, testNow)); len(n) != 1 || !n[0].Draft {
		t.Fatal("the note must be marked draft")
	}
}

func TestMultiplesOfTheFee(t *testing.T) {
	b := fleet(t)
	load(t, b, "a.csv", `12-04-2026 10:00,MH12AB1234,,Alpha Toll Plaza,M1,Toll,375.00,
13-04-2026 10:00,MH12AB1234,,Alpha Toll Plaza,M2,Toll,600.00,
14-04-2026 10:00,MH12AB1234,,Alpha Toll Plaza,M3,Toll,301.00,
`)
	a := Analyse(b, testNow)
	if r := rowByRef(t, a, "M1"); r.Verdict != VUPIRate || r.Claim != 7500 {
		t.Fatalf("1.25x: %+v", r)
	}
	if r := rowByRef(t, a, "M2"); r.Verdict != VENotice || r.Claim != 30000 {
		t.Fatalf("2x: %+v", r)
	}
	if r := rowByRef(t, a, "M3"); r.Verdict != VOver || r.Claim != 100 {
		t.Fatalf("₹1 over: %+v", r)
	}
	b.Settings.Tolerance = 100
	if r := rowByRef(t, Analyse(b, testNow), "M3"); r.Verdict != VOK {
		t.Fatal("within the tolerance the owner set")
	}
}

// Risk 5: names typed two ways.
func TestPlazaAliasesAndLookAlikes(t *testing.T) {
	b := fleet(t)
	load(t, b, "a.csv", `12-04-2026 10:00,MH 12 AB 1234,,TOLL PLAZA - ALPHA,L1,Toll,300.00,
12-04-2026 11:00,MH12AB1234,,Beta TP NH48,L2,Toll,200.00,
12-04-2026 12:00,MH12AB1234,,Alpah Toll Plaza,L3,Toll,300.00,
12-04-2026 13:00,MH12AB1243,,Beta,L4,Toll,200.00,
12-04-2026 14:00,,34161fa820328e400000a001,Beta,L5,Toll,200.00,
`)
	a := Analyse(b, testNow)
	if r := rowByRef(t, a, "L1"); r.PlazaName != "Alpha Toll Plaza" || r.VehicleReg != "MH 12 AB 1234" {
		t.Fatalf("word order and spaces: %+v", r)
	}
	if rowByRef(t, a, "L2").PlazaName != "Beta" {
		t.Fatal("alias should resolve")
	}
	if r := rowByRef(t, a, "L3"); r.PlazaID != "" || len(r.PlazaAka) != 1 || r.PlazaAka[0] != "Alpha Toll Plaza" {
		t.Fatalf("a misspelt plaza is unknown, with its look-alike shown: %+v", r.PlazaAka)
	}
	if r := rowByRef(t, a, "L4"); r.VehicleID != "" || len(r.VehicleAka) == 0 {
		t.Fatalf("transposed reg must not match silently: %+v", r)
	}
	if rowByRef(t, a, "L5").VehicleReg != "MH 12 AB 1234" {
		t.Fatal("tag ID should identify the truck")
	}
}

// An unmatched truck's toll is costed under what the statement printed.
func TestUnmatchedTollStaysInCost(t *testing.T) {
	b := fleet(t)
	load(t, b, "a.csv", jan+"12-04-2026 12:00,KA01ZZ0001,,Alpha Toll Plaza,X1,Toll,300.00,\n")
	c := Costs(b, Analyse(b, testNow))
	if c.Total.Charged != 110000+0 {
		t.Fatalf("total %v", c.Total.Charged)
	}
	found := false
	for _, l := range c.ByTruck {
		if !l.Matched && strings.Contains(l.Vehicle, "KA01ZZ0001") && l.Charged == 30000 {
			found = true
		}
	}
	if !found {
		t.Fatalf("unmatched truck missing from cost: %+v", c.ByTruck)
	}
}

func TestCostPerTruckAndTrip(t *testing.T) {
	b := fleet(t)
	must(t, b.PutTrip(Trip{ID: "LR-1", Vehicle: "MH12AB1234", From: at("2026-04-12 08:00"), To: at("2026-04-12 20:00"), Route: []string{"Alpha", "Beta"}}))
	load(t, b, "a.csv", jan)
	load(t, b, "b.csv", feb)
	a := Analyse(b, testNow)
	c := Costs(b, a)
	var trip CostLine
	for _, l := range c.ByTrip {
		if l.Trip == "LR-1" {
			trip = l
		}
	}
	// T1 300 + T2 300 (refunded 300) + T3 200 = charged 800, refunded 300, net 500
	if trip.Tolls != 3 || trip.Charged != 80000 || trip.Refunded != 30000 || trip.Net != 50000 {
		t.Fatalf("trip cost %+v", trip)
	}
	if c.Recharge != 500000 {
		t.Fatal("a recharge is not a toll")
	}
	for _, l := range c.ByTruck {
		if l.Vehicle == "MH 12 CD 5678" && (l.Month != "2026-04" || l.Net != 47000) {
			t.Fatalf("truck month %+v", l)
		}
	}
}

func TestTripMapping(t *testing.T) {
	b := fleet(t)
	must(t, b.PutTrip(Trip{ID: "LR-1", Vehicle: "MH12AB1234", From: at("2026-04-12 08:00"), To: at("2026-04-12 12:00"), Route: []string{"Alpha"}}))
	must(t, b.PutTrip(Trip{ID: "LR-2", Vehicle: "MH12AB1234", From: at("2026-04-13 08:00"), To: at("2026-04-13 12:00")}))
	must(t, b.PutTrip(Trip{ID: "LR-3", Vehicle: "MH12AB1234", From: at("2026-04-13 10:00"), To: at("2026-04-13 14:00")}))
	load(t, b, "a.csv", `12-04-2026 10:00,MH12AB1234,,Alpha,P1,Toll,300.00,
12-04-2026 11:00,MH12AB1234,,Beta,P2,Toll,200.00,
12-04-2026 23:00,MH12AB1234,,Beta,P3,Toll,200.00,
13-04-2026 11:00,MH12AB1234,,Beta,P4,Toll,200.00,
`)
	a := Analyse(b, testNow)
	if r := rowByRef(t, a, "P1"); r.TripID != "LR-1" || hasFlag(r, "off-route") {
		t.Fatalf("P1 %+v", r)
	}
	if r := rowByRef(t, a, "P2"); r.TripID != "LR-1" || !hasFlag(r, "off-route") {
		t.Fatal("Beta is off LR-1's route")
	}
	if r := rowByRef(t, a, "P3"); r.TripID != "" || !hasFlag(r, "no-trip") {
		t.Fatal("a toll while on no trip must be flagged")
	}
	if r := rowByRef(t, a, "P4"); r.TripID != "" || !hasFlag(r, "ambiguous-trip") {
		t.Fatal("overlapping trips must not pick one silently")
	}
}

func TestTimelessDuplicatesAreOnlyChecks(t *testing.T) {
	b := fleet(t)
	load(t, b, "a.csv", `12-04-2026,MH12AB1234,,Alpha,N1,Toll,300.00,
12-04-2026,MH12AB1234,,Alpha,N2,Toll,300.00,
`)
	r := rowByRef(t, Analyse(b, testNow), "N2")
	if r.Net != 0 || !hasFlag(r, "same-day") {
		t.Fatalf("without times the tool must ask, not claim: %+v", r)
	}
}

func TestDuplicateWindowBoundary(t *testing.T) {
	b := fleet(t)
	load(t, b, "a.csv", `12-04-2026 10:00,MH12AB1234,,Alpha,B1,Toll,300.00,
12-04-2026 10:30,MH12AB1234,,Alpha,B2,Toll,300.00,
12-04-2026 11:01,MH12AB1234,,Alpha,B3,Toll,300.00,
12-04-2026 11:02,MH12CD5678,,Alpha,B4,Toll,330.00,
`)
	a := Analyse(b, testNow)
	if !hasFlag(rowByRef(t, a, "B2"), "duplicate") {
		t.Fatal("30 minutes is inside a 30-minute window")
	}
	if hasFlag(rowByRef(t, a, "B3"), "duplicate") {
		t.Fatal("31 minutes is outside")
	}
	if hasFlag(rowByRef(t, a, "B4"), "duplicate") {
		t.Fatal("another truck is not a duplicate")
	}
}

func TestTagClassMismatch(t *testing.T) {
	b := fleet(t)
	v := b.Vehicles[0]
	v.TagClass = "VC7"
	must(t, b.PutVehicle(v))
	p, err := ParseStatement(strings.NewReader("Date,Vehicle No,Plaza,Txn ID,Vehicle Class,Amount,Dr/Cr\n12-04-2026 10:00,MH12AB1234,Alpha,C1,VC12,300.00,Dr\n"), "c.csv", nil, "")
	must(t, err)
	b.Merge(p, "c.csv", testNow)
	if r := rowByRef(t, Analyse(b, testNow), "C1"); !hasFlag(r, "tag-class") {
		t.Fatalf("class on statement differs from the tag's class: %+v", r.Flags)
	}
}

func TestRemoveImport(t *testing.T) {
	b := fleet(t)
	load(t, b, "a.csv", jan)
	load(t, b, "wrong.csv", feb)
	n, err := b.RemoveImport(2)
	must(t, err)
	if n != 3 || len(b.Txns) != 3 {
		t.Fatalf("removed %d, held %d", n, len(b.Txns))
	}
	if got := load(t, b, "b.csv", feb); got.Added != 3 {
		t.Fatalf("re-import after removal added %d", got.Added)
	}
	key := rowByRef(t, Analyse(b, testNow), "T2").Key
	_, err = b.AddEvent(Event{Txn: key, Kind: "dismiss", On: testNow, Note: "return trip"}, testNow)
	must(t, err)
	if _, err := b.RemoveImport(1); err == nil {
		t.Fatal("an import whose line carries a dispute step must not be removable")
	}
}

func TestKeysStayUniqueAfterRemoval(t *testing.T) {
	b := fleet(t)
	same := "12-04-2026 10:00,MH12AB1234,,Alpha,,Toll,300.00,\n"
	load(t, b, "one.csv", same)
	load(t, b, "two.csv", same+same)
	_, err := b.RemoveImport(1)
	must(t, err)
	load(t, b, "two.csv", same+same)
	keys := map[string]bool{}
	for _, x := range b.Txns {
		if keys[x.Key] {
			t.Fatalf("duplicate key %s", x.Key)
		}
		keys[x.Key] = true
	}
	if len(b.Txns) != 2 {
		t.Fatalf("held %d, want 2", len(b.Txns))
	}
}

func TestRechargeWithoutTruckIsNotAFinding(t *testing.T) {
	b := fleet(t)
	load(t, b, "a.csv", "15-04-2026 08:00,,,,R9,Recharge,,5000.00\n15-04-2026 09:00,,,,X9,Tag issuance fee,100.00,\n")
	a := Analyse(b, testNow)
	if len(rowByRef(t, a, "R9").Flags) != 0 || !hasFlag(rowByRef(t, a, "X9"), "no-vehicle") || a.Counts.Checks != 1 {
		t.Fatalf("%+v", a.Counts)
	}
}

// Review: a plaza that reverses its own charge and charges again a few
// minutes later (often at the right class) has charged once. The second
// deduction is not a duplicate, and nothing is owed back.
func TestReversedThenChargedAgainIsNotADuplicate(t *testing.T) {
	b := fleet(t)
	load(t, b, "a.csv", `12-04-2026 10:00,MH12AB1234,,Alpha Toll Plaza,T1,Toll Deduction,470.00,
12-04-2026 10:03,MH12AB1234,,Alpha Toll Plaza,R1,Toll Reversal,,470.00
12-04-2026 10:05,MH12AB1234,,Alpha Toll Plaza,T2,Toll Deduction,300.00,
12-04-2026 18:00,MH12AB1234,,Beta,T3,Toll Deduction,200.00,
12-04-2026 18:04,MH12AB1234,,Beta,R3,Toll Reversal,,200.00
12-04-2026 18:08,MH12AB1234,,Beta,T4,Toll Deduction,200.00,
`)
	a := Analyse(b, testNow)
	for _, ref := range []string{"T2", "T4"} {
		if r := rowByRef(t, a, ref); hasFlag(r, "duplicate") || r.Net != 0 {
			t.Errorf("%s follows a full reversal: not a duplicate, nothing owed: %+v", ref, r.Flags)
		}
	}
	if t1 := rowByRef(t, a, "T1"); t1.Net != 0 || t1.Reversed != 47000 {
		t.Errorf("T1 was given back in full: %+v", t1)
	}
	if a.Counts.Claims != 0 {
		t.Errorf("nothing to claim, got %+v", a.Counts)
	}
	// Without the reversal in between, the second deduction is still a duplicate.
	c := fleet(t)
	load(t, c, "b.csv", "12-04-2026 18:00,MH12AB1234,,Beta,T3,Toll Deduction,200.00,\n12-04-2026 18:08,MH12AB1234,,Beta,T4,Toll Deduction,200.00,\n")
	if r := rowByRef(t, Analyse(c, testNow), "T4"); !hasFlag(r, "duplicate") || r.Net != 20000 {
		t.Errorf("a plain double deduction is still a duplicate: %+v", r.Flags)
	}
}
