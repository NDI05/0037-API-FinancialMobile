package gmail

import (
	"strings"
	"testing"
	"time"

	"github.com/pam/recap/backend-go/internal/store"
)

// syntheticJagoMessage builds a plain-text Jago notification for parser-level tests. The sender
// domain is the fixture-only .example domain; no production address is involved.
func syntheticJagoMessage(t *testing.T, subject, body string) DecodedMessage {
	t.Helper()
	decoded, err := DecodeMessage(rawEmailFrom("Jago <fixture@jago.com.example>", subject, body))
	if err != nil {
		t.Fatalf("decode synthetic Jago message: %v", err)
	}
	return decoded
}

func syntheticJagoTransfer(t *testing.T, rows ...string) DecodedMessage {
	t.Helper()
	body := strings.Join(append([]string{jagoTransferComplete}, rows...), "\n")
	return syntheticJagoMessage(t, "You have made a transfer", body)
}

func TestJagoVariantsRequireExactTemplateContext(t *testing.T) {
	cases := []struct {
		name    string
		subject string
		body    string
		reason  string
		method  string
	}{
		{
			name:    "bare payment keyword",
			subject: "Payment successful",
			body: "Transaction Summary\nTo Merchant Example\nAmount Rp10.000\n" +
				"Transaction Date 30 November 2026 16:47 WIB",
			reason: ReasonUnsupportedTemplate,
		},
		{
			name:    "payment prefix without summary heading",
			subject: "You have made a payment to Merchant Example",
			body: "Transaction Status Successful\nTo Merchant Example\nAmount Rp10.000\n" +
				"Transaction Date 30 November 2026 16:47 WIB",
			reason: ReasonUnsupportedTemplate,
		},
		{
			name:    "bare transfer keyword",
			subject: "Transfer successful",
			body: "You have made a transfer\nTo Penerima Contoh\nAmount Rp10.000\n" +
				"Transaction Date 30 November 2026 16:47 WIB",
			reason: ReasonUnsupportedTemplate,
		},
		{
			name:    "exact failed marker",
			subject: jagoTransferFailed,
			body:    jagoTransferFailed,
			reason:  ReasonFailedStatus,
		},
		{
			name:    "exact top up variant",
			subject: "You have made a top up",
			body:    "Transaction Summary\nAmount Rp75.000\nTransaction Date 30 November 2026 16:47 WIB",
			reason:  ReasonTopUpNotEligible,
		},
		{
			name:    "hyphen top up variant",
			subject: "You have made a top-up",
			body:    "Transaction Summary\nAmount Rp75.000\nTransaction Date 30 November 2026 16:47 WIB",
			reason:  ReasonTopUpNotEligible,
		},
		{
			name:    "generic transfer summary",
			subject: "You have made a transfer",
			body: "Transaction Summary\nFrom Kantong Contoh\nTo Penerima Contoh\n" +
				"Amount Rp75.000\nTransaction Date 30 November 2026 16:47 WIB",
			reason: ReasonStatusUnproven,
			method: store.MethodTransfer,
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			parsed := ParseJagoNotification(syntheticJagoMessage(t, test.subject, test.body))
			if parsed.Status != "UNRESOLVED" || parsed.Reason != test.reason {
				t.Fatalf("status/reason = %s/%s, want UNRESOLVED/%s",
					parsed.Status, parsed.Reason, test.reason)
			}
			if parsed.MethodCode != test.method {
				t.Fatalf("method = %q, want %q", parsed.MethodCode, test.method)
			}
		})
	}
}

func TestJagoIncomingTransferPhrasingIsCreditOnly(t *testing.T) {
	raw := syntheticJagoMessage(t, "You have made a transfer",
		jagoTransferIncoming+"\nFrom Penerima Contoh\nTo Kantong Contoh\n"+
			"Amount Rp75.000\nTransaction Date 30 November 2026 16:47 WIB")
	parsed := ParseJagoNotification(raw)
	if parsed.Status != "UNRESOLVED" || parsed.Reason != ReasonCreditNotEligible {
		t.Fatalf("status/reason = %s/%s, want UNRESOLVED/%s",
			parsed.Status, parsed.Reason, ReasonCreditNotEligible)
	}
	if parsed.Direction != "CREDIT" {
		t.Fatalf("direction = %q, want CREDIT", parsed.Direction)
	}
	if parsed.MethodCode != "" {
		t.Fatalf("unexpected method inference: %q", parsed.MethodCode)
	}
}

