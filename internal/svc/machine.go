package svc

import (
	"fmt"
	"sort"
	"strings"
)

// Modality is a kind of diagnostic X-ray unit AERB's e-LORA licence covers, as
// named on AERB's medical X-ray page. Each has an explicit code so a form never
// submits a label as its value.
type Modality string

const (
	ModalityRadiography Modality = "radiography"
	ModalityFluoroscopy Modality = "fluoroscopy"
	ModalityCT          Modality = "ct"
	ModalityMammography Modality = "mammography"
	ModalityDentalIntra Modality = "dental-intra"
	ModalityDentalOPG   Modality = "dental-opg"
	ModalityBMD         Modality = "bmd"
	ModalityOther       Modality = "other"
)

// modalityLabels is the printed name of each modality, in a fixed display order.
var modalityOrder = []Modality{
	ModalityRadiography, ModalityFluoroscopy, ModalityCT, ModalityMammography,
	ModalityDentalIntra, ModalityDentalOPG, ModalityBMD, ModalityOther,
}

var modalityLabels = map[Modality]string{
	ModalityRadiography: "Radiography (fixed or mobile)",
	ModalityFluoroscopy: "Fluoroscopy / C-arm / interventional",
	ModalityCT:          "Computed tomography (CT)",
	ModalityMammography: "Mammography",
	ModalityDentalIntra: "Dental intra-oral",
	ModalityDentalOPG:   "Dental OPG / CBCT",
	ModalityBMD:         "Bone mineral densitometer (DEXA)",
	ModalityOther:       "Other diagnostic X-ray unit",
}

// ModalityInfo is one entry of the dropdown the UI builds.
type ModalityInfo struct {
	Code  Modality `json:"code"`
	Label string   `json:"label"`
}

// Modalities lists the modalities in display order for the interface.
func Modalities() []ModalityInfo {
	out := make([]ModalityInfo, 0, len(modalityOrder))
	for _, m := range modalityOrder {
		out = append(out, ModalityInfo{Code: m, Label: modalityLabels[m]})
	}
	return out
}

// ParseModality validates a modality from a form rather than trusting it.
func ParseModality(raw string) (Modality, error) {
	m := Modality(strings.ToLower(strings.TrimSpace(raw)))
	if _, ok := modalityLabels[m]; ok {
		return m, nil
	}
	return "", fmt.Errorf("%q is not an equipment type this tool knows: choose one from the list", raw)
}

// ModalityLabel is the printed name, or the raw code for one not in the list.
func ModalityLabel(m Modality) string {
	if label, ok := modalityLabels[m]; ok {
		return label
	}
	return string(m)
}

// Machine is one X-ray unit at one clinic, with its e-LORA registration and
// licence. It is master data the engineer maintains and may correct — the
// append-only record of what was done to it is the Log, not this row.
//
// The licence expiry is whatever is printed on the licence. This tool never
// works it out from the issue date: how long an AERB licence stays valid was
// not settled when the tool was written, and a guessed validity would put a
// wrong date on the board.
type Machine struct {
	ID       int      `json:"id"`
	Clinic   string   `json:"clinic"` // the clinic or hospital the unit is installed at
	Label    string   `json:"label"`  // the room or local name, e.g. "OPG Room 2"
	Modality Modality `json:"modality"`
	Make     string   `json:"make"`
	Model    string   `json:"model"`
	Serial   string   `json:"serial"`

	ELoRARegNo    string `json:"eloraRegNo"` // e-LORA registration/application number
	LicenceNo     string `json:"licenceNo"`
	LicenceIssued Date   `json:"licenceIssued"`
	LicenceExpiry Date   `json:"licenceExpiry"`

	// QAMonths overrides the register-wide QA interval for this unit; 0 uses it.
	QAMonths int `json:"qaMonths"`

	Decommissioned   bool `json:"decommissioned"`
	DecommissionedOn Date `json:"decommissionedOn"`

	Note string `json:"note"`
}

