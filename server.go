package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/batchslip-rmc-dispatch-mix-design-log/internal/batch"
)

const maxBodyBytes = 1 << 20

// Server wires the local web interface and the JSON API over one Store.
type Server struct {
	store *Store
	ui    fs.FS
	now   func() time.Time
	mux   *http.ServeMux
}

// NewServer builds the router. now is the clock; tests pass a fixed one.
func NewServer(store *Store, ui fs.FS, now func() time.Time) *Server {
	s := &Server{store: store, ui: ui, now: now, mux: http.NewServeMux()}
	s.mux.Handle("GET /", http.FileServerFS(ui))
	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/day", s.handleDay)
	s.mux.HandleFunc("GET /api/customers", s.handleCustomers)
	s.mux.HandleFunc("GET /api/verify", s.handleVerify)
	s.mux.HandleFunc("GET /api/slips.csv", s.handleSlipsCSV)
	s.mux.HandleFunc("GET /api/log.csv", s.handleLogCSV)
	s.mux.HandleFunc("POST /api/mix", s.handleMix)
	s.mux.HandleFunc("POST /api/mix/retire", s.handleRetire)
	s.mux.HandleFunc("POST /api/slip", s.handleSlip)
	s.mux.HandleFunc("POST /api/slip/correct", s.handleCorrect)
	s.mux.HandleFunc("POST /api/slip/void", s.handleVoid)
	s.mux.HandleFunc("PUT /api/settings", s.handleSettings)
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Frame-Options", "DENY")
	// A page on another site that points its own name at 127.0.0.1 must not
	// be able to read the book: answer only to "localhost" or an IP address.
	host := r.Host
	if h, _, err := net.SplitHostPort(r.Host); err == nil {
		host = h
	}
	if !allowedHost(host) {
		writeError(w, http.StatusForbidden, fmt.Errorf("this tool answers only to localhost or an IP address"))
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		// A cross-site form can post text/plain without asking; it cannot post JSON.
		if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/json" {
			writeError(w, http.StatusUnsupportedMediaType, fmt.Errorf("send JSON"))
			return
		}
	}
	s.mux.ServeHTTP(w, r)
}

func allowedHost(h string) bool {
	h = strings.Trim(h, "[]")
	return h == "localhost" || net.ParseIP(h) != nil
}

// ---------- reads ----------

type stateResponse struct {
	Now          batch.Clock        `json:"now"`
	DataFile     string             `json:"dataFile"`
	Settings     batch.Settings     `json:"settings"`
	TolConfirmed bool               `json:"tolConfirmed"`
	Mixes        []batch.MixView    `json:"mixes"`
	Slips        []batch.SlipView   `json:"slips"`
	Customers    []string           `json:"customers"`
	Verify       batch.Verification `json:"verify"`
	Preset       batch.Tolerances   `json:"preset"`
	Classes      []batch.Class      `json:"classes"`
}

// is4926Preset is offered as a starting point only; it is never confirmed on
// the operator's behalf.
var is4926Preset = batch.Tolerances{CementitiousBP: 200, OtherBP: 300,
	Source: "IS 4926:2003 Annex E-1(a), as first printed (Amendment No. 1 not seen: check it)"}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	out := stateResponse{Now: batch.ClockOf(s.now()), DataFile: s.store.Path(), Preset: is4926Preset, Classes: batch.Classes}
	s.store.Read(func(b *batch.Book) {
		out.Settings = b.Settings
		out.TolConfirmed = b.Settings.Tol.Confirmed()
		out.Mixes = b.Mixes()
		out.Slips = b.Slips()
		out.Customers = b.Customers()
		out.Verify = batch.Verify(b.Entries)
	})
	writeJSON(w, http.StatusOK, out)
}

func dateParam(r *http.Request, name string) (batch.Date, error) {
	return batch.ParseDate(r.URL.Query().Get(name))
}

func rangeParams(r *http.Request) (batch.Date, batch.Date, error) {
	from, err := dateParam(r, "from")
	if err != nil {
		return "", "", fmt.Errorf("from: %w", err)
	}
	to, err := dateParam(r, "to")
	if err != nil {
		return "", "", fmt.Errorf("to: %w", err)
	}
	if to < from {
		return "", "", fmt.Errorf("the range ends (%s) before it starts (%s)", to, from)
	}
	return from, to, nil
}