func TestJagoAmountAudit(t *testing.T) {
	cases := []struct {
		name     string
		rows     []string
		status   string
		reason   string
		amount   int64
		fee      int64
		total    int64
		imported int64
		merchant string
		eventAt  time.Time
	}{
		{
			name: "principal plus fee equals total",
			rows: []string{
				"From Kantong Contoh",
				"To Penerima Contoh",
				"Amount Rp100.000",
				"Biaya Transfer Rp2.500",
				"Total Transaksi Rp102.500",
				"Transaction Date 30 November 2026 16:47 WIB",
			},
			status:   "PARSED",
			amount:   10_000_000,
			fee:      250_000,
			total:    10_250_000,
			imported: 10_250_000,
			merchant: "Penerima Contoh",
			eventAt:  time.Date(2026, 11, 30, 16, 47, 0, 0, jakarta),
		},
		{
			name: "explicit zero fee",
			rows: []string{
				"From Kantong Contoh",
				"To Penerima Contoh",
				"Amount Rp100.000",
				"Biaya Layanan Rp0",
				"Total Transaksi Rp100.000",
				"Transaction Date 30 November 2026 16:47 WIB",
			},
			status:   "PARSED",
			amount:   10_000_000,
			fee:      0,
			total:    10_000_000,
			imported: 10_000_000,
			merchant: "Penerima Contoh",
			eventAt:  time.Date(2026, 11, 30, 16, 47, 0, 0, jakarta),
		},
		{
			name: "no printed fee or total",
			rows: []string{
				"From Kantong Contoh",
				"To Penerima Contoh",
				"Amount Rp100.000",
				"Transaction Date 30 November 2026 16:47 WIB",
			},
			status:   "PARSED",
			amount:   10_000_000,
			fee:      0,
			total:    0,
			imported: 10_000_000,
			merchant: "Penerima Contoh",
			eventAt:  time.Date(2026, 11, 30, 16, 47, 0, 0, jakarta),
		},
		{
			name: "inconsistent total is rejected",
			rows: []string{
				"From Kantong Contoh",
				"To Penerima Contoh",
				"Amount Rp100.000",
				"Biaya Transfer Rp2.500",
				"Total Transaksi Rp100.000",
				"Transaction Date 30 November 2026 16:47 WIB",
			},
			status:   "UNRESOLVED",
			reason:   ReasonFeeTotalMismatch,
			amount:   10_000_000,
			imported: 10_000_000,
			merchant: "Penerima Contoh",
			eventAt:  time.Date(2026, 11, 30, 16, 47, 0, 0, jakarta),
		},
		{
			name: "total below principal is rejected",
			rows: []string{
				"From Kantong Contoh",
				"To Penerima Contoh",
				"Amount Rp100.000",
				"Total Transaksi Rp90.000",
				"Transaction Date 30 November 2026 16:47 WIB",
			},
			status:   "UNRESOLVED",
			reason:   ReasonFeeTotalMismatch,
			amount:   10_000_000,
			imported: 10_000_000,
			merchant: "Penerima Contoh",
			eventAt:  time.Date(2026, 11, 30, 16, 47, 0, 0, jakarta),
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			parsed := ParseJagoNotification(syntheticJagoTransfer(t, test.rows...))
			if parsed.Status != test.status || parsed.Reason != test.reason {
				t.Fatalf("status/reason = %s/%s, want %s/%s",
					parsed.Status, parsed.Reason, test.status, test.reason)
			}
			if parsed.AmountMinor != test.amount || parsed.FeeMinor != test.fee ||
				parsed.TotalMinor != test.total {
				t.Fatalf("amount/fee/total = %d/%d/%d, want %d/%d/%d",
					parsed.AmountMinor, parsed.FeeMinor, parsed.TotalMinor,
					test.amount, test.fee, test.total)
			}
			if parsed.ImportAmountMinor() != test.imported {
				t.Fatalf("import amount = %d, want %d", parsed.ImportAmountMinor(), test.imported)
			}
			if parsed.MerchantLabel != test.merchant {
				t.Fatalf("merchant = %q, want %q", parsed.MerchantLabel, test.merchant)
			}
			if !parsed.EventAt.Equal(test.eventAt) {
				t.Fatalf("eventAt = %s, want %s", parsed.EventAt, test.eventAt)
			}
			if parsed.Direction != "DEBIT" {
				t.Fatalf("direction = %q, want DEBIT", parsed.Direction)
			}
		})
	}
}

