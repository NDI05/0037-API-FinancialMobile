package gmail

import (
	"strings"
	"time"

	"github.com/pam/recap/backend-go/internal/store"
)

// BRI notification parsing.
//
// BRImo sends a two-column HTML table. htmlToText turns every row into one "Label value" line
// without a colon, so the parser reads values by label prefix instead of guessing from prose. The
// source bank is never read from "Bank Penerima": an interbank transfer to BANK JAGO is still a BRI
// transaction, and the source gate proves that from the From domain.
func ParseBRINotification(decoded DecodedMessage) ParsedNotification {
	lines := NormalizeLines(decoded.Subject + "\n" + decoded.Text)
	haystack := strings.ToLower(decoded.Subject + "\n" + decoded.Text)
	subject := strings.ToLower(strings.Join(strings.Fields(decoded.Subject), " "))
	result := ParsedNotification{
		Status:      "UNRESOLVED",
		Direction:   inferDirection(haystack),
		Description: truncate(sanitize(decoded.Subject), 200),
	}
	if !looksLikeBRI(haystack) {
		result.Reason = ReasonUnsupportedTemplate
		return result
	}
	method := briMethod(lines, subject, haystack)
	result.MethodCode = method
	if method == "" {
		result.Reason = ReasonUnsupportedMethod
		return result
	}
	if reason := ineligibleReason(haystack); reason != "" {
		result.Reason = reason
		return result
	}
	if !successPattern.MatchString(haystack) {
		result.Reason = ReasonStatusUnproven
		return result
	}
	if method == store.MethodQRIS && !qrisPattern.MatchString(haystack) {
		result.Reason = ReasonQRISMarkerMissing
		return result
	}
	reference, _ := tableValue(lines, "nomor referensi", "no. referensi", "reference")
	if reference == "" {
		result.Reason = ReasonReferenceMissing
		return result
	}
	result.Reference = truncate(sanitize(reference), 64)

	merchant, _ := tableValue(lines, "nama merchant", "merchant", "alias penerima", "penerima",
		"nama penerima", "nama tujuan", "recipient")
	switch {
	case merchant == "":
		result.Reason = ReasonMerchantMissing
	case isIdentifierLabel(merchant):
		result.Reason = ReasonUnsafeMerchant
	default:
		result.MerchantLabel = truncate(sanitize(merchant), 160)
	}

	amount, ok := briPrincipal(lines)
	if !ok {
		result.Reason = firstReason(result.Reason, ReasonAmountMissing)
	} else {
		result.AmountMinor = amount
		fee, total, reason := auditAmounts(lines, amount)
		if reason != "" {
			result.Reason = firstReason(result.Reason, reason)
		} else {
			result.FeeMinor, result.TotalMinor = fee, total
		}
	}
	if eventAt, ok := briEventAt(lines); ok {
		result.EventAt = eventAt
	} else {
		result.Reason = firstReason(result.Reason, ReasonEventTimeMissing)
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

func looksLikeBRI(haystack string) bool {
	if hasAny(haystack, "livin", "transaction summary") {
		return false
	}
	return hasAny(haystack, "brimo", "pembelian qris", "pemindahan dana",
		"transfer bank bri", "transfer bi-fast")
}

// briMethod reads the method from the transaction's own "Jenis Transaksi" row first, then from the
// subject, then from the body. The scoping matters: a QRIS receipt with a "now supports BI-FAST"
// footer must stay QRIS instead of being reclassified by a marketing sentence. Two specific method
// markers in the same scope are ambiguous and are held instead of guessed.
func briMethod(lines []string, subject, haystack string) string {
	if value, ok := tableValue(lines, "jenis transaksi"); ok {
		if briMethodAmbiguous(value) {
			return ""
		}
		if method := briSpecificMethod(value); method != "" {
			return method
		}
		if hasAny(value, "transfer", "pemindahan dana") {
			return store.MethodTransfer
		}
	}
	if briMethodAmbiguous(subject) {
		return ""
	}
	if method := briSpecificMethod(subject); method != "" {
		return method
	}
	if briMethodAmbiguous(haystack) {
		return ""
	}
	if method := briSpecificMethod(haystack); method != "" {
		return method
	}
	if hasAny(subject, "transfer", "pemindahan dana") ||
		hasAny(haystack, "transfer", "pemindahan dana") {
		return store.MethodTransfer
	}
	return ""
}

// briSpecificMethod recognizes the two methods that outrank a generic transfer word. BI-FAST wins
// over QRIS only when both are not present; briMethodAmbiguous checks that first.
func briSpecificMethod(text string) string {
	switch {
	case hasAny(text, "bi fast", "bi-fast", "bifast"):
		return store.MethodBIFast
	case qrisPattern.MatchString(text):
		return store.MethodQRIS
	}
	return ""
}

func briMethodAmbiguous(text string) bool {
	return qrisPattern.MatchString(text) && hasAny(text, "bi fast", "bi-fast", "bifast")
}

func briPrincipal(lines []string) (int64, bool) {
	value, ok := tableValue(lines, "nominal")
	if !ok {
		return 0, false
	}
	return parsePrintedAmount(value)
}

func briEventAt(lines []string) (time.Time, bool) {
	value, ok := tableValue(lines, "tanggal transaksi", "tanggal", "transaction date", "date")
	if !ok {
		return time.Time{}, false
	}
	return parseDateValue(value)
}
