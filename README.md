# FASTag Toll Reconciliation & Overcharge Dispute Builder

Part of [Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/): free, open-source tools for micro and small businesses in India and the Philippines. Explainer: <https://sreenivas-sadhu-prabhakara.github.io/fastag-toll-reconciliation-overcharge/>.

## What it does

A local web app (one Go binary, standard library only) that:

- **Imports a FASTag issuer or bank statement** (CSV, or semicolon- or tab-separated). It finds the heading row under any preamble, recognises columns by name and shows the mapping back for you to correct. Importing the same or an overlapping statement again adds only the lines it does not already hold (lines are matched by fingerprint, counted as a multiset, so a genuine double deduction printed twice in one file is kept twice). A wrongly imported file can be removed, unless a dispute step is recorded on one of its lines.
- **Ties each toll to a truck** (by registration number or tag ID, compared with case, spaces and punctuation removed) **and to a trip** (the trip whose time span the toll falls in). It flags a toll while the truck was on no trip, at a plaza off the trip's route, or covered by two overlapping trips.
- **Flags** a second deduction for the same truck at the same plaza within a window (30 minutes by default; this is the tool's own rule of thumb); a charge equal to a dearer class's fee at that plaza; a charge at 1.25 times or 2 times the truck's fee; any other overcharge; a plaza or truck not on your list, with look-alike names shown beside it; and a class printed on the statement that differs from the tag's class.
- **Matches refunds** on the statement to the deduction they give back, either in full or just the excess, so money already returned is never claimed twice.
- **Prepares a plaza-wise dispute note** (print or copy as text). It records what you say happened (raised with complaint number, refunded, refused, set aside, "truck was not there") as append-only steps. A raised claim keeps a snapshot of what was asked for.
- **Adds up toll cost** per truck per month and per trip, net of refunds, with money still under dispute shown but not subtracted. Exports CSV.
- **Tracks toll e-notices**: plain fee until 72 hours after issue, twice the fee after that, the 72-hour representation window, the five-day decision, and VAHAN recording after 15 days. It also warns when the statement already shows that toll deducted.

## Who it's for

Fleet owners and transporters in India running several FASTag-fitted trucks.

## The named rules it implements

| Rule | Figure used | From | Source (read on) |
|---|---|---|---|
| National Highways Fee (Determination of Rates and Collection) (Second Amendment) Rules, 2026, rule 14: amount payable on a toll e-notice | 2 times the applicable toll (setting `enoticePercent`, default 200) | 17 Mar 2026 | [NHAI press release, 18 Mar 2026](https://nhai.gov.in/nhai/sites/default/files/2026-03/NHAI_Press_Release_18-03-2026.pdf) (29 Dec 2026; gazette not read) |
| Same rule: pay within this and only the original fee is due | 72 hours from issue | 17 Mar 2026 | same |
| Same rule: representation on the portal | within 72 hours of issue; to be disposed of within five days or the claim lapses (the tool counts the five days from the day you filed) | 17 Mar 2026 | same |
| Same rule: recorded in VAHAN | unpaid beyond 15 days with no representation pending | 17 Mar 2026 | same |
| Unpaid toll blocks a national permit, fitness renewal and NOC: CMV (Second Amendment) Rules 2026 | message only | 2026 | press reports, via the catalog's law check of 22 Dec 2026 |
| No cash at NH plazas; fee by UPI without a working FASTag | 1.25 times the fee (setting `upiPercent`, default 125) | 10 Apr 2026 | [Outlook Money, 6 Apr 2026](https://www.outlookmoney.com/news/cash-not-an-option-at-toll-plazas-fastag-mandatory-for-toll-fee-payment-upi-at-extra-cost) (29 Dec 2026; press, not the gazette) |
| NETC/FASTag dispute time limit with the issuer | **not settled**: no official figure found; blank setting you fill from your issuer | | searched 29 Dec 2026 |
| Plaza fees by vehicle class | **none shipped**: entered by you with a from-date and source; a claim on a fee not ticked "checked" is DRAFT and cannot be marked raised | | your plaza's fee board / NHAI fee page |

All rule figures live in one file, `internal/toll/params.go`.

## Install and run

```sh
go build
./fastag-toll-reconciliation-overcharge -addr 127.0.0.1:8080 -data ./fastag-toll-reconciliation-overcharge-data.json
```

Open the printed address. Tests: `go test ./...` (also `gofmt -l .` and `go vet ./...`).

**Your data.** Everything is in the one `-data` JSON file, written with mode 0600 (readable only by your user account and the machine's administrators). The file holds vehicle numbers, tag IDs and toll history. It is never sent anywhere: the tool makes no outbound connection. Exported CSV file names carry no vehicle or tag numbers. An empty, cut-off or foreign file is refused at start-up rather than opened as an empty book.

## Scope and accuracy: what it does NOT do

- It **does not file or send** anything. It prepares a note; you raise the dispute with your issuer (app, portal, branch, or the NHAI 1033 helpline) and type in the complaint number.
- The dispute note is **this tool's own working layout**, not a prescribed NPCI, NHAI or bank form.
- It knows **no plaza fees**, return-journey fees, monthly passes or local concessions. A charge below the fee on file is reported as "below the fee", never claimed. A toll with no fee on file reads **not checked**, never correct.
- Duplicate finding cannot tell a genuine second trip inside the window from a double deduction. You set the claim aside with a reason. With dates but no times on the statement, it only raises a "check" flag.
- Refund matching uses the same truck and plaza and the full amount or the excess, or a reference number quoted in the description. A refund for a statement you have not imported shows as unmatched.
- It reads CSV only (not PDF or Excel), with day-first dates. A file in which any date can only be read month first (04/13/2026) is refused whole; a month-first file whose days are all 12 or under cannot be told apart and is read day first, so check the dates on the first lines after an import. Amounts must use a point for paise; a comma is accepted only as a well-formed thousands separator.
- Times are Indian wall-clock times as printed; nothing is converted.
- One machine, one data file: no sync between devices.
- Not legal advice.

## Licence

MIT. See [LICENSE](LICENSE).
