package gmail

import (
	"regexp"
	"strings"

	"github.com/pam/recap/backend-go/internal/store"
)

// Template versions are the parser generations seeded in bank_import_sources. A source row is the
// only thing that maps a sender domain to one of these parsers; the email body never chooses it.
const (
	TemplateLivin = "gmail-livin-v3"
	TemplateBRI   = "gmail-bri-v1"
	TemplateJago  = "gmail-jago-v1"

	// ImportJobTemplateVersion labels an import job that may contain more than one bank template.
	ImportJobTemplateVersion = "gmail-multi-source-v1"
)

// Stable unresolved reason codes. They are stored in import_skipped.reason_code and are part of
// the import report contract, so they must not change casually.
const (
	ReasonTemplateUnknown     = "template_unknown"
	ReasonUnsupportedTemplate = "unsupported_template"
	ReasonAmbiguousTemplate   = "ambiguous_template"
	ReasonUnverifiedSender    = "unverified_sender"
	ReasonInactiveSource      = "inactive_source"
	ReasonBankNotSelected     = "bank_not_selected"
	ReasonUnsupportedMethod   = "unsupported_method"
	ReasonMerchantMissing     = "merchant_missing"
	ReasonUnsafeMerchant      = "unsafe_merchant"
	ReasonAmountMissing       = "amount_missing"
	ReasonAmountAmbiguous     = "amount_ambiguous"
	ReasonEventTimeMissing    = "event_time_missing"
	ReasonVANotEligible       = "va_not_eligible"
	ReasonTopUpNotEligible    = "top_up_not_eligible"
	ReasonCreditNotEligible   = "incoming_credit_not_eligible"
	ReasonDirectionUnproven   = "direction_unproven"
	ReasonRefundNotEligible   = "refund_not_eligible"
	ReasonReversalNotEligible = "reversal_not_eligible"
	ReasonFailedStatus        = "failed_status"
	ReasonOwnAccountTransfer  = "own_account_transfer"
	ReasonQRISMarkerMissing   = "qris_marker_missing"
	ReasonStatusUnproven      = "status_unproven"
	ReasonReferenceMissing    = "reference_missing"
	ReasonFeeTotalMismatch    = "fee_total_mismatch"
	// ReasonMessageMissing is a per-message skip: the id was listed but messages.get returned 404.
	ReasonMessageMissing = "message_missing"
)

var (
	feeAmountPattern = regexp.MustCompile(`(?i)^\s*biaya(?:\s+(?:admin|transfer|transaksi|layanan))?` +
		`\s*[:\-]?\s*(?:rp\.?\s*)?([0-9][0-9.,]*)`)
	totalAmountPattern = regexp.MustCompile(`(?i)^\s*total(?:\s+(?:transaksi|pembayaran|transfer))?` +
		`\s*[:\-]?\s*(?:rp\.?\s*)?([0-9][0-9.,]*)`)
	failedMarkerPattern = regexp.MustCompile(`(?i)\b(gagal|tidak berhasil|failed|ditolak|declined|` +
		`expired|kadaluarsa|dibatalkan|cancelled|canceled|unsuccessful)\b`)
	// pendingPattern is a rejection-only guard: a notification that says it is still waiting or
	// processing must never become a posted debit even if the subject already says "Berhasil".
	pendingPattern = regexp.MustCompile(`(?i)\b(tertunda|pending|menunggu|dalam proses|` +
		`sedang diproses|processing)\b`)
	virtualAccountPattern = regexp.MustCompile(`(?i)(\bva\b|virtual account|nomor va|no\.? va)`)
	topUpPattern          = regexp.MustCompile(`(?i)(top[\s-]?up|isi saldo|isi ulang|pengisian saldo)`)
	refundPattern         = regexp.MustCompile(`(?i)(\brefund\b|pengembalian dana|dana dikembalikan)`)
	reversalPattern       = regexp.MustCompile(`(?i)(\breversal\b|\breversed\b|pembatalan transaksi)`)
	ownAccountPattern     = regexp.MustCompile(`(?i)(rekening sendiri|akun sendiri|own account|` +
		`ke rekening saya|transfer ke diri sendiri)`)
	incomingPattern = regexp.MustCompile(`(?i)(menerima|diterima|dana masuk|transfer masuk|` +
		`uang masuk|incoming|received)`)
	successPattern = regexp.MustCompile(`(?i)(berhasil|successful|\bsuccess\b)`)
	qrisPattern    = regexp.MustCompile(`(?i)\bqris\b`)
)

// parseTemplate dispatches by the source row's template version. It never guesses a bank or a
// method from the body; the gate matches the returned method to an active source row afterwards.
func parseTemplate(template string, decoded DecodedMessage) ParsedNotification {
	switch template {
	case TemplateLivin:
		return ParseLivinNotification(decoded)
	case TemplateBRI:
		return ParseBRINotification(decoded)
	case TemplateJago:
		return ParseJagoNotification(decoded)
	default:
		return ParsedNotification{Status: "UNRESOLVED", Reason: ReasonUnsupportedTemplate,
			Description: truncate(sanitize(decoded.Subject), 200)}
	}
}

