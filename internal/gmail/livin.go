package gmail

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/pam/recap/backend-go/internal/store"
)

// Livin notification parsing.
//
// The parser is deliberately conservative: the merchant label must be the business name
// (`Penerima` first, then `Merchant`). A Merchant PAN, Customer PAN or reference number is an
// identifier, never a business name — the P0 bug this project already paid for. Anything it cannot
// prove becomes UNRESOLVED with a reason code so the import report stays honest.

// ParsedNotification is one notification after parsing. Reason is set only when Status is
// UNRESOLVED.
type ParsedNotification struct {
	Status        string
	Reason        string
	Direction     string
	AmountMinor   int64
	EventAt       time.Time
	MerchantLabel string
	Description   string
	Reference     string
	// MethodCode is the proven transaction method (QRIS/TRANSFER/BI_FAST). The source gate must
	// still match it to an active bank_import_sources row before the row may be imported.
	MethodCode string
	// FeeMinor and TotalMinor are the validated printed fee/total. OI-25: the imported expense is
	// the debited total (principal + fee) when TotalMinor is proven, and the fee is never a second
	// transaction. TotalMinor stays zero when the template prints no fee/total.
	FeeMinor   int64
	TotalMinor int64
}

// ImportAmountMinor is the amount the ledger records for a parsed debit. OI-25: when the template
// printed a fee and the validated total, the debited total is the expense; otherwise the principal
// is used. The fee is already inside the total, so it is counted exactly once.
func (p ParsedNotification) ImportAmountMinor() int64 {
	if p.TotalMinor > 0 {
		return p.TotalMinor
	}
	return p.AmountMinor
}

// TemplateVersion identifies the parser generation stored with imported rows. v3 parses every
// printed rupiah amount into minor units (1/100 IDR); v1/v2 stored whole rupiah, which made every
// imported row look 100x smaller than the same amount entered manually.
const TemplateVersion = TemplateLivin