func (s *Server) handleDay(w http.ResponseWriter, r *http.Request) {
	d, err := dateParam(r, "date")
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var out batch.DayReport
	s.store.Read(func(b *batch.Book) { out = b.Day(d) })
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleCustomers(w http.ResponseWriter, r *http.Request) {
	from, to, err := rangeParams(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var out batch.CustomerReport
	s.store.Read(func(b *batch.Book) { out = b.CustomerWise(from, to) })
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleVerify(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.store.Verify())
}

func (s *Server) handleSlipsCSV(w http.ResponseWriter, r *http.Request) {
	from, to, err := rangeParams(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="batch-record-%s-to-%s.csv"`, from, to))
	s.store.Read(func(b *batch.Book) { _ = batch.WriteSlipsCSV(w, b, from, to) })
}

func (s *Server) handleLogCSV(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="batchslip-log.csv"`)
	s.store.Read(func(b *batch.Book) { _ = batch.WriteLogCSV(w, b) })
}

// ---------- writes ----------

type materialRequest struct {
	Name  string `json:"name"`
	Class string `json:"class"`
	Unit  string `json:"unit"`
	PerM3 string `json:"perM3"`
}

type mixRequest struct {
	ReviseOf        string            `json:"reviseOf"`
	Code            string            `json:"code"`
	Grade           string            `json:"grade"`
	Basis           string            `json:"basis"`
	CementType      string            `json:"cementType"`
	MaxAggMM        string            `json:"maxAggMM"`
	TargetSlumpMM   string            `json:"targetSlumpMM"`
	SlumpTolMM      string            `json:"slumpTolMM"`
	MaxWC           string            `json:"maxWC"`
	MinCementitious string            `json:"minCementitious"`
	AdmixtureType   string            `json:"admixtureType"`
	Materials       []materialRequest `json:"materials"`
	ApprovedBy      string            `json:"approvedBy"`
	ApprovedOn      string            `json:"approvedOn"`
	Reference       string            `json:"reference"`
	Change          string            `json:"change"`
}

func optionalFixed(field, raw string) (int64, error) {
	if strings.TrimSpace(raw) == "" {
		return 0, nil
	}
	v, err := batch.ParseFixed(raw, batch.Scale)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", field, err)
	}
	return v, nil
}

func intField(field, raw string) (int, error) {
	v, err := batch.ParseInt(raw)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", field, err)
	}
	return v, nil
}

func (req mixRequest) design() (batch.MixDesign, error) {
	m := batch.MixDesign{Code: req.Code, Grade: req.Grade, Basis: req.Basis, CementType: req.CementType,
		AdmixtureType: req.AdmixtureType, ApprovedBy: req.ApprovedBy, Reference: req.Reference, Change: req.Change}
	var err error
	if m.MaxAggMM, err = intField("nominal maximum aggregate size", req.MaxAggMM); err != nil {
		return m, err
	}
	if m.TargetSlumpMM, err = intField("target slump", req.TargetSlumpMM); err != nil {
		return m, err
	}
	if m.SlumpTolMM, err = intField("slump tolerance", req.SlumpTolMM); err != nil {
		return m, err
	}
	if m.MaxWC, err = optionalFixed("maximum water/cement ratio", req.MaxWC); err != nil {
		return m, err
	}
	if m.MinCementitious, err = optionalFixed("minimum cement content", req.MinCementitious); err != nil {
		return m, err
	}
	if m.ApprovedOn, err = batch.ParseDate(req.ApprovedOn); err != nil {
		return m, fmt.Errorf("approval date: %w", err)
	}
	for i, x := range req.Materials {
		if strings.TrimSpace(x.Name) == "" && strings.TrimSpace(x.PerM3) == "" {
			continue // an empty row the form left behind
		}
		q, err := batch.ParseFixed(x.PerM3, batch.Scale)
		if err != nil {
			return m, fmt.Errorf("material line %d (%s): %w", i+1, x.Name, err)
		}
		m.Materials = append(m.Materials, batch.Material{Name: x.Name, Class: batch.Class(x.Class), Unit: batch.Unit(x.Unit), PerM3: q})
	}
	return m, nil
}

