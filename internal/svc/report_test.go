package svc

import (
	"testing"
	"time"
)

// FAILURE MODE 7 (unverified figures, trap 3): a compliance report is DRAFT
// until a named person confirms the governing figures, and any later change to a
// figure clears that confirmation. A guessed rate must never print as settled.
func TestReportDraftUntilConfirmed(t *testing.T) {
	r, m := seedMachine(t)
	rep, ok := r.BuildReport(m.ID, Today())
	if !ok {
		t.Fatal("report should build")
	}
	if !rep.Draft {
		t.Fatal("a new register's report must be DRAFT until the figures are confirmed")
	}

	// Confirm the figures.
	s := r.Settings
	s.FiguresConfirmedBy = "A. Rao, RSO"
	if err := r.UpdateSettings(s, clk(2026, time.January, 10)); err != nil {
		t.Fatal(err)
	}
	if r.Settings.Draft() {
		t.Fatal("after a named confirmation the register is no longer DRAFT")
	}
	if !r.Settings.FiguresConfirmedOn.Equal(NewDate(2026, time.January, 10)) {
		t.Fatalf("confirmation date should be taken at the moment of entry, got %s", r.Settings.FiguresConfirmedOn)
	}
	rep, _ = r.BuildReport(m.ID, Today())
	if rep.Draft {
		t.Fatal("report should not be DRAFT once figures are confirmed")
	}

	// Now change a figure: the confirmation must be cleared.
	s = r.Settings
	s.QAMonths = 36
	if err := r.UpdateSettings(s, clk(2026, time.February, 1)); err != nil {
		t.Fatal(err)
	}
	if !r.Settings.Draft() {
		t.Fatal("changing a governing figure must clear the confirmation and return to DRAFT")
	}
}

func TestConfirmationLoggedInChain(t *testing.T) {
	r, _ := seedMachine(t)
	s := r.Settings
	s.FiguresConfirmedBy = "A. Rao"
	if err := r.UpdateSettings(s, clk(2026, time.January, 10)); err != nil {
		t.Fatal(err)
	}
	// a settings record should be in the chain and the chain should still verify
	var settings int
	for _, rec := range r.Log {
		if rec.Kind == KindSettings {
			settings++
		}
	}
	if settings == 0 {
		t.Fatal("confirming the figures should be written to the append-only log")
	}
	if !VerifyLog(r.Log).OK {
		t.Fatal("the chain must still verify with a settings record in it")
	}
}

func TestReportHistoryNewestFirstWithCorrections(t *testing.T) {
	r, m := seedMachine(t)
	orig, _ := r.AppendRecord(Record{MachineID: m.ID, Kind: KindQA, EventDate: NewDate(2024, time.January, 1), Result: ResultFail}, clk(2024, time.January, 2))
	r.AppendRecord(Record{MachineID: m.ID, Kind: KindSurvey, EventDate: NewDate(2024, time.June, 1), Result: ResultPass}, clk(2024, time.June, 2))
	r.AppendRecord(Record{Supersedes: orig.ID, Kind: KindQA, EventDate: NewDate(2024, time.January, 1), Result: ResultPass, Reason: "fixed"}, clk(2024, time.July, 1))
	rep, _ := r.BuildReport(m.ID, Today())
	if len(rep.History) != 3 {
		t.Fatalf("history should show all three records (both sides of a correction), got %d", len(rep.History))
	}
	// the original QA should be marked superseded
	var sawSuperseded bool
	for _, line := range rep.History {
		if line.Record.ID == orig.ID {
			if !line.Superseded {
				t.Fatal("the corrected original must be marked superseded")
			}
			sawSuperseded = true
		}
	}
	if !sawSuperseded {
		t.Fatal("the original record should appear in history")
	}
}

func TestSettingsValidation(t *testing.T) {
	r := New()
	bad := DefaultSettings()
	bad.QAMonths = 0
	if err := r.UpdateSettings(bad, Today().Time()); err == nil {
		t.Fatal("a QA interval of 0 must be refused")
	}
	bad = DefaultSettings()
	bad.Limits.WorkerYear = 0
	if err := r.UpdateSettings(bad, Today().Time()); err == nil {
		t.Fatal("a zero dose limit must be refused")
	}
}
