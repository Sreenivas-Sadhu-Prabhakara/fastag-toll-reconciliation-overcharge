package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/fastag-toll-reconciliation-overcharge/internal/toll"
)

// maxBodyBytes caps every request body. A year of FASTag lines for a small
// fleet is well inside it.
const maxBodyBytes = 16 << 20

// Server wires the local web interface and the JSON API over one Store. The
// interface is served from the binary and talks to /api on the same loopback
// address; there is no other origin and no outbound request.
type Server struct {
	store *Store
	ui    fs.FS
	mux   *http.ServeMux
	now   func() time.Time
}

// NewServer builds the router.
func NewServer(store *Store, ui fs.FS) *Server {
	s := &Server{store: store, ui: ui, mux: http.NewServeMux(), now: toll.Now}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Frame-Options", "DENY")
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.Handle("GET /", http.FileServerFS(s.ui))
	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/analysis", s.handleAnalysis)
	s.mux.HandleFunc("GET /api/notes", s.handleNotes)
	s.mux.HandleFunc("GET /api/cost", s.handleCost)
	s.mux.HandleFunc("GET /api/notices", s.handleNotices)
	s.mux.HandleFunc("GET /api/lines.csv", s.handleLinesCSV)
	s.mux.HandleFunc("GET /api/cost.csv", s.handleCostCSV)

	s.mux.HandleFunc("POST /api/import", s.handleImport)
	s.mux.HandleFunc("POST /api/import/remove", s.handleRemoveImport)
	s.mux.HandleFunc("PUT /api/vehicle", s.handlePutVehicle)
	s.mux.HandleFunc("DELETE /api/vehicle", s.handleDeleteVehicle)
	s.mux.HandleFunc("PUT /api/trip", s.handlePutTrip)
	s.mux.HandleFunc("DELETE /api/trip", s.handleDeleteTrip)
	s.mux.HandleFunc("PUT /api/plaza", s.handlePutPlaza)
	s.mux.HandleFunc("DELETE /api/plaza", s.handleDeletePlaza)
	s.mux.HandleFunc("POST /api/events", s.handleEvents)
	s.mux.HandleFunc("POST /api/notice", s.handleNotice)
	s.mux.HandleFunc("POST /api/notice/step", s.handleNoticeStep)
	s.mux.HandleFunc("PUT /api/settings", s.handleSettings)
}

// ---------- reads ----------

