package svc

import "sort"

// A compliance report is what the engineer leaves with the clinic after a
// service. It states, for one unit, the e-LORA licence position, the QA
// position and the radiation-protection survey position, and lists the records
// behind them. It is assembled here so the same figures drive the screen, the
// print view and any future export.
//
// The report is stamped DRAFT until a named person has confirmed the governing
// figures against the current AERB documents. A DRAFT report is not clinic-ready
// and says so: it must never read as a clean bill the clinic can file.

// ReportLine is one record shown in the report's history, newest first.
type ReportLine struct {
	Record       Record `json:"record"`
	Superseded   bool   `json:"superseded"` // replaced by a later correction
	SupersededBy int    `json:"supersededBy"`
	Corrects     int    `json:"corrects"` // the id this record itself corrects
}

// Report is a unit's full compliance picture as of a day.
type Report struct {
	AsOf     Date         `json:"asOf"`
	Draft    bool         `json:"draft"`
	Engineer string       `json:"engineer"`
	Act      string       `json:"actAndRules"`
	Machine  Machine      `json:"machine"`
	Licence  BoardItem    `json:"licence"`
	QA       QAState      `json:"qa"`
	QALevel  string       `json:"qaLevel"`
	Survey   SurveyState  `json:"survey"`
	History  []ReportLine `json:"history"`
	Limits   Limits       `json:"limits"`
	Sources  Sources      `json:"sources"`
}

// Sources carries the citation strings so the report and the UI print the same
// provenance.
type Sources struct {
	QA         string `json:"qa"`
	Licence    string `json:"licence"`
	DoseLimits string `json:"doseLimits"`
}

// DefaultSources is the citation set.
func DefaultSources() Sources {
	return Sources{QA: SourceQA, Licence: SourceLicence, DoseLimits: SourceDoseLimits}
}

// BuildReport assembles the compliance report for one unit.
func (r *Register) BuildReport(machineID int, today Date) (Report, bool) {
	m, ok := r.Machine(machineID)
	if !ok {
		return Report{}, false
	}
	rep := Report{
		AsOf:     today,
		Draft:    r.Settings.Draft(),
		Engineer: r.Settings.Engineer,
		Act:      r.Settings.ActAndRules,
		Machine:  m,
		QA:       r.QA(m),
		Survey:   r.Survey(m),
		Limits:   r.Settings.Limits,
		Sources:  DefaultSources(),
		History:  []ReportLine{},
	}

	// Licence line, same rule as the board.
	if m.LicenceExpiry.Zero() {
		rep.Licence = BoardItem{Level: LevelNoDate, Area: "licence", MachineID: m.ID, Clinic: m.Clinic, Subject: m.Name(),
			What: "No e-LORA licence expiry recorded"}
	} else {
		lv, d := LevelFor(m.LicenceExpiry, today)
		rep.Licence = BoardItem{Level: lv, Area: "licence", MachineID: m.ID, Clinic: m.Clinic, Subject: m.Name(),
			Due: m.LicenceExpiry, DaysLeft: d}
	}

	// QA level for the badge colour, using the same tiers.
	switch {
	case rep.QA.NoQA:
		rep.QALevel = LevelNoDate
	case rep.QA.DueNow:
		rep.QALevel = LevelOverdue
	default:
		rep.QALevel, _ = LevelFor(rep.QA.Due, today)
	}

	// History: every record for this unit, newest first, with correction links.
	gone := supersededIDs(r.Log)
	correctedBy := map[int]int{}
	for _, rec := range r.Log {
		if rec.Supersedes != 0 {
			correctedBy[rec.Supersedes] = rec.ID
		}
	}
	for _, rec := range r.Log {
		if rec.MachineID != m.ID || rec.Kind == KindSettings {
			continue
		}
		rep.History = append(rep.History, ReportLine{
			Record:       rec,
			Superseded:   gone[rec.ID] != 0,
			SupersededBy: gone[rec.ID],
			Corrects:     rec.Supersedes,
		})
	}
	sort.SliceStable(rep.History, func(i, j int) bool {
		a, b := rep.History[i].Record, rep.History[j].Record
		// newest event first; a record with no event date (a void) sorts by seq
		if a.EventDate.Equal(b.EventDate) {
			return a.Seq > b.Seq
		}
		return a.EventDate.After(b.EventDate)
	})
	return rep, true
}