// Key folds a string for matching so "Apollo" and "apollo " are one thing: it
// lowercases and drops every space and punctuation mark (trap: one thing typed
// two ways silently becomes two).
func Key(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Name is how a unit is shown: clinic, room, modality and serial.
func (m Machine) Name() string {
	parts := []string{}
	if strings.TrimSpace(m.Clinic) != "" {
		parts = append(parts, m.Clinic)
	}
	label := strings.TrimSpace(m.Label)
	if label == "" {
		label = ModalityLabel(m.Modality)
	}
	parts = append(parts, label)
	s := strings.Join(parts, " · ")
	if strings.TrimSpace(m.Serial) != "" {
		s += " · S/N " + m.Serial
	}
	return s
}

func (m *Machine) trim() {
	m.Clinic = strings.TrimSpace(m.Clinic)
	m.Label = strings.TrimSpace(m.Label)
	m.Make = strings.TrimSpace(m.Make)
	m.Model = strings.TrimSpace(m.Model)
	m.Serial = strings.TrimSpace(m.Serial)
	m.ELoRARegNo = strings.TrimSpace(m.ELoRARegNo)
	m.LicenceNo = strings.TrimSpace(m.LicenceNo)
	m.Note = strings.TrimSpace(m.Note)
	m.Modality = Modality(strings.ToLower(strings.TrimSpace(string(m.Modality))))
}

// Validate refuses a machine a form is trying to save.
func (m Machine) Validate() error {
	if strings.TrimSpace(m.Clinic) == "" {
		return fmt.Errorf("name the clinic the unit is installed at")
	}
	if _, err := ParseModality(string(m.Modality)); err != nil {
		return err
	}
	if m.QAMonths < 0 || m.QAMonths > MaxQAMonths {
		return fmt.Errorf("a QA interval of %d months is outside 0 to %d (0 uses the register default)", m.QAMonths, MaxQAMonths)
	}
	if err := boundYear(m.LicenceIssued, "licence issue date"); err != nil {
		return err
	}
	if err := boundYear(m.LicenceExpiry, "licence expiry date"); err != nil {
		return err
	}
	if !m.LicenceIssued.Zero() && !m.LicenceExpiry.Zero() && m.LicenceExpiry.Before(m.LicenceIssued) {
		return fmt.Errorf("the licence expires on %s, before it was issued on %s", m.LicenceExpiry, m.LicenceIssued)
	}
	if m.Decommissioned {
		if err := boundYear(m.DecommissionedOn, "decommission date"); err != nil {
			return err
		}
	}
	return nil
}

const earliestYear, latestYear = 1900, 2200

func boundYear(d Date, what string) error {
	if d.Zero() {
		return nil
	}
	if d.Year < earliestYear || d.Year > latestYear {
		return fmt.Errorf("the %s %s looks like a typing slip — this tool takes years %d to %d", what, d, earliestYear, latestYear)
	}
	return nil
}

// Machine finds a unit by id.
func (r *Register) Machine(id int) (Machine, bool) {
	for _, m := range r.Machines {
		if m.ID == id {
			return m, true
		}
	}
	return Machine{}, false
}

// EffectiveQAMonths is the QA interval that applies to a unit: its own override,
// or the register default.
func (r *Register) EffectiveQAMonths(m Machine) int {
	if m.QAMonths > 0 {
		return m.QAMonths
	}
	return r.Settings.QAMonths
}

// LookAlikeClinics lists clinic names that fold to the same key but are typed
// differently, so the interface can warn that two spellings became one group.
func (r *Register) LookAlikeClinics() map[string][]string {
	byKey := map[string]map[string]bool{}
	for _, m := range r.Machines {
		k := Key(m.Clinic)
		if k == "" {
			continue
		}
		if byKey[k] == nil {
			byKey[k] = map[string]bool{}
		}
		byKey[k][m.Clinic] = true
	}
	out := map[string][]string{}
	for k, set := range byKey {
		if len(set) < 2 {
			continue
		}
		names := make([]string, 0, len(set))
		for n := range set {
			names = append(names, n)
		}
		sort.Strings(names)
		out[k] = names
	}
	return out
}

// PutMachine adds a unit (ID 0) or edits one. Two units whose clinic and serial
// fold to the same key are refused: they would be one machine split across two
// rows, each holding half its history.
func (r *Register) PutMachine(in Machine) (Machine, error) {
	in.trim()
	if err := in.Validate(); err != nil {
		return Machine{}, err
	}
	if !in.Decommissioned {
		in.DecommissionedOn = Date{}
	}
	if sk := Key(in.Serial); sk != "" {
		for _, m := range r.Machines {
			if m.ID != in.ID && Key(m.Clinic) == Key(in.Clinic) && Key(m.Serial) == sk {
				return Machine{}, fmt.Errorf("serial number %q at %s is already on the register as %s", in.Serial, in.Clinic, m.Name())
			}
		}
	}
	if in.ID == 0 {
		if len(r.Machines) >= MaxMachines {
			return Machine{}, fmt.Errorf("this register already holds %d machines, which is as many as the tool keeps", MaxMachines)
		}
		in.ID = r.newID()
		r.Machines = append(r.Machines, in)
		return in, nil
	}
	for i, m := range r.Machines {
		if m.ID == in.ID {
			r.Machines[i] = in
			return in, nil
		}
	}
	return Machine{}, fmt.Errorf("no machine #%d on the register", in.ID)
}

// Clinics lists the distinct clinic names on the register, each with the first
// spelling seen, in alphabetical order.
func (r *Register) Clinics() []string {
	seen := map[string]bool{}
	var out []string
	for _, m := range r.Machines {
		k := Key(m.Clinic)
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, m.Clinic)
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i]) < strings.ToLower(out[j]) })
	return out
}
