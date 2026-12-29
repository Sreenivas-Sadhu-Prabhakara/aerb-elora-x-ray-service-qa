package svc

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// The record log is append-only. There is no edit path and no delete path: a
// mistake is corrected by a NEW record that names the one it replaces and why,
// and both stay in the log. Balances and due dates are DERIVED by replaying the
// log, never stored, so the order records were entered in never changes an
// answer.
//
// Each record is linked to the one before it by a SHA-256 hash chain, so a data
// file edited outside the tool can be caught: Verify re-walks the chain and
// names the first record whose content no longer matches its hash. The chain is
// stamped with a version so adding a field in a later build does not make every
// old record read as broken — old records keep hashing under their own version.

// HashVersion is the canonical-form tag mixed into every record hash.
const HashVersion = "aerb-xray-record-v1"

// Record kinds.
const (
	KindQA       = "qa"       // a quality-assurance test
	KindSurvey   = "survey"   // a radiation-protection survey
	KindService  = "service"  // a service or repair visit
	KindVoid     = "void"     // a correction that cancels the record it supersedes
	KindSettings = "settings" // a change to the governing figures, for the audit trail
)

// Results a QA test or survey can carry.
const (
	ResultPass         = "pass"
	ResultObservations = "observations" // passed, with observations to act on
	ResultFail         = "fail"
)

func qaResultOK(r string) bool {
	return r == ResultPass || r == ResultObservations || r == ResultFail
}

// ResultLabel is the printed name of a result.
func ResultLabel(r string) string {
	switch r {
	case ResultPass:
		return "Pass"
	case ResultObservations:
		return "Pass with observations"
	case ResultFail:
		return "Fail"
	default:
		return r
	}
}

// Record is one line of the append-only log.
//
// EventDate is the day the engineer says the test, survey or service happened.
// RecordedAt is the machine clock when it was entered. They are separate on
// purpose: a record entered late still carries the true day of the work.
type Record struct {
	Seq        int    `json:"seq"` // 1-based position in the append chain
	ID         int    `json:"id"`  // stable identity, used by corrections
	RecordedAt string `json:"recordedAt"`
	MachineID  int    `json:"machineId"`
	Kind       string `json:"kind"`

	EventDate Date   `json:"eventDate"`
	Result    string `json:"result"`    // for qa/survey
	Agency    string `json:"agency"`    // AERB-authorised agency / surveyor / engineer
	ReportRef string `json:"reportRef"` // where the paper report is kept
	Note      string `json:"note"`

	// QASnapshot is the QA interval (months) in force when a QA record was made,
	// so relaxing the interval later cannot silently re-date a past "next due".
	QASnapshot int `json:"qaSnapshot"`

	Supersedes int    `json:"supersedes"` // ID of the record this corrects; 0 = none
	Reason     string `json:"reason"`

	Prev    string `json:"prev"`
	Hash    string `json:"hash"`
	HashVer string `json:"hashVer"`
}

// hashContent is the record's content in a fixed field order, everything that
// the hash must cover but the hash itself.
type hashContent struct {
	Seq        int    `json:"seq"`
	ID         int    `json:"id"`
	RecordedAt string `json:"recordedAt"`
	MachineID  int    `json:"machineId"`
	Kind       string `json:"kind"`
	EventDate  Date   `json:"eventDate"`
	Result     string `json:"result"`
	Agency     string `json:"agency"`
	ReportRef  string `json:"reportRef"`
	Note       string `json:"note"`
	QASnapshot int    `json:"qaSnapshot"`
	Supersedes int    `json:"supersedes"`
	Reason     string `json:"reason"`
}

func (rec Record) content() hashContent {
	return hashContent{
		Seq: rec.Seq, ID: rec.ID, RecordedAt: rec.RecordedAt, MachineID: rec.MachineID,
		Kind: rec.Kind, EventDate: rec.EventDate, Result: rec.Result, Agency: rec.Agency,
		ReportRef: rec.ReportRef, Note: rec.Note, QASnapshot: rec.QASnapshot,
		Supersedes: rec.Supersedes, Reason: rec.Reason,
	}
}

// chainHash is sha256 over the version tag, the previous hash and this record's
// content, with NUL separators so no two fields can run together.
func chainHash(version, prev string, rec Record) string {
	h := sha256.New()
	h.Write([]byte(version))
	h.Write([]byte{0})
	h.Write([]byte(prev))
	h.Write([]byte{0})
	body, _ := json.Marshal(rec.content())
	h.Write(body)
	return hex.EncodeToString(h.Sum(nil))
}

// VerifyResult is the outcome of re-walking the hash chain.
type VerifyResult struct {
	OK       bool   `json:"ok"`
	Count    int    `json:"count"`
	BreakSeq int    `json:"breakSeq"` // 1-based position of the first bad record; 0 if OK
	Detail   string `json:"detail"`
}

// Verify re-walks the log and reports the first record whose content, link or
// position does not match. A record written by an older build keeps its own
// HashVer, so its hash is checked under the version it was made with.
func VerifyLog(log []Record) VerifyResult {
	prev := ""
	for i, rec := range log {
		seq := i + 1
		if rec.Seq != seq {
			return VerifyResult{Count: len(log), BreakSeq: seq, Detail: fmt.Sprintf("record at position %d is numbered %d: the log has been reordered or a record was removed", seq, rec.Seq)}
		}
		if rec.Prev != prev {
			return VerifyResult{Count: len(log), BreakSeq: seq, Detail: fmt.Sprintf("record %d does not link to the one before it: the chain is broken", seq)}
		}
		version := rec.HashVer
		if version == "" {
			version = HashVersion
		}
		if want := chainHash(version, prev, rec); want != rec.Hash {
			return VerifyResult{Count: len(log), BreakSeq: seq, Detail: fmt.Sprintf("record %d has been changed since it was written: its content no longer matches its hash", seq)}
		}
		prev = rec.Hash
	}
	return VerifyResult{OK: true, Count: len(log), Detail: "every record matches its hash and links to the one before it"}
}

