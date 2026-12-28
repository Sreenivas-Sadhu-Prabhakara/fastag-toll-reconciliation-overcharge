package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/fastag-toll-reconciliation-overcharge/internal/toll"
)

// Figures here are made up for the tests.

func newTestServer(t *testing.T) (*Server, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "book.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	s := NewServer(store, fstest.MapFS{"index.html": {Data: []byte("<html></html>")}})
	s.now = func() time.Time { return time.Date(2026, 5, 20, 12, 0, 0, 0, time.UTC) }
	return s, path
}

func call(t *testing.T, s *Server, method, url, body string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, url, strings.NewReader(body))
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func ok(t *testing.T, code int, out map[string]any) {
	t.Helper()
	if code != http.StatusOK {
		t.Fatalf("status %d: %v", code, out)
	}
}

const stmt = "Transaction Date Time,Vehicle Number,Plaza Name,Transaction ID,Description,Debit,Credit\n" +
	"12-04-2026 10:00,MH12AB1234,Alpha,T1,Toll,470.00,\n" +
	"12-04-2026 10:05,MH12AB1234,Alpha,T2,Toll,470.00,\n"

func setUp(t *testing.T, s *Server, verified bool) {
	t.Helper()
	mustCall(t, s, "PUT", "/api/vehicle", `{"reg":"MH 12 AB 1234","tags":"","class":"2 axle","tagClass":"","note":"","was":""}`)
	v := "false"
	if verified {
		v = "true"
	}
	mustCall(t, s, "PUT", "/api/plaza", `{"was":"","name":"Alpha","aliases":"","fees":[{"class":"2 axle","from":"2026-04-01","amount":"300","source":"fee board","verified":`+v+`},{"class":"4 to 6 axle","from":"2026-04-01","amount":"470","source":"fee board","verified":`+v+`}]}`)
}

func TestImportPreviewSavesNothing(t *testing.T) {
	s, path := newTestServer(t)
	setUp(t, s, true)
	code, out := call(t, s, "POST", "/api/import?file=apr.csv&preview=1", stmt)
	ok(t, code, out)
	if out["result"].(map[string]any)["added"].(float64) != 2 {
		t.Fatalf("%v", out)
	}
	var lines int
	s.store.Read(func(b *toll.Book) { lines = len(b.Txns) })
	if lines != 0 {
		t.Fatal("a preview must not save lines")
	}
	mustCall(t, s, "POST", "/api/import?file=apr.csv", stmt)
	code, out = call(t, s, "POST", "/api/import?file=apr.csv", stmt)
	ok(t, code, out)
	if r := out["result"].(map[string]any); r["added"].(float64) != 0 || r["already"].(float64) != 2 {
		t.Fatalf("second import %v", r)
	}
	raw, _ := os.ReadFile(path)
	if !strings.Contains(string(raw), "T1") {
		t.Fatal("not on disk")
	}
}

func TestImportRefusalIsLoud(t *testing.T) {
	s, _ := newTestServer(t)
	code, out := call(t, s, "POST", "/api/import", "Date,Amount\n04/13/2026,300\n")
	if code != http.StatusBadRequest || !strings.Contains(out["error"].(string), "month first") {
		t.Fatalf("%d %v", code, out)
	}
	if code, _ := call(t, s, "POST", "/api/import?vehicle=XX99", stmt); code != http.StatusBadRequest {
		t.Fatal("a fallback truck not on the list must be refused")
	}
}

// Trap 24: correcting a fee names the lines it re-reads, the raised one too.
func TestFeeCorrectionPreviewNamesChangedLines(t *testing.T) {
	s, _ := newTestServer(t)
	setUp(t, s, true)
	mustCall(t, s, "POST", "/api/import?file=apr.csv", stmt)
	var key string
	s.store.Read(func(b *toll.Book) {
		for _, r := range toll.Analyse(b, s.now()).Rows {
			if r.Ref == "T1" {
				key = r.Key
			}
		}
	})
	mustCall(t, s, "POST", "/api/events", `{"txns":["`+key+`"],"kind":"raised","on":"2026-05-19","ref":"C1","note":""}`)
	body := `{"was":"Alpha","name":"Alpha","aliases":"","fees":[{"class":"2 axle","from":"2026-04-01","amount":"470","source":"corrected","verified":true}]}`
	code, out := call(t, s, "PUT", "/api/plaza?dryRun=1", body)
	ok(t, code, out)
	changes := out["changes"].([]any)
	if len(changes) != 2 {
		t.Fatalf("both tolls are re-read: %v", changes)
	}
	raisedNamed := false
	for _, c := range changes {
		raisedNamed = raisedNamed || strings.Contains(c.(map[string]any)["raised"].(string), "C1")
	}
	if !raisedNamed {
		t.Fatal("the already-raised line must be named")
	}
	var fee toll.Money
	s.store.Read(func(b *toll.Book) { fee = b.Plazas[0].Fees[0].Amount })
	if fee != 30000 {
		t.Fatal("a dry run must not save")
	}
}

