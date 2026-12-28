package toll

import (
	"bufio"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

// Direction is which way the money moved on the tag account.
type Direction string

const (
	Debit  Direction = "debit"
	Credit Direction = "credit"
)

// Txn is one statement line as the issuer printed it. It is never edited
// after import: what the bank said stays what the bank said, and everything the
// tool concludes about it is worked out again from the current master data.
type Txn struct {
	Key       string    `json:"key"` // fingerprint + "#n" occurrence: see Merge
	At        time.Time `json:"at"`  // Indian wall clock, see when.go
	NoTime    bool      `json:"noTime,omitempty"`
	Vehicle   string    `json:"vehicle,omitempty"` // registration number as printed
	Tag       string    `json:"tag,omitempty"`     // tag ID as printed
	Plaza     string    `json:"plaza,omitempty"`
	Ref       string    `json:"ref,omitempty"`
	Narration string    `json:"narration,omitempty"`
	Class     string    `json:"class,omitempty"` // vehicle class the issuer printed, if any
	Dir       Direction `json:"dir"`
	Amount    Money     `json:"amount"` // paise, always positive; Dir says which way
	Source    string    `json:"source"` // file name and line
	Batch     int       `json:"batch"`  // which import added it
	Imported  time.Time `json:"imported"`
}

type role string

const (
	rDate      role = "date"
	rTime      role = "time"
	rVehicle   role = "vehicle"
	rTag       role = "tag"
	rPlaza     role = "plaza"
	rRef       role = "ref"
	rNarration role = "narration"
	rDebit     role = "debit"
	rCredit    role = "credit"
	rAmount    role = "amount"
	rType      role = "type"
	rClass     role = "class"
)

// Roles lists the columns the reader looks for, in the order the import form
// shows them.
var Roles = []string{"date", "time", "vehicle", "tag", "plaza", "ref", "narration", "debit", "credit", "amount", "type", "class"}

// synonyms are header names seen on FASTag issuer and bank exports, compared
// after Key (case, spaces and punctuation removed). Earlier names win, so the
// reader time of a toll is preferred to the later processing date.
var synonyms = []struct {
	role  role
	names []string
}{
	{rDate, []string{"READERDATETIME", "READERDATE", "TRANSACTIONDATETIME", "TRANSACTIONDATEANDTIME", "TXNDATETIME", "TRANSACTIONDATE", "TXNDATE", "TOLLDATETIME", "TOLLDATE", "DATETIME", "DATEANDTIME", "DATE", "TRANDATE", "PROCESSINGDATETIME", "PROCESSINGDATE", "PROCESSEDDATE", "POSTINGDATE"}},
	{rTime, []string{"READERTIME", "TRANSACTIONTIME", "TXNTIME", "TOLLTIME", "TIME"}},
	{rVehicle, []string{"VEHICLENUMBER", "VEHICLENO", "VEHICLEREGNO", "VEHICLEREGISTRATIONNUMBER", "VEHICLEREGISTRATIONNO", "VRN", "REGNO", "REGISTRATIONNUMBER", "REGISTRATIONNO", "VEHICLE"}},
	{rTag, []string{"TAGID", "TAGNUMBER", "TAGNO", "TID", "TAGSERIALNUMBER", "TAGSERIALNO", "FASTAGID", "FASTAGNUMBER", "TAGSERIAL"}},
	{rPlaza, []string{"PLAZANAME", "TOLLPLAZANAME", "TOLLPLAZA", "PLAZA", "TOLLNAME", "PLAZADESCRIPTION", "TOLLLOCATION", "LOCATION", "PLAZACODE", "PLAZAID"}},
	{rRef, []string{"TRANSACTIONID", "TXNID", "TRANSACTIONREFERENCENO", "TRANSACTIONREFERENCENUMBER", "TRANSACTIONREFNO", "TXNREFNO", "REFERENCENO", "REFERENCENUMBER", "REFNO", "RRN", "UNIQUETRANSACTIONID", "TRANSACTIONNO", "TXNNO"}},
	{rNarration, []string{"DESCRIPTION", "NARRATION", "PARTICULARS", "REMARKS", "TRANSACTIONDESCRIPTION", "DETAILS", "ACTIVITY", "TRANSACTIONDETAILS"}},
	{rDebit, []string{"DEBIT", "DEBITAMOUNT", "DEBITAMT", "DRAMOUNT", "DEBITRS", "DEBITINR", "AMOUNTDEBITED", "WITHDRAWAL", "WITHDRAWALAMOUNT", "DR"}},
	{rCredit, []string{"CREDIT", "CREDITAMOUNT", "CREDITAMT", "CRAMOUNT", "CREDITRS", "CREDITINR", "AMOUNTCREDITED", "DEPOSIT", "DEPOSITAMOUNT", "CR"}},
	{rAmount, []string{"AMOUNT", "TRANSACTIONAMOUNT", "TXNAMOUNT", "TOLLAMOUNT", "AMOUNTRS", "AMOUNTINR", "AMT", "TOLLFEE", "FARE"}},
	{rType, []string{"DRCR", "CRDR", "DEBITCREDIT", "CREDITDEBIT", "TRANSACTIONTYPE", "TXNTYPE", "TYPE", "ENTRYTYPE"}},
	{rClass, []string{"VEHICLECLASS", "CLASSOFVEHICLE", "VEHICLECATEGORY", "TAGCLASS", "AVCCLASS", "VC", "CLASS"}},
}

// Mapping is which statement column was read as what, keyed by role. It is
// shown back to the owner before anything is saved.
type Mapping map[string]string

func mapColumns(header []string, overrides map[string]string) (map[role]int, Mapping, error) {
	cols, taken, mapping := map[role]int{}, map[int]bool{}, Mapping{}
	for name, col := range overrides {
		if !knownRole(name) {
			return nil, nil, fmt.Errorf("%q is not a column this tool reads", name)
		}
		if col == "" {
			cols[role(name)] = -1 // the owner said: this file has no such column
			continue
		}
		found := -1
		for i, h := range header {
			if strings.TrimSpace(h) == col {
				found = i
			}
		}
		if found < 0 {
			return nil, nil, fmt.Errorf("the file has no column headed %q", col)
		}
		if taken[found] {
			return nil, nil, fmt.Errorf("the column %q is chosen for two things", col)
		}
		cols[role(name)], taken[found], mapping[name] = found, true, col
	}
	for _, syn := range synonyms {
		if _, done := cols[syn.role]; done {
			continue
		}
	names:
		for _, name := range syn.names {
			for i, h := range header {
				if !taken[i] && Key(h) == name {
					cols[syn.role], taken[i], mapping[string(syn.role)] = i, true, strings.TrimSpace(h)
					break names
				}
			}
		}
	}
	for r, i := range cols {
		if i < 0 {
			delete(cols, r)
		}
	}
	return cols, mapping, nil
}

func knownRole(name string) bool {
	for _, r := range Roles {
		if r == name {
			return true
		}
	}
	return false
}

// Parsed is a statement read but not yet merged into the book.
type Parsed struct {
	Headers  []string `json:"headers"`
	Mapping  Mapping  `json:"mapping"`
	Txns     []Txn    `json:"-"`
	Rows     int      `json:"rows"`     // data rows below the header
	Read     int      `json:"read"`     // rows turned into transactions
	Skipped  int      `json:"skipped"`  // rows refused, each named in Warnings
	FromText int      `json:"fromText"` // rows whose direction came from the description
	Warnings []string `json:"warnings"`
}

const maxWarnings = 60

func (p *Parsed) warn(format string, args ...any) {
	if len(p.Warnings) < maxWarnings {
		p.Warnings = append(p.Warnings, fmt.Sprintf(format, args...))
	} else if len(p.Warnings) == maxWarnings {
		p.Warnings = append(p.Warnings, "… and more rows like these: fix the file and import it again")
	}
}

// ParseStatement reads a FASTag issuer or bank statement exported as CSV (or
// semicolon- or tab-separated text). overrides pins a role to a header the
// owner chose; fallbackVehicle is used for a single-truck statement that has
// no vehicle column. A row that cannot be read is skipped and named in the
// warnings. A file whose dates read month-first is refused whole, because
// every date in it might then be silently swapped.
func ParseStatement(r io.Reader, file string, overrides map[string]string, fallbackVehicle string) (Parsed, error) {
	raw, err := io.ReadAll(bufio.NewReader(r))
	if err != nil {
		return Parsed{}, fmt.Errorf("could not read the file: %w", err)
	}
	text := strings.TrimPrefix(string(raw), "\ufeff")
	if strings.TrimSpace(text) == "" {
		return Parsed{}, errors.New("the file is empty")
	}
	reader := csv.NewReader(strings.NewReader(text))
	reader.Comma = sniffDelimiter(text)
	reader.FieldsPerRecord = -1
	reader.LazyQuotes = true
	var records [][]string
	var lines []int
	for {
		rec, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return Parsed{}, fmt.Errorf("the file is not readable as CSV: %w", err)
		}
		line, _ := reader.FieldPos(0)
		records, lines = append(records, rec), append(lines, line)
	}

	headerAt := -1
	var cols map[role]int
	out := Parsed{Warnings: []string{}}
	for i := 0; i < len(records) && i < 40; i++ {
		c, m, err := mapColumns(records[i], overrides)
		if err != nil {
			continue
		}
		_, hasDate := c[rDate]
		_, hasAmt := c[rAmount]
		_, hasDr := c[rDebit]
		_, hasCr := c[rCredit]
		if hasDate && (hasAmt || hasDr || hasCr) {
			headerAt, cols, out.Mapping = i, c, m
			break
		}
	}
	if headerAt < 0 && len(overrides) > 0 {
		return Parsed{}, errors.New("no row of the file has the column headings you chose, with a date and an amount among them")
	}
	if headerAt < 0 {
		return Parsed{}, errors.New("no header row with a date column and an amount column was found in the first 40 rows; export the statement as CSV with its column headings")
	}
	out.Headers = records[headerAt]
	_, hasVehicle := cols[rVehicle]
	_, hasTag := cols[rTag]
	if !hasVehicle && !hasTag && Key(fallbackVehicle) == "" {
		out.warn("the file has no vehicle or tag column: choose the truck this statement belongs to, or every row stays unmatched")
	}
	if _, ok := cols[rPlaza]; !ok {
		out.warn("the file has no plaza column: no deduction can be checked against a plaza fee until you choose one")
	}

	cell := func(rec []string, r role) string {
		i, ok := cols[r]
		if !ok || i >= len(rec) {
			return ""
		}
		return strings.TrimSpace(rec[i])
	}
	var monthFirstRows []string
	for i := headerAt + 1; i < len(records); i++ {
		rec, line := records[i], lines[i]
		if blank(rec) {
			continue
		}
		out.Rows++
		where := fmt.Sprintf("line %d", line)
		dateText := cell(rec, rDate)
		if t := cell(rec, rTime); t != "" {
			dateText += " " + t
		}
		if dateText == "" && isFooter(rec) {
			out.Rows--
			continue
		}
		at, noTime, err := ParseStamp(dateText)
		if err != nil {
			if monthFirst(dateText) {
				monthFirstRows = append(monthFirstRows, fmt.Sprintf("%s (%s)", dateText, where))
			}
			if !isFooter(rec) {
				out.Skipped++
				out.warn("%s skipped: %v", where, err)
			} else {
				out.Rows--
			}
			continue
		}
		dir, amount, fromText, err := direction(cell(rec, rDebit), cell(rec, rCredit), cell(rec, rAmount), cell(rec, rType), cell(rec, rNarration))
		if err != nil {
			out.Skipped++
			out.warn("%s skipped: %v", where, err)
			continue
		}
		if amount == 0 {
			out.Skipped++
			out.warn("%s skipped: the amount is zero", where)
			continue
		}
		if fromText {
			out.FromText++
		}
		narr := cell(rec, rNarration)
		if t := cell(rec, rType); t != "" && typeDirection(t) == "" && !strings.Contains(strings.ToUpper(narr), strings.ToUpper(t)) {
			narr = strings.TrimSpace(t + " " + narr)
		}
		vehicle := cell(rec, rVehicle)
		if vehicle == "" && cell(rec, rTag) == "" {
			vehicle = strings.TrimSpace(fallbackVehicle)
		}
		out.Txns = append(out.Txns, Txn{
			At: at, NoTime: noTime, Vehicle: vehicle, Tag: cell(rec, rTag), Plaza: cell(rec, rPlaza),
			Ref: cell(rec, rRef), Narration: narr, Class: cell(rec, rClass), Dir: dir, Amount: amount,
			Source: fmt.Sprintf("%s %s", file, where),
		})
	}
	if len(monthFirstRows) > 0 {
		return Parsed{}, fmt.Errorf("dates in this file read month first, e.g. %s. This tool reads day first (12-04-2026 is 12 April), so every other date in the file could be silently swapped. Export the statement with day-first or YYYY-MM-DD dates and import again", monthFirstRows[0])
	}
	out.Read = len(out.Txns)
	if out.Read == 0 {
		return out, errors.New("no transaction in the file could be read: see the reasons below")
	}
	return out, nil
}

