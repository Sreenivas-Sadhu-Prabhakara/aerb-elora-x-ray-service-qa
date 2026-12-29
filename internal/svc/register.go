package svc

import (
	"sort"
	"strconv"
	"strings"
	"time"
)

// MaxMachines and MaxRecords bound the register so a corrupt or hostile data
// file cannot make the tool allocate without end.
const (
	MaxMachines = 2000
	MaxRecords  = 100000
)

// Register is the whole data file: the engineer's settings, the machines they
// maintain across clinics, the append-only record log, and the id counter.
type Register struct {
	Settings Settings  `json:"settings"`
	Machines []Machine `json:"machines"`
	Log      []Record  `json:"log"`
	NextID   int       `json:"nextId"`
}

// New starts an empty register with the default settings.
func New() *Register {
	return &Register{Settings: DefaultSettings(), Machines: []Machine{}, Log: []Record{}}
}

// newID hands out the next stable id, shared by machines and records so an id
// is unique across the whole register.
func (r *Register) newID() int {
	if r.NextID < 1 {
		r.NextID = 1
		for _, m := range r.Machines {
			if m.ID >= r.NextID {
				r.NextID = m.ID + 1
			}
		}
		for _, rec := range r.Log {
			if rec.ID >= r.NextID {
				r.NextID = rec.ID + 1
			}
		}
	}
	id := r.NextID
	r.NextID++
	return id
}

// Normalise tidies a register loaded from disk. It trims text and fills in
// missing settings, but it never rewrites the log: the log is the record, and
// repairing it would be the very tampering the hash chain exists to catch.
func (r *Register) Normalise() {
	if r.Settings.QAMonths < 1 || r.Settings.QAMonths > MaxQAMonths {
		r.Settings.QAMonths = DefaultSettings().QAMonths
	}
	if strings.TrimSpace(r.Settings.ActAndRules) == "" {
		r.Settings.ActAndRules = DefaultActAndRules
	}
	if r.Settings.Limits == (Limits{}) {
		r.Settings.Limits = DefaultLimits()
	}
	r.Settings.Engineer = strings.TrimSpace(r.Settings.Engineer)
	for i := range r.Machines {
		r.Machines[i].trim()
	}
	if r.Machines == nil {
		r.Machines = []Machine{}
	}
	if r.Log == nil {
		r.Log = []Record{}
	}
}

// UpdateSettings validates and saves new settings. If the governing figures
// changed, the confirmation is cleared and the change is logged. Confirming the
// figures (a named person, a day) is itself a settings change, logged too.
func (r *Register) UpdateSettings(in Settings, now time.Time) error {
	in.Engineer = strings.TrimSpace(in.Engineer)
	in.ActAndRules = strings.TrimSpace(in.ActAndRules)
	in.FiguresConfirmedBy = strings.TrimSpace(in.FiguresConfirmedBy)
	if err := in.Validate(); err != nil {
		return err
	}
	old := r.Settings
	if !figuresEqual(old, in) {
		// A figure moved: the previous confirmation can no longer stand.
		in.FiguresConfirmedOn = Date{}
		in.FiguresConfirmedBy = ""
		r.Settings = in
		r.appendSettingsRecord(now, "Governing figures changed; confirmation cleared. "+figureDiff(old, in))
		return nil
	}
	// Figures unchanged: carry a confirmation through, or record a new one.
	if in.FiguresConfirmedBy == "" {
		in.FiguresConfirmedOn = Date{}
	} else if in.FiguresConfirmedOn.Zero() {
		in.FiguresConfirmedOn = DateOf(now)
	}
	becameConfirmed := old.FiguresConfirmedOn.Zero() && !in.FiguresConfirmedOn.Zero()
	r.Settings = in
	if becameConfirmed {
		r.appendSettingsRecord(now, "Governing figures confirmed by "+in.FiguresConfirmedBy+" on "+in.FiguresConfirmedOn.String())
	}
	return nil
}

func figureDiff(a, b Settings) string {
	var parts []string
	if a.QAMonths != b.QAMonths {
		parts = append(parts, "QA interval "+strconv.Itoa(a.QAMonths)+"→"+strconv.Itoa(b.QAMonths)+" months")
	}
	if a.Limits != b.Limits {
		parts = append(parts, "dose limits edited")
	}
	if strings.TrimSpace(a.ActAndRules) != strings.TrimSpace(b.ActAndRules) {
		parts = append(parts, "governing law text edited")
	}
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, "; ")
}

// ---------- derived QA status ----------