var (
	jakarta = mustLoadJakarta()
	// WITA (Asia/Makassar) and WIT (Asia/Jayapura) are fixed-offset zones, so no tzdata is needed.
	wita = time.FixedZone("WITA", 8*60*60)
	wit  = time.FixedZone("WIT", 9*60*60)

	labelKeyPattern = regexp.MustCompile(`(?i)^(penerima|nama penerima|merchant|nama merchant|` +
		`toko|nama toko|biller|nama biller|merchant name|recipient)\s*[:\-]\s*(.+)$`)
	// labelBarePattern handles the production Livin layout where the label sits alone on its line
	// and the business name follows on the next line (no colon). Fixtures used inline labels; real
	// notification emails use the stacked form, so both must parse.
	labelBarePattern = regexp.MustCompile(`(?i)^(penerima|nama penerima|merchant|nama merchant|` +
		`toko|nama toko|biller|nama biller|merchant name|recipient)\s*:?\s*$`)
	// labelSpacePattern handles the two-column HTML layout where the label and its value are on the
	// same line without a colon ("Penerima Penerima Contoh"). It is tried last so an inline
	// "Label: value" and a stacked bare label keep their existing precedence.
	labelSpacePattern = regexp.MustCompile(`(?i)^(penerima|nama penerima|merchant|nama merchant|` +
		`toko|nama toko|biller|nama biller|merchant name|recipient)\s+(.+)$`)
	amountPattern = regexp.MustCompile(`(?i)(?:jumlah|nominal(?:\s+(?:transfer|transaksi))?|` +
		`total(?:\s+pembayaran)?|amount)\s*[:\-]?\s*(?:rp\.?\s*)?([0-9][0-9.,]*)`)
	standaloneAmountPattern = regexp.MustCompile(`(?i)rp\.?\s*([0-9][0-9.,]*)`)
	datePattern             = regexp.MustCompile(`(?i)(?:tanggal(?:\s*(?:&|dan)?\s*waktu)?|` +
		`waktu|transaction date|date)\s*[:\-]\s*(.+)$`)
	referencePattern = regexp.MustCompile(`(?i)(?:no\.?\s*referensi(?:\s+bi[\s-]?fast)?|` +
		`nomor referensi|reference|ref(?:erence)?\s*(?:no|number)?|no\.?\s*transaksi)` +
		`\s*[:\-]?\s*([A-Za-z0-9.\-]{4,64})`)
	identifierPattern = regexp.MustCompile(`^[0-9][0-9 .\-/:]*$`)
	// dateLabelPattern strips the inline label words that travel with the date value in the
	// stacked production layout. Case-insensitive because production prints "Tanggal".
	dateLabelPattern = regexp.MustCompile(`(?i)\b(?:pkl\.?|tanggal|waktu|pukul|jam)\b\s*`)
	// indonesianMonths maps the Indonesian month names/abbreviations used by production mail
	// ("12 Okt 2026", "5 Agustus 2026", "5 Nop 2026") to the English tokens the date layouts
	// expect. Common short forms seen in older templates are included so a real transaction is
	// not skipped as event_time_missing.
	indonesianMonths = regexp.MustCompile(`(?i)\b(januari|jan|februari|pebruari|feb|peb|maret|mar|` +
		`april|apr|mei|juni|jun|juli|jul|agustus|agust|agu|agt|ags|september|sept|sep|oktober|okt|` +
		`nopember|november|nop|nov|desember|des)\b`)
	// timezoneTokenPattern identifies the WIB/WITA/WIT marker printed after the time. WITA and WIT
	// carry real offsets, so the marker selects the location instead of being silently dropped.
	timezoneTokenPattern = regexp.MustCompile(`(?i)\b(WITA|WIT|WIB)\b`)
	// yearPattern distinguishes a real date ("24 Nov 2026") from a merchant that happens to
	// contain a month word and a street number.
	yearPattern = regexp.MustCompile(`\b(?:19|20)\d{2}\b`)
	// fieldLabelPattern matches a generic "Some Field: value" line. Production templates stack
	// labels like "Merchant PAN: 9360..." directly under the business-name label; such a line must
	// never become a merchant name.
	fieldLabelPattern = regexp.MustCompile(`(?i)^[a-z][a-z .]{0,28}:`)
	// longIdentifierPattern catches PAN/reference numbers printed as one token ("936009110000123456").
	longIdentifierPattern = regexp.MustCompile(`\d{6,}`)
	// looseFieldPattern catches colon-less reference lines ("Ref ABC123", "ID 12345"): a field word
	// followed by a token that contains a digit.
	looseFieldPattern = regexp.MustCompile(`(?i)^(?:ref|reference|no\.?\s*(?:ref(?:erensi)?|kartu|hp)` +
		`|id|kartu|nomor)\b[\s:#.-]*[a-z0-9-]*\d[a-z0-9-]*$`)
	// bareTimePattern catches a time-only next line ("pkl 09:30:45", "09:30") before the date pair
	// logic gets a chance to join it with the date.
	bareTimePattern = regexp.MustCompile(`(?i)^(?:pkl|pukul|waktu|jam)?\.?\s*\d{1,2}[:.]\d{2}`)

	dateLayouts = []string{
		"02 Jan 2006 15:04:05",
		"02 Jan 2006 15:04",
		"2 Jan 2006 15:04:05",
		"2 Jan 2006 15:04",
		"02 January 2006 15:04:05",
		"02 January 2006 15:04",
		"02 January 2006, 03:04 PM",
		"02 January 2006 03:04 PM",
		"2 January 2006, 03:04 PM",
		"2 January 2006 03:04 PM",
		"02 Jan 2006, 03:04 PM",
		"02 Jan 2006 03:04 PM",
		"2 Jan 2006, 03:04 PM",
		"2 Jan 2006 03:04 PM",
		"02 January 2006, 15:04",
		"02 January 2006, 15:04:05",
		"02 Jan 2006, 15:04:05",
		"2 Jan 2006, 15:04:05",
		"02 Jan 2006",
		"2 Jan 2006",
		"02/01/2006 15:04:05",
		"02/01/2006 15:04",
		"02-01-2006 15:04:05",
		"02-01-2006 15:04",
		"02/01/2006",
		"02-01-2006",
		"2006-01-02 15:04:05",
		"2006-01-02 15:04",
		"2006-01-02",
	}
)

