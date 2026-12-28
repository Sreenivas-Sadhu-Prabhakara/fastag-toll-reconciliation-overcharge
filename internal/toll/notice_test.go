package toll

import (
	"strings"
	"testing"
	"time"
)

func notice(t *testing.T, b *Book) Notice {
	t.Helper()
	n, err := b.AddNotice(Notice{Vehicle: "MH12AB1234", Plaza: "Alpha", Passed: at("2026-05-01 09:00"), Issued: at("2026-05-01 18:00"), Fee: 30000, Demanded: 60000}, at("2026-05-01 19:00"))
	must(t, err)
	return n
}

func TestNoticeClockBoundaries(t *testing.T) {
	b := fleet(t)
	n := notice(t, b)
	s := b.Settings
	cases := []struct {
		now   string
		stage string
		due   Money
	}{
		{"2026-05-01 19:00", "plain-fee", 30000},
		{"2026-05-04 18:00", "plain-fee", 30000}, // exactly 72 hours: still within
		{"2026-05-04 18:01", "double-fee", 60000},
		{"2026-05-16 18:00", "double-fee", 60000}, // exactly 15 days
		{"2026-05-16 18:01", "vahan", 60000},
	}
	for _, c := range cases {
		got := ClockOf(n, s, at(c.now))
		if got.Stage != c.stage || got.DueNow != c.due {
			t.Errorf("%s: %s %v, want %s %v", c.now, got.Stage, got.DueNow, c.stage, c.due)
		}
	}
	if c := ClockOf(n, s, at("2026-05-01 19:00")); c.PlainUntil != "2026-05-04 18:00" || c.VahanAfter != "2026-05-16 18:00" || c.HoursLeft != 71 {
		t.Fatalf("%+v", c)
	}
}

func TestRepresentationPendingHoldsVahan(t *testing.T) {
	b := fleet(t)
	n := notice(t, b)
	must(t, b.AddNoticeStep(n.ID, NoticeStep{Kind: "represented", At: at("2026-05-02 10:00"), Ref: "P1"}, at("2026-05-02 11:00")))
	n = b.Notices[0]
	if c := ClockOf(n, b.Settings, at("2026-05-06 10:00")); c.Stage != "represented" || c.DecideBy != "2026-05-07 10:00" {
		t.Fatalf("%+v", c)
	}
	if c := ClockOf(n, b.Settings, at("2026-05-20 10:00")); c.Stage != "lapsed" {
		t.Fatalf("undecided past five days: %+v", c.Stage)
	}
	must(t, b.AddNoticeStep(n.ID, NoticeStep{Kind: "decided", Outcome: "refused", At: at("2026-05-05 10:00")}, at("2026-05-05 11:00")))
	if c := ClockOf(b.Notices[0], b.Settings, at("2026-05-20 10:00")); c.Stage != "vahan" {
		t.Fatalf("refused, still unpaid past 15 days: %+v", c.Stage)
	}
}

func TestNoticePaidAndChecks(t *testing.T) {
	b := fleet(t)
	n := notice(t, b)
	if err := b.AddNoticeStep(n.ID, NoticeStep{Kind: "paid", At: at("2026-05-02 10:00")}, at("2026-05-02 11:00")); err == nil {
		t.Fatal("paid needs an amount")
	}
	must(t, b.AddNoticeStep(n.ID, NoticeStep{Kind: "paid", At: at("2026-05-02 10:00"), Amount: 60000}, at("2026-05-02 11:00")))
	c := ClockOf(b.Notices[0], b.Settings, at("2026-05-30 10:00"))
	if c.Stage != "paid" || !strings.Contains(c.Alerts[len(c.Alerts)-1].Text, "₹300.00 more") {
		t.Fatalf("paying double inside 72 hours overpays ₹300: %+v", c.Alerts)
	}
	if err := b.AddNoticeStep(n.ID, NoticeStep{Kind: "paid", At: at("2026-05-03 10:00"), Amount: 1}, at("2026-05-03 11:00")); err == nil {
		t.Fatal("a paid notice takes no more steps")
	}
	m, err := b.AddNotice(Notice{Vehicle: "MH12AB1234", Issued: at("2026-05-01 18:00"), Fee: 30000, Demanded: 70000}, testNow)
	must(t, err)
	if c := ClockOf(m, b.Settings, testNow); !strings.Contains(c.Alerts[0].Text, "asks for ₹700.00") {
		t.Fatalf("demand not 2x the fee: %+v", c.Alerts)
	}
	if _, err := b.AddNotice(Notice{Vehicle: "X", Issued: testNow.Add(time.Hour), Fee: 1}, testNow); err == nil {
		t.Fatal("future issue time")
	}
}

func TestNoticeForATollAlreadyDeducted(t *testing.T) {
	b := fleet(t)
	notice(t, b)
	load(t, b, "a.csv", "01-05-2026 09:20,MH12AB1234,,Alpha Toll Plaza,Z1,Toll,300.00,\n")
	cs := Clocks(b, Analyse(b, testNow), testNow)
	found := false
	for _, a := range cs[0].Alerts {
		found = found || a.Code == "already-deducted"
	}
	if !found {
		t.Fatalf("a toll already deducted must be pointed out: %+v", cs[0].Alerts)
	}
}