func TestJagoTransferRequiresRecipientField(t *testing.T) {
	// The "Total Transaksi" line must not satisfy the short "To" label; a missing recipient is a
	// missing required field, not a merchant named "tal Transaksi ...".
	parsed := ParseJagoNotification(syntheticJagoTransfer(t,
		"From Kantong Contoh",
		"Amount Rp100.000",
		"Biaya Transfer Rp2.500",
		"Total Transaksi Rp102.500",
		"Transaction Date 30 November 2026 16:47 WIB",
	))
	if parsed.Status != "UNRESOLVED" || parsed.Reason != ReasonMerchantMissing {
		t.Fatalf("status/reason = %s/%s, want UNRESOLVED/%s",
			parsed.Status, parsed.Reason, ReasonMerchantMissing)
	}
	if parsed.MerchantLabel != "" {
		t.Fatalf("merchant = %q, want empty", parsed.MerchantLabel)
	}
}

// TestJagoCompletionMatcherAnchorsToTemplateLine pins the matcher contract: one normalized line,
// optional short greeting with a comma, the exact phrase, then a bounded recipient clause and/or
// one trailing sentence. It is not a body-wide substring search.
func TestJagoCompletionMatcherAnchorsToTemplateLine(t *testing.T) {
	cases := []struct {
		name string
		line string
		want bool
	}{
		{"standalone line", jagoTransferComplete, true},
		{
			"greeting opening sentence",
			"Hi Contoh, you have transferred some money to Penerima Contoh. Here are the details:",
			true,
		},
		{
			"thank-you opening sentence",
			"Thank you for trusting Jago! You have transferred some money and here are the details:",
			true,
		},
		{
			"thank-you opening with recipient",
			"Thank you for trusting Jago! You have transferred some money to Penerima Contoh " +
				"and here are the details:",
			true,
		},
		{"halo greeting", "Halo Budi, you have transferred some money.", true},
		{"bare greeting", "Halo, you have transferred some money.", true},
		{
			"recipient clause without punctuation",
			"Hi Contoh, you have transferred some money to Penerima Contoh",
			true,
		},
		{
			"greeting without comma",
			"Hi Contoh you have transferred some money to Penerima Contoh.",
			false,
		},
		{
			"overlong introduction",
			"Hi " + strings.Repeat("Contoh ", 12) + ", you have transferred some money.",
			false,
		},
		{
			"arbitrary prose prefix",
			"This email confirms that you have transferred some money.",
			false,
		},
		{
			"different gratitude opening",
			"Thanks for trusting Jago! You have transferred some money and here are the details:",
			false,
		},
		{
			"gratitude after prose",
			"Good news! Thank you for trusting Jago! You have transferred some money.",
			false,
		},
		{
			"wrong thank-you continuation",
			"Thank you for trusting Jago! You have transferred some money and here are the next steps:",
			false,
		},
		{"gratitude without completion", "Thank you for trusting Jago!", false},
		{
			"footer sentence",
			"Need help? This email confirms that you have transferred some money to a recipient.",
			false,
		},
		{"phrase embedded in a token", "you have transferred some moneybag", false},
		{
			"unbounded trailing detail",
			"Hi Contoh, you have transferred some money. " + strings.Repeat("detail ", 30),
			false,
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			if got := jagoCompletionLinePattern.MatchString(test.line); got != test.want {
				t.Fatalf("match(%q) = %v, want %v", test.line, got, test.want)
			}
		})
	}
}