type stateResponse struct {
	Now      string           `json:"now"`
	DataFile string           `json:"dataFile"`
	Fleet    string           `json:"fleet"`
	Settings toll.Settings    `json:"settings"`
	Vehicles []toll.Vehicle   `json:"vehicles"`
	Trips    []toll.Trip      `json:"trips"`
	Plazas   []toll.Plaza     `json:"plazas"`
	Imports  []toll.Imported  `json:"imports"`
	Rules    []toll.Rule      `json:"rules"`
	Roles    []string         `json:"roles"`
	Counts   toll.Counts      `json:"counts"`
	Lines    int              `json:"lines"`
	Defaults map[string]int64 `json:"defaults"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	now := s.now()
	out := stateResponse{Now: toll.FormatStamp(now, false), DataFile: s.store.Path(), Rules: toll.Rules(), Roles: toll.Roles,
		Defaults: map[string]int64{"duplicateMinutes": toll.DefaultDuplicateWindow, "reversalDays": toll.DefaultReversalDays, "upiPercent": toll.DefaultUPIPercent, "enoticePercent": toll.DefaultENoticePercent}}
	s.store.Read(func(b *toll.Book) {
		out.Fleet, out.Settings = b.Fleet, b.Settings
		out.Vehicles = append([]toll.Vehicle{}, b.Vehicles...)
		out.Trips = append([]toll.Trip{}, b.Trips...)
		out.Plazas = append([]toll.Plaza{}, b.Plazas...)
		out.Imports = append([]toll.Imported{}, b.Imports...)
		out.Lines = len(b.Txns)
		out.Counts = toll.Analyse(b, now).Counts
	})
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) analysis() (toll.Analysis, *toll.Book) {
	var a toll.Analysis
	var copyOf *toll.Book
	s.store.Read(func(b *toll.Book) {
		a = toll.Analyse(b, s.now())
		copyOf, _ = clone(b)
	})
	return a, copyOf
}

func (s *Server) handleAnalysis(w http.ResponseWriter, r *http.Request) {
	a, _ := s.analysis()
	show := r.URL.Query().Get("show")
	keep := func(row toll.Row) bool { return true }
	switch show {
	case "", "attention":
		keep = func(row toll.Row) bool {
			if row.Net > 0 && row.Status.Open() {
				return true
			}
			for _, f := range row.Flags {
				if f.Level == "check" && row.Status == toll.StatusOpen {
					return true
				}
			}
			return false
		}
	case "claims":
		keep = func(row toll.Row) bool { return row.Net > 0 && row.Status.Open() }
	case "unmatched":
		keep = func(row toll.Row) bool {
			return row.Kind == toll.KindToll && (row.VehicleID == "" || row.PlazaID == "")
		}
	case "notchecked":
		keep = func(row toll.Row) bool { return row.Verdict == toll.VNoFee }
	case "closed":
		keep = func(row toll.Row) bool { return row.Status != toll.StatusOpen }
	case "all":
	default:
		writeError(w, http.StatusBadRequest, fmt.Errorf("%q is not a view", show))
		return
	}
	rows := []toll.Row{}
	for _, row := range a.Rows {
		if keep(row) {
			rows = append(rows, row)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"counts": a.Counts, "rows": rows, "total": len(a.Rows)})
}

func (s *Server) handleNotes(w http.ResponseWriter, r *http.Request) {
	a, b := s.analysis()
	writeJSON(w, http.StatusOK, map[string]any{"notes": toll.Notes(a), "fleet": b.Fleet, "prepared": toll.FormatStamp(s.now(), false), "disputeDays": b.Settings.DisputeDays})
}

func (s *Server) handleCost(w http.ResponseWriter, r *http.Request) {
	a, b := s.analysis()
	writeJSON(w, http.StatusOK, toll.Costs(b, a))
}

func (s *Server) handleNotices(w http.ResponseWriter, r *http.Request) {
	a, b := s.analysis()
	writeJSON(w, http.StatusOK, map[string]any{"now": toll.FormatStamp(s.now(), false), "clocks": toll.Clocks(b, a, s.now())})
}

func (s *Server) handleLinesCSV(w http.ResponseWriter, r *http.Request) {
	a, _ := s.analysis()
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="fastag-lines.csv"`)
	_ = toll.WriteRowsCSV(w, a)
}