// supersededIDs is the set of record ids replaced by a later correction.
func supersededIDs(log []Record) map[int]int {
	out := map[int]int{}
	for _, rec := range log {
		if rec.Supersedes != 0 {
			out[rec.Supersedes] = rec.ID
		}
	}
	return out
}

// EffectiveRecords are the records for a machine still in force: not superseded
// and not a void. The order of the log does not change this set.
func (r *Register) EffectiveRecords(machineID int) []Record {
	gone := supersededIDs(r.Log)
	var out []Record
	for _, rec := range r.Log {
		if rec.MachineID != machineID || rec.Kind == KindVoid || rec.Kind == KindSettings {
			continue
		}
		if gone[rec.ID] != 0 {
			continue
		}
		out = append(out, rec)
	}
	return out
}

// recordByID finds a record by its stable id.
func (r *Register) recordByID(id int) (*Record, int) {
	for i := range r.Log {
		if r.Log[i].ID == id {
			return &r.Log[i], i
		}
	}
	return nil, -1
}

// AppendRecord validates a record and appends it to the chain. A rejected
// record changes nothing. With Supersedes set it is a correction of an earlier
// record; the Kind may then be KindVoid to cancel it outright.
func (r *Register) AppendRecord(in Record, now time.Time) (Record, error) {
	in.Agency = strings.TrimSpace(in.Agency)
	in.ReportRef = strings.TrimSpace(in.ReportRef)
	in.Note = strings.TrimSpace(in.Note)
	in.Reason = strings.TrimSpace(in.Reason)
	today := DateOf(now)

	if in.Supersedes != 0 {
		old, _ := r.recordByID(in.Supersedes)
		gone := supersededIDs(r.Log)
		if old == nil || old.Kind == KindVoid || old.Kind == KindSettings {
			return Record{}, fmt.Errorf("there is no record #%d to correct", in.Supersedes)
		}
		if by := gone[old.ID]; by != 0 {
			return Record{}, fmt.Errorf("record #%d was already corrected by #%d: correct that one instead", old.ID, by)
		}
		if in.Reason == "" {
			return Record{}, errors.New("a correction needs a reason")
		}
		in.MachineID = old.MachineID
		if in.Kind == KindVoid {
			in.EventDate, in.Result, in.QASnapshot = Date{}, "", 0
		} else if in.Kind == "" {
			in.Kind = old.Kind
		}
	} else if in.Kind == KindVoid {
		return Record{}, errors.New("a correction that cancels a record must name the record it cancels")
	}

	switch in.Kind {
	case KindQA, KindSurvey:
		if _, ok := r.Machine(in.MachineID); !ok {
			return Record{}, fmt.Errorf("no machine #%d on the register", in.MachineID)
		}
		if !qaResultOK(in.Result) {
			return Record{}, errors.New("say whether it was a pass, a pass with observations, or a fail")
		}
	case KindService:
		if _, ok := r.Machine(in.MachineID); !ok {
			return Record{}, fmt.Errorf("no machine #%d on the register", in.MachineID)
		}
		in.Result = ""
		if in.Note == "" {
			return Record{}, errors.New("say what service or repair was done")
		}
	case KindVoid:
		// already validated above
	default:
		return Record{}, fmt.Errorf("%q is not a kind of record this tool keeps", in.Kind)
	}

	if in.Kind != KindVoid {
		if in.EventDate.Zero() {
			return Record{}, errors.New("give the date the test, survey or service happened")
		}
		if in.EventDate.After(today) {
			return Record{}, fmt.Errorf("%s is in the future: record the work once it has happened", in.EventDate)
		}
		if err := boundYear(in.EventDate, "date"); err != nil {
			return Record{}, err
		}
	}

	// Snapshot the QA interval in force, so a later change cannot re-date this.
	if in.Kind == KindQA {
		m, _ := r.Machine(in.MachineID)
		in.QASnapshot = r.EffectiveQAMonths(m)
	}

	in.ID = r.newID()
	in.Seq = len(r.Log) + 1
	in.RecordedAt = now.UTC().Truncate(time.Second).Format(time.RFC3339)
	in.HashVer = HashVersion
	in.Prev = ""
	if n := len(r.Log); n > 0 {
		in.Prev = r.Log[n-1].Hash
	}
	in.Hash = chainHash(HashVersion, in.Prev, in)
	r.Log = append(r.Log, in)
	return in, nil
}

// appendSettingsRecord writes a settings-change line into the same chain, for
// the audit trail. It never fails validation: the figures were validated before
// the call.
func (r *Register) appendSettingsRecord(now time.Time, note string) {
	in := Record{
		Kind:       KindSettings,
		Note:       strings.TrimSpace(note),
		ID:         r.newID(),
		Seq:        len(r.Log) + 1,
		RecordedAt: now.UTC().Truncate(time.Second).Format(time.RFC3339),
		HashVer:    HashVersion,
	}
	if n := len(r.Log); n > 0 {
		in.Prev = r.Log[n-1].Hash
	}
	in.Hash = chainHash(HashVersion, in.Prev, in)
	r.Log = append(r.Log, in)
}