func TestJagoOpeningSentenceCompletionParses(t *testing.T) {
	body := "Hi Contoh, " + jagoTransferComplete + " to Penerima Contoh. " +
		"Here are the details:\nFrom Kantong Contoh\nTo Penerima Contoh\n" +
		"Amount Rp75.000\nTransaction Date 30 November 2026 16:47 WIB"
	parsed := ParseJagoNotification(syntheticJagoMessage(t, "You have made a transfer", body))
	if parsed.Status != "PARSED" || parsed.Reason != "" {
		t.Fatalf("status/reason = %s/%s, want PARSED", parsed.Status, parsed.Reason)
	}
	if parsed.MethodCode != store.MethodTransfer || parsed.Direction != "DEBIT" {
		t.Fatalf("method/direction = %q/%q", parsed.MethodCode, parsed.Direction)
	}
	if parsed.AmountMinor != 7_500_000 || parsed.MerchantLabel != "Penerima Contoh" {
		t.Fatalf("amount/merchant = %d/%q", parsed.AmountMinor, parsed.MerchantLabel)
	}
	if want := time.Date(2026, 11, 30, 16, 47, 0, 0, jakarta); !parsed.EventAt.Equal(want) {
		t.Fatalf("eventAt = %s, want %s", parsed.EventAt, want)
	}
}

func TestJagoThankYouOpeningParses(t *testing.T) {
	body := "Thank you for trusting Jago! " + jagoTransferComplete +
		" and here are the details:\nTransaction Summary\nFrom\nKantong Contoh\nTo\n" +
		"Penerima Contoh\nAmount\nRp75.000\nTransaction Date\n30 November 2026 16:47 WIB"
	parsed := ParseJagoNotification(syntheticJagoMessage(t, "You have made a transfer", body))
	if parsed.Status != "PARSED" || parsed.Reason != "" {
		t.Fatalf("status/reason = %s/%s, want PARSED", parsed.Status, parsed.Reason)
	}
	if parsed.MethodCode != store.MethodTransfer || parsed.Direction != "DEBIT" {
		t.Fatalf("method/direction = %q/%q", parsed.MethodCode, parsed.Direction)
	}
	if parsed.AmountMinor != 7_500_000 || parsed.MerchantLabel != "Penerima Contoh" {
		t.Fatalf("amount/merchant = %d/%q", parsed.AmountMinor, parsed.MerchantLabel)
	}
	if want := time.Date(2026, 11, 30, 16, 47, 0, 0, jakarta); !parsed.EventAt.Equal(want) {
		t.Fatalf("eventAt = %s, want %s", parsed.EventAt, want)
	}
}

func TestJagoThankYouOpeningCountsStackedFeeOnceAtTotal(t *testing.T) {
	body := "Thank you for trusting Jago! " + jagoTransferComplete +
		" and here are the details:\nTransaction Summary\nFrom\nKantong Contoh\nTo\n" +
		"Penerima Contoh\nAmount\nRp100.000\nBiaya\nRp2.500\nTotal\nRp102.500\n" +
		"Transaction Date\n30 November 2026 16:47 WIB"
	parsed := ParseJagoNotification(syntheticJagoMessage(t, "You have made a transfer", body))
	if parsed.Status != "PARSED" || parsed.Reason != "" {
		t.Fatalf("status/reason = %s/%s, want PARSED", parsed.Status, parsed.Reason)
	}
	if parsed.AmountMinor != 10_000_000 || parsed.FeeMinor != 250_000 ||
		parsed.TotalMinor != 10_250_000 {
		t.Fatalf("principal/fee/total = %d/%d/%d, want 10000000/250000/10250000",
			parsed.AmountMinor, parsed.FeeMinor, parsed.TotalMinor)
	}
	if parsed.ImportAmountMinor() != 10_250_000 {
		t.Fatalf("import amount = %d, want 10250000", parsed.ImportAmountMinor())
	}
}