func mustLoadJakarta() *time.Location {
	loc, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		return time.FixedZone("Asia/Jakarta", 7*60*60)
	}
	return loc
}

// ParseLivinNotification turns a decoded email into a candidate. A non-Livin template is
// UNRESOLVED rather than silently skipped, so the import counters explain themselves.
func ParseLivinNotification(decoded DecodedMessage) ParsedNotification {
	lines := NormalizeLines(decoded.Subject + "\n" + decoded.Text)
	haystack := strings.ToLower(decoded.Subject + "\n" + decoded.Text)
	subject := strings.ToLower(strings.Join(strings.Fields(decoded.Subject), " "))
	if !looksLikeLivin(haystack) {
		return ParsedNotification{Status: "UNRESOLVED", Reason: ReasonTemplateUnknown}
	}
	result := ParsedNotification{
		Status:      "UNRESOLVED",
		Direction:   inferDirection(haystack),
		Description: truncate(sanitize(decoded.Subject), 200),
		MethodCode:  inferLivinMethod(lines, subject, haystack),
	}
	if reason := ineligibleReason(haystack); reason != "" {
		result.Reason = reason
		return result
	}
	// A template is only importable when it proves the successful posting state. A QRIS mention or
	// a bank name alone is not success.
	if !successPattern.MatchString(haystack) {
		result.Reason = ReasonStatusUnproven
		return result
	}
	if result.MethodCode == "" {
		// The body looked like Livin but no method marker could be proven (for example a QRIS
		// subject that also names BI-FAST). Never let the gate guess a method from the bank.
		result.Reason = ReasonUnsupportedMethod
		return result
	}
	reference := ""
	if match := referencePattern.FindStringSubmatch(decoded.Subject + "\n" + decoded.Text); match != nil {
		reference = strings.TrimSpace(match[1])
		result.Reference = reference
	}
	if result.MethodCode == store.MethodBIFast && reference == "" {
		// BI-FAST is a cross-bank movement: without a printed reference it cannot be reconciled,
		// so it stays unresolved instead of importing an unreconcilable row.
		result.Reason = ReasonReferenceMissing
	}
	merchant := findLabel(lines, reference)
	switch {
	case merchant == "":
		result.Reason = ReasonMerchantMissing
	case isIdentifierLabel(merchant):
		result.Reason = ReasonUnsafeMerchant
	default:
		result.MerchantLabel = truncate(sanitize(merchant), 160)
	}
	amount, amountReason := findAmount(lines)
	if amountReason != "" {
		result.Reason = firstReason(result.Reason, amountReason)
	} else {
		result.AmountMinor = amount
		fee, total, reason := auditAmounts(lines, amount)
		if reason != "" {
			result.Reason = firstReason(result.Reason, reason)
		} else {
			result.FeeMinor, result.TotalMinor = fee, total
		}
	}
	eventAt, ok := findEventAt(lines)
	if !ok {
		result.Reason = firstReason(result.Reason, ReasonEventTimeMissing)
	} else {
		result.EventAt = eventAt
	}
	if result.Reason == "" && result.MerchantLabel != "" && result.AmountMinor > 0 &&
		!result.EventAt.IsZero() {
		result.Status = "PARSED"
	}
	if result.Description == "" && result.MerchantLabel != "" {
		result.Description = truncate("Pembayaran ke "+result.MerchantLabel, 200)
	}
	return result
}

