package gmail

import (
	"regexp"
	"strings"

	"github.com/pam/recap/backend-go/internal/store"
)

// Jago notification parsing is pinned to the template variants observed in the 3 December 2026
// read-only mailbox audit. The source gate selects this parser from an active sender row; this
// function then proves which audited variant the message is. A bare word ("transfer", "payment",
// "qris", "successful") never selects a variant or proves success.
//
// Audited variants:
//   - Payment summary: exact payment subject prefix plus the "Transaction Summary" heading. The
//     audited issuer table proves QRIS only when it carries the exact label set, a Bank Jago
//     Customer PAN (NSS 93600542, listed for Bank Jago in Bank Indonesia's public QRIS issuer
//     register) and the printed status "Successful". The legacy explicit-QRIS form names QRIS but
//     prints no positive status field, so it stays status_unproven. A successful payment summary
//     without the audited issuer table has no proven method and stays unsupported_method:
//     merchant/tip/location fields never imply QRIS.
//   - Outgoing transfer completion: exact transfer subject prefix plus the exact completion
//     narrative. That narrative is the validated success marker; the table must still prove
//     recipient, amount and WIB transaction time. No printed reference is required.
//   - Generic transfer summary: same subject prefix but only the "Transaction Summary" heading and
//     no completion narrative, so success stays unproven.
//   - Failed variants: exact failed template markers, rejected before any positive transfer word.
//   - Top-up summary: rejected as an ineligible method.
//
// Incoming transfer phrasing is a rejection-only synthetic guard: no incoming Jago sample was
// audited, so the parser must never turn credit phrasing into an importable debit.
const (
	jagoPaymentSubject     = "you have made a payment to"
	jagoTransferSubject    = "you have made a transfer"
	jagoTopUpSubject       = "you have made a top up"
	jagoTransactionSummary = "transaction summary"
	jagoTransferFailed     = "transfer failed"
	jagoQRFailed           = "qr payment failed"
	jagoTransferComplete   = "you have transferred some money"
	jagoTransferIncoming   = "you have received some money"
)

// jagoCompletionLinePattern is the template-scoped success matcher for the audited transfer
// completion sentence. It anchors at the start of one normalized line and accepts only:
//   - an optional short greeting that ends with a comma (for example "Hi Contoh,"), or the exact
//     gratitude opening audited on 3 December 2026 ("Thank you for trusting Jago!"),
//   - the exact completion phrase at a token boundary,
//   - an optional recipient clause ("to ..."),
//   - either a sentence end plus one bounded trailing detail, or the exact audited continuation
//     ("and here are the details:").
//
// Arbitrary prose before the phrase, a footer sentence, a different gratitude sentence, and a
// phrase embedded in a longer token never match. Matching the line pattern alone is not success:
// jagoCompletionLine also requires the transaction table to follow the line, so the same sentence
// printed in a footer or other out-of-context block stays held. The line is already sanitized and
// whitespace-collapsed by NormalizeLines.
var jagoCompletionLinePattern = regexp.MustCompile(`(?i)^` +
	`(?:` +
	`(?:hi|halo|hai|hello|dear)\b[^,!?]{0,64},\s*` +
	`|thank\s+you\s+for\s+trusting\s+jago!\s+` +
	`)?` +
	regexp.QuoteMeta(jagoTransferComplete) +
	`(?:\s+to\s+[^.!?]{1,120})?` +
	`(?:` +
	`[.!?](?:\s+[^.!?]{1,120}[.!?]?)?` +
	`|\s+and\s+here\s+are\s+the\s+details\s*:?` +
	`)?$`)