func blank(rec []string) bool {
	for _, f := range rec {
		if strings.TrimSpace(f) != "" {
			return false
		}
	}
	return true
}

func isFooter(rec []string) bool {
	for _, f := range rec {
		k := Key(f)
		if strings.HasPrefix(k, "TOTAL") || strings.HasPrefix(k, "OPENINGBALANCE") || strings.HasPrefix(k, "CLOSINGBALANCE") || strings.HasPrefix(k, "GRANDTOTAL") {
			return true
		}
	}
	return false
}

func typeDirection(t string) Direction {
	switch Key(t) {
	case "DR", "D", "DEBIT", "DEBITED", "WITHDRAWAL":
		return Debit
	case "CR", "C", "CREDIT", "CREDITED", "DEPOSIT":
		return Credit
	}
	return ""
}

// textDirection reads the way the money went from a description, only for
// words that leave no doubt.
func textDirection(s string) Direction {
	k := Key(s)
	for _, w := range []string{"REVERS", "REFUND", "CHARGEBACK", "RECHARGE", "TOPUP", "LOADMONEY", "ADDMONEY", "CASHBACK"} {
		if strings.Contains(k, w) {
			return Credit
		}
	}
	for _, w := range []string{"TOLL", "DEDUCT", "PARKING"} {
		if strings.Contains(k, w) {
			return Debit
		}
	}
	return ""
}