func TestBulkEventsAllOrNothing(t *testing.T) {
	s, _ := newTestServer(t)
	setUp(t, s, false)
	mustCall(t, s, "POST", "/api/import?file=apr.csv", stmt)
	var keys []string
	s.store.Read(func(b *toll.Book) {
		for _, r := range toll.Analyse(b, s.now()).Rows {
			keys = append(keys, r.Key)
		}
	})
	// T2 is a duplicate (not a draft); T1 is a wrong-class claim on an unchecked fee (a draft).
	code, out := call(t, s, "POST", "/api/events", `{"txns":["`+keys[1]+`","`+keys[0]+`"],"kind":"raised","on":"2026-05-19","ref":"C1","note":""}`)
	if code != http.StatusBadRequest || !strings.Contains(out["error"].(string), "draft") {
		t.Fatalf("%d %v", code, out)
	}
	var events int
	s.store.Read(func(b *toll.Book) { events = len(b.Events) })
	if events != 0 {
		t.Fatal("a refused batch must record nothing")
	}
}

func TestReadsAnswer(t *testing.T) {
	s, _ := newTestServer(t)
	setUp(t, s, true)
	mustCall(t, s, "POST", "/api/import?file=apr.csv", stmt)
	for _, u := range []string{"/api/state", "/api/analysis", "/api/analysis?show=all", "/api/notes", "/api/cost", "/api/notices"} {
		mustCall(t, s, "GET", u, "")
	}
	if code, _ := call(t, s, "GET", "/api/analysis?show=nope", ""); code != http.StatusBadRequest {
		t.Fatal("unknown view must be refused")
	}
	_, out := call(t, s, "GET", "/api/notes", "")
	notes := out["notes"].([]any)
	if len(notes) != 1 || notes[0].(map[string]any)["total"].(float64) != 47000+17000 {
		t.Fatalf("note total: T2 duplicate ₹470 + T1 excess ₹170: %v", notes)
	}
	req := httptest.NewRequest("GET", "/api/lines.csv", nil)
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if !strings.Contains(rec.Body.String(), "wrong-class") {
		t.Fatal("CSV export")
	}
}

func TestSettingsRefuseAWideTolerance(t *testing.T) {
	s, _ := newTestServer(t)
	code, _ := call(t, s, "PUT", "/api/settings", `{"fleet":"x","duplicateMinutes":30,"reversalDays":60,"tolerance":"50","disputeDays":0,"upiPercent":125,"enoticePercent":200}`)
	if code != http.StatusBadRequest {
		t.Fatal("₹50 tolerance must be refused")
	}
	code, _ = call(t, s, "PUT", "/api/settings", `{"fleet":"x","duplicateMinutes":30,"reversalDays":60,"tolerance":"1,5","disputeDays":0,"upiPercent":125,"enoticePercent":200}`)
	if code != http.StatusBadRequest {
		t.Fatal("a comma as decimal must be refused")
	}
}

func TestNoticeFlow(t *testing.T) {
	s, _ := newTestServer(t)
	mustCall(t, s, "POST", "/api/notice", `{"vehicle":"MH12AB1234","plaza":"Alpha","passed":"2026-05-19T09:00","issued":"2026-05-19T18:00","fee":"300","demanded":"600","ref":"EN1"}`)
	_, out := call(t, s, "GET", "/api/notices", "")
	c := out["clocks"].([]any)[0].(map[string]any)
	if c["stage"] != "plain-fee" || c["dueNow"].(float64) != 30000 {
		t.Fatalf("%v", c)
	}
	mustCall(t, s, "POST", "/api/notice/step", `{"id":1,"kind":"paid","at":"2026-05-20T10:00","amount":"300","outcome":"","ref":"","note":""}`)
	_, out = call(t, s, "GET", "/api/notices", "")
	if out["clocks"].([]any)[0].(map[string]any)["stage"] != "paid" {
		t.Fatal("paid")
	}
}

func mustCall(t *testing.T, s *Server, method, url, body string) map[string]any {
	t.Helper()
	code, out := call(t, s, method, url, body)
	ok(t, code, out)
	return out
}