func TestJagoCompletionOutsideOpeningBlockStaysHeld(t *testing.T) {
	table := "Transaction Summary\nFrom Kantong Contoh\nTo Penerima Contoh\n" +
		"Amount Rp75.000\nTransaction Date 30 November 2026 16:47 WIB"
	cases := []struct {
		name string
		body string
	}{
		{
			name: "standalone phrase in footer",
			body: table + "\n" + jagoTransferComplete,
		},
		{
			name: "thank-you sentence in footer",
			body: table + "\nThank you for trusting Jago! " + jagoTransferComplete +
				" and here are the details:",
		},
		{
			name: "standalone phrase before prose and table",
			body: jagoTransferComplete + "\nTransaction Summary\nNeed help? Read the guide.\n" +
				"From Kantong Contoh\nTo Penerima Contoh\nAmount Rp75.000\n" +
				"Transaction Date 30 November 2026 16:47 WIB",
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			parsed := ParseJagoNotification(syntheticJagoMessage(t,
				"You have made a transfer", test.body))
			if parsed.Status != "UNRESOLVED" || parsed.Reason != ReasonStatusUnproven {
				t.Fatalf("status/reason = %s/%s, want UNRESOLVED/%s",
					parsed.Status, parsed.Reason, ReasonStatusUnproven)
			}
			if parsed.MethodCode != store.MethodTransfer {
				t.Fatalf("method = %q, want %q", parsed.MethodCode, store.MethodTransfer)
			}
		})
	}
}

func TestJagoCompletionInFooterStaysHeld(t *testing.T) {
	body := "Transaction Summary\nFrom Kantong Contoh\nTo Penerima Contoh\n" +
		"Amount Rp75.000\nTransaction Date 30 November 2026 16:47 WIB\n" +
		"Need help? This email confirms that you have transferred some money to a recipient. " +
		"Do not reply to this message."
	parsed := ParseJagoNotification(syntheticJagoMessage(t, "You have made a transfer", body))
	if parsed.Status != "UNRESOLVED" || parsed.Reason != ReasonStatusUnproven {
		t.Fatalf("status/reason = %s/%s, want UNRESOLVED/%s",
			parsed.Status, parsed.Reason, ReasonStatusUnproven)
	}
	if parsed.MethodCode != store.MethodTransfer {
		t.Fatalf("method = %q, want %q", parsed.MethodCode, store.MethodTransfer)
	}
	if parsed.AmountMinor != 7_500_000 || parsed.MerchantLabel != "Penerima Contoh" {
		t.Fatalf("amount/merchant = %d/%q", parsed.AmountMinor, parsed.MerchantLabel)
	}
}

func TestJagoOwnAccountTransferRejected(t *testing.T) {
	cases := []struct {
		name           string
		completionLine string
		recipient      string
		footer         string
		wantStatus     string
		wantReason     string
	}{
		{
			name:           "completion line names own account",
			completionLine: "Hi Contoh, you have transferred some money to Rekening Sendiri. Here are the details:",
			recipient:      "Rekening Sendiri",
			wantStatus:     "UNRESOLVED",
			wantReason:     ReasonOwnAccountTransfer,
		},
		{
			name:           "recipient label names own account",
			completionLine: "Hi Contoh, you have transferred some money to Penerima Contoh. Here are the details:",
			recipient:      "Rekening Sendiri",
			wantStatus:     "UNRESOLVED",
			wantReason:     ReasonOwnAccountTransfer,
		},
		{
			name:           "footer mention is not evidence",
			completionLine: "Hi Contoh, you have transferred some money to Penerima Contoh. Here are the details:",
			recipient:      "Penerima Contoh",
			footer:         "This message is not about a transfer ke rekening sendiri.",
			wantStatus:     "PARSED",
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			body := test.completionLine + "\nFrom Kantong Contoh\nTo " + test.recipient + "\n" +
				"Amount Rp75.000\nTransaction Date 30 November 2026 16:47 WIB"
			if test.footer != "" {
				body += "\n" + test.footer
			}
			parsed := ParseJagoNotification(syntheticJagoMessage(t, "You have made a transfer", body))
			if parsed.Status != test.wantStatus || parsed.Reason != test.wantReason {
				t.Fatalf("status/reason = %s/%s, want %s/%s",
					parsed.Status, parsed.Reason, test.wantStatus, test.wantReason)
			}
			if parsed.MethodCode != store.MethodTransfer {
				t.Fatalf("method = %q, want %q", parsed.MethodCode, store.MethodTransfer)
			}
		})
	}
}

