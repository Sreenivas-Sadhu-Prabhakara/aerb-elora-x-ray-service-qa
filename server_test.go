package main

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/sreenivas-sadhu-prabhakara/aerb-elora-x-ray-service-qa/internal/svc"
)

func newTestServer(t *testing.T) *Server {
	t.Helper()
	dir := t.TempDir()
	store, err := OpenStore(filepath.Join(dir, "data.json"))
	if err != nil {
		t.Fatal(err)
	}
	ui := fstest()
	return NewServer(store, ui)
}

func fstest() fs.FS {
	return os.DirFS(".")
}

func do(t *testing.T, srv *Server, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	return rec
}

func TestAPIFlow(t *testing.T) {
	srv := newTestServer(t)

	// Add a machine.
	rec := do(t, srv, "PUT", "/api/machine", svc.Machine{
		Clinic: "Asha Diagnostics", Label: "OPG Room", Modality: svc.ModalityDentalOPG, Serial: "OPG-7",
		LicenceNo: "DEL/1234", LicenceExpiry: svc.NewDate(2027, 6, 30),
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("put machine: %d %s", rec.Code, rec.Body.String())
	}
	var m svc.Machine
	json.Unmarshal(rec.Body.Bytes(), &m)
	if m.ID == 0 {
		t.Fatal("machine should get an id")
	}

	// Record a passing QA.
	rec = do(t, srv, "POST", "/api/record", svc.Record{
		MachineID: m.ID, Kind: svc.KindQA, EventDate: svc.NewDate(2025, 1, 10), Result: svc.ResultPass,
		Agency: "ABC QA Services", ReportRef: "QA-2025-01",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("post record: %d %s", rec.Code, rec.Body.String())
	}

	// Board should list the machine, not be empty, and be DRAFT.
	rec = do(t, srv, "GET", "/api/board", nil)
	var board svc.Board
	json.Unmarshal(rec.Body.Bytes(), &board)
	if board.Empty {
		t.Fatal("board should not be empty")
	}
	if !board.Draft {
		t.Fatal("board should be DRAFT until figures confirmed")
	}

	// Report builds and is DRAFT.
	rec = do(t, srv, "GET", "/api/report?machine="+itoa(m.ID), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("report: %d %s", rec.Code, rec.Body.String())
	}
	var rep svc.Report
	json.Unmarshal(rec.Body.Bytes(), &rep)
	if !rep.Draft {
		t.Fatal("report should be DRAFT")
	}
	if rep.QA.NoQA {
		t.Fatal("QA was recorded; report should not say NoQA")
	}

	// Verify chain OK.
	rec = do(t, srv, "GET", "/api/verify", nil)
	var vr svc.VerifyResult
	json.Unmarshal(rec.Body.Bytes(), &vr)
	if !vr.OK {
		t.Fatalf("chain should verify: %s", vr.Detail)
	}

	// Export log CSV carries the "own layout" warning.
	rec = do(t, srv, "GET", "/api/log.csv", nil)
	if !strings.Contains(rec.Body.String(), "not a form prescribed by AERB") {
		t.Fatal("log CSV must carry the own-layout warning")
	}

	// Confirm figures, then board is no longer DRAFT.
	st := settingsFromState(t, srv)
	st.FiguresConfirmedBy = "A. Rao, RSO"
	rec = do(t, srv, "PUT", "/api/settings", st)
	if rec.Code != http.StatusOK {
		t.Fatalf("put settings: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(t, srv, "GET", "/api/board", nil)
	json.Unmarshal(rec.Body.Bytes(), &board)
	if board.Draft {
		t.Fatal("board should not be DRAFT after confirmation")
	}
}

func TestAPIRejectsBadModality(t *testing.T) {
	srv := newTestServer(t)
	rec := do(t, srv, "PUT", "/api/machine", map[string]any{"clinic": "X", "modality": "x-ray-thing"})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("an unknown modality should be refused, got %d", rec.Code)
	}
}

func TestOpenStoreRefusesEmptyFile(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "data.json")
	if err := os.WriteFile(p, []byte{}, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(p); err == nil {
		t.Fatal("an empty data file must be refused, not opened as a new register")
	}
}

func TestOpenStoreRefusesGarbage(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "data.json")
	if err := os.WriteFile(p, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(p); err == nil {
		t.Fatal("an unreadable data file must be refused")
	}
}

func settingsFromState(t *testing.T, srv *Server) svc.Settings {
	t.Helper()
	rec := do(t, srv, "GET", "/api/state", nil)
	var st stateResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	return st.Settings
}

func itoa(n int) string { return strconv.Itoa(n) }
