package main

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/aerb-elora-x-ray-service-qa/internal/svc"
)

// maxBodyBytes caps every request body. The interface never sends anything
// large.
const maxBodyBytes = 2 << 20 // 2 MiB

// Server wires the local web interface and the JSON API over one Store.
// Everything is same-origin and there is no outbound request of any kind.
type Server struct {
	store *Store
	ui    fs.FS
	mux   *http.ServeMux
}

// NewServer builds the router.
func NewServer(store *Store, ui fs.FS) *Server {
	s := &Server{store: store, ui: ui, mux: http.NewServeMux()}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.Handle("GET /", http.FileServerFS(s.ui))

	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/board", s.handleBoard)
	s.mux.HandleFunc("GET /api/report", s.handleReport)
	s.mux.HandleFunc("GET /api/verify", s.handleVerify)
	s.mux.HandleFunc("GET /api/log.csv", s.handleExportLog)
	s.mux.HandleFunc("GET /api/machines.csv", s.handleExportMachines)

	s.mux.HandleFunc("PUT /api/machine", s.handlePutMachine)
	s.mux.HandleFunc("POST /api/record", s.handlePostRecord)
	s.mux.HandleFunc("PUT /api/settings", s.handlePutSettings)
}

// ---------- reads ----------

type stateResponse struct {
	Today      svc.Date            `json:"today"`
	DataFile   string              `json:"dataFile"`
	Settings   svc.Settings        `json:"settings"`
	Machines   []svc.Machine       `json:"machines"`
	Clinics    []string            `json:"clinics"`
	Modalities []svc.ModalityInfo  `json:"modalities"`
	LookAlikes map[string][]string `json:"lookAlikeClinics"`
	Sources    svc.Sources         `json:"sources"`
	Verify     svc.VerifyResult    `json:"verify"`
	Tiers      []int               `json:"tiers"`
	Draft      bool                `json:"draft"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	out := stateResponse{
		Today:      svc.Today(),
		DataFile:   s.store.Path(),
		Machines:   []svc.Machine{},
		Clinics:    []string{},
		Modalities: svc.Modalities(),
		LookAlikes: map[string][]string{},
		Sources:    svc.DefaultSources(),
		Tiers:      svc.Tiers,
	}
	s.store.Read(func(reg *svc.Register) {
		out.Settings = reg.Settings
		out.Machines = append(out.Machines, reg.Machines...)
		out.Clinics = append(out.Clinics, reg.Clinics()...)
		out.LookAlikes = reg.LookAlikeClinics()
		out.Verify = svc.VerifyLog(reg.Log)
		out.Draft = reg.Settings.Draft()
	})
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleBoard(w http.ResponseWriter, r *http.Request) {
	asOf, err := asOfParam(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var board svc.Board
	s.store.Read(func(reg *svc.Register) { board = reg.BuildBoard(asOf) })
	writeJSON(w, http.StatusOK, board)
}

func (s *Server) handleReport(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("machine")))
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("which machine? give its id"))
		return
	}
	asOf, err := asOfParam(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var rep svc.Report
	var ok bool
	s.store.Read(func(reg *svc.Register) { rep, ok = reg.BuildReport(id, asOf) })
	if !ok {
		writeError(w, http.StatusNotFound, fmt.Errorf("no machine #%d on the register", id))
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

func (s *Server) handleVerify(w http.ResponseWriter, r *http.Request) {
	var res svc.VerifyResult
	s.store.Read(func(reg *svc.Register) { res = svc.VerifyLog(reg.Log) })
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleExportLog(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="xray-record-log.csv"`)
	s.store.Read(func(reg *svc.Register) { _ = svc.WriteLogCSV(w, reg) })
}

func (s *Server) handleExportMachines(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="xray-machines.csv"`)
	s.store.Read(func(reg *svc.Register) { _ = svc.WriteMachinesCSV(w, reg) })
}

// ---------- writes ----------

func (s *Server) handlePutMachine(w http.ResponseWriter, r *http.Request) {
	var in svc.Machine
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved svc.Machine
	if err := s.store.Write(func(reg *svc.Register) error {
		var err error
		saved, err = reg.PutMachine(in)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handlePostRecord(w http.ResponseWriter, r *http.Request) {
	var in svc.Record
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	now := time.Now()
	var saved svc.Record
	if err := s.store.Write(func(reg *svc.Register) error {
		var err error
		saved, err = reg.AppendRecord(in, now)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handlePutSettings(w http.ResponseWriter, r *http.Request) {
	var in svc.Settings
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	now := time.Now()
	if err := s.store.Write(func(reg *svc.Register) error {
		return reg.UpdateSettings(in, now)
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.handleState(w, r)
}

// ---------- plumbing ----------

func asOfParam(r *http.Request) (svc.Date, error) {
	raw := strings.TrimSpace(r.URL.Query().Get("asOf"))
	if raw == "" {
		return svc.Today(), nil
	}
	parsed, err := svc.ParseDate(raw)
	if err != nil {
		return svc.Date{}, err
	}
	if parsed.Zero() {
		return svc.Today(), nil
	}
	return parsed, nil
}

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
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(true)
	_ = encoder.Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