func ParseJagoNotification(decoded DecodedMessage) ParsedNotification {
	lines := NormalizeLines(decoded.Subject + "\n" + decoded.Text)
	haystack := strings.ToLower(decoded.Subject + "\n" + decoded.Text)
	subject := strings.ToLower(strings.Join(strings.Fields(decoded.Subject), " "))
	result := ParsedNotification{
		Status:      "UNRESOLVED",
		Direction:   "DEBIT",
		Description: truncate(sanitize(decoded.Subject), 200),
	}

	// Failed variants win over any positive word elsewhere in the message. Only an exact template
	// marker qualifies; a merchant containing "failed" or a prose mention is not a failed status.
	if subject == jagoTransferFailed || subject == jagoQRFailed ||
		jagoTemplateLine(lines, jagoTransferFailed) || jagoTemplateLine(lines, jagoQRFailed) {
		result.Reason = ReasonFailedStatus
		return result
	}
	// The top-up template reuses the transaction table but is never an importable movement.
	if strings.HasPrefix(subject, jagoTopUpSubject) ||
		strings.HasPrefix(subject, "you have made a top-up") {
		result.Reason = ReasonTopUpNotEligible
		return result
	}
	// Refund and incoming subjects are rejection-only guards: no incoming or refund Jago sample
	// was audited, so the parser must never turn credit phrasing into an importable debit. The
	// guards are scoped to the subject so a footer sentence cannot reclassify a completed transfer.
	if refundSubject(subject) {
		result.Direction = "CREDIT"
		result.Reason = ReasonRefundNotEligible
		return result
	}
	if strings.HasPrefix(subject, "you have received") {
		result.Direction = "CREDIT"
		result.Reason = ReasonCreditNotEligible
		parseJagoFields(&result, lines)
		return result
	}

	switch {
	case strings.HasPrefix(subject, jagoPaymentSubject) &&
		jagoTemplateLine(lines, jagoTransactionSummary):
		if table := jagoQRISSummary(lines); table != nil {
			return parseJagoQRIS(result, table, lines)
		}
		return parseJagoPaymentSummary(result, lines, haystack)
	case strings.HasPrefix(subject, jagoTransferSubject) &&
		jagoTemplateLine(lines, jagoTransferIncoming):
		// Rejection-only guard for credit phrasing inside the transfer template.
		result.Direction = "CREDIT"
		result.Reason = ReasonCreditNotEligible
		parseJagoFields(&result, lines)
		return result
	case strings.HasPrefix(subject, jagoTransferSubject):
		if completionLine, ok := jagoCompletionLine(lines); ok {
			return parseJagoTransferCompletion(result, lines, subject, completionLine)
		}
		if jagoTemplateLine(lines, jagoTransactionSummary) {
			// The older transfer summary prints From/To/Amount/Date but no completion narrative and
			// no status field. The word "transfer" alone is not success.
			result.MethodCode = store.MethodTransfer
			result.Reason = ReasonStatusUnproven
			if fieldReason := parseJagoFields(&result, lines); fieldReason == ReasonFeeTotalMismatch {
				result.Reason = fieldReason
			}
			return result
		}
		result.Reason = ReasonUnsupportedTemplate
		return result
	default:
		result.Reason = ReasonUnsupportedTemplate
		return result
	}
}

// parseJagoPaymentSummary records why a payment summary without the audited issuer table is held.
// A QRIS word alone is not a success marker, and merchant/tip/location fields do not prove QRIS.
func parseJagoPaymentSummary(result ParsedNotification, lines []string, haystack string) ParsedNotification {
	fieldReason := parseJagoFields(&result, lines)
	if qrisPattern.MatchString(haystack) {
		result.MethodCode = store.MethodQRIS
		result.Reason = ReasonStatusUnproven
	} else {
		// A generic successful status proves posting, not the method. Merchant location and tip
		// fields are not QRIS evidence.
		result.Reason = ReasonUnsupportedMethod
	}
	if fieldReason == ReasonFeeTotalMismatch {
		result.Reason = fieldReason
	}
	return result
}

