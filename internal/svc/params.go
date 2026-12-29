package svc

import (
	"errors"
	"fmt"
	"strings"
)

// Every statutory figure this tool prints lives in this one file. Each is a
// default the engineer can change under Settings, and each change is written to
// the append-only log as a settings entry. Until a named person confirms the
// figures against the current AERB documents, every compliance report is
// stamped DRAFT and cannot be marked ready for a clinic.

// SourceQA is where the two-year QA interval comes from.
const SourceQA = "AERB, Regulatory requirements for diagnostic radiology facilities (2017): quality assurance at least once in two years and after repairs — https://aerb.gov.in/images/PDF/DiagnosticRadiology/3.4.1-Regulatory-requirements-for-diagnostic-radiology-facilities.pdf (law check of 22 December 2026)"

// SourceLicence is where the e-LORA licence duty comes from.
const SourceLicence = "AERB, Safety in medical diagnostic X-rays: a diagnostic X-ray unit needs an AERB licence to operate, obtained through e-LORA and displayed on site — https://aerb.gov.in/english/safety-in-medical-diagnostic-x-rays (law check of 22 December 2026)"

// SourceDoseLimits is where the reference dose limits come from. AERB's order on
// dose limits (Ref. CH/AERB/ITSD/125/2011/1507, 27 April 2011, under rule 15 of
// the Atomic Energy (Radiation Protection) Rules, 2004) is restated in an
// appendix of the AERB safety guide AERB/RF/SG/XGE of December 2025. That guide
// is for X-ray equipment used in research, education, inspection and analysis,
// not medical use, so the limits are cited as AERB's general limits.
const SourceDoseLimits = "AERB order on dose limits, Ref. CH/AERB/ITSD/125/2011/1507 of 27 April 2011 (under rule 15, Atomic Energy (Radiation Protection) Rules 2004), as restated in AERB safety guide AERB/RF/SG/XGE (December 2025), Appendix — https://aerb.gov.in/storage/uploads/documents/regdocTyjvJ.pdf (read 29 December 2026)"

// DefaultActAndRules names the governing law as editable text. The SHANTI Act
// 2025 received assent on 20 December 2025; its rules were still in draft when
// this tool was written and AERB's pages still cited the 2004 rules.
const DefaultActAndRules = "Atomic Energy (Radiation Protection) Rules, 2004 and AERB's directions under them; the SHANTI Act, 2025 (assent 20 December 2025) gives AERB a statutory footing and its rules were in draft as of December 2026 — check current rules"

// Limits are AERB's general dose limits, shown on the compliance report as
// reference context for a radiation-protection survey. This tool does NOT
// measure or compute any dose: the figures are printed so the survey report can
// be read against them by the person who did the survey. Each value is in
// microsievert (µSv) to keep it an exact integer, and shown in mSv in the UI.
type Limits struct {
	WorkerYear      int `json:"workerYearUSv"`      // effective dose in any one year: 30 mSv
	WorkerFiveYear  int `json:"workerFiveYearUSv"`  // 20 mSv/yr averaged over five consecutive years: 100 mSv in any five
	WorkerLens      int `json:"workerLensUSv"`      // lens of the eye: 150 mSv a year
	WorkerSkin      int `json:"workerSkinUSv"`      // skin: 500 mSv a year
	WorkerExtremity int `json:"workerExtremityUSv"` // hands and feet: 500 mSv a year

	TraineeYear      int `json:"traineeYearUSv"`      // apprentices/trainees aged 16 to 18: 6 mSv a year
	TraineeLens      int `json:"traineeLensUSv"`      // 50 mSv a year
	TraineeSkin      int `json:"traineeSkinUSv"`      // 150 mSv a year
	TraineeExtremity int `json:"traineeExtremityUSv"` // 150 mSv a year

	Public    int `json:"publicYearUSv"` // member of the public: 1 mSv a year
	Pregnancy int `json:"pregnancyUSv"`  // embryo/foetus, once pregnancy is declared: 1 mSv for the rest of the pregnancy
}

