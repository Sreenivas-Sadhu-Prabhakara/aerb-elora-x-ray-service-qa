package svc

import (
	"encoding/json"
	"testing"
	"time"
)

// clk returns a fixed instant for deterministic RecordedAt values.
func clk(y int, mo time.Month, d int) time.Time {
	return time.Date(y, mo, d, 9, 0, 0, 0, time.UTC)
}

// seedMachine puts one unit on a fresh register and returns both.
func seedMachine(t *testing.T) (*Register, Machine) {
	t.Helper()
	r := New()
	m, err := r.PutMachine(Machine{Clinic: "Asha Clinic", Label: "Room 1", Modality: ModalityDentalOPG, Serial: "SN-100"})
	if err != nil {
		t.Fatalf("PutMachine: %v", err)
	}
	return r, m
}

func TestHashChainVerifies(t *testing.T) {
	r, m := seedMachine(t)
	for i := 0; i < 4; i++ {
		_, err := r.AppendRecord(Record{MachineID: m.ID, Kind: KindQA, EventDate: NewDate(2024, time.January, 1+i), Result: ResultPass}, clk(2024, time.January, 2+i))
		if err != nil {
			t.Fatalf("append %d: %v", i, err)
		}
	}
	res := VerifyLog(r.Log)
	if !res.OK {
		t.Fatalf("a freshly built log should verify, got break at %d: %s", res.BreakSeq, res.Detail)
	}
	if res.Count != 4 {
		t.Fatalf("want 4 records, got %d", res.Count)
	}
}

// A field changed by editing the serialised data file must be caught, and the
// break must name the record that was changed — the core tamper-evidence claim.
func TestHashChainCatchesMutation(t *testing.T) {
	r, m := seedMachine(t)
	for i := 0; i < 3; i++ {
		if _, err := r.AppendRecord(Record{MachineID: m.ID, Kind: KindQA, EventDate: NewDate(2024, time.March, 1+i), Result: ResultPass}, clk(2024, time.March, 2+i)); err != nil {
			t.Fatal(err)
		}
	}
	// Round-trip through JSON the way the data file does, then mutate the
	// middle record's result from pass to fail — exactly the change that would
	// make a failed unit read as passed.
	raw, err := json.Marshal(r.Log)
	if err != nil {
		t.Fatal(err)
	}
	var log []Record
	if err := json.Unmarshal(raw, &log); err != nil {
		t.Fatal(err)
	}
	if VerifyLog(log).OK != true {
		t.Fatal("round-trip alone should still verify")
	}
	log[1].Result = ResultFail // tamper
	res := VerifyLog(log)
	if res.OK {
		t.Fatal("a mutated record must not verify")
	}
	if res.BreakSeq != 2 {
		t.Fatalf("the break should be at record 2, got %d (%s)", res.BreakSeq, res.Detail)
	}
}

// Removing or reordering a record breaks the chain too.
func TestHashChainCatchesRemoval(t *testing.T) {
	r, m := seedMachine(t)
	for i := 0; i < 3; i++ {
		if _, err := r.AppendRecord(Record{MachineID: m.ID, Kind: KindQA, EventDate: NewDate(2024, time.May, 1+i), Result: ResultPass}, clk(2024, time.May, 2+i)); err != nil {
			t.Fatal(err)
		}
	}
	log := append([]Record{}, r.Log[0], r.Log[2]) // drop the middle one
	res := VerifyLog(log)
	if res.OK {
		t.Fatal("dropping a record must break the chain")
	}
}

// An older record keeps its own HashVer, so a hypothetical later version tag
// does not make it read as broken.
func TestHashChainHonoursPerRecordVersion(t *testing.T) {
	r, m := seedMachine(t)
	if _, err := r.AppendRecord(Record{MachineID: m.ID, Kind: KindQA, EventDate: NewDate(2024, time.June, 1), Result: ResultPass}, clk(2024, time.June, 2)); err != nil {
		t.Fatal(err)
	}
	// The record carries a version tag; verifying uses that tag, so the record
	// remains valid even if HashVersion (the current default) later changes.
	if r.Log[0].HashVer != HashVersion {
		t.Fatalf("record should carry the version tag, got %q", r.Log[0].HashVer)
	}
	if !VerifyLog(r.Log).OK {
		t.Fatal("record with its own version tag should verify")
	}
}

