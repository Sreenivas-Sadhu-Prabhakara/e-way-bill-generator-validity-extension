package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/e-way-bill-generator-validity-extension/internal/ewb"
)

const maxBodyBytes = 1 << 20

// Server is the local web interface and its JSON API over one Store.
type Server struct {
	store *Store
	ui    fs.FS
	now   func() time.Time
	mux   *http.ServeMux
}

// NewServer builds the router. now is the clock, so tests can fix it.
func NewServer(store *Store, ui fs.FS, now func() time.Time) *Server {
	s := &Server{store: store, ui: ui, now: now, mux: http.NewServeMux()}
	s.mux.Handle("GET /", http.FileServerFS(ui))
	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/reminders.ics", s.handleICS)
	s.mux.HandleFunc("POST /api/prepare", s.handlePrepare)
	s.mux.HandleFunc("POST /api/bills", s.handleAddBill)
	s.mux.HandleFunc("POST /api/events", s.handleAddEvent)
	s.mux.HandleFunc("PUT /api/params", s.handleParams)
	s.mux.HandleFunc("POST /api/confirm", s.handleConfirm)
	s.mux.HandleFunc("PUT /api/state-limits", s.handleStateLimits)
	s.mux.HandleFunc("PUT /api/exempt", s.handleExempt)
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		// Another site open in the same browser must not be able to write
		// to this book: JSON only (which forces a CORS preflight), and never
		// a cross-site request.
		mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if mt != "application/json" || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
			writeError(w, http.StatusForbidden, errors.New("writes are accepted only as JSON from this tool's own page"))
			return
		}
	}
	s.mux.ServeHTTP(w, r)
}

type stateOption struct {
	Code int    `json:"code"`
	Name string `json:"name"`
}

type stateResponse struct {
	Now         time.Time                   `json:"now"`
	DataFile    string                      `json:"dataFile"`
	Params      ewb.Params                  `json:"params"`
	Defaults    ewb.Params                  `json:"defaults"`
	Sources     []ewb.Source                `json:"sources"`
	ConfirmedAt time.Time                   `json:"confirmedAt"`
	StateLimits []ewb.StateLimit            `json:"stateLimits"`
	Exempt      []ewb.ExemptGoods           `json:"exempt"`
	States      []stateOption               `json:"states"`
	Board       []ewb.Status                `json:"board"`
	SubTypes    map[string]map[int][]string `json:"subTypes"`
	SubNames    map[int]string              `json:"subNames"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	now := s.now()
	out := stateResponse{Now: now, DataFile: s.store.Path(), Defaults: ewb.DefaultParams(), Sources: ewb.Sources,
		SubTypes: ewb.SubTypes, SubNames: ewb.SubTypeNames}
	for code, name := range ewb.States {
		out.States = append(out.States, stateOption{code, name})
	}
	sort.Slice(out.States, func(i, j int) bool { return out.States[i].Code < out.States[j].Code })
	s.store.Read(func(b *ewb.Book) {
		out.Params, out.ConfirmedAt = b.Params, b.ConfirmedAt
		out.StateLimits = append([]ewb.StateLimit{}, b.StateLimits...)
		out.Exempt = append([]ewb.ExemptGoods{}, b.Exempt...)
		out.Board = b.Board(now)
	})
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleICS(w http.ResponseWriter, r *http.Request) {
	now := s.now()
	var body string
	s.store.Read(func(b *ewb.Book) { body = ewb.ICS(b.Board(now), now, b.Params.RemindLeadHours) })
	w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="e-way-bill-reminders.ics"`)
	_, _ = io.WriteString(w, body)
}

type prepareResponse struct {
	Result  ewb.Result      `json:"result"`
	Request *ewb.GenRequest `json:"request"`
	// Draft says why no request is given even though the consignment is ready.
	Draft string `json:"draft"`
}

