# AERB e-LORA X-ray Service & QA Register

Part of **Open MSME**, free and open-source tools for micro and small businesses in India and the Philippines.
Hub: https://sreenivas-sadhu-prabhakara.github.io/openmsme/

A single-binary tool for a service engineer who maintains diagnostic X-ray units across several clinics. It keeps one
register per machine of its AERB e-LORA licence, its quality-assurance tests and its radiation-protection surveys, shows
what is due or overdue, and prints a clinic-ready compliance report after each service. The record log is append-only and
SHA-256 hash-chained. It runs on the engineer's own machine and makes no network calls.

## What it does

- **Machines.** Each diagnostic X-ray unit with its clinic, make, model and serial, its AERB e-LORA registration and
  licence number, and the expiry printed on the licence. Grouped by clinic. Two units with the same serial at one clinic
  are refused; two spellings of one clinic name are flagged, not silently merged into one.
- **Append-only record log.** Per unit, every QA test, radiation-protection survey and service/repair, as a record that
  cannot be edited or deleted. A correction is a new entry that names the one it supersedes and why; both stay in the log,
  the original struck through. Each record is linked to the previous one by a SHA-256 hash, so a data file changed outside
  the tool is caught: the integrity check names the first record that no longer matches its hash.
- **QA scheduling.** The next QA is due the QA interval (24 months by default) after the last passing test — or now, if the
  unit was serviced on or after the last test, or the last test failed. The interval in force is snapshotted into each QA
  record, so relaxing it later never re-dates a past test. A unit with no QA on record reads **unknown**, never compliant.
- **Due board.** Licences, QA and surveys across all clinics, worst first, as of any date. An empty register reads empty,
  never "nothing due".
- **Compliance report.** One printable page per unit: licence, QA and survey position plus the full record history.
  Stamped **DRAFT** until a named person confirms the governing figures; a DRAFT report is not clinic-ready.
- **Reference dose limits.** AERB's general dose limits shown on the report as context for a survey. The tool does **not**
  measure or compute any dose.
- **Export.** The log and the machine register as CSV, in this tool's own column layout (stated in the file).

## Who it's for

Service engineers and radiographic-equipment maintenance firms in India looking after diagnostic X-ray, CT, mammography,
dental, C-arm and bone-densitometry units for clinics and hospitals, and the clinics' radiation safety officers who
receive the reports. It does **not** track workers' personal radiation doses (TLD dosimetry) — that is a separate job.

## The rules it implements

Every figure lives in `internal/svc/params.go`, is editable in the tool, and is shown with its source. Until a named
person confirms them, every compliance report is stamped DRAFT, and changing any figure clears that confirmation.

| Rule | Figure used | Source (checked) |
|---|---|---|
| e-LORA licence | A diagnostic X-ray unit needs an AERB licence to operate, obtained through e-LORA and displayed on site | AERB, Safety in medical diagnostic X-rays: https://aerb.gov.in/english/safety-in-medical-diagnostic-x-rays (law check of 22 Dec 2026) |
| Licence validity | **Not settled.** The tool takes the expiry printed on the licence and never computes one | no answer found |
| QA interval | At least once in 2 years, and after repairs | AERB, Regulatory requirements for diagnostic radiology facilities (2017): https://aerb.gov.in/images/PDF/DiagnosticRadiology/3.4.1-Regulatory-requirements-for-diagnostic-radiology-facilities.pdf (law check of 22 Dec 2026) |
| Worker dose limit | 20 mSv/yr averaged over 5 consecutive years; no more than 30 mSv in any one year | AERB order on dose limits, Ref. CH/AERB/ITSD/125/2011/1507 of 27 Apr 2011 (under rule 15, Atomic Energy (Radiation Protection) Rules 2004), restated in AERB safety guide AERB/RF/SG/XGE, Dec 2025, Appendix: https://aerb.gov.in/storage/uploads/documents/regdocTyjvJ.pdf (read 29 Dec 2026) |
| Worker, lens / skin / hands and feet | 150 / 500 / 500 mSv a year | same |
| Apprentice or trainee aged 16–18 | 6 mSv effective; 50 lens; 150 skin; 150 hands and feet, a year | same (over 18: worker limits) |
| Public | 1 mSv a year | same |
| Declared pregnancy | 1 mSv to the embryo/foetus for the rest of the pregnancy | same |
| Governing law | Atomic Energy (Radiation Protection) Rules 2004; SHANTI Act 2025 (assent 20 Dec 2025), rules in draft as of Dec 2026. Editable text | https://pib.gov.in/PressReleasePage.aspx?PRID=2220298 (law check of 22 Dec 2026) |

The December 2025 guide the dose limits come from is written for X-ray equipment used in research, education, inspection
and analysis, **not medical use**; the limits are therefore cited as AERB's general limits and shown on the report as
reference only. This tool does not measure, compute or assess any dose.

## Install and run

Go 1.25 or later, standard library only.

```sh
go test ./...
go build -o aerb-elora-x-ray-service-qa .
./aerb-elora-x-ray-service-qa -addr 127.0.0.1:8080 -data ./aerb-elora-x-ray-service-qa-data.json
```

Open the address it prints. It binds to loopback. Back up the one data file.

## Scope and accuracy

What it will **not** do:

- **Treat missing data as a pass.** A unit with no QA test or no survey on record reads *unknown*, and a failed test or
  survey reads *action needed now* — never "all clear". An empty register reads empty.
- **Track personnel doses.** It records machines, not people. Worker TLD badge dosimetry is out of scope. The dose limits
  it shows are reference context for a survey, not a dose assessment.
- **Compute a licence validity.** It takes the expiry printed on the licence; it never works one out from the issue date.
- **Follow a prescribed export layout.** The CSV uses this tool's own column layout, not a form prescribed by AERB or
  e-LORA, and the file says so. Do not file it as one.
- **Prove more than its own log.** The log is append-only and hash-chained *within the tool*: a change made to the data
  file outside the tool is detected by the integrity check, which names the first broken record. It does not sign or
  timestamp the log with any external authority.
- **Connect to anything.** No network calls, no e-LORA or AERB link, no telemetry.
- **Make anyone compliant.** It knows only the rules in the table above and only the data you type in. It does not make a
  clinic or a unit compliant, licensed or safe. Confirm every date, interval and figure with AERB and the current e-LORA
  system before acting.

**Who can read the data:** the data file is created with permission 0600, so only the user account that runs the tool can
read it, plus anyone with administrator access to the machine and anyone holding a backup. It holds clinics' names,
equipment serials and AERB licence numbers. Exported file names carry no clinic names.

**Same-browser only:** the interface is served by the local binary. Other devices cannot use it unless you deliberately
change `-addr`, and nothing syncs between machines.

## Licence

MIT. See `LICENSE`.
