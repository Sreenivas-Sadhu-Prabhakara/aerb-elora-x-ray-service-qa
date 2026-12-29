package svc

import (
	"encoding/csv"
	"io"
	"strconv"
)

// The log and the machine register both come out as CSV, because a spreadsheet
// is where a service engineer already keeps notes and because a printed sheet
// is what gets carried to a clinic.
//
// This is THIS TOOL'S OWN column layout. It is NOT a form prescribed by AERB or
// e-LORA, and must not be filed as one. The header lines say so, so a printed or
// forwarded sheet carries that warning with it. The layout lives only here.

// WriteLogCSV writes the whole append-only log, oldest first, exactly as held,
// so the export is a faithful copy of the record — including superseded entries
// and corrections, which stay in the log.
func WriteLogCSV(w io.Writer, r *Register) error {
	out := csv.NewWriter(w)
	preamble := [][]string{
		{"AERB e-LORA X-ray Service & QA Register — record log"},
		{"This is this tool's own column layout, not a form prescribed by AERB or e-LORA. Do not file it as one."},
		{"engineer", r.Settings.Engineer},
		{"governing law", r.Settings.ActAndRules},
		{},
	}
	for _, line := range preamble {
		if err := out.Write(line); err != nil {
			return err
		}
	}
	header := []string{
		"seq", "id", "recorded_at", "machine_id", "clinic", "unit", "kind",
		"event_date", "result", "agency_or_engineer", "report_reference",
		"note", "qa_interval_months_snapshot", "corrects_id", "reason",
		"superseded_by_id", "hash",
	}
	if err := out.Write(header); err != nil {
		return err
	}
	gone := supersededIDs(r.Log)
	for _, rec := range r.Log {
		clinic, unit := "", ""
		if m, ok := r.Machine(rec.MachineID); ok {
			clinic, unit = m.Clinic, m.Name()
		}
		row := []string{
			strconv.Itoa(rec.Seq),
			strconv.Itoa(rec.ID),
			rec.RecordedAt,
			strconv.Itoa(rec.MachineID),
			clinic,
			unit,
			rec.Kind,
			rec.EventDate.String(),
			rec.Result,
			rec.Agency,
			rec.ReportRef,
			rec.Note,
			qaSnapshotCell(rec),
			intOrBlank(rec.Supersedes),
			rec.Reason,
			intOrBlank(gone[rec.ID]),
			rec.Hash,
		}
		if err := out.Write(row); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}

// WriteMachinesCSV writes the machine register.
func WriteMachinesCSV(w io.Writer, r *Register) error {
	out := csv.NewWriter(w)
	preamble := [][]string{
		{"AERB e-LORA X-ray Service & QA Register — machines"},
		{"This is this tool's own column layout, not a form prescribed by AERB or e-LORA."},
		{},
	}
	for _, line := range preamble {
		if err := out.Write(line); err != nil {
			return err
		}
	}
	header := []string{
		"id", "clinic", "unit", "modality", "make", "model", "serial",
		"elora_registration_no", "licence_no", "licence_issued", "licence_expiry",
		"qa_interval_months_override", "decommissioned", "decommissioned_on", "note",
	}
	if err := out.Write(header); err != nil {
		return err
	}
	for _, m := range r.Machines {
		row := []string{
			strconv.Itoa(m.ID),
			m.Clinic,
			m.Label,
			ModalityLabel(m.Modality),
			m.Make,
			m.Model,
			m.Serial,
			m.ELoRARegNo,
			m.LicenceNo,
			m.LicenceIssued.String(),
			m.LicenceExpiry.String(),
			intOrBlank(m.QAMonths),
			yesNo(m.Decommissioned),
			m.DecommissionedOn.String(),
			m.Note,
		}
		if err := out.Write(row); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}

func qaSnapshotCell(rec Record) string {
	if rec.Kind != KindQA {
		return ""
	}
	return strconv.Itoa(rec.QASnapshot)
}

func intOrBlank(n int) string {
	if n == 0 {
		return ""
	}
	return strconv.Itoa(n)
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}