// mSvToUSv converts whole millisievert to microsievert.
func mSvToUSv(mSv int) int { return mSv * 1000 }

// DefaultLimits are AERB's figures as read on 29 December 2026.
func DefaultLimits() Limits {
	return Limits{
		WorkerYear: mSvToUSv(30), WorkerFiveYear: mSvToUSv(100), WorkerLens: mSvToUSv(150),
		WorkerSkin: mSvToUSv(500), WorkerExtremity: mSvToUSv(500),
		TraineeYear: mSvToUSv(6), TraineeLens: mSvToUSv(50), TraineeSkin: mSvToUSv(150), TraineeExtremity: mSvToUSv(150),
		Public: mSvToUSv(1), Pregnancy: mSvToUSv(1),
	}
}

func (l Limits) named() map[string]int {
	return map[string]int{
		"worker, any one year": l.WorkerYear, "worker, any five consecutive years": l.WorkerFiveYear,
		"worker, lens of the eye": l.WorkerLens, "worker, skin": l.WorkerSkin, "worker, hands and feet": l.WorkerExtremity,
		"trainee, a year": l.TraineeYear, "trainee, lens of the eye": l.TraineeLens, "trainee, skin": l.TraineeSkin,
		"trainee, hands and feet": l.TraineeExtremity, "public, a year": l.Public,
		"declared pregnancy, rest of pregnancy": l.Pregnancy,
	}
}

// Validate refuses a limit of nought or less and an obviously transposed pair.
func (l Limits) Validate() error {
	for name, v := range l.named() {
		if v <= 0 {
			return fmt.Errorf("the limit %q must be more than 0 µSv", name)
		}
	}
	if l.TraineeYear > l.WorkerYear {
		return errors.New("the trainee yearly limit is higher than the worker limit: check the figures")
	}
	return nil
}

// MaxQAMonths bounds the editable QA interval.
const MaxQAMonths = 120

// Settings is everything the engineer can set. It governs the whole register,
// not one clinic: a service engineer works to the same AERB rules everywhere.
type Settings struct {
	Engineer    string `json:"engineer"`    // who maintains this register
	ActAndRules string `json:"actAndRules"` // governing law, editable
	QAMonths    int    `json:"qaMonths"`    // longest gap between QA tests; source SourceQA
	Limits      Limits `json:"limits"`      // reference dose limits

	// FiguresConfirmedOn is the day a named person confirmed the figures above
	// against the current AERB documents. Zero means not confirmed: every
	// compliance report is then a DRAFT and cannot be marked clinic-ready. Any
	// change to QAMonths, the limits or the Act text clears it.
	FiguresConfirmedOn Date   `json:"figuresConfirmedOn"`
	FiguresConfirmedBy string `json:"figuresConfirmedBy"`
}

// DefaultSettings is a new register's settings.
func DefaultSettings() Settings {
	return Settings{ActAndRules: DefaultActAndRules, QAMonths: 24, Limits: DefaultLimits()}
}

// Validate checks settings arriving from a form.
func (s Settings) Validate() error {
	if err := s.Limits.Validate(); err != nil {
		return err
	}
	if s.QAMonths < 1 || s.QAMonths > MaxQAMonths {
		return fmt.Errorf("a QA interval of %d months is outside 1 to %d", s.QAMonths, MaxQAMonths)
	}
	if strings.TrimSpace(s.ActAndRules) == "" {
		return errors.New("name the governing Act and rules: leave the default text if unsure")
	}
	return nil
}

// Draft reports whether compliance reports must be stamped DRAFT because the
// figures have not been confirmed.
func (s Settings) Draft() bool { return s.FiguresConfirmedOn.Zero() }

// figuresEqual reports whether two settings carry the same governing figures,
// so a save that leaves them untouched keeps the confirmation.
func figuresEqual(a, b Settings) bool {
	return a.QAMonths == b.QAMonths && a.Limits == b.Limits &&
		strings.TrimSpace(a.ActAndRules) == strings.TrimSpace(b.ActAndRules)
}