func TestJagoVirtualAccountTransferRejected(t *testing.T) {
	body := "Hi Contoh, you have transferred some money to Virtual Account 1234567890. " +
		"Here are the details:\nFrom Kantong Contoh\nTo Virtual Account 1234567890\n" +
		"Amount Rp75.000\nTransaction Date 30 November 2026 16:47 WIB"
	parsed := ParseJagoNotification(syntheticJagoMessage(t, "You have made a transfer", body))
	if parsed.Status != "UNRESOLVED" || parsed.Reason != ReasonVANotEligible {
		t.Fatalf("status/reason = %s/%s, want UNRESOLVED/%s",
			parsed.Status, parsed.Reason, ReasonVANotEligible)
	}
	if parsed.MethodCode != store.MethodTransfer {
		t.Fatalf("method = %q, want %q", parsed.MethodCode, store.MethodTransfer)
	}
}

func TestJagoAmbiguousAmountStaysHeld(t *testing.T) {
	body := "Hi Contoh, " + jagoTransferComplete + " to Penerima Contoh. Here are the details:\n" +
		"From Kantong Contoh\nTo Penerima Contoh\nAmount Rp75.000\nAmount Rp80.000\n" +
		"Transaction Date 30 November 2026 16:47 WIB"
	parsed := ParseJagoNotification(syntheticJagoMessage(t, "You have made a transfer", body))
	if parsed.Status != "UNRESOLVED" || parsed.Reason != ReasonAmountAmbiguous {
		t.Fatalf("status/reason = %s/%s, want UNRESOLVED/%s",
			parsed.Status, parsed.Reason, ReasonAmountAmbiguous)
	}
	if parsed.AmountMinor != 0 {
		t.Fatalf("ambiguous amount was invented: %d", parsed.AmountMinor)
	}
	if parsed.MethodCode != store.MethodTransfer {
		t.Fatalf("method = %q, want %q", parsed.MethodCode, store.MethodTransfer)
	}
}

func TestJagoWIBDateLayoutsUseAsiaJakarta(t *testing.T) {
	cases := []struct {
		raw  string
		want time.Time
	}{
		{"20 November 2025 16:35 WIB", time.Date(2025, 11, 20, 16, 35, 0, 0, jakarta)},
		{"02 December 2026, 16:35 WIB", time.Date(2026, 12, 2, 16, 35, 0, 0, jakarta)},
	}
	for _, test := range cases {
		parsed, ok := parseDateValue(test.raw)
		if !ok {
			t.Fatalf("parse %q failed", test.raw)
		}
		if !parsed.Equal(test.want) {
			t.Fatalf("parse %q = %s, want %s", test.raw, parsed, test.want)
		}
		if parsed.Location().String() != "Asia/Jakarta" {
			t.Fatalf("location = %q, want Asia/Jakarta", parsed.Location())
		}
		if _, offset := parsed.Zone(); offset != 7*60*60 {
			t.Fatalf("offset = %d, want WIB +07:00", offset)
		}
	}
}