func looksLikeLivin(haystack string) bool {
	// Reject another bank's template before accepting a shared phrase such as "QRIS" or
	// "Transaksi Berhasil". The source gate already picks the parser from the sender row; this
	// second check keeps a mislabelled body from crossing templates.
	if hasAny(haystack, "brimo transaction details", "transaction summary") {
		return false
	}
	if strings.Contains(haystack, "livin") {
		return true
	}
	for _, marker := range []string{"pembayaran berhasil", "transaksi berhasil",
		"transfer berhasil", "pembayaran qris", "qris", "bi fast", "bi-fast",
		"transfer dengan"} {
		if strings.Contains(haystack, marker) {
			return true
		}
	}
	return false
}

// findLabel returns the business name, preferring Penerima over Merchant. Values that are only
// digits/separators are identifiers (PAN or reference) and are rejected.
func findLabel(lines []string, reference string) string {
	priority := map[string]int{
		"penerima": 1, "nama penerima": 1, "recipient": 1,
		"merchant": 2, "nama merchant": 2, "merchant name": 2,
		"toko": 3, "nama toko": 3, "biller": 3, "nama biller": 3,
	}
	bestRank := 99
	best := ""
	for index, line := range lines {
		key := ""
		value := ""
		if match := labelKeyPattern.FindStringSubmatch(line); match != nil {
			key = strings.ToLower(strings.TrimSpace(match[1]))
			value = stripRecipientAccountSuffix(strings.TrimSpace(match[2]))
			if looksLikeFieldValue(value) {
				continue
			}
		} else if match := labelBarePattern.FindStringSubmatch(line); match != nil {
			key = strings.ToLower(strings.TrimSpace(match[1]))
			for offset := 1; offset <= 2 && index+offset < len(lines); offset++ {
				candidate := strings.TrimSpace(lines[index+offset])
				if isSeparatorLine(candidate) {
					continue
				}
				value = candidate
				break
			}
			value = stripRecipientAccountSuffix(value)
			if looksLikeFieldValue(value) {
				continue
			}
		} else if match := labelSpacePattern.FindStringSubmatch(line); match != nil {
			key = strings.ToLower(strings.TrimSpace(match[1]))
			value = stripRecipientAccountSuffix(strings.TrimSpace(match[2]))
			if looksLikeFieldValue(value) {
				continue
			}
		}
		if key == "" {
			continue
		}
		value = strings.Trim(value, " :-\t")
		if value == "" || isIdentifierLabel(value) || isReferenceValue(value, reference) ||
			labelBarePattern.MatchString(value) || labelKeyPattern.MatchString(value) {
			continue
		}
		if rank := priority[key]; rank < bestRank {
			bestRank = rank
			best = value
		}
	}
	return best
}

// stripRecipientAccountSuffix removes the account number printed after the recipient name on one
// line ("Nama Bank - 1234567890"). The suffix must be a pure identifier; the remaining name is
// still checked by looksLikeFieldValue so a name containing a PAN/reference is never accepted.
func stripRecipientAccountSuffix(value string) string {
	value = strings.TrimSpace(value)
	index := strings.LastIndex(value, " - ")
	if index <= 0 {
		return value
	}
	left := strings.TrimSpace(value[:index])
	right := strings.TrimSpace(value[index+3:])
	if left == "" || !isIdentifierLabel(right) {
		return value
	}
	return left
}

func isReferenceValue(value, reference string) bool {
	if reference == "" {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(value), strings.TrimSpace(reference))
}

// isIdentifierLabel mirrors the app guard: a label made only of digits and separators is a PAN or
// reference number, not a business name.
func isIdentifierLabel(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" {
		return true
	}
	digits := 0
	for _, r := range value {
		switch {
		case r >= '0' && r <= '9':
			digits++
		case r == ' ' || r == '-' || r == '.' || r == '/' || r == ':' || r == ',':
		default:
			return false
		}
	}
	return digits >= 4
}

