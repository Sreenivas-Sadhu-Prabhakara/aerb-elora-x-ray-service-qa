package svc

import (
	"testing"
	"time"
)

// Reviewer regression tests (hand calcs), added with the survey-board fix.

func atNoon(d Date) time.Time { return time.Date(d.Year, d.Month, d.Day, 12, 0, 0, 0, time.UTC) }

func reviewMachine(t *testing.T, r *Register) Machine {
	t.Helper()
	m, err := r.PutMachine(Machine{Clinic: "Apollo", Label: "Room 1", Modality: ModalityRadiography})
	if err != nil {
		t.Fatalf("put machine: %v", err)
	}
	return m
}

func reviewAppend(t *testing.T, r *Register, rec Record, on Date) {
	t.Helper()
	if _, err := r.AppendRecord(rec, atNoon(on)); err != nil {
		t.Fatalf("append %s: %v", rec.Kind, err)
	}
}

// QA pass 2024-02-15, 24-month interval -> due 2026-02-15, 317 days overdue
// as of 2026-12-29 (the tool's headline claim, recomputed by hand).
func TestReviewer_QADueAndOverdueCount(t *testing.T) {
	r := New()
	m := reviewMachine(t, r)
	reviewAppend(t, r, Record{MachineID: m.ID, Kind: KindQA, EventDate: MustParseDate("2024-02-15"), Result: ResultPass}, MustParseDate("2024-02-16"))
	qa := r.QA(m)
	if qa.DueNow || qa.NoQA || qa.Due.String() != "2026-02-15" {
		t.Fatalf("due = %q dueNow=%v noQA=%v, want 2026-02-15 / false / false", qa.Due, qa.DueNow, qa.NoQA)
	}
	if lv, days := LevelFor(qa.Due, MustParseDate("2026-12-29")); lv != LevelOverdue || days != -317 {
		t.Fatalf("level=%s days=%d, want overdue / -317", lv, days)
	}
}

// Awkward boundary: a QA on leap day 2024-02-29, 24 months, clamps to
// 2026-02-28 — not an impossible 29th and not spilling into March.
func TestReviewer_QADueLeapDayClamp(t *testing.T) {
	r := New()
	m := reviewMachine(t, r)
	reviewAppend(t, r, Record{MachineID: m.ID, Kind: KindQA, EventDate: MustParseDate("2024-02-29"), Result: ResultPass}, MustParseDate("2024-03-01"))
	if got := r.QA(m).Due.String(); got != "2026-02-28" {
		t.Fatalf("leap-day due = %s, want 2026-02-28", got)
	}
}

// The fixed bug: a passed survey must not put its past date into the board's Due,
// or the UI reads "today · <old date>" (DaysLeft 0) for a survey years old.
func TestReviewer_SurveyInfoRowCarriesNoDueDate(t *testing.T) {
	r := New()
	m := reviewMachine(t, r)
	reviewAppend(t, r, Record{MachineID: m.ID, Kind: KindSurvey, EventDate: MustParseDate("2024-06-01"), Result: ResultPass}, MustParseDate("2024-06-01"))
	var sv *BoardItem
	b := r.BuildBoard(MustParseDate("2026-12-29"))
	for i := range b.Items {
		if b.Items[i].Area == "survey" && b.Items[i].MachineID == m.ID {
			sv = &b.Items[i]
		}
	}
	if sv == nil {
		t.Fatal("no survey board item")
	}
	if sv.Level != LevelInfo {
		t.Fatalf("survey level = %s, want info", sv.Level)
	}
	if !sv.Due.Zero() {
		t.Fatalf("survey info row must carry no Due (got %s); the last date rides in What: %q", sv.Due, sv.What)
	}
}