// parseJagoTransferCompletion turns the audited completion narrative into a debit. The narrative is
// the only success marker this parser accepts for Jago transfers; the table fields still have to be
// complete and internally consistent.
//
// Own-account and virtual-account destinations are rejected from the validated context only: the
// subject, the parsed recipient label, and the completion line that actually matched. A footer that
// happens to mention "rekening sendiri" or "virtual account" is not evidence about this transfer.
func parseJagoTransferCompletion(result ParsedNotification, lines []string,
	subject, completionLine string) ParsedNotification {
	result.MethodCode = store.MethodTransfer
	// A printed status field that contradicts the completion narrative wins. The audited transfer
	// template has no status row, so this is a rejection-only guard for variants that add one; a
	// footer sentence without a status label is not evidence.
	if reason := jagoStatusRejection(lines); reason != "" {
		result.Reason = reason
		return result
	}
	fieldReason := parseJagoFields(&result, lines)
	switch {
	case ownAccountPattern.MatchString(subject) ||
		ownAccountPattern.MatchString(result.MerchantLabel) ||
		ownAccountPattern.MatchString(completionLine):
		result.Reason = ReasonOwnAccountTransfer
	case virtualAccountPattern.MatchString(subject) ||
		virtualAccountPattern.MatchString(result.MerchantLabel) ||
		virtualAccountPattern.MatchString(completionLine):
		result.Reason = ReasonVANotEligible
	case fieldReason != "":
		result.Reason = fieldReason
	case result.AmountMinor <= 0:
		result.Reason = ReasonAmountMissing
	case result.EventAt.IsZero():
		result.Reason = ReasonEventTimeMissing
	case result.MerchantLabel == "":
		result.Reason = ReasonMerchantMissing
	default:
		result.Status = "PARSED"
	}
	if result.Description == "" && result.MerchantLabel != "" {
		result.Description = truncate("Transfer ke "+result.MerchantLabel, 200)
	}
	return result
}

// jagoStatusRejection reads only status-labelled values and rejects a failed or pending state. The
// completion narrative is a positive marker, but a contradictory printed status must not be
// overridden by it. Other status words are ignored so an unfamiliar but non-negative label does not
// silently become a success marker.
func jagoStatusRejection(lines []string) string {
	statuses := append(jagoStackedValues(lines, "transaction status", "status"),
		jagoInlineValues(lines, "transaction status", "status")...)
	for _, printed := range statuses {
		if failedMarkerPattern.MatchString(printed) {
			return ReasonFailedStatus
		}
	}
	for _, printed := range statuses {
		if pendingPattern.MatchString(printed) {
			return ReasonStatusUnproven
		}
	}
	for _, printed := range statuses {
		if refundPattern.MatchString(printed) {
			return ReasonRefundNotEligible
		}
	}
	for _, printed := range statuses {
		if reversalPattern.MatchString(printed) {
			return ReasonReversalNotEligible
		}
	}
	return ""
}

// refundSubject scopes the shared refund pattern to subjects that open with a credit or refund
// phrase. A payment to a merchant whose name contains "refund" is not a refund notification.
func refundSubject(subject string) bool {
	for _, prefix := range []string{"you have received", "refund", "pengembalian dana",
		"dana dikembalikan"} {
		if strings.HasPrefix(subject, prefix) && refundPattern.MatchString(subject) {
			return true
		}
	}
	return false
}

// parseJagoFields extracts the audited table fields and applies the shared OI-25 amount audit. It
// returns only the reasons that must override a variant's primary reason (an inconsistent printed
// total or an unsafe identifier); missing fields are left to the caller because held variants do
// not need them to stay held.
func parseJagoFields(result *ParsedNotification, lines []string) string {
	reason := ""
	amounts := make([]int64, 0, 2)
	seenAmounts := map[int64]bool{}
	for _, amountText := range jagoTableValues(lines, "amount") {
		amount, ok := parsePrintedAmount(amountText)
		if !ok || seenAmounts[amount] {
			continue
		}
		seenAmounts[amount] = true
		amounts = append(amounts, amount)
	}
	switch {
	case len(amounts) > 1:
		// Two different printed principals cannot be reconciled; picking one would invent the
		// movement's value.
		reason = ReasonAmountAmbiguous
	case len(amounts) == 1:
		result.AmountMinor = amounts[0]
		fee, total, amountReason := auditAmounts(jagoAmountLines(lines), result.AmountMinor)
		if amountReason != "" {
			reason = amountReason
		} else {
			result.FeeMinor, result.TotalMinor = fee, total
		}
	}
	if dateText, ok := jagoTableValue(lines, "transaction date", "date"); ok {
		if eventAt, ok := parseDateValue(dateText); ok {
			result.EventAt = eventAt
		}
	}
	if merchant, ok := jagoTableValue(lines, "to", "penerima", "recipient"); ok {
		if isIdentifierLabel(merchant) {
			reason = firstReason(reason, ReasonUnsafeMerchant)
		} else {
			result.MerchantLabel = truncate(sanitize(merchant), 160)
		}
	}
	return reason
}