// looksLikeFieldValue rejects a bare label's next line when it is actually another email field
// (amount, date/time, reference). Live templates stack "Penerima" directly above field lines, so
// without this guard the amount/date line could be stored as the merchant name.
func looksLikeFieldValue(value string) bool {
	lower := strings.ToLower(strings.TrimSpace(value))
	if lower == "" {
		return true
	}
	// Field lines start with a known label word; a real business name practically never does.
	for _, prefix := range []string{"nominal", "tanggal", "tgl", "waktu", "pukul", "pkl", "saldo",
		"jumlah", "no. referensi", "no. ref", "nomor referensi", "referensi", "ref.", "reference",
		"transaction date", "amount", "total pembayaran", "merchant pan", "customer pan",
		"no. kartu", "nomor kartu", "pan", "kode referensi", "id transaksi", "transaction id"} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	// A generic "Label: value" line is another email field, not a business name.
	if fieldLabelPattern.MatchString(lower) {
		return true
	}
	// A single long digit token is a PAN/reference; business names never contain one.
	if longIdentifierPattern.MatchString(value) {
		return true
	}
	// Colon-less field lines ("Ref ABC123", "ID 12345", "Kartu 1234").
	if looseFieldPattern.MatchString(lower) {
		return true
	}
	if amountPattern.MatchString(value) || standaloneAmountPattern.MatchString(value) {
		return true
	}
	if datePattern.MatchString(value) {
		return true
	}
	if bareTimePattern.MatchString(value) {
		return true
	}
	// A date-looking value carries a month token plus a four-digit year ("24 Nov 2026").
	// A month word next to a street number ("TOKO MAJU 88 MEI") is a business name, not a date.
	if indonesianMonths.MatchString(value) && yearPattern.MatchString(value) {
		return true
	}
	return false
}

// isSeparatorLine reports a decorative divider ("------", "=====") printed between a stacked
// label and its value in some Livin templates.
func isSeparatorLine(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" {
		return false
	}
	for _, r := range value {
		switch r {
		case '-', '_', '=', '.', ':', '*', '~', ' ':
		default:
			return false
		}
	}
	return true
}

// isBridgeFieldLine reports a line that may sit between the stacked date and time (amount,
// reference, PAN, date/time, separator). Ordinary prose — even with a colon — must not bridge.
func isBridgeFieldLine(value string) bool {
	lower := strings.ToLower(strings.TrimSpace(value))
	if lower == "" {
		return false
	}
	if isSeparatorLine(value) {
		return true
	}
	// "Jam" is the time label in the production QRIS template ("Tanggal" / date / "Jam" / time).
	// Match it as a whole label so a merchant line like "Jambu Sehat" is not treated as a field.
	if lower == "jam" || strings.HasPrefix(lower, "jam:") || strings.HasPrefix(lower, "jam ") {
		return true
	}
	for _, prefix := range []string{"nominal", "tanggal", "tgl", "pukul", "pkl", "waktu", "jumlah",
		"saldo", "no.", "no ", "ref", "referensi", "merchant pan", "customer pan", "kartu",
		"id transaksi", "transaction", "amount", "total"} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return amountPattern.MatchString(value) || standaloneAmountPattern.MatchString(value) ||
		datePattern.MatchString(value) || bareTimePattern.MatchString(value)
}

func findAmount(lines []string) (int64, string) {
	for _, line := range lines {
		if match := amountPattern.FindStringSubmatch(line); match != nil {
			if value, ok := parseIDRAmount(match[1]); ok {
				return value, ""
			}
		}
	}
	var candidates []int64
	for _, line := range lines {
		for _, match := range standaloneAmountPattern.FindAllStringSubmatch(line, -1) {
			if value, ok := parseIDRAmount(match[1]); ok {
				candidates = append(candidates, value)
			}
		}
	}
	if len(candidates) == 1 {
		return candidates[0], ""
	}
	if len(candidates) > 1 {
		return 0, ReasonAmountAmbiguous
	}
	return 0, ReasonAmountMissing
}