// ineligibleReason returns a stable reason for notification categories that are never importable,
// in priority order. It is shared by the bank templates so the reason vocabulary stays identical.
func ineligibleReason(haystack string) string {
	switch {
	case failedMarkerPattern.MatchString(haystack):
		return ReasonFailedStatus
	case pendingPattern.MatchString(haystack):
		return ReasonStatusUnproven
	case virtualAccountPattern.MatchString(haystack):
		return ReasonVANotEligible
	case topUpPattern.MatchString(haystack):
		return ReasonTopUpNotEligible
	case refundPattern.MatchString(haystack):
		return ReasonRefundNotEligible
	case reversalPattern.MatchString(haystack):
		return ReasonReversalNotEligible
	case ownAccountPattern.MatchString(haystack):
		return ReasonOwnAccountTransfer
	}
	return ""
}

// inferDirection returns CREDIT only when an incoming marker is present. The gate rejects CREDIT
// for import; keeping the parser result honest lets tests distinguish incoming mail from junk.
func inferDirection(haystack string) string {
	if incomingPattern.MatchString(haystack) {
		return "CREDIT"
	}
	return "DEBIT"
}

// inferLivinMethod distinguishes the three methods the schema accepts. A plain "Pembayaran
// Berhasil" Livin template is the legacy QRIS form and keeps parsing as QRIS; BI-FAST and transfer
// markers win over it so a BI-FAST mail is never mislabelled as QRIS. The method is read from the
// transaction's own "Jenis Transaksi"/"Metode" row first, then from the subject, then from the
// body, so a footer sentence cannot reclassify a QRIS receipt. Two specific markers in the same
// scope are ambiguous and stay unresolved.
func inferLivinMethod(lines []string, subject, haystack string) string {
	if value, ok := tableValue(lines, "jenis transaksi", "metode", "method"); ok {
		if livinMethodAmbiguous(value) {
			return ""
		}
		if method := livinSpecificMethod(value); method != "" {
			return method
		}
		if hasAny(value, "transfer", "pemindahan dana") {
			return store.MethodTransfer
		}
		if hasAny(value, "pembayaran", "payment") {
			return store.MethodQRIS
		}
	}
	if livinMethodAmbiguous(subject) {
		return ""
	}
	if method := livinSpecificMethod(subject); method != "" {
		return method
	}
	if livinMethodAmbiguous(haystack) {
		return ""
	}
	if method := livinSpecificMethod(haystack); method != "" {
		return method
	}
	if hasAny(subject, "transfer", "pemindahan dana") ||
		hasAny(haystack, "transfer", "pemindahan dana") {
		return store.MethodTransfer
	}
	if hasAny(subject, "pembayaran", "payment") ||
		hasAny(haystack, "pembayaran", "payment") {
		return store.MethodQRIS
	}
	return ""
}

func livinSpecificMethod(text string) string {
	switch {
	case hasAny(text, "bi fast", "bi-fast", "bifast"):
		return store.MethodBIFast
	case qrisPattern.MatchString(text):
		return store.MethodQRIS
	}
	return ""
}

func livinMethodAmbiguous(text string) bool {
	return qrisPattern.MatchString(text) && hasAny(text, "bi fast", "bi-fast", "bifast")
}

// auditAmounts extracts the printed fee and total and checks them against the principal. A
// mismatch is unresolved instead of guessed. Missing fee/total are filled from the other value
// only when that arithmetic is unambiguous; the principal is never replaced by the total.
func auditAmounts(lines []string, principal int64) (fee, total int64, reason string) {
	haveFee, haveTotal := false, false
	for _, line := range lines {
		if !haveFee {
			if match := feeAmountPattern.FindStringSubmatch(line); match != nil {
				if value, ok := parseIDRAmount(match[1]); ok {
					fee, haveFee = value, true
				}
			}
		}
		if !haveTotal {
			if match := totalAmountPattern.FindStringSubmatch(line); match != nil {
				if value, ok := parseIDRAmount(match[1]); ok {
					total, haveTotal = value, true
				}
			}
		}
	}
	switch {
	case haveFee && haveTotal:
		if total != principal+fee {
			return 0, 0, ReasonFeeTotalMismatch
		}
	case haveFee:
		total = principal + fee
	case haveTotal:
		if total < principal {
			return 0, 0, ReasonFeeTotalMismatch
		}
		fee = total - principal
	}
	return fee, total, ""
}

// tableValue returns the first "Label value" line for one of the labels, matching the stacked
// two-column HTML layout where labels and values have no colon. Labels must be longest-first.
func tableValue(lines []string, labels ...string) (string, bool) {
	for _, line := range lines {
		lower := strings.ToLower(strings.TrimSpace(line))
		for _, label := range labels {
			if !strings.HasPrefix(lower, label) {
				continue
			}
			value := strings.TrimSpace(line[len(label):])
			value = strings.TrimLeft(value, " :-\t")
			if value != "" {
				return value, true
			}
		}
	}
	return "", false
}

var rupiahPrefixPattern = regexp.MustCompile(`(?i)^rp\.?\s*`)

// parsePrintedAmount accepts a table cell that still carries the "Rp" prefix.
func parsePrintedAmount(raw string) (int64, bool) {
	raw = strings.TrimSpace(rupiahPrefixPattern.ReplaceAllString(strings.TrimSpace(raw), ""))
	return parseIDRAmount(raw)
}

func hasAny(haystack string, markers ...string) bool {
	haystack = strings.ToLower(haystack)
	for _, marker := range markers {
		if strings.Contains(haystack, marker) {
			return true
		}
	}
	return false
}
