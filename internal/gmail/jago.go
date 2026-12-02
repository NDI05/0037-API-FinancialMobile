package gmail

import (
	"strings"

	"github.com/pam/recap/backend-go/internal/store"
)

// Jago notification parsing.
//
// The two Jago fixtures are deliberately ambiguous evidence: the payment mail never says QRIS and
// the transfer mail has no explicit success or reference field. The parser therefore reports stable
// unresolved reasons instead of guessing a transaction. Jago's source rows also stay inactive, so
// the source gate rejects the sender even before this parser runs.
func ParseJagoNotification(decoded DecodedMessage) ParsedNotification {
	lines := NormalizeLines(decoded.Subject + "\n" + decoded.Text)
	haystack := strings.ToLower(decoded.Subject + "\n" + decoded.Text)
	result := ParsedNotification{
		Status:      "UNRESOLVED",
		Direction:   inferDirection(haystack),
		Description: truncate(sanitize(decoded.Subject), 200),
	}
	if !looksLikeJago(haystack) {
		result.Reason = ReasonUnsupportedTemplate
		return result
	}
	method := jagoMethod(haystack)
	result.MethodCode = method
	if method == "" {
		result.Reason = ReasonUnsupportedTemplate
		return result
	}
	if reason := ineligibleReason(haystack); reason != "" {
		result.Reason = reason
		return result
	}

	if amountText, ok := tableValue(lines, "amount"); ok {
		if amount, ok := parsePrintedAmount(amountText); ok {
			result.AmountMinor = amount
		}
	}
	if dateText, ok := tableValue(lines, "transaction date", "date"); ok {
		if eventAt, ok := parseDateValue(dateText); ok {
			result.EventAt = eventAt
		}
	}
	if merchant, ok := tableValue(lines, "to", "merchant", "penerima", "recipient"); ok &&
		!isIdentifierLabel(merchant) {
		result.MerchantLabel = truncate(sanitize(merchant), 160)
	}
	if reference, ok := tableValue(lines, "reference", "nomor referensi", "no. referensi"); ok {
		result.Reference = truncate(sanitize(reference), 64)
	}

	switch {
	case !successPattern.MatchString(haystack):
		result.Reason = ReasonStatusUnproven
	case method == store.MethodQRIS && !qrisPattern.MatchString(haystack):
		result.Reason = ReasonQRISMarkerMissing
	case result.Reference == "":
		result.Reason = ReasonReferenceMissing
	case result.MerchantLabel == "":
		result.Reason = ReasonMerchantMissing
	case result.AmountMinor <= 0:
		result.Reason = ReasonAmountMissing
	case result.EventAt.IsZero():
		result.Reason = ReasonEventTimeMissing
	default:
		result.Status = "PARSED"
	}
	if result.Description == "" && result.MerchantLabel != "" {
		result.Description = truncate("Pembayaran ke "+result.MerchantLabel, 200)
	}
	return result
}

func looksLikeJago(haystack string) bool {
	if hasAny(haystack, "livin", "brimo") {
		return false
	}
	return hasAny(haystack, "transaction summary", "you have made a")
}

func jagoMethod(haystack string) string {
	switch {
	case hasAny(haystack, "transfer", "pemindahan dana"):
		return store.MethodTransfer
	case hasAny(haystack, "payment", "pembayaran", "qris"):
		return store.MethodQRIS
	}
	return ""
}