func (s *Server) handlePrepare(w http.ResponseWriter, r *http.Request) {
	var c ewb.Consignment
	if err := decodeBody(r, &c); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var out prepareResponse
	s.store.Read(func(b *ewb.Book) {
		out.Result = ewb.Prepare(c, b.Params, b.StateLimits, b.Exempt, s.now())
		if !out.Result.Ready {
			return
		}
		if !b.Confirmed() {
			out.Draft = "The settings have not been confirmed against the rules in force. Open Settings & rules, check each figure, and confirm; the request body is given only after that."
			return
		}
		if g, ok := ewb.BuildGenRequest(c, out.Result); ok {
			out.Request = &g
		}
	})
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleAddBill(w http.ResponseWriter, r *http.Request) {
	var in ewb.BillInput
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var bill ewb.Bill
	err := s.store.Write(func(b *ewb.Book) error {
		var err error
		bill, err = b.AddBill(in, s.now())
		return err
	})
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err)
		return
	}
	writeJSON(w, http.StatusCreated, bill)
}

func (s *Server) handleAddEvent(w http.ResponseWriter, r *http.Request) {
	var in ewb.EventInput
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var ev ewb.Event
	err := s.store.Write(func(b *ewb.Book) error {
		var err error
		ev, err = b.AddEvent(in, s.now())
		return err
	})
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err)
		return
	}
	writeJSON(w, http.StatusCreated, ev)
}

func (s *Server) handleParams(w http.ResponseWriter, r *http.Request) {
	var p ewb.Params
	if err := decodeBody(r, &p); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(b *ewb.Book) error { return b.SetParams(p) }); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) handleConfirm(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Checked bool `json:"checked"`
	}
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if !in.Checked {
		writeError(w, http.StatusUnprocessableEntity, errors.New("tick that you have checked each figure first"))
		return
	}
	now := s.now()
	if err := s.store.Write(func(b *ewb.Book) error { b.ConfirmedAt = now; return nil }); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]time.Time{"confirmedAt": now})
}

func (s *Server) handleStateLimits(w http.ResponseWriter, r *http.Request) {
	var in []ewb.StateLimit
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	seen := map[int]bool{}
	for i := range in {
		in[i].Source = strings.TrimSpace(in[i].Source)
		if err := ewb.CheckStateLimit(in[i]); err != nil {
			writeError(w, http.StatusUnprocessableEntity, err)
			return
		}
		if seen[in[i].State] {
			writeError(w, http.StatusUnprocessableEntity, fmt.Errorf("%s is entered twice", ewb.States[in[i].State]))
			return
		}
		seen[in[i].State] = true
	}
	if err := s.store.Write(func(b *ewb.Book) error { b.StateLimits = append([]ewb.StateLimit{}, in...); return nil }); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, in)
}

func (s *Server) handleExempt(w http.ResponseWriter, r *http.Request) {
	var in []ewb.ExemptGoods
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	seen := map[string]bool{}
	for i := range in {
		in[i].HSNPrefix = ewb.MatchKey(in[i].HSNPrefix)
		in[i].Description, in[i].Source = strings.TrimSpace(in[i].Description), strings.TrimSpace(in[i].Source)
		if err := ewb.CheckExemptGoods(in[i]); err != nil {
			writeError(w, http.StatusUnprocessableEntity, err)
			return
		}
		if seen[in[i].HSNPrefix] {
			writeError(w, http.StatusUnprocessableEntity, fmt.Errorf("HSN %s is on the list twice", in[i].HSNPrefix))
			return
		}
		seen[in[i].HSNPrefix] = true
	}
	if err := s.store.Write(func(b *ewb.Book) error { b.Exempt = append([]ewb.ExemptGoods{}, in...); return nil }); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, in)
}

func decodeBody(r *http.Request, target any) error {
	d := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	d.DisallowUnknownFields()
	if err := d.Decode(target); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	raw, err := json.Marshal(payload)
	if err != nil { // never an empty 200 the page would read as success
		status, raw = http.StatusInternalServerError, []byte(`{"error":"the tool could not encode its answer"}`)
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(append(raw, '\n'))
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