// jagoTemplateLine reports whether one normalized line is exactly the template marker. Compared to
// a substring search, this keeps a merchant name or footer sentence from selecting a variant.
func jagoTemplateLine(lines []string, marker string) bool {
	for _, line := range lines {
		if strings.EqualFold(strings.TrimSpace(line), marker) {
			return true
		}
	}
	return false
}

// jagoCompletionLine returns the normalized line that carries the audited completion sentence and
// is followed by the transaction table. Matching one anchored line (not the whole body) plus the
// opening table block is what keeps a footer mention or an isolated sentence from proving success.
func jagoCompletionLine(lines []string) (string, bool) {
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if jagoCompletionLinePattern.MatchString(trimmed) &&
			jagoOpeningTable(lines[i+1:]) {
			return trimmed, true
		}
	}
	return "", false
}

// jagoCompletionTableWindow bounds how far below the completion sentence the table may start. The
// audited template needs nine lines; sixteen leaves room for extra table rows without letting a
// footer phrase reach an unrelated table far below it.
const jagoCompletionTableWindow = 16

// jagoOpeningTable reports whether the lines immediately below the completion sentence are the
// transaction table. The first non-empty line must be a table label (or the summary heading
// followed by one), and both Amount and Transaction Date must appear inside the bounded window. A
// standalone completion line followed by prose, or a footer sentence after the table, therefore
// cannot prove success.
func jagoOpeningTable(after []string) bool {
	limit := len(after)
	if limit > jagoCompletionTableWindow {
		limit = jagoCompletionTableWindow
	}
	first, second := "", ""
	seen := 0
	hasAmount, hasDate := false, false
	for _, line := range after[:limit] {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		seen++
		switch seen {
		case 1:
			first = trimmed
		case 2:
			second = trimmed
		}
		if jagoLineHasLabel(trimmed, "amount") {
			hasAmount = true
		}
		if jagoLineHasLabel(trimmed, "transaction date") || jagoLineHasLabel(trimmed, "date") {
			hasDate = true
		}
	}
	if first == "" {
		return false
	}
	start := first
	if strings.EqualFold(strings.TrimRight(first, " :-\t"), "transaction summary") {
		start = second
	}
	return jagoLabelLine(start) && hasAmount && hasDate
}

// jagoTableLabels is the closed set of field labels used by the audited Jago templates. A stacked
// table puts a label on one line and its value on the next, so the reader must recognize a label
// line to avoid taking the next label as the previous field's value.
var jagoTableLabels = []string{
	"transaction summary", "transaction id", "transaction date", "date",
	"from", "to", "penerima", "recipient", "amount", "biaya", "biaya transfer",
	"fee", "total", "total transaksi", "status", "reference", "no. referensi",
	"nomor referensi", "source", "destination", "sumber dana", "metode",
}

// jagoLabelLine reports whether one line begins a known table label. The label must stand alone or
// be followed by a value boundary, so "Total Transaksi" is a label while "Kantong Contoh" is not.
func jagoLabelLine(line string) bool {
	lower := strings.ToLower(strings.TrimSpace(line))
	for _, label := range jagoTableLabels {
		if !strings.HasPrefix(lower, label) {
			continue
		}
		rest := lower[len(label):]
		if rest == "" || strings.ContainsRune(" :-\t", rune(rest[0])) {
			return true
		}
	}
	return false
}

// jagoLineHasLabel reports whether one line starts with a specific label at a value boundary.
func jagoLineHasLabel(line, label string) bool {
	lower := strings.ToLower(strings.TrimSpace(line))
	if !strings.HasPrefix(lower, label) {
		return false
	}
	rest := lower[len(label):]
	return rest == "" || strings.ContainsRune(" :-\t", rune(rest[0]))
}

