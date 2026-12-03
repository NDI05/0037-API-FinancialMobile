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
//     legacy explicit-QRIS form names QRIS, but prints no positive status field and has no
//     QRIS-specific success marker validated. It stays status_unproven. The recent payment form
//     prints a generic successful status but no method marker, so it stays unsupported_method:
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
//   - an optional short greeting that ends with a comma (for example "Hi Contoh,"),
//   - the exact completion phrase at a token boundary,
//   - an optional recipient clause ("to ..."),
//   - an optional sentence end plus one bounded trailing detail ("Here are the details:").
//
// Arbitrary prose before the phrase, a footer sentence, and a phrase embedded in a longer token
// never match. The line is already sanitized and whitespace-collapsed by NormalizeLines.
var jagoCompletionLinePattern = regexp.MustCompile(`(?i)^` +
	`(?:(?:hi|halo|hai|hello|dear)\b[^,!?]{0,64},\s*)?` +
	regexp.QuoteMeta(jagoTransferComplete) +
	`(?:\s+to\s+[^.!?]{1,120})?` +
	`(?:[.!?](?:\s+[^.!?]{1,120}[.!?]?)?)?$`)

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
	if strings.HasPrefix(subject, jagoTopUpSubject) {
		result.Reason = ReasonTopUpNotEligible
		return result
	}

	switch {
	case strings.HasPrefix(subject, jagoPaymentSubject) &&
		jagoTemplateLine(lines, jagoTransactionSummary):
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

// parseJagoPaymentSummary handles both audited payment variants. Neither is importable: the legacy
// explicit-QRIS form has no validated success marker, and the recent generic form has no proven
// method. The distinction only keeps the reason code precise.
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
		fee, total, amountReason := auditAmounts(lines, result.AmountMinor)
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

// jagoCompletionLine returns the normalized line that carries the audited completion sentence.
// Matching one anchored line (not the whole body) is what keeps a footer mention from proving
// success.
func jagoCompletionLine(lines []string) (string, bool) {
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if jagoCompletionLinePattern.MatchString(trimmed) {
			return trimmed, true
		}
	}
	return "", false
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
func jagoTableValues(lines []string, labels ...string) []string {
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
			value := strings.TrimLeft(rest, " :-\t")
			if value != "" {
				values = append(values, value)
			}
		}
	}
	return values
}