// QAState is where a unit stands on its quality-assurance tests.
type QAState struct {
	LastQA     Date   `json:"lastQa"`
	LastResult string `json:"lastResult"`
	LastRepair Date   `json:"lastRepair"`
	Months     int    `json:"months"`
	// Due is the date the next QA is due when there is a passing test to count
	// from. It is the zero date when QA is due now or when none is on record.
	Due    Date   `json:"due"`
	DueNow bool   `json:"dueNow"`
	NoQA   bool   `json:"noQa"` // nothing on record — status unknown, not "all clear"
	Why    string `json:"why"`
}

// QA works out a unit's QA position from its effective log. A repair dated on
// or after the last QA test makes a test due at once; a failed test makes one
// due at once. No QA on record is reported as unknown, never as compliant.
func (r *Register) QA(m Machine) QAState {
	st := QAState{Months: r.EffectiveQAMonths(m)}
	var lastQA Record
	haveQA := false
	for _, rec := range r.EffectiveRecords(m.ID) {
		switch rec.Kind {
		case KindQA:
			if !haveQA || rec.EventDate.After(lastQA.EventDate) ||
				(rec.EventDate.Equal(lastQA.EventDate) && rec.Result == ResultFail) {
				lastQA = rec
				haveQA = true
			}
		case KindService:
			if rec.EventDate.After(st.LastRepair) {
				st.LastRepair = rec.EventDate
			}
		}
	}
	if haveQA {
		st.LastQA, st.LastResult = lastQA.EventDate, lastQA.Result
		if lastQA.QASnapshot > 0 {
			st.Months = lastQA.QASnapshot
		}
	}
	switch {
	case !haveQA:
		st.NoQA = true
		st.DueNow = true
		st.Why = "No QA test on record for this unit — its QA status is unknown"
	case lastQA.Result == ResultFail:
		st.DueNow = true
		st.Why = "The last QA test, on " + lastQA.EventDate.String() + ", failed"
	case !st.LastRepair.Zero() && !st.LastRepair.Before(lastQA.EventDate):
		st.DueNow = true
		st.Why = "Serviced on " + st.LastRepair.String() + ", on or after the last QA test (" + lastQA.EventDate.String() + "): a QA test is required after a repair"
	default:
		st.Due = AddMonths(lastQA.EventDate, st.Months)
		st.Why = "Last QA " + lastQA.EventDate.String() + " " + ResultLabel(lastQA.Result) + "; due at least every " + strconv.Itoa(st.Months) + " months"
	}
	return st
}

// SurveyState is where a unit stands on radiation-protection surveys. There is
// no statutory periodic interval this tool can source, so it reports the last
// survey and flags a unit with none; it never invents a "survey due" date.
type SurveyState struct {
	Last       Date   `json:"last"`
	LastResult string `json:"lastResult"`
	None       bool   `json:"none"`
	Why        string `json:"why"`
}

// Survey works out a unit's survey position from its effective log.
func (r *Register) Survey(m Machine) SurveyState {
	var last Record
	have := false
	for _, rec := range r.EffectiveRecords(m.ID) {
		if rec.Kind != KindSurvey {
			continue
		}
		if !have || rec.EventDate.After(last.EventDate) ||
			(rec.EventDate.Equal(last.EventDate) && rec.Result == ResultFail) {
			last = rec
			have = true
		}
	}
	if !have {
		return SurveyState{None: true, Why: "No radiation-protection survey on record for this unit"}
	}
	st := SurveyState{Last: last.EventDate, LastResult: last.Result}
	if last.Result == ResultFail {
		st.Why = "Last survey on " + last.EventDate.String() + " FAILED: act on it before the unit is used"
	} else {
		st.Why = "Last survey " + last.EventDate.String() + " " + ResultLabel(last.Result)
	}
	return st
}

// ---------- the due board ----------

// Board levels, worst first.
const (
	LevelOverdue = "overdue"
	Level30      = "d30"
	Level60      = "d60"
	Level90      = "d90"
	LevelNoDate  = "nodate" // nothing recorded to judge by; status unknown
	LevelOK      = "ok"
	LevelInfo    = "info"
)

// Tiers are the reminder windows: 90, 60 and 30 days before a date.
var Tiers = []int{90, 60, 30}

var levelRank = map[string]int{LevelOverdue: 0, LevelNoDate: 1, Level30: 2, Level60: 3, Level90: 4, LevelInfo: 5, LevelOK: 6}

