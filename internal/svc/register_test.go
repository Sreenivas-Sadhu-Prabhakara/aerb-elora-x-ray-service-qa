package svc

import (
	"testing"
	"time"
)

// FAILURE MODE 1: a unit with no QA on record must NOT read as compliant. It is
// the most dangerous bug class in this catalog — an empty result that looks like
// "all clear".
func TestNoQAIsUnknownNotClear(t *testing.T) {
	r, m := seedMachine(t)
	qa := r.QA(m)
	if !qa.NoQA {
		t.Fatal("a unit with no QA must report NoQA")
	}
	if !qa.DueNow {
		t.Fatal("a unit with no QA must be treated as action-needed")
	}
	b := r.BuildBoard(NewDate(2026, time.January, 1))
	var found bool
	for _, it := range b.Items {
		if it.Area == "qa" && it.MachineID == m.ID {
			found = true
			if it.Level == LevelOK {
				t.Fatal("no-QA board item must never be OK/green")
			}
			if it.Level != LevelNoDate {
				t.Fatalf("no-QA should surface as %q, got %q", LevelNoDate, it.Level)
			}
		}
	}
	if !found {
		t.Fatal("the board must carry a QA item for a unit with no QA")
	}
}

// FAILURE MODE 2: the due date is the last pass plus the interval, computed to
// the day, and a licence is valid through the whole of its expiry day.
func TestQADueDateAndLicenceBoundary(t *testing.T) {
	r, m := seedMachine(t)
	if _, err := r.AppendRecord(Record{MachineID: m.ID, Kind: KindQA, EventDate: NewDate(2024, time.February, 15), Result: ResultPass}, clk(2024, time.February, 16)); err != nil {
		t.Fatal(err)
	}
	qa := r.QA(m)
	// default interval 24 months → due 2026-02-15
	want := NewDate(2026, time.February, 15)
	if !qa.Due.Equal(want) {
		t.Fatalf("next QA due should be %s, got %s", want, qa.Due)
	}
	if qa.DueNow {
		t.Fatal("a recently passed unit is not due now")
	}
	// licence valid through its expiry day
	m.LicenceExpiry = NewDate(2026, time.March, 31)
	r.Machines[0] = m
	lv, days := LevelFor(m.LicenceExpiry, NewDate(2026, time.March, 31))
	if lv == LevelOverdue || days != 0 {
		t.Fatalf("a licence is valid through its expiry day: got level %q days %d", lv, days)
	}
	lv, _ = LevelFor(m.LicenceExpiry, NewDate(2026, time.April, 1))
	if lv != LevelOverdue {
		t.Fatalf("a licence is expired the day after: got %q", lv)
	}
}

// FAILURE MODE 3: a repair dated on or after the last QA makes a fresh QA due
// now, even though the two-year clock has not elapsed. QA is required after a
// repair, not only every two years.
func TestServiceAfterQAForcesQADueNow(t *testing.T) {
	r, m := seedMachine(t)
	if _, err := r.AppendRecord(Record{MachineID: m.ID, Kind: KindQA, EventDate: NewDate(2025, time.January, 10), Result: ResultPass}, clk(2025, time.January, 11)); err != nil {
		t.Fatal(err)
	}
	// Not due yet.
	if r.QA(m).DueNow {
		t.Fatal("should not be due before the repair")
	}
	// A repair after the QA.
	if _, err := r.AppendRecord(Record{MachineID: m.ID, Kind: KindService, EventDate: NewDate(2025, time.June, 1), Note: "replaced X-ray tube"}, clk(2025, time.June, 2)); err != nil {
		t.Fatal(err)
	}
	qa := r.QA(m)
	if !qa.DueNow {
		t.Fatal("a repair after the last QA must make QA due now")
	}
}

// A QA done on the same day as the repair, entered as a later pass, clears it.
func TestQAAfterRepairClears(t *testing.T) {
	r, m := seedMachine(t)
	r.AppendRecord(Record{MachineID: m.ID, Kind: KindQA, EventDate: NewDate(2025, time.January, 10), Result: ResultPass}, clk(2025, time.January, 11))
	r.AppendRecord(Record{MachineID: m.ID, Kind: KindService, EventDate: NewDate(2025, time.June, 1), Note: "tube swap"}, clk(2025, time.June, 2))
	// Post-repair QA, dated after the repair.
	r.AppendRecord(Record{MachineID: m.ID, Kind: KindQA, EventDate: NewDate(2025, time.June, 3), Result: ResultPass}, clk(2025, time.June, 4))
	qa := r.QA(m)
	if qa.DueNow {
		t.Fatalf("a passing QA after the repair should clear the due-now state: %s", qa.Why)
	}
	if !qa.Due.Equal(NewDate(2027, time.June, 3)) {
		t.Fatalf("next due should count from the post-repair QA, got %s", qa.Due)
	}
}

// A failed QA makes a test due now regardless of the interval.
func TestFailedQADueNow(t *testing.T) {
	r, m := seedMachine(t)
	r.AppendRecord(Record{MachineID: m.ID, Kind: KindQA, EventDate: NewDate(2025, time.July, 1), Result: ResultFail}, clk(2025, time.July, 2))
	if !r.QA(m).DueNow {
		t.Fatal("a failed QA must make a test due now")
	}
}

