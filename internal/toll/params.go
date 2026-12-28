package toll

// Every figure this tool prints that comes from a rule lives in this file,
// with where it came from. Anything not here is the owner's own setting.

// Rule is one figure from a published rule, as the tool shows it.
type Rule struct {
	What      string `json:"what"`
	Value     string `json:"value"`
	Effective string `json:"effective"`
	Source    string `json:"source"`
	Checked   string `json:"checked"`
}

// E-notice clocks: National Highways Fee (Determination of Rates and
// Collection) (Second Amendment) Rules, 2026, rule 14, as described by the
// NHAI press release of 18 March 2026. The gazette text was not read.
const (
	ENoticePlainFeeHours   = 72 // pay within this and only the original fee is due
	ENoticeRepresentHours  = 72 // representation through the portal within this
	ENoticeDisposeDays     = 5  // representation must be disposed of within this, or the claim lapses
	ENoticeVahanAfterDays  = 15 // unpaid beyond this, with no representation pending, recorded in VAHAN
	DefaultENoticePercent  = 200
	DefaultUPIPercent      = 125
	DefaultDuplicateWindow = 30 // minutes: this tool's own heuristic, not a rule
	DefaultReversalDays    = 60 // days after a deduction a refund is looked for: this tool's own heuristic
)

const (
	srcNHAI    = "https://nhai.gov.in/nhai/sites/default/files/2026-03/NHAI_Press_Release_18-03-2026.pdf"
	srcOutlook = "https://www.outlookmoney.com/news/cash-not-an-option-at-toll-plazas-fastag-mandatory-for-toll-fee-payment-upi-at-extra-cost"
)

// Rules is the list shown on the Settings tab and in the README.
func Rules() []Rule {
	return []Rule{
		{"Amount payable on a toll e-notice", "2 times the applicable toll", "17 March 2026", srcNHAI, "NHAI press release read 29 Dec 2026; gazette not read"},
		{"Pay within this and only the original fee is due", "72 hours of issue of the e-notice", "17 March 2026", srcNHAI, "NHAI press release read 29 Dec 2026"},
		{"Representation against an e-notice", "through the designated portal within 72 hours of issue; to be disposed of within five days, or the claim lapses", "17 March 2026", srcNHAI, "NHAI press release read 29 Dec 2026"},
		{"Unpaid e-notice recorded in VAHAN", "unpaid beyond 15 days with no representation pending", "17 March 2026", srcNHAI, "NHAI press release read 29 Dec 2026"},
		{"Fee when paying by UPI without a working FASTag", "1.25 times the normal fee; cash no longer taken", "10 April 2026", srcOutlook, "press report (Outlook Money, 6 Apr 2026), not the gazette"},
		{"Time limit to dispute a FASTag deduction with the issuer", "NOT SETTLED: no official NPCI/NETC figure found. Set your issuer's own limit in Settings", "", "", "searched 29 Dec 2026, only conflicting consumer guides found"},
	}
}