// parseIDRAmount turns a printed rupiah amount into minor units (1/100 IDR), the unit the API
// contract and the Android client use. "25.000", "25.000,00" and "25,000.00" all become
// 2_500_000, while "25.000,50" becomes 2_500_050. Ambiguous merges are rejected instead of
// guessed: a separator followed by three digits is grouping, a final two-digit group is cents.
func parseIDRAmount(raw string) (int64, bool) {
	raw = strings.TrimSpace(raw)
	raw = strings.TrimRight(raw, ".-")
	if raw == "" {
		return 0, false
	}
	hasDot := strings.Contains(raw, ".")
	hasComma := strings.Contains(raw, ",")
	switch {
	case hasDot && hasComma:
		// The separator that appears last is the decimal separator.
		if strings.LastIndex(raw, ",") > strings.LastIndex(raw, ".") {
			raw = strings.ReplaceAll(raw, ".", "")
			raw = strings.ReplaceAll(raw, ",", ".")
		} else {
			raw = strings.ReplaceAll(raw, ",", "")
		}
	case hasComma:
		parts := strings.Split(raw, ",")
		if len(parts) == 2 && len(parts[1]) == 2 {
			raw = parts[0] + "." + parts[1]
		} else {
			raw = strings.ReplaceAll(raw, ",", "")
		}
	case hasDot:
		parts := strings.Split(raw, ".")
		if len(parts) > 1 && len(parts[len(parts)-1]) == 2 {
			raw = strings.Join(parts[:len(parts)-1], "") + "." + parts[len(parts)-1]
		} else {
			raw = strings.ReplaceAll(raw, ".", "")
		}
	}
	major, fraction, _ := strings.Cut(raw, ".")
	if major == "" || len(fraction) > 2 {
		return 0, false
	}
	for _, ch := range fraction {
		if ch < '0' || ch > '9' {
			return 0, false
		}
	}
	whole, err := strconv.ParseInt(major, 10, 64)
	if err != nil || whole < 0 || whole > 10_000_000_000_000 {
		return 0, false
	}
	var cents int64
	if len(fraction) == 1 {
		cents = int64(fraction[0]-'0') * 10
	} else if len(fraction) == 2 {
		cents = int64(fraction[0]-'0')*10 + int64(fraction[1]-'0')
	}
	minor := whole*100 + cents
	if minor <= 0 || minor > 1_000_000_000_000_000 {
		return 0, false
	}
	return minor, true
}