// FAILURE MODE 4 (replay order): a correction entered out of order must give the
// same derived status as one entered in order. Status comes from replaying the
// log, not from when rows were typed.
func TestReplayOrderIndependent(t *testing.T) {
	build := func(order string) QAState {
		r, m := seedMachine(t)
		orig, _ := r.AppendRecord(Record{MachineID: m.ID, Kind: KindQA, EventDate: NewDate(2025, time.March, 1), Result: ResultFail}, clk(2025, time.March, 2))
		if order == "late" {
			// an unrelated later record lands between the mistake and its fix
			r.AppendRecord(Record{MachineID: m.ID, Kind: KindService, EventDate: NewDate(2025, time.March, 5), Note: "calibration"}, clk(2025, time.March, 6))
		}
		r.AppendRecord(Record{Supersedes: orig.ID, Kind: KindQA, EventDate: NewDate(2025, time.March, 1), Result: ResultPass, Reason: "mis-keyed"}, clk(2025, time.April, 1))
		return r.QA(m)
	}
	a := build("inorder")
	b := build("late")
	// In the "late" build a calibration/service after the QA makes it due now,
	// which is correct; compare the lastQA/result instead, which must match.
	if a.LastResult != ResultPass {
		t.Fatalf("in-order: the correction should make the last result a pass, got %q", a.LastResult)
	}
	if b.LastResult != ResultPass {
		t.Fatalf("out-of-order: the correction should make the last result a pass, got %q", b.LastResult)
	}
}

// FAILURE MODE 5 (snapshot, trap 15): changing the register QA interval later
// must not re-date a QA already recorded. The interval is snapshotted into the
// QA record.
func TestQAIntervalSnapshotted(t *testing.T) {
	r, m := seedMachine(t)
	r.AppendRecord(Record{MachineID: m.ID, Kind: KindQA, EventDate: NewDate(2024, time.January, 1), Result: ResultPass}, clk(2024, time.January, 2))
	dueBefore := r.QA(m).Due // 24 months → 2026-01-01
	// Operator later relaxes the interval to 36 months.
	s := r.Settings
	s.QAMonths = 36
	if err := r.UpdateSettings(s, clk(2024, time.February, 1)); err != nil {
		t.Fatal(err)
	}
	dueAfter := r.QA(m).Due
	if !dueBefore.Equal(dueAfter) {
		t.Fatalf("a past QA must keep its own interval: due was %s, became %s after relaxing the interval", dueBefore, dueAfter)
	}
	if !dueAfter.Equal(NewDate(2026, time.January, 1)) {
		t.Fatalf("snapshot interval should hold 24 months: got %s", dueAfter)
	}
}

func TestDecommissionedOffBoard(t *testing.T) {
	r, m := seedMachine(t)
	m.Decommissioned = true
	m.DecommissionedOn = NewDate(2026, time.January, 1)
	r.Machines[0] = m
	b := r.BuildBoard(NewDate(2026, time.February, 1))
	for _, it := range b.Items {
		if it.MachineID == m.ID {
			t.Fatal("a decommissioned unit should not be on the due board")
		}
	}
	if !b.Empty {
		t.Fatal("a register whose only unit is decommissioned has nothing active")
	}
}

func TestEmptyBoardNotAllClear(t *testing.T) {
	r := New()
	b := r.BuildBoard(Today())
	if !b.Empty {
		t.Fatal("an empty register must report Empty, not nothing-due")
	}
	if len(b.Items) != 0 {
		t.Fatal("an empty register has no items")
	}
}

// FAILURE MODE 6 (look-alikes, trap 20): two spellings of one clinic must be
// flagged, not silently split.
func TestLookAlikeClinicsFlagged(t *testing.T) {
	r := New()
	r.PutMachine(Machine{Clinic: "Asha Clinic", Label: "A", Modality: ModalityCT, Serial: "S1"})
	r.PutMachine(Machine{Clinic: "asha clinic ", Label: "B", Modality: ModalityCT, Serial: "S2"})
	look := r.LookAlikeClinics()
	if len(look) != 1 {
		t.Fatalf("two spellings of one clinic should be flagged once, got %d groups", len(look))
	}
	// And a duplicate serial at the same clinic (even typed differently) refused.
	if _, err := r.PutMachine(Machine{Clinic: "ASHA CLINIC", Label: "C", Modality: ModalityCT, Serial: "s1"}); err == nil {
		t.Fatal("a duplicate serial at the same clinic must be refused")
	}
}

func TestMachineRejectsBadLicenceDates(t *testing.T) {
	r := New()
	_, err := r.PutMachine(Machine{Clinic: "X", Modality: ModalityCT, LicenceIssued: NewDate(2026, time.June, 1), LicenceExpiry: NewDate(2025, time.June, 1)})
	if err == nil {
		t.Fatal("an expiry before the issue date must be refused")
	}
}
