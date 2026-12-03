package gmail

import (
	"context"
	"testing"

	"github.com/pam/recap/backend-go/internal/store"
)

func syntheticBankMessage(t *testing.T, from, subject, body string) DecodedMessage {
	t.Helper()
	decoded, err := DecodeMessage(rawEmailFrom(from, subject, body))
	if err != nil {
		t.Fatalf("decode synthetic bank message: %v", err)
	}
	return decoded
}

// A marketing footer that mentions BI-FAST must not reclassify an explicit QRIS transaction. The
// method comes from the transaction row or the subject first; the body is only a fallback.
func TestBRIMethodUsesTransactionRowNotFooter(t *testing.T) {
	body := "BRImo Transaction Details\nTotal Transaksi Rp55.000\n" +
		"Nomor Referensi 900000000007\nTanggal Transaksi 12 Nov 2026, 15:01:23 WIB\n" +
		"Jenis Transaksi QRIS Bayar\nNama Merchant Toko Contoh\nNominal Rp55.000\n" +
		"Biaya Admin Rp0\nKini hadir BI-FAST untuk transfer antarbank"
	parsed := ParseBRINotification(syntheticBankMessage(t,
		"BRI <fixture@bri.co.id.example>", "Pembelian QRIS Berhasil", body))
	if parsed.Status != "PARSED" || parsed.MethodCode != store.MethodQRIS {
		t.Fatalf("status/method = %s/%q, want PARSED/%s",
			parsed.Status, parsed.MethodCode, store.MethodQRIS)
	}
	if parsed.ImportAmountMinor() != 5_500_000 {
		t.Fatalf("import amount = %d, want 5500000", parsed.ImportAmountMinor())
	}
}

func TestLivinMethodUsesSubjectNotFooter(t *testing.T) {
	body := "Pembayaran QRIS\nPenerima Toko Contoh\nTanggal 12 Nov 2026 15:01 WIB\n" +
		"Nominal Rp55.000\nBiaya Admin Rp0\nTotal Transaksi Rp55.000\n" +
		"No. Referensi 900000000005\nKini hadir BI-FAST untuk transfer antarbank"
	parsed := ParseLivinNotification(syntheticBankMessage(t,
		"Mandiri <fixture@bankmandiri.co.id.example>", "Pembayaran QRIS Berhasil", body))
	if parsed.Status != "PARSED" || parsed.MethodCode != store.MethodQRIS {
		t.Fatalf("status/method = %s/%q, want PARSED/%s",
			parsed.Status, parsed.MethodCode, store.MethodQRIS)
	}
	if parsed.ImportAmountMinor() != 5_500_000 {
		t.Fatalf("import amount = %d, want 5500000", parsed.ImportAmountMinor())
	}
}

// Two specific method markers in the same scope cannot prove one method. The parser must hold the
// message instead of letting the more specific-looking word win.
func TestSpecificMethodMarkersStayHeldWhenAmbiguous(t *testing.T) {
	briBody := "BRImo Transaction Details\nNomor Referensi 900000000007\n" +
		"Tanggal Transaksi 12 Nov 2026, 15:01:23 WIB\n" +
		"Jenis Transaksi QRIS / BI-FAST\nNama Merchant Toko Contoh\n" +
		"Nominal Rp55.000\nBiaya Admin Rp0\nTotal Transaksi Rp55.000"
	bri := ParseBRINotification(syntheticBankMessage(t,
		"BRI <fixture@bri.co.id.example>", "Pembelian QRIS Berhasil", briBody))
	if bri.Status != "UNRESOLVED" || bri.Reason != ReasonUnsupportedMethod ||
		bri.MethodCode != "" {
		t.Fatalf("BRI ambiguous = %+v, want UNRESOLVED/%s", bri, ReasonUnsupportedMethod)
	}

	livinBody := "Pembayaran QRIS\nPenerima Toko Contoh\nTanggal 12 Nov 2026 15:01 WIB\n" +
		"Nominal Rp55.000\nBiaya Admin Rp0\nTotal Transaksi Rp55.000\n" +
		"No. Referensi 900000000005"
	livin := ParseLivinNotification(syntheticBankMessage(t,
		"Mandiri <fixture@bankmandiri.co.id.example>",
		"Pembayaran QRIS via BI-FAST Berhasil", livinBody))
	if livin.Status != "UNRESOLVED" || livin.Reason != ReasonUnsupportedMethod ||
		livin.MethodCode != "" {
		t.Fatalf("Livin ambiguous = %+v, want UNRESOLVED/%s", livin, ReasonUnsupportedMethod)
	}
}