// A printed status row that contradicts the completion narrative must win. The audited transfer
// template has no status field, so this is a rejection-only guard for variants that add one.
func TestJagoTransferStatusContradictionWins(t *testing.T) {
	cases := []struct {
		name   string
		status string
		reason string
	}{
		{"failed stacked", "Transaction Status\nFailed", ReasonFailedStatus},
		{"failed inline", "Transaction Status Failed", ReasonFailedStatus},
		{"pending stacked", "Transaction Status\nPending", ReasonStatusUnproven},
		{"pending inline", "Transaction Status Tertunda", ReasonStatusUnproven},
		{"refund stacked", "Transaction Status\nRefund", ReasonRefundNotEligible},
		{"reversal inline", "Transaction Status Reversal", ReasonReversalNotEligible},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			body := "Hi Contoh, " + jagoTransferComplete +
				" to Penerima Contoh. Here are the details:\nFrom Kantong Contoh\n" +
				"To Penerima Contoh\nAmount Rp75.000\n" +
				"Transaction Date 30 November 2026 16:47 WIB\n" + test.status
			parsed := ParseJagoNotification(syntheticJagoMessage(t, "You have made a transfer", body))
			if parsed.Status != "UNRESOLVED" || parsed.Reason != test.reason {
				t.Fatalf("status/reason = %s/%s, want UNRESOLVED/%s",
					parsed.Status, parsed.Reason, test.reason)
			}
			if parsed.MethodCode != store.MethodTransfer {
				t.Fatalf("method = %q, want %q", parsed.MethodCode, store.MethodTransfer)
			}
		})
	}
}

// Incoming and refund subjects are rejection-only guards. They must never become a debit, and a
// generic unsupported_template reason would hide why the notification was held.
func TestJagoIncomingAndRefundSubjectsRejected(t *testing.T) {
	body := "From Penerima Contoh\nTo Kantong Contoh\nAmount Rp75.000\n" +
		"Transaction Date 30 November 2026 16:47 WIB"
	cases := []struct {
		subject   string
		reason    string
		direction string
	}{
		{"You have received some money", ReasonCreditNotEligible, "CREDIT"},
		{"You have received a refund", ReasonRefundNotEligible, "CREDIT"},
		{"Refund for your payment", ReasonRefundNotEligible, "CREDIT"},
	}
	for _, test := range cases {
		t.Run(test.subject, func(t *testing.T) {
			parsed := ParseJagoNotification(syntheticJagoMessage(t, test.subject, body))
			if parsed.Status != "UNRESOLVED" || parsed.Reason != test.reason {
				t.Fatalf("status/reason = %s/%s, want UNRESOLVED/%s",
					parsed.Status, parsed.Reason, test.reason)
			}
			if parsed.Direction != test.direction {
				t.Fatalf("direction = %q, want %q", parsed.Direction, test.direction)
			}
		})
	}
}

// A non-zero tip is the one audited field the template cannot reconcile: Amount may already include
// the tip, or the tip may be additional. Neither answer can be proven without a printed total, so the
// parser holds the message instead of importing an amount that might omit the tip.
func TestJagoQRISNonZeroTipIsHeldNotGuessed(t *testing.T) {
	table := "Transaction Summary\nFrom\nKantong Contoh\nTo\nToko Contoh\n" +
		"Amount\nRp45.000\nTransaction Date\n02 December 2026, 16:35 WIB\n" +
		"Transaction Status\nSuccessful\nAcquirer Name\nAcquirer Contoh\n" +
		"Merchant Location\nLokasi Contoh\nTerminal ID\nTRM-CONTOH-01\n" +
		"Customer PAN\n9360054200000000000\nTip Amount\nRp5.000"
	cases := []struct {
		name string
		body string
	}{
		{"no printed total", table},
		{"unaudited total row", table + "\nTotal\nRp50.000"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			parsed := ParseJagoNotification(syntheticJagoMessage(t,
				"You have made a payment to Toko Contoh", test.body))
			if parsed.Status != "UNRESOLVED" || parsed.Reason != ReasonFeeTotalMismatch {
				t.Fatalf("status/reason = %s/%s, want UNRESOLVED/%s",
					parsed.Status, parsed.Reason, ReasonFeeTotalMismatch)
			}
			if parsed.AmountMinor != 0 || parsed.ImportAmountMinor() != 0 {
				t.Fatalf("tip amount was guessed: principal=%d import=%d",
					parsed.AmountMinor, parsed.ImportAmountMinor())
			}
		})
	}
}