// jagoTableValue is the Jago-local label reader. It requires a label boundary so the short "To"
// label cannot match "Total ..." and the merchant/recipient value is never taken from a total line.
func jagoTableValue(lines []string, labels ...string) (string, bool) {
	values := jagoTableValues(lines, labels...)
	if len(values) == 0 {
		return "", false
	}
	return values[0], true
}

// jagoTableValues returns every value for the labels. It exists so duplicate fields can be audited
// for ambiguity; callers that need one value use jagoTableValue, which keeps the first.
//
// Both audited layouts are read, but not mixed: the real 3 December 2026 form puts a label alone on
// one line and the value on the next, while the older fixtures put "Label value" on one line. A
// stacked label wins when present, so a recipient literally named "Penerima Contoh" is read as the
// value after "To", not as a second "penerima" label.
func jagoTableValues(lines []string, labels ...string) []string {
	if values := jagoStackedValues(lines, labels...); len(values) > 0 {
		return values
	}
	return jagoInlineValues(lines, labels...)
}

// jagoStackedValues reads standalone label lines and the next non-label line.
func jagoStackedValues(lines []string, labels ...string) []string {
	values := make([]string, 0, 1)
	for i, line := range lines {
		if !jagoStandaloneLabelLine(line, labels...) {
			continue
		}
		if value := jagoStackedValue(lines, i+1); value != "" {
			values = append(values, value)
		}
	}
	return values
}

// jagoInlineValues reads the older "Label value" single-line layout.
func jagoInlineValues(lines []string, labels ...string) []string {
	values := make([]string, 0, 1)
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		lower := strings.ToLower(trimmed)
		for _, label := range labels {
			if !strings.HasPrefix(lower, label) {
				continue
			}
			rest := trimmed[len(label):]
			if rest != "" && rest[0] != ' ' && rest[0] != '\t' && rest[0] != ':' && rest[0] != '-' {
				continue
			}
			if value := strings.TrimLeft(rest, " :-\t"); value != "" {
				values = append(values, value)
			}
		}
	}
	return values
}

// jagoStandaloneLabelLine reports whether the line is exactly one of the labels, optionally followed
// by a colon or dash. A line with an inline value is not a stacked label.
func jagoStandaloneLabelLine(line string, labels ...string) bool {
	normalized := strings.TrimRight(strings.ToLower(strings.TrimSpace(line)), " :-\t")
	for _, label := range labels {
		if normalized == label {
			return true
		}
	}
	return false
}

// jagoAmountLines adds synthesized same-line fee/total rows for the stacked layout so the shared
// OI-25 audit can reconcile principal, fee, and total. Original lines are preserved for the other
// fields; only the first fee and total rows are used by auditAmounts.
func jagoAmountLines(lines []string) []string {
	extra := make([]string, 0, 2)
	for i, line := range lines {
		switch {
		case jagoStandaloneLabelLine(line, "biaya", "biaya transfer", "fee"):
			if value := jagoStackedValue(lines, i+1); value != "" {
				extra = append(extra, strings.TrimSpace(line)+" "+value)
			}
		case jagoStandaloneLabelLine(line, "total", "total transaksi"):
			if value := jagoStackedValue(lines, i+1); value != "" {
				extra = append(extra, strings.TrimSpace(line)+" "+value)
			}
		}
	}
	if len(extra) == 0 {
		return lines
	}
	combined := make([]string, 0, len(lines)+len(extra))
	combined = append(combined, lines...)
	return append(combined, extra...)
}

// jagoStackedValue reads the value that follows a standalone label line. It stops at the next known
// standalone label so a missing Amount cannot borrow the following Transaction Date as its value.
func jagoStackedValue(lines []string, start int) string {
	for i := start; i < len(lines); i++ {
		candidate := strings.TrimSpace(lines[i])
		if candidate == "" {
			continue
		}
		if jagoStandaloneLabelLine(candidate, jagoTableLabels...) {
			return ""
		}
		return candidate
	}
	return ""
}