// LevelFor places a due date in a tier as of a day. A date is good through the
// whole of that day: the day itself reads 0 days left and is not yet overdue.
func LevelFor(due, today Date) (string, int) {
	if due.Zero() {
		return LevelNoDate, 0
	}
	days := DaysBetween(today, due)
	switch {
	case days < 0:
		return LevelOverdue, days
	case days <= 30:
		return Level30, days
	case days <= 60:
		return Level60, days
	case days <= 90:
		return Level90, days
	}
	return LevelOK, days
}

// BoardItem is one line of the due dashboard.
type BoardItem struct {
	Level     string `json:"level"`
	Area      string `json:"area"` // licence, qa, survey
	MachineID int    `json:"machineId"`
	Clinic    string `json:"clinic"`
	Subject   string `json:"subject"`
	What      string `json:"what"`
	Due       Date   `json:"due"`
	DaysLeft  int    `json:"daysLeft"`
}

// Board is the whole due dashboard as of a day.
type Board struct {
	AsOf   Date           `json:"asOf"`
	Items  []BoardItem    `json:"items"`
	Counts map[string]int `json:"counts"`
	Empty  bool           `json:"empty"`
	Draft  bool           `json:"draft"`
}

// BuildBoard lists everything due, overdue or missing across all active units.
// An empty register is reported as empty, never as "nothing due". A unit with
// no QA or no survey on record is reported as unknown, never as compliant.
func (r *Register) BuildBoard(today Date) Board {
	b := Board{AsOf: today, Items: []BoardItem{}, Counts: map[string]int{}, Draft: r.Settings.Draft()}
	add := func(it BoardItem) { b.Items = append(b.Items, it) }

	active := 0
	for _, m := range r.Machines {
		if m.Decommissioned {
			continue
		}
		active++
		name := m.Name()

		// Licence
		if m.LicenceExpiry.Zero() {
			add(BoardItem{Level: LevelNoDate, Area: "licence", MachineID: m.ID, Clinic: m.Clinic, Subject: name,
				What: "No e-LORA licence expiry recorded: type in the date printed on the licence"})
		} else {
			lv, d := LevelFor(m.LicenceExpiry, today)
			what := "e-LORA licence " + strings.TrimSpace(m.LicenceNo)
			if lv == LevelOverdue {
				what = strings.TrimRight(what+" EXPIRED", " ")
			} else {
				what = strings.TrimRight(what+" expires", " ")
			}
			add(BoardItem{Level: lv, Area: "licence", MachineID: m.ID, Clinic: m.Clinic, Subject: name,
				What: what, Due: m.LicenceExpiry, DaysLeft: d})
		}

		// QA
		qa := r.QA(m)
		if qa.NoQA {
			add(BoardItem{Level: LevelNoDate, Area: "qa", MachineID: m.ID, Clinic: m.Clinic, Subject: name, What: qa.Why})
		} else if qa.DueNow {
			add(BoardItem{Level: LevelOverdue, Area: "qa", MachineID: m.ID, Clinic: m.Clinic, Subject: name, What: "QA test needed now: " + qa.Why})
		} else {
			lv, d := LevelFor(qa.Due, today)
			add(BoardItem{Level: lv, Area: "qa", MachineID: m.ID, Clinic: m.Clinic, Subject: name,
				What: "Next QA test due (" + qa.Why + ")", Due: qa.Due, DaysLeft: d})
		}

		// Survey
		sv := r.Survey(m)
		switch {
		case sv.None:
			add(BoardItem{Level: LevelNoDate, Area: "survey", MachineID: m.ID, Clinic: m.Clinic, Subject: name, What: sv.Why})
		case sv.LastResult == ResultFail:
			add(BoardItem{Level: LevelOverdue, Area: "survey", MachineID: m.ID, Clinic: m.Clinic, Subject: name, What: sv.Why})
		default:
			// No Due date here: a survey has no computed "next due", and the last
			// survey date already rides in What. Putting a past date in Due made the
			// board read "today · <old date>" (DaysLeft 0), which is misleading.
			add(BoardItem{Level: LevelInfo, Area: "survey", MachineID: m.ID, Clinic: m.Clinic, Subject: name, What: sv.Why})
		}
	}

	b.Empty = active == 0
	sort.SliceStable(b.Items, func(i, j int) bool {
		a, c := b.Items[i], b.Items[j]
		if levelRank[a.Level] != levelRank[c.Level] {
			return levelRank[a.Level] < levelRank[c.Level]
		}
		if a.DaysLeft != c.DaysLeft {
			return a.DaysLeft < c.DaysLeft
		}
		return a.Subject < c.Subject
	})
	for _, it := range b.Items {
		b.Counts[it.Level]++
	}
	return b
}