func (s *Server) handleMix(w http.ResponseWriter, r *http.Request) {
	var req mixRequest
	if !readJSON(w, r, &req) {
		return
	}
	m, err := req.design()
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var e batch.Entry
	s.write(w, func(b *batch.Book) (err error) { e, err = b.AddMix(m, req.ReviseOf, s.now()); return }, func() any { return e })
}

type retireRequest struct {
	Code   string `json:"code"`
	From   string `json:"from"`
	Reason string `json:"reason"`
	By     string `json:"by"`
}

func (s *Server) handleRetire(w http.ResponseWriter, r *http.Request) {
	var req retireRequest
	if !readJSON(w, r, &req) {
		return
	}
	from, err := batch.ParseDate(req.From)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var e batch.Entry
	s.write(w, func(b *batch.Book) (err error) {
		e, err = b.RetireMix(req.Code, from, req.Reason, req.By, s.now())
		return
	}, func() any { return e })
}

type slipRequest struct {
	MixCode     string   `json:"mixCode"`
	Customer    string   `json:"customer"`
	Site        string   `json:"site"`
	Vehicle     string   `json:"vehicle"`
	Driver      string   `json:"driver"`
	Operator    string   `json:"operator"`
	BatchedAt   string   `json:"batchedAt"`
	M3          string   `json:"m3"`
	SlumpMM     string   `json:"slumpMM"`
	Actuals     []string `json:"actuals"` // "" means not recorded
	Remark      string   `json:"remark"`
	NewCustomer bool     `json:"newCustomer"`
	MixSeq      int      `json:"mixSeq"`
}

func (req slipRequest) input() (batch.SlipInput, error) {
	in := batch.SlipInput{MixCode: req.MixCode, Customer: req.Customer, Site: req.Site, Vehicle: req.Vehicle,
		Driver: req.Driver, Operator: req.Operator, Remark: req.Remark, NewCustomer: req.NewCustomer, ExpectMixSeq: req.MixSeq}
	var err error
	if strings.TrimSpace(req.BatchedAt) != "" {
		if in.BatchedAt, err = batch.ParseClock(req.BatchedAt); err != nil {
			return in, fmt.Errorf("time of loading: %w", err)
		}
	}
	if in.Litres, err = batch.ParseFixed(req.M3, batch.Scale); err != nil {
		return in, fmt.Errorf("quantity loaded (m3): %w", err)
	}
	if in.SlumpMM, err = intField("estimated slump", req.SlumpMM); err != nil {
		return in, err
	}
	for i, a := range req.Actuals {
		if strings.TrimSpace(a) == "" {
			in.Actuals = append(in.Actuals, batch.Actual{})
			continue
		}
		v, err := batch.ParseFixed(a, batch.Scale)
		if err != nil {
			return in, fmt.Errorf("batched quantity, line %d: %w", i+1, err)
		}
		in.Actuals = append(in.Actuals, batch.Actual{Recorded: true, Value: v})
	}
	return in, nil
}

func (s *Server) handleSlip(w http.ResponseWriter, r *http.Request) {
	var req slipRequest
	if !readJSON(w, r, &req) {
		return
	}
	in, err := req.input()
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var e batch.Entry
	s.write(w, func(b *batch.Book) (err error) { e, err = b.IssueSlip(in, s.now()); return }, func() any { return e })
}

type correctRequest struct {
	slipRequest
	Serial  int    `json:"serial"`
	BasedOn int    `json:"basedOn"`
	Reason  string `json:"reason"`
	By      string `json:"by"`
}

func (s *Server) handleCorrect(w http.ResponseWriter, r *http.Request) {
	var req correctRequest
	if !readJSON(w, r, &req) {
		return
	}
	in, err := req.input()
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var e batch.Entry
	s.write(w, func(b *batch.Book) (err error) {
		e, err = b.CorrectSlip(req.Serial, req.BasedOn, in, req.Reason, req.By, s.now())
		return
	}, func() any { return e })
}

type voidRequest struct {
	Serial  int    `json:"serial"`
	BasedOn int    `json:"basedOn"`
	Reason  string `json:"reason"`
	By      string `json:"by"`
}

func (s *Server) handleVoid(w http.ResponseWriter, r *http.Request) {
	var req voidRequest
	if !readJSON(w, r, &req) {
		return
	}
	var e batch.Entry
	s.write(w, func(b *batch.Book) (err error) {
		e, err = b.VoidSlip(req.Serial, req.BasedOn, req.Reason, req.By, s.now())
		return
	}, func() any { return e })
}

