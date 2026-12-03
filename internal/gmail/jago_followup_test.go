package gmail

import (
	"strings"
	"testing"
	"time"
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
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			parsed := ParseJagoNotification(syntheticJagoMessage(t, test.subject, test.body))
			if parsed.Status != "UNRESOLVED" || parsed.Reason != test.reason {
				t.Fatalf("status/reason = %s/%s, want UNRESOLVED/%s",
					parsed.Status, parsed.Reason, test.reason)
			}
			if parsed.MethodCode != "" {
				t.Fatalf("unexpected method inference: %q", parsed.MethodCode)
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
