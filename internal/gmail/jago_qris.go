package gmail

import (
	"regexp"
	"strings"

	"github.com/pam/recap/backend-go/internal/store"
)

// Bank Indonesia's public QRIS issuer register lists NSS 93600542 for Bank Jago. The audited
// payment notification prints that eight-digit NSS as the prefix of the 19-digit Customer PAN
// alongside Acquirer Name, Terminal ID and the transaction status. The remaining digits are checked
// in memory and never returned from the parser. No other prefix is accepted as Bank Jago QRIS.
var jagoQRISCustomerPAN = regexp.MustCompile(`^93600542[0-9]{11}$`)

// jagoQRISLabels is the exact audited issuer-table order. A reordered, duplicated, missing or
// additional label before the final row makes the table unproven instead of letting the generic
// payment path guess a method.
var jagoQRISLabels = [...]string{
	"from", "to", "amount", "transaction date", "transaction status", "acquirer name",
	"merchant location", "terminal id", "customer pan", "tip amount",
}

// jagoQRISSummary accepts only the observed label order inside the Transaction Summary block. The
// merchant cell can span two lines; the secondary line is skipped without being interpreted or
// stored.
func jagoQRISSummary(lines []string) map[string]string {
	for i, line := range lines {
		if strings.EqualFold(strings.TrimSpace(line), jagoTransactionSummary) {
			return readJagoQRISTable(lines[i+1:])
		}
	}
	return nil
}

func readJagoQRISTable(lines []string) map[string]string {
	fields := make(map[string]string, len(jagoQRISLabels))
	for _, label := range jagoQRISLabels {
		if len(lines) < 2 || !strings.EqualFold(strings.TrimSpace(lines[0]), label) ||
			jagoStandaloneLabelLine(lines[1], jagoQRISLabels[:]...) {
			return nil
		}
		fields[label] = strings.TrimSpace(lines[1])
		lines = lines[2:]
		if label == "to" && len(lines) >= 2 && strings.EqualFold(strings.TrimSpace(lines[1]), "amount") &&
			!jagoStandaloneLabelLine(lines[0], jagoQRISLabels[:]...) {
			// The audited merchant cell may print a second line. Skip it only when it sits between
			// the recipient value and the Amount label.
			lines = lines[1:]
		}
	}
	if !jagoQRISCustomerPAN.MatchString(fields["customer pan"]) {
		return nil
	}
	return fields
}

func parseJagoQRIS(result ParsedNotification, table map[string]string, lines []string) ParsedNotification {
	result.MethodCode = store.MethodQRIS
	statuses := append(jagoStackedValues(lines, "transaction status"),
		jagoInlineValues(lines, "transaction status")...)
	for _, printed := range statuses {
		if failedMarkerPattern.MatchString(printed) {
			result.Reason = ReasonFailedStatus
			return result
		}
	}
	if len(statuses) != 1 || !strings.EqualFold(strings.TrimSpace(table["transaction status"]), "successful") {
		result.Reason = ReasonStatusUnproven
		return result
	}

	// Zero was the only audited tip value. Without a reconciled total the parser cannot safely
	// decide whether a positive tip is already in Amount or should be added to it.
	tip, tipOK := parseJagoTipAmount(table["tip amount"])
	if !tipOK || tip != 0 {
		result.Reason = ReasonFeeTotalMismatch
		return result
	}
	if fieldReason := parseJagoFields(&result, lines); fieldReason != "" {
		result.Reason = fieldReason
		return result
	}
	switch {
	case result.AmountMinor <= 0:
		result.Reason = ReasonAmountMissing
	case result.EventAt.IsZero():
		result.Reason = ReasonEventTimeMissing
	case result.MerchantLabel == "":
		result.Reason = ReasonMerchantMissing
	default:
		result.Status = "PARSED"
	}
	return result
}

// parseJagoTipAmount is the one amount reader that accepts an explicit zero. The shared
// parsePrintedAmount rejects zero so a missing amount cannot become zero; a printed "Rp 0" tip is
// evidence that no tip was charged and must remain distinguishable from a missing Tip Amount row.
func parseJagoTipAmount(raw string) (int64, bool) {
	normalized := strings.TrimSpace(rupiahPrefixPattern.ReplaceAllString(strings.TrimSpace(raw), ""))
	if explicitZeroAmountPattern.MatchString(normalized) {
		return 0, true
	}
	return parseIDRAmount(normalized)
}

var explicitZeroAmountPattern = regexp.MustCompile(`^0(?:[.,]0{1,2}|[.,]-)?$`)