type settingsRequest struct {
	Plant           string `json:"plant"`
	Market          string `json:"market"`
	Prefix          string `json:"prefix"`
	Warning         string `json:"warning"`
	TolCementitious string `json:"tolCementitious"` // per cent, e.g. "2" or "2.00"
	TolOther        string `json:"tolOther"`
	TolSource       string `json:"tolSource"`
	ConfirmBy       string `json:"confirmBy"` // a name here confirms the two figures as they now stand
}

var prefixPattern = regexp.MustCompile(`^[A-Za-z0-9/-]{0,10}$`)

func percentBP(field, raw string) (int64, error) {
	if strings.TrimSpace(raw) == "" {
		return 0, nil
	}
	v, err := batch.ParseFixed(raw, 2)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", field, err)
	}
	if v > 2000 {
		return 0, fmt.Errorf("%s: %s %% is not a batching tolerance", field, batch.FormatFixed(v, 2))
	}
	return v, nil
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	var req settingsRequest
	if !readJSON(w, r, &req) {
		return
	}
	cem, err := percentBP("cement and mineral admixture tolerance", req.TolCementitious)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	other, err := percentBP("aggregate, water and chemical admixture tolerance", req.TolOther)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	req.Prefix = strings.TrimSpace(req.Prefix)
	if !prefixPattern.MatchString(req.Prefix) {
		writeError(w, http.StatusBadRequest, fmt.Errorf("the slip prefix may have up to 10 letters, digits, '-' or '/'"))
		return
	}
	if req.Market != "IN" && req.Market != "PH" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("choose India or the Philippines"))
		return
	}
	for name, v := range map[string]string{"plant": req.Plant, "warning": req.Warning, "source": req.TolSource, "name": req.ConfirmBy} {
		if strings.ContainsAny(v, "\x00\r\n\t") || len(v) > 300 {
			writeError(w, http.StatusBadRequest, fmt.Errorf("the %s has a control character or is too long", name))
			return
		}
	}
	confirm := strings.Join(strings.Fields(req.ConfirmBy), " ")
	if confirm != "" && (cem == 0 || other == 0) {
		writeError(w, http.StatusBadRequest, fmt.Errorf("enter both tolerances before confirming them"))
		return
	}
	now := s.now()
	s.write(w, func(b *batch.Book) error {
		st := &b.Settings
		st.Plant, st.Market, st.Prefix = strings.TrimSpace(req.Plant), req.Market, req.Prefix
		st.Warning = strings.TrimSpace(req.Warning)
		if st.Warning == "" {
			st.Warning = batch.DefaultWarning
		}
		tol := batch.Tolerances{CementitiousBP: cem, OtherBP: other, Source: strings.TrimSpace(req.TolSource)}
		old := st.Tol
		switch {
		case confirm != "":
			tol.ConfirmedBy, tol.ConfirmedOn = confirm, batch.Date(now.Format("2006-01-02"))
		case old.CementitiousBP == cem && old.OtherBP == other && old.Source == tol.Source:
			tol.ConfirmedBy, tol.ConfirmedOn = old.ConfirmedBy, old.ConfirmedOn // unchanged figures stay confirmed
		}
		// Any change to a figure without a name against it leaves it unconfirmed.
		st.Tol = tol
		return nil
	}, func() any { return map[string]bool{"ok": true} })
}

// write runs a change through the store and answers with its result, or with
// the reason it was refused. A customer name that looks like another is a 409
// carrying the names, so the form can offer them.
func (s *Server) write(w http.ResponseWriter, fn func(b *batch.Book) error, result func() any) {
	err := s.store.Write(fn)
	var la *batch.LookAlikeError
	switch {
	case errors.As(err, &la):
		writeJSON(w, http.StatusConflict, map[string]any{"error": err.Error(), "similar": la.Similar})
	case err != nil:
		writeError(w, http.StatusBadRequest, err)
	default:
		writeJSON(w, http.StatusOK, result())
	}
}

func readJSON(w http.ResponseWriter, r *http.Request, into any) bool {
	dec := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("could not read the request: %v", err))
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