func (s *Server) handleCostCSV(w http.ResponseWriter, r *http.Request) {
	a, b := s.analysis()
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="fastag-toll-cost.csv"`)
	_ = toll.WriteCostCSV(w, toll.Costs(b, a))
}

// ---------- writes ----------

// change is one statement line whose reading a write would alter.
type change struct {
	When   string `json:"when"`
	Line   string `json:"line"`
	Before string `json:"before"`
	After  string `json:"after"`
	Raised string `json:"raised,omitempty"`
}

func summary(r toll.Row) string {
	s := string(r.Verdict)
	if s == "" {
		s = string(r.Kind)
	}
	s += ", owed " + r.Net.String()
	if r.VehicleReg != "" {
		s += ", truck " + r.VehicleReg
	} else {
		s += ", no truck"
	}
	if r.TripID != "" {
		s += ", trip " + r.TripID
	}
	return s
}

// diff names every line whose verdict, claim, truck or trip a write changes,
// so the owner sees before saving which past tolls a corrected fee or trip
// re-reads — including those already raised at the old figure.
func diff(before, after toll.Analysis) []change {
	was := map[string]toll.Row{}
	for _, r := range before.Rows {
		was[r.Key] = r
	}
	out := []change{}
	for _, r := range after.Rows {
		old, ok := was[r.Key]
		if !ok {
			continue
		}
		if b, a := summary(old), summary(r); b != a {
			c := change{When: r.When, Line: fmt.Sprintf("%s at %s, %s", r.Amount, strings.TrimSpace(r.Plaza), strings.TrimSpace(r.Vehicle+" "+r.Tag)), Before: b, After: a}
			if r.Status == toll.StatusRaised {
				c.Raised = r.StatusNote
			}
			out = append(out, c)
		}
	}
	return out
}

// write applies fn, or with ?dryRun=1 only reports what it would change.
func (s *Server) write(w http.ResponseWriter, r *http.Request, fn func(b *toll.Book) error) {
	now := s.now()
	var before toll.Analysis
	s.store.Read(func(b *toll.Book) { before = toll.Analyse(b, now) })
	if r.URL.Query().Get("dryRun") == "1" {
		next, err := s.store.Try(fn)
		if err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"dryRun": true, "changes": diff(before, toll.Analyse(next, now))})
		return
	}
	var after toll.Analysis
	if err := s.store.Write(func(b *toll.Book) error {
		if err := fn(b); err != nil {
			return err
		}
		after = toll.Analyse(b, now)
		return nil
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"saved": true, "changes": diff(before, after)})
}

type importResponse struct {
	toll.Parsed
	Preview bool          `json:"preview"`
	Result  toll.Imported `json:"result"`
}

func (s *Server) handleImport(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, fmt.Errorf("that file is too large to import: %w", err))
		return
	}
	q := r.URL.Query()
	file := strings.TrimSpace(q.Get("file"))
	if file == "" {
		file = "statement"
	}
	overrides := map[string]string{}
	for _, role := range toll.Roles {
		if q.Has("col." + role) {
			overrides[role] = q.Get("col." + role)
		}
	}
	vehicle := strings.TrimSpace(q.Get("vehicle"))
	if vehicle != "" {
		known := false
		s.store.Read(func(b *toll.Book) {
			for _, v := range b.Vehicles {
				known = known || v.ID() == toll.Key(vehicle)
			}
		})
		if !known {
			writeError(w, http.StatusBadRequest, fmt.Errorf("%s is not a truck on your list", vehicle))
			return
		}
	}
	parsed, err := toll.ParseStatement(strings.NewReader(string(body)), file, overrides, vehicle)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error(), "warnings": parsed.Warnings, "headers": parsed.Headers, "mapping": parsed.Mapping})
		return
	}
	out := importResponse{Parsed: parsed, Preview: q.Get("preview") == "1"}
	merge := func(b *toll.Book) error { out.Result = b.Merge(parsed, file, s.now()); return nil }
	if out.Preview {
		if _, err := s.store.Try(merge); err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, http.StatusOK, out)
		return
	}
	if err := s.store.Write(merge); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleRemoveImport(w http.ResponseWriter, r *http.Request) {
	batch, err := strconv.Atoi(r.URL.Query().Get("batch"))
	if err != nil {
		writeError(w, http.StatusBadRequest, errors.New("which import?"))
		return
	}
	s.write(w, r, func(b *toll.Book) error { _, err := b.RemoveImport(batch); return err })
}

type vehicleIn struct {
	Was      string `json:"was"`
	Reg      string `json:"reg"`
	Tags     string `json:"tags"`
	Class    string `json:"class"`
	TagClass string `json:"tagClass"`
	Note     string `json:"note"`
}

func splitList(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == '\n' || r == ';' })
}

func (s *Server) handlePutVehicle(w http.ResponseWriter, r *http.Request) {
	var in vehicleIn
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.write(w, r, func(b *toll.Book) error {
		if in.Was != "" && toll.Key(in.Was) != toll.Key(in.Reg) {
			trips := []toll.Trip{}
			for _, t := range b.Trips {
				if t.Vehicle == toll.Key(in.Was) {
					t.Vehicle = toll.Key(in.Reg)
					trips = append(trips, t)
				}
			}
			if err := b.RemoveVehicle(in.Was); err != nil {
				return err
			}
			if err := b.PutVehicle(toll.Vehicle{Reg: in.Reg, Tags: splitList(in.Tags), Class: in.Class, TagClass: in.TagClass, Note: in.Note}); err != nil {
				return err
			}
			for _, t := range trips {
				if err := b.PutTrip(t); err != nil {
					return err
				}
			}
			return nil
		}
		return b.PutVehicle(toll.Vehicle{Reg: in.Reg, Tags: splitList(in.Tags), Class: in.Class, TagClass: in.TagClass, Note: in.Note})
	})
}

func (s *Server) handleDeleteVehicle(w http.ResponseWriter, r *http.Request) {
	reg := r.URL.Query().Get("reg")
	s.write(w, r, func(b *toll.Book) error { return b.RemoveVehicle(reg) })
}

type tripIn struct {
	Was     string `json:"was"`
	ID      string `json:"id"`
	Vehicle string `json:"vehicle"`
	From    string `json:"from"`
	To      string `json:"to"`
	Route   string `json:"route"`
	Note    string `json:"note"`
}

func (s *Server) handlePutTrip(w http.ResponseWriter, r *http.Request) {
	var in tripIn
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	from, err := toll.ParseLocal(in.From)
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("trip start: %w", err))
		return
	}
	to, err := toll.ParseLocal(in.To)
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("trip end: %w", err))
		return
	}
	s.write(w, r, func(b *toll.Book) error {
		if in.Was != "" && toll.Key(in.Was) != toll.Key(in.ID) {
			if err := b.RemoveTrip(in.Was); err != nil {
				return err
			}
		}
		return b.PutTrip(toll.Trip{ID: in.ID, Vehicle: in.Vehicle, From: from, To: to, Route: splitList(in.Route), Note: strings.TrimSpace(in.Note)})
	})
}

func (s *Server) handleDeleteTrip(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	s.write(w, r, func(b *toll.Book) error { return b.RemoveTrip(id) })
}

type feeIn struct {
	Class    string `json:"class"`
	From     string `json:"from"`
	Amount   string `json:"amount"`
	Source   string `json:"source"`
	Verified bool   `json:"verified"`
}

type plazaIn struct {
	Was     string  `json:"was"`
	Name    string  `json:"name"`
	Aliases string  `json:"aliases"`
	Fees    []feeIn `json:"fees"`
}

func (s *Server) handlePutPlaza(w http.ResponseWriter, r *http.Request) {
	var in plazaIn
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	p := toll.Plaza{Name: in.Name, Aliases: splitList(in.Aliases), Fees: []toll.Fee{}}
	for i, f := range in.Fees {
		if strings.TrimSpace(f.Class+f.From+f.Amount+f.Source) == "" {
			continue // an empty row the form left
		}
		from, err := toll.ParseDay(f.From)
		if err != nil {
			writeError(w, http.StatusBadRequest, fmt.Errorf("fee row %d: %w", i+1, err))
			return
		}
		amount, err := toll.ParseRupees(f.Amount)
		if err != nil {
			writeError(w, http.StatusBadRequest, fmt.Errorf("fee row %d: %w", i+1, err))
			return
		}
		p.Fees = append(p.Fees, toll.Fee{Class: f.Class, From: from, Amount: amount, Source: f.Source, Verified: f.Verified})
	}
	s.write(w, r, func(b *toll.Book) error {
		if in.Was != "" && toll.PlazaKey(in.Was) != toll.PlazaKey(in.Name) {
			if err := b.RemovePlaza(in.Was); err != nil {
				return err
			}
		}
		return b.PutPlaza(p)
	})
}

func (s *Server) handleDeletePlaza(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	s.write(w, r, func(b *toll.Book) error { return b.RemovePlaza(name) })
}

type eventsIn struct {
	Txns []string `json:"txns"`
	Kind string   `json:"kind"`
	On   string   `json:"on"`
	Ref  string   `json:"ref"`
	Note string   `json:"note"`
}

// handleEvents records one step on one line, or on every line of a dispute
// note at once. All of them are recorded or none is.
func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	var in eventsIn
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if len(in.Txns) == 0 {
		writeError(w, http.StatusBadRequest, errors.New("no line chosen"))
		return
	}
	on, err := toll.ParseDay(in.On)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	now := s.now()
	err = s.store.Write(func(b *toll.Book) error {
		for _, key := range in.Txns {
			if _, err := b.AddEvent(toll.Event{Txn: key, Kind: in.Kind, On: on, Ref: in.Ref, Note: in.Note}, now); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"saved": len(in.Txns)})
}

type noticeIn struct {
	Vehicle  string `json:"vehicle"`
	Plaza    string `json:"plaza"`
	Passed   string `json:"passed"`
	Issued   string `json:"issued"`
	Fee      string `json:"fee"`
	Demanded string `json:"demanded"`
	Ref      string `json:"ref"`
}

func (s *Server) handleNotice(w http.ResponseWriter, r *http.Request) {
	var in noticeIn
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	n := toll.Notice{Vehicle: in.Vehicle, Plaza: in.Plaza, Ref: in.Ref}
	var err error
	if n.Issued, err = toll.ParseLocal(in.Issued); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("issued: %w", err))
		return
	}
	if strings.TrimSpace(in.Passed) != "" {
		if n.Passed, err = toll.ParseLocal(in.Passed); err != nil {
			writeError(w, http.StatusBadRequest, fmt.Errorf("passage: %w", err))
			return
		}
	}
	if n.Fee, err = toll.ParseRupees(in.Fee); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("fee %w", err))
		return
	}
	if strings.TrimSpace(in.Demanded) != "" {
		if n.Demanded, err = toll.ParseRupees(in.Demanded); err != nil {
			writeError(w, http.StatusBadRequest, fmt.Errorf("amount asked %w", err))
			return
		}
	}
	now := s.now()
	if err := s.store.Write(func(b *toll.Book) error { _, err := b.AddNotice(n, now); return err }); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"saved": true})
}

type stepIn struct {
	ID      int    `json:"id"`
	Kind    string `json:"kind"`
	At      string `json:"at"`
	Amount  string `json:"amount"`
	Outcome string `json:"outcome"`
	Ref     string `json:"ref"`
	Note    string `json:"note"`
}

func (s *Server) handleNoticeStep(w http.ResponseWriter, r *http.Request) {
	var in stepIn
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	at, err := toll.ParseLocal(in.At)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	step := toll.NoticeStep{Kind: in.Kind, At: at, Outcome: in.Outcome, Ref: strings.TrimSpace(in.Ref), Note: strings.TrimSpace(in.Note)}
	if strings.TrimSpace(in.Amount) != "" {
		if step.Amount, err = toll.ParseRupees(in.Amount); err != nil {
			writeError(w, http.StatusBadRequest, fmt.Errorf("amount %w", err))
			return
		}
	}
	now := s.now()
	if err := s.store.Write(func(b *toll.Book) error { return b.AddNoticeStep(in.ID, step, now) }); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"saved": true})
}

type settingsIn struct {
	Fleet            string `json:"fleet"`
	DuplicateMinutes int    `json:"duplicateMinutes"`
	ReversalDays     int    `json:"reversalDays"`
	Tolerance        string `json:"tolerance"`
	DisputeDays      int    `json:"disputeDays"`
	UPIPercent       int64  `json:"upiPercent"`
	ENoticePercent   int64  `json:"enoticePercent"`
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	var in settingsIn
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	tol := toll.Money(0)
	if strings.TrimSpace(in.Tolerance) != "" {
		var err error
		if tol, err = toll.ParseRupees(in.Tolerance); err != nil {
			writeError(w, http.StatusBadRequest, fmt.Errorf("tolerance %w", err))
			return
		}
	}
	set := toll.Settings{DuplicateMinutes: in.DuplicateMinutes, ReversalDays: in.ReversalDays, Tolerance: tol,
		DisputeDays: in.DisputeDays, UPIPercent: in.UPIPercent, ENoticePercent: in.ENoticePercent}
	if err := toll.ValidateSettings(set); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.write(w, r, func(b *toll.Book) error {
		b.Fleet, b.Settings = strings.TrimSpace(in.Fleet), set
		return nil
	})
}

// ---------- plumbing ----------

func decodeBody(r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(true)
	_ = enc.Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
