package toll

import (
	"strings"
	"testing"
)

func parse(t *testing.T, body string, over map[string]string, fallback string) (Parsed, error) {
	t.Helper()
	return ParseStatement(strings.NewReader(body), "s.csv", over, fallback)
}

// Risk 4: a file whose dates are month first must be refused whole: read day
// first, 04/05/2026 would silently become 4 May instead of 5 April.
func TestMonthFirstFileRefused(t *testing.T) {
	_, err := parse(t, "Date,Vehicle No,Plaza,Amount,Dr/Cr\n04/05/2026 10:00,MH12AB1234,Alpha,300,Dr\n04/13/2026 10:00,MH12AB1234,Alpha,300,Dr\n", nil, "")
	if err == nil || !strings.Contains(err.Error(), "month first") {
		t.Fatalf("want refusal, got %v", err)
	}
}

func TestPreambleDirectionsAndWarnings(t *testing.T) {
	body := `FASTag statement for ACME LOGISTICS
Period: 01-04-2026 to 30-04-2026

Reader Date Time,Vehicle No,Toll Plaza Name,Transaction ID,Description,Amount,Dr/Cr
12-04-2026 10:00,MH12AB1234,Alpha,A1,Toll,"1,045.00",Dr
12-04-2026 11:00,MH12AB1234,Alpha,A2,Refund,300.00,Cr
12-04-2026 12:00,MH12AB1234,Alpha,A3,Toll,"1,0450",Dr
12-04-2026 13:00,MH12AB1234,Alpha,A4,Toll,"300,50",Dr
bad date,MH12AB1234,Alpha,A5,Toll,300,Dr
12-04-2026 14:00,MH12AB1234,Alpha,A6,Toll,0.00,Dr
Total,,,,,"1,345.00",
`
	p, err := parse(t, body, nil, "")
	must(t, err)
	if p.Read != 2 || p.Skipped != 4 || len(p.Warnings) != 4 {
		t.Fatalf("read %d skipped %d warnings %v", p.Read, p.Skipped, p.Warnings)
	}
	if p.Txns[0].Amount != 104500 || p.Txns[0].Dir != Debit || p.Txns[1].Dir != Credit {
		t.Fatalf("%+v", p.Txns)
	}
	if p.Mapping["date"] != "Reader Date Time" || p.Mapping["plaza"] != "Toll Plaza Name" || p.Mapping["type"] != "Dr/Cr" {
		t.Fatalf("mapping %v", p.Mapping)
	}
	for _, w := range p.Warnings {
		if strings.Contains(w, "line 7") || strings.Contains(w, "line 8") {
			if !strings.Contains(w, "comma") {
				t.Errorf("a misplaced comma must be named: %s", w)
			}
		}
	}
	if !strings.Contains(strings.Join(p.Warnings, "\n"), "line 9 skipped") {
		t.Error("warnings must name the line of the file")
	}
}

func TestSeparateDebitCreditAndSignedAmounts(t *testing.T) {
	p, err := parse(t, "Txn Date,Txn Time,Tag ID,Plaza,Debit Amount,Credit Amount\n12/04/2026,10:00:05,TAG1,Alpha,300.00,\n12/04/2026,11:00,TAG1,Alpha,,300.00\n12/04/2026,12:00,TAG1,Alpha,300.00,300.00\n", nil, "")
	must(t, err)
	if p.Read != 2 || p.Skipped != 1 || p.Txns[0].At.Second() != 5 || p.Txns[1].Dir != Credit {
		t.Fatalf("%+v %v", p.Txns, p.Warnings)
	}
	p, err = parse(t, "Date,Vehicle,Plaza,Amount,Narration\n12-04-2026 10:00,MH12AB1234,Alpha,-300.00,x\n12-04-2026 11:00,MH12AB1234,Alpha,300.00,toll deducted\n12-04-2026 12:00,MH12AB1234,,500.00,Recharge via UPI\n12-04-2026 13:00,MH12AB1234,Alpha,300.00,something\n", nil, "")
	must(t, err)
	if p.Read != 3 || p.FromText != 2 || p.Txns[0].Dir != Debit || p.Txns[1].Dir != Debit || p.Txns[2].Dir != Credit {
		t.Fatalf("%+v %v", p.Txns, p.Warnings)
	}
	if !strings.Contains(p.Warnings[0], "money in or out") {
		t.Fatalf("an undirected amount must be refused, not guessed: %v", p.Warnings)
	}
}

func TestNoHeaderAndEmpty(t *testing.T) {
	if _, err := parse(t, "", nil, ""); err == nil {
		t.Error("empty file")
	}
	if _, err := parse(t, "a,b,c\n1,2,3\n", nil, ""); err == nil || !strings.Contains(err.Error(), "header") {
		t.Errorf("no header: %v", err)
	}
	if _, err := parse(t, "Date,Amount,Type\nx,y,z\n", nil, ""); err == nil {
		t.Error("nothing readable must be an error, not an empty import")
	}
}

func TestOverridesAndFallbackVehicle(t *testing.T) {
	body := "Date,Where,Amount,Dir\n12-04-2026 10:00,Alpha,300,D\n"
	p, err := parse(t, body, map[string]string{"type": "Dir"}, "MH12AB1234")
	must(t, err)
	if p.Txns[0].Plaza != "" || !strings.Contains(strings.Join(p.Warnings, " "), "plaza") {
		t.Fatal("without a plaza column the tool must say so")
	}
	if _, err := parse(t, "Date,Where,Amount,Dir\n12-04-2026 10:00,Alpha,300,D\n", map[string]string{"plaza": "Where", "type": "Dir", "date": "Date", "amount": "Amount"}, "MH12AB1234"); err != nil {
		t.Fatal(err)
	}
	p, err = parse(t, "Date,Where,Amount,Dir\n12-04-2026 10:00,Alpha,300,D\n", map[string]string{"plaza": "Where", "type": "Dir"}, "MH12AB1234")
	must(t, err)
	if p.Txns[0].Plaza != "Alpha" || p.Txns[0].Vehicle != "MH12AB1234" || p.Txns[0].Dir != Debit {
		t.Fatalf("%+v", p.Txns[0])
	}
	if _, err := parse(t, body, map[string]string{"plaza": "Nope"}, ""); err == nil {
		t.Error("an override naming no column must be refused")
	}
	if _, err := parse(t, body, map[string]string{"plaza": "Where", "narration": "Where"}, ""); err == nil {
		t.Error("one column for two roles must be refused")
	}
}

func TestSemicolonFile(t *testing.T) {
	p, err := parse(t, "Date;Vehicle Number;Plaza;Debit;Credit\n12-04-2026 10:00;MH12AB1234;Alpha;300,00;\n12-04-2026 11:00;MH12AB1234;Alpha;300.00;\n", nil, "")
	must(t, err)
	if p.Read != 1 || !strings.Contains(p.Warnings[0], "comma") {
		t.Fatalf("a decimal comma is refused, never read as ₹30,000: %+v %v", p.Txns, p.Warnings)
	}
}
