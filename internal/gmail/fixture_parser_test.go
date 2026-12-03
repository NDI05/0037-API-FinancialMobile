package gmail

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/pam/recap/backend-go/internal/store"
)

func loadV03FixtureRaw(t *testing.T, name string) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "fixtures", "gmail", "finance-mobile-v03", name))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func loadV03Fixture(t *testing.T, name string) DecodedMessage {
	t.Helper()
	decoded, err := DecodeMessage(loadV03FixtureRaw(t, name))
	if err != nil {
		t.Fatalf("decode %s: %v", name, err)
	}
	return decoded
}

func TestV03FixtureParsers(t *testing.T) {
	cases := []struct {
		name      string
		parse     func(DecodedMessage) ParsedNotification
		status    string
		reason    string
		method    string
		amount    int64
		fee       int64
		total     int64
		eventAt   time.Time
		merchant  string
		reference string
		direction string
	}{
		{
			name:      "mandiri-bi-fast.eml",
			parse:     ParseLivinNotification,
			status:    "PARSED",
			method:    store.MethodBIFast,
			amount:    10_000_000,
			fee:       250_000,
			total:     10_250_000,
			eventAt:   time.Date(2026, 11, 12, 14, 20, 0, 0, jakarta),
			merchant:  "Penerima Contoh",
			reference: "900000000001",
			direction: "DEBIT",
		},
		{
			// Real inline layout: the recipient value appends the destination bank and account
			// number. Only the safe name portion may become MerchantLabel.
			name:      "mandiri-bi-fast-inline.eml",
			parse:     ParseLivinNotification,
			status:    "PARSED",
			method:    store.MethodBIFast,
			amount:    10_000_000,
			fee:       250_000,
			total:     10_250_000,
			eventAt:   time.Date(2026, 11, 12, 14, 20, 15, 0, jakarta),
			merchant:  "Penerima Contoh Bank Contoh",
			reference: "900000000006",
			direction: "DEBIT",
		},
		{
			name:      "mandiri-qris.eml",
			parse:     ParseLivinNotification,
			status:    "PARSED",
			method:    store.MethodQRIS,
			amount:    5_500_000,
			fee:       0,
			total:     5_500_000,
			eventAt:   time.Date(2026, 11, 12, 15, 1, 0, 0, jakarta),
			merchant:  "Toko Contoh",
			reference: "900000000005",
			direction: "DEBIT",
		},
		{
			name:      "bri-qris.eml",
			parse:     ParseBRINotification,
			status:    "PARSED",
			method:    store.MethodQRIS,
			amount:    5_500_000,
			fee:       0,
			total:     5_500_000,
			eventAt:   time.Date(2026, 11, 12, 15, 1, 0, 0, jakarta),
			merchant:  "Toko Contoh",
			reference: "900000000002",
			direction: "DEBIT",
		},
		{
			// Real inline BRImo layout: a timestamp with seconds after a comma.
			name:      "bri-qris-inline.eml",
			parse:     ParseBRINotification,
			status:    "PARSED",
			method:    store.MethodQRIS,
			amount:    5_500_000,
			fee:       0,
			total:     5_500_000,
			eventAt:   time.Date(2026, 11, 12, 15, 1, 23, 0, jakarta),
			merchant:  "Toko Contoh",
			reference: "900000000007",
			direction: "DEBIT",
		},
		{
			// Real inline BRImo layout uses Nama Tujuan and a space before the timestamp comma.
			name:      "bri-transfer-sesama-inline.eml",
			parse:     ParseBRINotification,
			status:    "PARSED",
			method:    store.MethodTransfer,
			amount:    9_000_000,
			fee:       0,
			total:     9_000_000,
			eventAt:   time.Date(2026, 11, 12, 15, 12, 23, 0, jakarta),
			merchant:  "Penerima Contoh",
			reference: "900000000008",
			direction: "DEBIT",
		},
		{
			name:      "bri-transfer-sesama.eml",
			parse:     ParseBRINotification,
			status:    "PARSED",
			method:    store.MethodTransfer,
			amount:    9_000_000,
			fee:       0,
			total:     9_000_000,
			eventAt:   time.Date(2026, 11, 12, 15, 12, 0, 0, jakarta),
			merchant:  "Penerima Contoh",
			reference: "900000000003",
			direction: "DEBIT",
		},
		{
			name:      "bri-transfer-antarbank.eml",
			parse:     ParseBRINotification,
			status:    "PARSED",
			method:    store.MethodBIFast,
			amount:    6_000_000,
			fee:       250_000,
			total:     6_250_000,
			eventAt:   time.Date(2026, 11, 12, 15, 23, 0, 0, jakarta),
			merchant:  "Penerima Contoh",
			reference: "900000000004",
			direction: "DEBIT",
		},
		{
			// A failed QRIS template still names the method, but the failed marker wins before any
			// amount or merchant can be imported.
			name:      "bri-qris-failed.eml",
			parse:     ParseBRINotification,
			status:    "UNRESOLVED",
			reason:    ReasonFailedStatus,
			method:    store.MethodQRIS,
			direction: "DEBIT",
		},
		{
			name:      "bri-transfer-own-account.eml",
			parse:     ParseBRINotification,
			status:    "UNRESOLVED",
			reason:    ReasonOwnAccountTransfer,
			method:    store.MethodTransfer,
			direction: "DEBIT",
		},
		{
			name:      "bri-transfer-va.eml",
			parse:     ParseBRINotification,
			status:    "UNRESOLVED",
			reason:    ReasonVANotEligible,
			method:    store.MethodTransfer,
			direction: "DEBIT",
		},
		{
			name:      "bri-transfer-pending.eml",
			parse:     ParseBRINotification,
			status:    "UNRESOLVED",
			reason:    ReasonStatusUnproven,
			method:    store.MethodTransfer,
			direction: "DEBIT",
		},
		{
			name:      "mandiri-qris-failed.eml",
			parse:     ParseLivinNotification,
			status:    "UNRESOLVED",
			reason:    ReasonFailedStatus,
			method:    store.MethodQRIS,
			direction: "DEBIT",
		},
		{
			// Generic payment status is proven, but the method is not: no QRIS marker exists, so
			// merchant/tip fields must not promote it to QRIS.
			name:      "jago-payment.eml",
			parse:     ParseJagoNotification,
			status:    "UNRESOLVED",
			reason:    ReasonUnsupportedMethod,
			method:    "",
			amount:    4_500_000,
			eventAt:   time.Date(2026, 11, 12, 16, 35, 0, 0, jakarta),
			merchant:  "Merchant Example",
			direction: "DEBIT",
		},
		{
			// Only the generic transfer summary exists, with no completion narrative.
			name:      "jago-transfer.eml",
			parse:     ParseJagoNotification,
			status:    "UNRESOLVED",
			reason:    ReasonStatusUnproven,
			method:    store.MethodTransfer,
			amount:    7_500_000,
			eventAt:   time.Date(2026, 11, 12, 16, 47, 0, 0, jakarta),
			merchant:  "Penerima Contoh",
			direction: "DEBIT",
		},
		{
			// Legacy explicit-QRIS form: the QRIS marker exists, but no QRIS-specific success
			// marker has been validated. It must never parse.
			name:      "jago-qr-explicit-older.eml",
			parse:     ParseJagoNotification,
			status:    "UNRESOLVED",
			reason:    ReasonStatusUnproven,
			method:    store.MethodQRIS,
			amount:    4_500_000,
			eventAt:   time.Date(2025, 11, 20, 16, 35, 0, 0, jakarta),
			merchant:  "Merchant Example QRIS",
			direction: "DEBIT",
		},
		{
			name:      "jago-qr-failed.eml",
			parse:     ParseJagoNotification,
			status:    "UNRESOLVED",
			reason:    ReasonFailedStatus,
			method:    "",
			direction: "DEBIT",
		},
		{
			// Audited issuer table plus Bank Jago NSS prefix and exact successful status is the
			// only payment shape that proves QRIS.
			name:      "jago-qris-success.eml",
			parse:     ParseJagoNotification,
			status:    "PARSED",
			method:    store.MethodQRIS,
			amount:    4_500_000,
			fee:       0,
			total:     0,
			eventAt:   time.Date(2026, 12, 2, 16, 35, 0, 0, jakarta),
			merchant:  "Toko Contoh",
			direction: "DEBIT",
		},
		{
			// The issuer table is complete but prints a failed status: the failed marker wins.
			name:      "jago-qris-failed-status.eml",
			parse:     ParseJagoNotification,
			status:    "UNRESOLVED",
			reason:    ReasonFailedStatus,
			method:    store.MethodQRIS,
			direction: "DEBIT",
		},
		{
			// A non-zero tip cannot be reconciled to Amount without a printed total.
			name:      "jago-qris-tip-nonzero.eml",
			parse:     ParseJagoNotification,
			status:    "UNRESOLVED",
			reason:    ReasonFeeTotalMismatch,
			method:    store.MethodQRIS,
			direction: "DEBIT",
		},
		{
			// The label set alone does not prove Bank Jago QRIS: a foreign NSS stays ambiguous.
			name:      "jago-qris-foreign-pan.eml",
			parse:     ParseJagoNotification,
			status:    "UNRESOLVED",
			reason:    ReasonUnsupportedMethod,
			method:    "",
			amount:    4_500_000,
			eventAt:   time.Date(2026, 12, 2, 16, 35, 0, 0, jakarta),
			merchant:  "Toko Contoh",
			direction: "DEBIT",
		},
		{
			// Recent payment form: generic successful status, no method marker. It is held as an
			// unsupported method, never inferred as QRIS.
			name:      "jago-payment-success-method-unknown.eml",
			parse:     ParseJagoNotification,
			status:    "UNRESOLVED",
			reason:    ReasonUnsupportedMethod,
			method:    "",
			amount:    4_500_000,
			eventAt:   time.Date(2026, 12, 2, 16, 35, 0, 0, jakarta),
			merchant:  "Merchant Example",
			direction: "DEBIT",
		},
		{
			// Exact completion narrative is the success marker; no printed reference is needed.
			name:      "jago-transfer-outgoing-candidate.eml",
			parse:     ParseJagoNotification,
			status:    "PARSED",
			method:    store.MethodTransfer,
			amount:    7_500_000,
			eventAt:   time.Date(2026, 11, 30, 16, 47, 0, 0, jakarta),
			merchant:  "Penerima Contoh",
			direction: "DEBIT",
		},
		{
			// The audited opening sentence embeds the completion phrase after a greeting and before
			// a recipient clause plus continuation; it is one HTML <h1> line after htmlToText.
			name:      "jago-transfer-opening-sentence.eml",
			parse:     ParseJagoNotification,
			status:    "PARSED",
			method:    store.MethodTransfer,
			amount:    7_500_000,
			eventAt:   time.Date(2026, 11, 30, 16, 47, 0, 0, jakarta),
			merchant:  "Penerima Contoh",
			direction: "DEBIT",
		},
		{
			// Real 3 December 2026 shape: the exact gratitude opening plus "and here are the
			// details:" in one <h1>, followed by the stacked label/value table.
			name:      "jago-transfer-thank-you-opening.eml",
			parse:     ParseJagoNotification,
			status:    "PARSED",
			method:    store.MethodTransfer,
			amount:    7_500_000,
			eventAt:   time.Date(2026, 11, 30, 16, 47, 0, 0, jakarta),
			merchant:  "Penerima Contoh",
			direction: "DEBIT",
		},
		{
			// The real opening shape naming the owner's own account is never a debit.
			name:      "jago-transfer-thank-you-own-account.eml",
			parse:     ParseJagoNotification,
			status:    "UNRESOLVED",
			reason:    ReasonOwnAccountTransfer,
			method:    store.MethodTransfer,
			amount:    7_500_000,
			eventAt:   time.Date(2026, 11, 30, 16, 47, 0, 0, jakarta),
			merchant:  "Rekening Sendiri",
			direction: "DEBIT",
		},
		{
			// The same success sentence printed after the table, including as its own footer line,
			// must not prove success: only the opening block followed by the table qualifies.
			name:      "jago-transfer-thank-you-footer.eml",
			parse:     ParseJagoNotification,
			status:    "UNRESOLVED",
			reason:    ReasonStatusUnproven,
			method:    store.MethodTransfer,
			amount:    7_500_000,
			eventAt:   time.Date(2026, 11, 30, 16, 47, 0, 0, jakarta),
			merchant:  "Penerima Contoh",
			direction: "DEBIT",
		},
		{
			// A validated completion line naming the owner's own account is never a debit.
			name:      "jago-transfer-own-account.eml",
			parse:     ParseJagoNotification,
			status:    "UNRESOLVED",
			reason:    ReasonOwnAccountTransfer,
			method:    store.MethodTransfer,
			amount:    7_500_000,
			eventAt:   time.Date(2026, 11, 30, 16, 47, 0, 0, jakarta),
			merchant:  "Rekening Sendiri",
			direction: "DEBIT",
		},
		{
			// The completion phrase appears only inside footer prose, so the summary stays held.
			name:      "jago-transfer-completion-footer.eml",
			parse:     ParseJagoNotification,
			status:    "UNRESOLVED",
			reason:    ReasonStatusUnproven,
			method:    store.MethodTransfer,
			amount:    7_500_000,
			eventAt:   time.Date(2026, 11, 30, 16, 47, 0, 0, jakarta),
			merchant:  "Penerima Contoh",
			direction: "DEBIT",
		},
		{
			name:      "jago-transfer-failed.eml",
			parse:     ParseJagoNotification,
			status:    "UNRESOLVED",
			reason:    ReasonFailedStatus,
			method:    "",
			direction: "DEBIT",
		},
		{
			name:      "jago-top-up-excluded.eml",
			parse:     ParseJagoNotification,
			status:    "UNRESOLVED",
			reason:    ReasonTopUpNotEligible,
			method:    "",
			direction: "DEBIT",
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			parsed := test.parse(loadV03Fixture(t, test.name))
			if parsed.Status != test.status || parsed.Reason != test.reason {
				t.Fatalf("status/reason = %s/%s, want %s/%s", parsed.Status, parsed.Reason,
					test.status, test.reason)
			}
			if parsed.MethodCode != test.method {
				t.Fatalf("method = %q, want %q", parsed.MethodCode, test.method)
			}
			if parsed.AmountMinor != test.amount {
				t.Fatalf("amount = %d, want %d", parsed.AmountMinor, test.amount)
			}
			if parsed.FeeMinor != test.fee || parsed.TotalMinor != test.total {
				t.Fatalf("fee/total = %d/%d, want %d/%d", parsed.FeeMinor, parsed.TotalMinor,
					test.fee, test.total)
			}
			wantImported := test.total
			if wantImported == 0 {
				wantImported = test.amount
			}
			if parsed.ImportAmountMinor() != wantImported {
				t.Fatalf("import amount = %d, want %d", parsed.ImportAmountMinor(), wantImported)
			}
			if !parsed.EventAt.Equal(test.eventAt) {
				t.Fatalf("eventAt = %s, want %s", parsed.EventAt, test.eventAt)
			}
			if parsed.MerchantLabel != test.merchant {
				t.Fatalf("merchant = %q, want %q", parsed.MerchantLabel, test.merchant)
			}
			if parsed.Reference != test.reference {
				t.Fatalf("reference = %q, want %q", parsed.Reference, test.reference)
			}
			if parsed.Direction != test.direction {
				t.Fatalf("direction = %q, want %q", parsed.Direction, test.direction)
			}
		})
	}
}