func TestCorrectionSupersedesAndKeepsBoth(t *testing.T) {
	r, m := seedMachine(t)
	orig, err := r.AppendRecord(Record{MachineID: m.ID, Kind: KindQA, EventDate: NewDate(2024, time.July, 1), Result: ResultFail}, clk(2024, time.July, 2))
	if err != nil {
		t.Fatal(err)
	}
	// The engineer entered a fail by mistake; correct it to a pass.
	corr, err := r.AppendRecord(Record{Supersedes: orig.ID, Kind: KindQA, EventDate: NewDate(2024, time.July, 1), Result: ResultPass, Reason: "entered fail in error, test passed"}, clk(2024, time.July, 3))
	if err != nil {
		t.Fatalf("correction: %v", err)
	}
	if len(r.Log) != 2 {
		t.Fatalf("both records must stay in the log, got %d", len(r.Log))
	}
	// The effective set has only the correction.
	eff := r.EffectiveRecords(m.ID)
	if len(eff) != 1 || eff[0].ID != corr.ID {
		t.Fatalf("effective set should be the correction alone, got %+v", eff)
	}
	// Correcting an already-corrected record is refused.
	if _, err := r.AppendRecord(Record{Supersedes: orig.ID, Kind: KindQA, EventDate: NewDate(2024, time.July, 1), Result: ResultPass, Reason: "again"}, clk(2024, time.July, 4)); err == nil {
		t.Fatal("correcting an already-corrected record must be refused")
	}
	if !VerifyLog(r.Log).OK {
		t.Fatal("log with a correction must still verify")
	}
}

func TestCorrectionNeedsReason(t *testing.T) {
	r, m := seedMachine(t)
	orig, _ := r.AppendRecord(Record{MachineID: m.ID, Kind: KindQA, EventDate: NewDate(2024, time.August, 1), Result: ResultPass}, clk(2024, time.August, 2))
	if _, err := r.AppendRecord(Record{Supersedes: orig.ID, Kind: KindQA, EventDate: NewDate(2024, time.August, 1), Result: ResultFail}, clk(2024, time.August, 3)); err == nil {
		t.Fatal("a correction with no reason must be refused")
	}
}

func TestFutureDateRefused(t *testing.T) {
	r, m := seedMachine(t)
	now := clk(2024, time.September, 10)
	if _, err := r.AppendRecord(Record{MachineID: m.ID, Kind: KindQA, EventDate: NewDate(2024, time.September, 11), Result: ResultPass}, now); err == nil {
		t.Fatal("a record dated after today must be refused")
	}
	// today itself is allowed
	if _, err := r.AppendRecord(Record{MachineID: m.ID, Kind: KindQA, EventDate: NewDate(2024, time.September, 10), Result: ResultPass}, now); err != nil {
		t.Fatalf("a record dated today should be allowed: %v", err)
	}
}

func TestServiceNeedsNote(t *testing.T) {
	r, m := seedMachine(t)
	if _, err := r.AppendRecord(Record{MachineID: m.ID, Kind: KindService, EventDate: NewDate(2024, time.October, 1)}, clk(2024, time.October, 2)); err == nil {
		t.Fatal("a service record with no description must be refused")
	}
}

func TestQAResultValidated(t *testing.T) {
	r, m := seedMachine(t)
	if _, err := r.AppendRecord(Record{MachineID: m.ID, Kind: KindQA, EventDate: NewDate(2024, time.October, 1), Result: "maybe"}, clk(2024, time.October, 2)); err == nil {
		t.Fatal("an unknown QA result must be refused")
	}
}