// BRI's own template markers decide eligibility before the amount or merchant is read. Every case
// here is a notification the SRS excludes, not a parser error.
func TestBRIRejectsIneligibleVariants(t *testing.T) {
	base := "Tanggal 12 Nov 2026, 15:12:23 WIB\nNomor Referensi 900000000008\n" +
		"Jenis Transaksi Transfer Bank BRI\nNama Tujuan Penerima Contoh\nNominal Rp90.000\n" +
		"Biaya Admin Rp0\nTotal Rp90.000\nTransaksi Berhasil\n"
	cases := []struct {
		name    string
		subject string
		body    string
		reason  string
	}{
		{"virtual account", "Pemindahan Dana Sesama Rekening BRI",
			base + "Virtual Account 1234567890", ReasonVANotEligible},
		{"top up", "Pemindahan Dana Sesama Rekening BRI",
			base + "Top Up Saldo", ReasonTopUpNotEligible},
		{"refund", "Pemindahan Dana Sesama Rekening BRI",
			base + "Refund dana", ReasonRefundNotEligible},
		{"failed", "Pemindahan Dana Gagal", base + "Status Gagal", ReasonFailedStatus},
		{"pending", "Pemindahan Dana Sesama Rekening BRI",
			base + "Status Tertunda", ReasonStatusUnproven},
		{"own account", "Pemindahan Dana Sesama Rekening BRI",
			base + "Transfer ke Rekening Sendiri", ReasonOwnAccountTransfer},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			parsed := ParseBRINotification(syntheticBankMessage(t,
				"BRI <fixture@bri.co.id.example>", test.subject, test.body))
			if parsed.Status != "UNRESOLVED" || parsed.Reason != test.reason {
				t.Fatalf("status/reason = %s/%s, want UNRESOLVED/%s",
					parsed.Status, parsed.Reason, test.reason)
			}
		})
	}
}

// The parser may honestly report CREDIT, but the source gate is the layer that refuses to import
// it. This keeps incoming money out of the ledger even when the BRI body has a valid debit table.
func TestSourceGateRejectsBRIIncomingCredit(t *testing.T) {
	f := newSyncFixture(t)
	f.connect(t, "100")
	if _, _, err := f.Store.AddUserBank(context.Background(), f.Owner,
		store.BankSelection{CatalogID: "bank_bri"}); err != nil {
		t.Fatal(err)
	}
	setFixtureDomains(t, f.Store, "bank_bri", "bri.co.id.example")
	body := "BRImo Transaction Details\nTanggal 12 Nov 2026, 15:12:23 WIB\n" +
		"Nomor Referensi 900000000008\nJenis Transaksi Transfer Bank BRI\n" +
		"Nama Tujuan Penerima Contoh\nNominal Rp90.000\nBiaya Admin Rp0\n" +
		"Total Rp90.000\nTransaksi Berhasil\nTransfer Masuk"
	raw := rawEmailFrom("BRI <fixture@bri.co.id.example>",
		"Pemindahan Dana Sesama Rekening BRI", body)
	candidate := candidateForRaw(t, f, raw, "bri-incoming")
	if candidate.Status != "UNRESOLVED" || candidate.Reason != ReasonCreditNotEligible {
		t.Fatalf("candidate = %+v, want UNRESOLVED/%s", candidate, ReasonCreditNotEligible)
	}
	if got := f.transactionCount(t); got != 0 {
		t.Fatalf("incoming BRI credit imported %d transactions", got)
	}
}