func findEventAt(lines []string) (time.Time, bool) {
	// Production notifications stack the local time on the line after the date, often with other
	// fields in between: "Tanggal 24 Nov 2026", "No. Referensi ...", "pkl 09:30:45 WIB". Try the
	// labelled date lines and their nearest neighbours first, preferring a candidate that carries a
	// time-of-day; a date-only fallback is kept so a date without a printed time still parses.
	var dateOnly time.Time
	haveDateOnly := false
	// nearestZone picks a WIB/WITA/WIT marker within two lines of the date; some templates print
	// the zone on its own line, so it would be ignored by parseDateValue otherwise.
	nearestZone := func(index int) string {
		for offset := 0; offset <= 2; offset++ {
			for _, candidate := range []int{index + offset, index - offset} {
				if candidate < 0 || candidate >= len(lines) {
					continue
				}
				if match := timezoneTokenPattern.FindStringSubmatch(lines[candidate]); match != nil {
					return strings.ToUpper(match[1])
				}
			}
		}
		return ""
	}
	consider := func(raw string, zone string) (time.Time, bool, bool) {
		parsed, ok := parseDateValue(raw)
		if ok && zone != "" && timezoneTokenPattern.MatchString(raw) == false {
			// The zone lives on a neighbouring line; replay the parse with it appended.
			parsed, ok = parseDateValue(raw + " " + zone)
		}
		if !ok {
			return time.Time{}, false, false
		}
		timed := parsed.Hour() != 0 || parsed.Minute() != 0 || parsed.Second() != 0
		if !timed && !haveDateOnly {
			dateOnly, haveDateOnly = parsed, true
		}
		return parsed, true, timed
	}
	for index := range lines {
		zone := nearestZone(index)
		if parsed, ok, timed := consider(lines[index], zone); ok && timed {
			return parsed, true
		}
		for _, offset := range []int{1, -1, 2, -2, 3, -3} {
			neighbour := index + offset
			if neighbour < 0 || neighbour >= len(lines) {
				continue
			}
			if offset > 1 || offset < -1 {
				// Only reach across intervening lines when every one is a field/separator line: the
				// production template prints "Tanggal", then reference/amount lines, then
				// "pkl ...". Ordinary prose must not bind an unrelated time of day.
				step := 1
				if offset < 0 {
					step = -1
				}
				ok := true
				for middle := index + step; middle != neighbour; middle += step {
					if !isBridgeFieldLine(lines[middle]) {
						ok = false
						break
					}
				}
				if !ok {
					continue
				}
			}
			joined := lines[index] + " " + lines[neighbour]
			if len(strings.Fields(joined)) < 3 {
				continue
			}
			if parsed, ok, timed := consider(joined, zone); ok && timed {
				return parsed, true
			}
		}
	}
	if haveDateOnly {
		return dateOnly, true
	}
	for _, line := range lines {
		if parsed, ok := parseDateValue(line); ok {
			return parsed, true
		}
	}
	return time.Time{}, false
}

func parseDateValue(raw string) (time.Time, bool) {
	raw = strings.TrimSpace(raw)
	// Label words and the short time marker travel with the value in the stacked production
	// layout ("Tanggal 24 Nov 2026 pkl 09:30:45 WIB"); drop them so the date layouts apply.
	raw = dateLabelPattern.ReplaceAllString(raw, "")
	raw = indonesianMonths.ReplaceAllStringFunc(raw, func(word string) string {
		switch strings.ToLower(word) {
		case "januari":
			return "Jan"
		case "februari", "pebruari", "feb", "peb":
			return "Feb"
		case "maret":
			return "Mar"
		case "april":
			return "Apr"
		case "mei":
			return "May"
		case "juni":
			return "Jun"
		case "juli":
			return "Jul"
		case "agustus", "agust", "agu", "agt", "ags":
			return "Aug"
		case "september", "sept", "sep":
			return "Sep"
		case "oktober", "okt":
			return "Oct"
		case "nopember", "november", "nop", "nov":
			return "Nov"
		case "desember", "des":
			return "Dec"
		default:
			return word
		}
	})
	loc := jakarta
	if match := timezoneTokenPattern.FindStringSubmatch(raw); match != nil {
		switch strings.ToUpper(match[1]) {
		case "WITA":
			loc = wita
		case "WIT":
			loc = wit
		}
	}
	raw = timezoneTokenPattern.ReplaceAllString(raw, "")
	// Some inline templates print a space before the date/time comma ("12 Nov 2026 , 15:01:23").
	// The layouts expect the comma attached to the date, so normalize that separator first.
	raw = strings.ReplaceAll(raw, " ,", ",")
	raw = strings.Join(strings.Fields(raw), " ")
	// A stacked line starts with the label and its colon ("Tanggal: 24 Nov 2026"); the layouts do
	// not accept surrounding punctuation, so trim it after the label words are gone.
	raw = strings.Trim(raw, " :,-\t")
	for _, layout := range dateLayouts {
		if parsed, err := time.ParseInLocation(layout, raw, loc); err == nil {
			return parsed, true
		}
	}
	return time.Time{}, false
}

func firstReason(current, next string) string {
	if current != "" {
		return current
	}
	return next
}

func truncate(raw string, limit int) string {
	raw = strings.TrimSpace(raw)
	runes := []rune(raw)
	if len(runes) <= limit {
		return raw
	}
	return string(runes[:limit])
}