// direction works out which way the money moved and how much, from whichever
// columns the statement has: separate debit and credit columns, an amount with
// a Dr/Cr type column, a signed or marked amount, or failing all of those the
// description. It refuses a row it cannot tell, rather than guess.
func direction(debit, credit, amount, typ, narration string) (Direction, Money, bool, error) {
	dr, err := parseAmount(debit)
	if err != nil {
		return "", 0, false, fmt.Errorf("debit %v", err)
	}
	cr, err := parseAmount(credit)
	if err != nil {
		return "", 0, false, fmt.Errorf("credit %v", err)
	}
	if !dr.empty && dr.value == 0 {
		dr.empty = true
	}
	if !cr.empty && cr.value == 0 {
		cr.empty = true
	}
	switch {
	case !dr.empty && !cr.empty:
		return "", 0, false, fmt.Errorf("both a debit (%s) and a credit (%s) on one row", debit, credit)
	case !dr.empty:
		return Debit, dr.value, false, nil
	case !cr.empty:
		return Credit, cr.value, false, nil
	}
	amt, err := parseAmount(amount)
	if err != nil {
		return "", 0, false, fmt.Errorf("amount %v", err)
	}
	if amt.empty {
		return "", 0, false, errors.New("no amount")
	}
	if d := typeDirection(typ); d != "" {
		return d, amt.value, false, nil
	}
	switch {
	case amt.marker == "DR":
		return Debit, amt.value, false, nil
	case amt.marker == "CR":
		return Credit, amt.value, false, nil
	case amt.negative:
		return Debit, amt.value, false, nil
	}
	if d := textDirection(typ + " " + narration); d != "" {
		return d, amt.value, true, nil
	}
	return "", 0, false, fmt.Errorf("cannot tell whether %s was money in or out: choose a debit/credit or type column", amount)
}

func sniffDelimiter(text string) rune {
	best, bestCount := ',', 0
	lines := strings.SplitN(text, "\n", 41)
	for _, d := range []rune{',', ';', '\t', '|'} {
		count := 0
		for _, line := range lines {
			count += strings.Count(line, string(d))
		}
		if count > bestCount {
			best, bestCount = d, count
		}
	}
	return best
}

// fingerprint identifies a statement line across exports. The description is
// left out because issuers reword it between exports; the reference, when the
// statement prints one, carries the identity.
func fingerprint(t Txn) string {
	parts := []string{FormatStamp(t.At, t.NoTime), string(t.Dir), t.Amount.Plain(), Key(t.Ref)}
	if Key(t.Ref) == "" {
		parts = append(parts, Key(t.Vehicle), Key(t.Tag), PlazaKey(t.Plaza))
	}
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x1f")))
	return hex.EncodeToString(sum[:8])
}
