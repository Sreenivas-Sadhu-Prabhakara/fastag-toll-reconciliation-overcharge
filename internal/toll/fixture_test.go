package toll

import (
	"strings"
	"testing"
	"time"
)

// All figures in these tests are made up for the tests; none is a real fee.

var testNow = time.Date(2026, 5, 20, 12, 0, 0, 0, time.UTC)

func at(s string) time.Time {
	t, err := ParseLocal(s)
	if err != nil {
		panic(err)
	}
	return t
}

func dayOf(s string) time.Time {
	t, err := ParseDay(s)
	if err != nil {
		panic(err)
	}
	return t
}

// fleet is a book with two trucks, one plaza with fees for three classes and
// a second plaza, all fees checked.
func fleet(t *testing.T) *Book {
	t.Helper()
	b := New()
	must(t, b.PutVehicle(Vehicle{Reg: "MH 12 AB 1234", Tags: []string{"34161FA820328E400000A001"}, Class: "2 axle"}))
	must(t, b.PutVehicle(Vehicle{Reg: "MH 12 CD 5678", Tags: []string{"34161FA820328E400000B002"}, Class: "3 axle"}))
	must(t, b.PutPlaza(Plaza{Name: "Alpha Toll Plaza", Fees: []Fee{
		{Class: "2 axle", From: dayOf("2026-04-01"), Amount: 30000, Source: "test", Verified: true},
		{Class: "3 axle", From: dayOf("2026-04-01"), Amount: 33000, Source: "test", Verified: true},
		{Class: "4 to 6 axle", From: dayOf("2026-04-01"), Amount: 47000, Source: "test", Verified: true},
		{Class: "2 axle", From: dayOf("2025-04-01"), Amount: 28500, Source: "test", Verified: true},
	}}))
	must(t, b.PutPlaza(Plaza{Name: "Beta", Aliases: []string{"BETA TP NH48"}, Fees: []Fee{
		{Class: "2 axle", From: dayOf("2026-04-01"), Amount: 20000, Source: "test", Verified: true},
	}}))
	return b
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

const header = "Transaction Date Time,Vehicle Number,Tag ID,Plaza Name,Transaction ID,Description,Debit,Credit\n"

func load(t *testing.T, b *Book, name, csvBody string) Imported {
	t.Helper()
	p, err := ParseStatement(strings.NewReader(header+csvBody), name, nil, "")
	if err != nil {
		t.Fatalf("parse %s: %v", name, err)
	}
	return b.Merge(p, name, testNow)
}

func rowByRef(t *testing.T, a Analysis, ref string) Row {
	t.Helper()
	for _, r := range a.Rows {
		if r.Ref == ref {
			return r
		}
	}
	t.Fatalf("no row %s", ref)
	return Row{}
}

func hasFlag(r Row, code string) bool {
	for _, f := range r.Flags {
		if f.Code == code {
			return true
		}
	}
	return false
}
