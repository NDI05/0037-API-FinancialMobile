package gmail

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/pam/recap/backend-go/internal/store"
)

func setFixtureDomains(t *testing.T, data *store.Store, catalogID string, domains ...string) {
	t.Helper()
	encoded, err := json.Marshal(domains)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := data.DB.Exec(`UPDATE bank_import_sources SET sender_domains = ?
		WHERE catalog_id = ?`, string(encoded), catalogID); err != nil {
		t.Fatal(err)
	}
}

func userBankID(t *testing.T, data *store.Store, ownerID, catalogID string) string {
	t.Helper()
	banks, err := data.ListUserBanks(context.Background(), ownerID, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, bank := range banks {
		if bank.CatalogID == catalogID {
			return bank.BankID
		}
	}
	t.Fatalf("owner has no selected bank %s", catalogID)
	return ""
}

func rawEmailFrom(from, subject, body string) []byte {
	return []byte("From: " + from + "\r\n" +
		"To: user@gmail.test\r\n" +
		"Subject: " + subject + "\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: text/plain; charset=utf-8\r\n" +
		"Content-Transfer-Encoding: quoted-printable\r\n" +
		"\r\n" + body)
}

func candidateForRaw(t *testing.T, f *syncFixture, raw []byte, messageID string) store.ImportCandidate {
	t.Helper()
	ctx := context.Background()
	if f.Provider.RawByID == nil {
		f.Provider.RawByID = map[string]RawMessage{}
	}
	f.Provider.RawByID[messageID] = RawMessage{ID: messageID, Raw: raw}
	connection, err := f.Store.GetGmailConnection(ctx, f.Owner)
	if err != nil {
		t.Fatal(err)
	}
	gate, err := f.Service.loadSourceGate(ctx, f.Owner)
	if err != nil {
		t.Fatal(err)
	}
	candidate, _, err := f.Service.buildCandidate(ctx, connection, "access-1", gate, messageID)
	if err != nil {
		t.Fatal(err)
	}
	return candidate
}

func TestSourceGateImportsMandiriBIFastAsMandiri(t *testing.T) {
	f := newSyncFixture(t)
	f.connect(t, "100")
	setFixtureDomains(t, f.Store, "bank_mandiri", "bankmandiri.co.id.example")
	candidate := candidateForRaw(t, f, loadV03FixtureRaw(t, "mandiri-bi-fast.eml"), "mandiri-bi-fast")
	if candidate.Status != "PARSED" {
		t.Fatalf("candidate = %+v", candidate)
	}
	mandiri := userBankID(t, f.Store, f.Owner, "bank_mandiri")
	if candidate.BankID != mandiri {
		t.Fatalf("bank = %q, want Mandiri %q", candidate.BankID, mandiri)
	}
	// OI-25: the imported expense is principal + debited fee, not the principal alone.
	if candidate.MethodCode != store.MethodBIFast || candidate.AmountMinor != 10_250_000 {
		t.Fatalf("method/amount = %s/%d", candidate.MethodCode, candidate.AmountMinor)
	}
	if candidate.ParserVersion != TemplateLivin {
		t.Fatalf("parser version = %q", candidate.ParserVersion)
	}
	if candidate.Attributes["principalMinor"] != int64(10_000_000) ||
		candidate.Attributes["feeMinor"] != int64(250_000) ||
		candidate.Attributes["totalMinor"] != int64(10_250_000) ||
		candidate.Attributes["amountBasis"] != "TOTAL" {
		t.Fatalf("audit attributes = %#v", candidate.Attributes)
	}
	// The fingerprint stays principal-based so a replay after the OI-25 parser upgrade is still
	// recognized as the same movement.
	eventAt := time.Date(2026, 11, 12, 14, 20, 0, 0, jakarta)
	wantFingerprint := f.Store.IngestFingerprint(candidate.SourceRef, "Penerima Contoh", "DEBIT",
		10_000_000, eventAt)
	if candidate.Fingerprint != wantFingerprint {
		t.Fatalf("fingerprint = %q, want principal-stable %q", candidate.Fingerprint,
			wantFingerprint)
	}
	// The body names Bank Jago as the destination; that must never become the source bank.
	if candidate.BankID == "" || candidate.BankID == "bank_jago" {
		t.Fatalf("destination bank leaked into source bank: %q", candidate.BankID)
	}
}

func TestSourceGateImportsMandiriQRISAsMandiri(t *testing.T) {
	f := newSyncFixture(t)
	f.connect(t, "100")
	setFixtureDomains(t, f.Store, "bank_mandiri", "bankmandiri.co.id.example")
	const messageID = "mandiri-qris"
	candidate := candidateForRaw(t, f, loadV03FixtureRaw(t, "mandiri-qris.eml"), messageID)
	if candidate.Status != "PARSED" {
		t.Fatalf("candidate = %+v", candidate)
	}
	mandiri := userBankID(t, f.Store, f.Owner, "bank_mandiri")
	if candidate.BankID != mandiri || candidate.MethodCode != store.MethodQRIS ||
		candidate.AmountMinor != 5_500_000 {
		t.Fatalf("bank/method/amount = %q/%q/%d", candidate.BankID, candidate.MethodCode,
			candidate.AmountMinor)
	}
	if candidate.ParserVersion != TemplateLivin {
		t.Fatalf("parser version = %q", candidate.ParserVersion)
	}
	// Replaying the same message must not add a second row or double the total.
	f.Provider.RawByID = map[string]RawMessage{messageID: {
		ID: messageID, Raw: loadV03FixtureRaw(t, "mandiri-qris.eml")}}
	gate, err := f.Service.loadSourceGate(context.Background(), f.Owner)
	if err != nil {
		t.Fatal(err)
	}
	connection, err := f.Store.GetGmailConnection(context.Background(), f.Owner)
	if err != nil {
		t.Fatal(err)
	}
	for attempt := 0; attempt < 2; attempt++ {
		if _, err := f.Service.importHistoryMessages(context.Background(), connection, "access-1",
			gate, store.GmailSyncJob{ID: store.NewID("gsj")}, []string{messageID}, true); err != nil {
			t.Fatal(err)
		}
	}
	var count int
	var total int64
	if err := f.Store.DB.QueryRow(`SELECT COUNT(*), COALESCE(SUM(amount_minor), 0)
		FROM transactions WHERE owner_id = ?`, f.Owner).Scan(&count, &total); err != nil {
		t.Fatal(err)
	}
	if count != 1 || total != 5_500_000 {
		t.Fatalf("QRIS replay rows/total = %d/%d, want 1/5500000", count, total)
	}
}

func TestSourceGateImportsBRIQRISAndSameBankOnce(t *testing.T) {
	cases := []struct {
		name     string
		fixture  string
		method   string
		amount   int64
		merchant string
	}{
		{"qris", "bri-qris.eml", store.MethodQRIS, 5_500_000, "Toko Contoh"},
		{"sesama bri", "bri-transfer-sesama.eml", store.MethodTransfer, 9_000_000,
			"Penerima Contoh"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			f := newSyncFixture(t)
			f.connect(t, "100")
			if _, _, err := f.Store.AddUserBank(context.Background(), f.Owner,
				store.BankSelection{CatalogID: "bank_bri"}); err != nil {
				t.Fatal(err)
			}
			setFixtureDomains(t, f.Store, "bank_bri", "bri.co.id.example")
			messageID := "bri-" + strings.ReplaceAll(test.name, " ", "-")
			candidate := candidateForRaw(t, f, loadV03FixtureRaw(t, test.fixture), messageID)
			if candidate.Status != "PARSED" {
				t.Fatalf("candidate = %+v", candidate)
			}
			bri := userBankID(t, f.Store, f.Owner, "bank_bri")
			if candidate.BankID != bri || candidate.MethodCode != test.method ||
				candidate.AmountMinor != test.amount ||
				candidate.MerchantLabel != test.merchant {
				t.Fatalf("bank/method/amount/merchant = %q/%q/%d/%q",
					candidate.BankID, candidate.MethodCode, candidate.AmountMinor,
					candidate.MerchantLabel)
			}
			if candidate.ParserVersion != TemplateBRI {
				t.Fatalf("parser version = %q", candidate.ParserVersion)
			}
			f.Provider.RawByID = map[string]RawMessage{messageID: {
				ID: messageID, Raw: loadV03FixtureRaw(t, test.fixture)}}
			gate, err := f.Service.loadSourceGate(context.Background(), f.Owner)
			if err != nil {
				t.Fatal(err)
			}
			connection, err := f.Store.GetGmailConnection(context.Background(), f.Owner)
			if err != nil {
				t.Fatal(err)
			}
			for attempt := 0; attempt < 2; attempt++ {
				if _, err := f.Service.importHistoryMessages(context.Background(), connection,
					"access-1", gate, store.GmailSyncJob{ID: store.NewID("gsj")},
					[]string{messageID}, true); err != nil {
					t.Fatal(err)
				}
			}
			if got := f.transactionCount(t); got != 1 {
				t.Fatalf("replay transactions = %d, want 1", got)
			}
		})
	}
}

func TestSourceGateImportsBRIInterbankAsBRI(t *testing.T) {
	f := newSyncFixture(t)
	f.connect(t, "100")
	if _, _, err := f.Store.AddUserBank(context.Background(), f.Owner,
		store.BankSelection{CatalogID: "bank_bri"}); err != nil {
		t.Fatal(err)
	}
	setFixtureDomains(t, f.Store, "bank_bri", "bri.co.id.example")
	candidate := candidateForRaw(t, f, loadV03FixtureRaw(t, "bri-transfer-antarbank.eml"),
		"bri-antarbank")
	if candidate.Status != "PARSED" {
		t.Fatalf("candidate = %+v", candidate)
	}
	bri := userBankID(t, f.Store, f.Owner, "bank_bri")
	if candidate.BankID != bri {
		t.Fatalf("bank = %q, want BRI %q", candidate.BankID, bri)
	}
	if candidate.MethodCode != store.MethodBIFast || candidate.AmountMinor != 6_250_000 {
		t.Fatalf("method/amount = %s/%d", candidate.MethodCode, candidate.AmountMinor)
	}
	if candidate.Attributes["principalMinor"] != int64(6_000_000) ||
		candidate.Attributes["feeMinor"] != int64(250_000) {
		t.Fatalf("audit attributes = %#v", candidate.Attributes)
	}
	if candidate.ParserVersion != TemplateBRI {
		t.Fatalf("parser version = %q", candidate.ParserVersion)
	}
	// The interbank template is a BI-FAST debit: the source bank stays BRI and the ledger amount is
	// principal + fee once. Replaying the same message must not add a row.
	messageID := "bri-antarbank"
	gate, err := f.Service.loadSourceGate(context.Background(), f.Owner)
	if err != nil {
		t.Fatal(err)
	}
	connection, err := f.Store.GetGmailConnection(context.Background(), f.Owner)
	if err != nil {
		t.Fatal(err)
	}
	f.Provider.RawByID = map[string]RawMessage{messageID: {
		ID: messageID, Raw: loadV03FixtureRaw(t, "bri-transfer-antarbank.eml")}}
	for attempt := 0; attempt < 2; attempt++ {
		if _, err := f.Service.importHistoryMessages(context.Background(), connection, "access-1",
			gate, store.GmailSyncJob{ID: store.NewID("gsj")}, []string{messageID}, true); err != nil {
			t.Fatal(err)
		}
	}
	var count int
	var total int64
	if err := f.Store.DB.QueryRow(`SELECT COUNT(*), COALESCE(SUM(amount_minor), 0)
		FROM transactions WHERE owner_id = ?`, f.Owner).Scan(&count, &total); err != nil {
		t.Fatal(err)
	}
	if count != 1 || total != 6_250_000 {
		t.Fatalf("interbank replay rows/total = %d/%d, want 1/6250000", count, total)
	}
}

func TestSourceGateRejectsSpoofedSenderWithCorrectBody(t *testing.T) {
	f := newSyncFixture(t)
	f.connect(t, "100")
	candidate := candidateForRaw(t, f, rawEmailFrom("BRI <no-reply@bri.co.id.evil.example>",
		"Pembayaran Berhasil!", livinDebitBody), "spoofed")
	if candidate.Status != "UNRESOLVED" || candidate.Reason != ReasonUnverifiedSender {
		t.Fatalf("spoofed sender = %+v", candidate)
	}
}

func TestSourceGateRejectsInactiveSourceAndUnselectedBank(t *testing.T) {
	t.Run("inactive Jago source", func(t *testing.T) {
		f := newSyncFixture(t)
		f.connect(t, "100")
		if _, _, err := f.Store.AddUserBank(context.Background(), f.Owner,
			store.BankSelection{CatalogID: "bank_jago"}); err != nil {
			t.Fatal(err)
		}
		setFixtureDomains(t, f.Store, "bank_jago", "jago.com.example")
		// Migration 031 activates the audited Jago TRANSFER variant. This subtest is about the
		// inactive-source rejection path, so hold every Jago source explicitly.
		setJagoSourceActive(t, f, store.MethodTransfer, false)
		candidate := candidateForRaw(t, f, loadV03FixtureRaw(t, "jago-payment.eml"), "jago-pay")
		if candidate.Status != "UNRESOLVED" || candidate.Reason != ReasonInactiveSource {
			t.Fatalf("inactive Jago = %+v", candidate)
		}
	})
	t.Run("BRI active but not selected", func(t *testing.T) {
		f := newSyncFixture(t)
		f.connect(t, "100")
		setFixtureDomains(t, f.Store, "bank_bri", "bri.co.id.example")
		candidate := candidateForRaw(t, f, loadV03FixtureRaw(t, "bri-qris.eml"), "bri-unselected")
		if candidate.Status != "UNRESOLVED" || candidate.Reason != ReasonBankNotSelected {
			t.Fatalf("unselected BRI = %+v", candidate)
		}
	})
}

func TestSourceGateRejectCases(t *testing.T) {
	f := newSyncFixture(t)
	f.connect(t, "100")
	base := "Penerima: TOKO CONTOH\nJumlah: Rp10.000\nTanggal: 10 Nov 2026 09:30:45\n"
	cases := []struct {
		name    string
		subject string
		body    string
		reason  string
	}{
		{"va", "Pembayaran Berhasil",
			"Virtual Account: 1234567890\n" + base, ReasonVANotEligible},
		{"top up", "Pembayaran Berhasil",
			"Top Up Saldo\n" + base, ReasonTopUpNotEligible},
		{"credit", "Transaksi Berhasil",
			"Transfer Masuk\n" + base, ReasonCreditNotEligible},
		{"refund", "Pembayaran Berhasil",
			"Refund dana\n" + base, ReasonRefundNotEligible},
		{"failed", "Pembayaran QRIS Gagal",
			"Status: Gagal\n" + base, ReasonFailedStatus},
		{"pending", "Transfer dengan BI Fast Berhasil",
			"Status: Tertunda\n" + base, ReasonStatusUnproven},
		{"own account", "Pembayaran Berhasil",
			"Transfer ke Rekening Sendiri\n" + base, ReasonOwnAccountTransfer},
		{"unsupported template", "Newsletter",
			"Promo bulan ini\n" + base, ReasonTemplateUnknown},
		{"cross-bank template", "Pembayaran QRIS Berhasil",
			"BRImo Transaction Details\nPenerima: TOKO CONTOH\nJumlah: Rp10.000\n" +
				"Tanggal: 10 Nov 2026 09:30:45\n", ReasonTemplateUnknown},
		{"success unproven", "Pembayaran QRIS",
			"QRIS\nPenerima: TOKO CONTOH\nJumlah: Rp10.000\n" +
				"Tanggal: 10 Nov 2026 09:30:45\n", ReasonStatusUnproven},
		{"missing amount", "Pembayaran Berhasil",
			"Penerima: TOKO CONTOH\nTanggal: 10 Nov 2026 09:30:45\n", ReasonAmountMissing},
		{"ambiguous amount", "Pembayaran Berhasil",
			"Penerima: TOKO CONTOH\nRp10.000\nRp20.000\nTanggal: 10 Nov 2026 09:30:45\n",
			ReasonAmountAmbiguous},
		{"missing event time", "Pembayaran Berhasil",
			"Penerima: TOKO CONTOH\nJumlah: Rp10.000\n", ReasonEventTimeMissing},
		{"fee total mismatch", "Transfer dengan BI Fast Berhasil",
			"Status Berhasil\nPenerima Penerima Contoh\nTanggal 12 Nov 2026 14:20 WIB\n" +
				"Nominal Transfer Rp100.000\nBiaya Transfer Rp2.500\nTotal Transaksi Rp100.000\n" +
				"No. Referensi BI Fast 900000000001\n", ReasonFeeTotalMismatch},
		{"reference missing", "Transfer dengan BI Fast Berhasil",
			"Status Berhasil\nPenerima Penerima Contoh\nTanggal 12 Nov 2026 14:20 WIB\n" +
				"Nominal Transfer Rp100.000\nBiaya Transfer Rp2.500\nTotal Transaksi Rp102.500\n",
			ReasonReferenceMissing},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			candidate := candidateForRaw(t, f, rawEmailFrom("Livin <no-reply@bankmandiri.co.id>",
				test.subject, test.body), "reject-"+test.name)
			if candidate.Status != "UNRESOLVED" || candidate.Reason != test.reason {
				t.Fatalf("candidate = %+v, want reason %s", candidate, test.reason)
			}
		})
	}
}

func TestGmailQueryUsesOnlyVerifiedActiveDomainsForSelectedBanks(t *testing.T) {
	f := newSyncFixture(t)
	f.connect(t, "100")
	f.Provider.Pages = []MessageList{{}}
	if _, err := f.Service.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(f.Provider.ListQueries) == 0 {
		t.Fatal("backfill did not issue a query")
	}
	query := f.Provider.ListQueries[0]
	if !strings.Contains(query, "from:bankmandiri.co.id") {
		t.Fatalf("query missing Mandiri domain: %q", query)
	}
	for _, forbidden := range []string{"from:bri.co.id", "from:jago.com", "subject:"} {
		if strings.Contains(query, forbidden) {
			t.Fatalf("query contains %q: %q", forbidden, query)
		}
	}

	if _, _, err := f.Store.AddUserBank(context.Background(), f.Owner,
		store.BankSelection{CatalogID: "bank_bri"}); err != nil {
		t.Fatal(err)
	}
	f.Provider.ListQueries = nil
	f.Provider.ListCalls = 0
	// A fresh backfill month issues a fresh query with both selected banks.
	if _, err := f.Store.DB.Exec(`UPDATE gmail_sync_jobs SET state = 'CREATED',
		page_token_ciphertext = NULL, page_token_iv = NULL, page_token_tag = NULL,
		page_token_key_version = NULL WHERE owner_id = ?`, f.Owner); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Service.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(f.Provider.ListQueries) == 0 || !strings.Contains(f.Provider.ListQueries[0],
		"from:bri.co.id") {
		t.Fatalf("query after selecting BRI = %v", f.Provider.ListQueries)
	}
}

func TestNoEligibleSourceDoesNotScan(t *testing.T) {
	for _, test := range []struct {
		name    string
		prepare func(t *testing.T, f *syncFixture)
	}{
		{"no bank selected", func(t *testing.T, f *syncFixture) {
			if _, err := f.Store.DB.Exec(`DELETE FROM user_banks WHERE owner_id = ?`,
				f.Owner); err != nil {
				t.Fatal(err)
			}
		}},
		{"only inactive Jago selected", func(t *testing.T, f *syncFixture) {
			if _, err := f.Store.DB.Exec(`DELETE FROM user_banks WHERE owner_id = ?`,
				f.Owner); err != nil {
				t.Fatal(err)
			}
			if _, _, err := f.Store.AddUserBank(context.Background(), f.Owner,
				store.BankSelection{CatalogID: "bank_jago"}); err != nil {
				t.Fatal(err)
			}
			// The audited transfer source is active by default after migration 031. This case
			// needs a deliberately inactive Jago so the scan must not start.
			setJagoSourceActive(t, f, store.MethodTransfer, false)
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newSyncFixture(t)
			f.connect(t, "100")
			test.prepare(t, f)
			f.Provider.Pages = []MessageList{{Messages: []MessageRef{{ID: "never"}}}}
			report, err := f.Service.RunOnce(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if f.Provider.ListCalls != 0 || f.Provider.HistoryCalls != 0 {
				t.Fatalf("no-source scan made provider calls: list=%d history=%d",
					f.Provider.ListCalls, f.Provider.HistoryCalls)
			}
			if report.Failures != 0 {
				t.Fatalf("no-source skip reported a failure: %+v", report)
			}
			if status, err := f.Service.Status(context.Background(), f.Owner); err != nil ||
				status.SyncState != "idle" {
				t.Fatalf("status = %+v err=%v", status, err)
			}
		})
	}
}

func TestBackfillAndDeltaShareTheSourceGate(t *testing.T) {
	f := newSyncFixture(t)
	connection := f.connect(t, "100")
	if _, _, err := f.Store.AddUserBank(context.Background(), f.Owner,
		store.BankSelection{CatalogID: "bank_jago"}); err != nil {
		t.Fatal(err)
	}
	setFixtureDomains(t, f.Store, "bank_jago", "jago.com.example")
	// Keep both Jago sources inactive: this test proves backfill and delta share the same source
	// gate, not the Jago template semantics.
	setJagoSourceActive(t, f, store.MethodTransfer, false)
	jagoRaw := loadV03FixtureRaw(t, "jago-payment.eml")

	f.Provider.Pages = []MessageList{{Messages: []MessageRef{{ID: "jago-b"}}}}
	f.Provider.RawByID = map[string]RawMessage{"jago-b": {ID: "jago-b", Raw: jagoRaw}}
	if _, err := f.Service.importMonthPages(context.Background(), connection, "access-1",
		"2026-11", "", "gate", "", func(pageProgress) error { return nil }); err != nil {
		t.Fatal(err)
	}
	f.Provider.HistoryPages = []HistoryPage{{MessageIDs: []string{"jago-d"}, LatestHistoryID: "950"}}
	f.Provider.RawByID["jago-d"] = RawMessage{ID: "jago-d", Raw: jagoRaw}
	if err := f.Service.runDelta(context.Background(), connection, "access-1"); err != nil {
		t.Fatal(err)
	}
	if got := f.transactionCount(t); got != 0 {
		t.Fatalf("inactive Jago imported %d transactions", got)
	}
	rows, err := f.Store.DB.Query(`SELECT reason_code FROM import_skipped WHERE owner_id = ?
		ORDER BY created_at, id`, f.Owner)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	reasons := []string{}
	for rows.Next() {
		var reason string
		if err := rows.Scan(&reason); err != nil {
			t.Fatal(err)
		}
		reasons = append(reasons, reason)
	}
	if len(reasons) < 2 {
		t.Fatalf("expected a skip from both backfill and delta, got %v", reasons)
	}
	for _, reason := range reasons {
		if reason != ReasonInactiveSource {
			t.Fatalf("skip reason = %q, want %s", reason, ReasonInactiveSource)
		}
	}
}

func TestGmailImportDedupeWritesBankAndMethod(t *testing.T) {
	f := newSyncFixture(t)
	f.connect(t, "100")
	if _, _, err := f.Store.AddUserBank(context.Background(), f.Owner,
		store.BankSelection{CatalogID: "bank_bri"}); err != nil {
		t.Fatal(err)
	}
	setFixtureDomains(t, f.Store, "bank_bri", "bri.co.id.example")
	raw := loadV03FixtureRaw(t, "bri-qris.eml")
	f.Provider.RawByID = map[string]RawMessage{"bri-1": {ID: "bri-1", Raw: raw}}
	f.Provider.Pages = []MessageList{
		{Messages: []MessageRef{{ID: "bri-1"}}, NextPageToken: "page-2"},
		{Messages: []MessageRef{{ID: "bri-1"}}},
	}
	if _, err := f.Service.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := f.transactionCount(t); got != 1 {
		t.Fatalf("transactions = %d, want 1", got)
	}
	var bankID, methodCode string
	var amount int64
	if err := f.Store.DB.QueryRow(`SELECT COALESCE(bank_id, ''), COALESCE(method_code, ''),
		amount_minor FROM transactions WHERE owner_id = ?`, f.Owner).
		Scan(&bankID, &methodCode, &amount); err != nil {
		t.Fatal(err)
	}
	bri := userBankID(t, f.Store, f.Owner, "bank_bri")
	if bankID != bri || methodCode != store.MethodQRIS || amount != 5_500_000 {
		t.Fatalf("stored bank=%q method=%q amount=%d", bankID, methodCode, amount)
	}

	// Replay the same message through delta: one transaction, duplicate count, no fee row.
	connection, err := f.Store.GetGmailConnection(context.Background(), f.Owner)
	if err != nil {
		t.Fatal(err)
	}
	f.Provider.HistoryPages = []HistoryPage{{MessageIDs: []string{"bri-1"}, LatestHistoryID: "950"}}
	if err := f.Service.runDelta(context.Background(), connection, "access-1"); err != nil {
		t.Fatal(err)
	}
	if got := f.transactionCount(t); got != 1 {
		t.Fatalf("delta replay created %d transactions", got)
	}
	var feeRows int
	if err := f.Store.DB.QueryRow(`SELECT COUNT(*) FROM transactions WHERE owner_id = ?
		AND amount_minor = 250_000`, f.Owner).Scan(&feeRows); err != nil {
		t.Fatal(err)
	}
	if feeRows != 0 {
		t.Fatalf("fee was imported as a separate transaction")
	}
}

func TestGmailImportCountsTransferFeeOnceAtTotal(t *testing.T) {
	f := newSyncFixture(t)
	f.connect(t, "100")
	setFixtureDomains(t, f.Store, "bank_mandiri", "bankmandiri.co.id.example")
	raw := loadV03FixtureRaw(t, "mandiri-bi-fast.eml")
	f.Provider.RawByID = map[string]RawMessage{"mandiri-total": {ID: "mandiri-total", Raw: raw}}
	f.Provider.Pages = []MessageList{{Messages: []MessageRef{{ID: "mandiri-total"}}}}
	if _, err := f.Service.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	var count int
	var amount int64
	if err := f.Store.DB.QueryRow(`SELECT COUNT(*), COALESCE(MAX(amount_minor), 0)
		FROM transactions WHERE owner_id = ?`, f.Owner).Scan(&count, &amount); err != nil {
		t.Fatal(err)
	}
	if count != 1 || amount != 10_250_000 {
		t.Fatalf("transactions = %d, amount = %d; want one 10.250.000 row", count, amount)
	}
	var feeRows int
	if err := f.Store.DB.QueryRow(`SELECT COUNT(*) FROM transactions WHERE owner_id = ?
		AND amount_minor = 250_000`, f.Owner).Scan(&feeRows); err != nil {
		t.Fatal(err)
	}
	if feeRows != 0 {
		t.Fatalf("fee was imported as a separate transaction")
	}

	// Replaying the same notification through the delta path must dedupe against the
	// principal-based fingerprint and keep the total unchanged (the fee is counted once).
	connection, err := f.Store.GetGmailConnection(context.Background(), f.Owner)
	if err != nil {
		t.Fatal(err)
	}
	f.Provider.HistoryPages = []HistoryPage{{MessageIDs: []string{"mandiri-total"},
		LatestHistoryID: "950"}}
	if err := f.Service.runDelta(context.Background(), connection, "access-1"); err != nil {
		t.Fatal(err)
	}
	if err := f.Store.DB.QueryRow(`SELECT COUNT(*), COALESCE(MAX(amount_minor), 0)
		FROM transactions WHERE owner_id = ?`, f.Owner).Scan(&count, &amount); err != nil {
		t.Fatal(err)
	}
	if count != 1 || amount != 10_250_000 {
		t.Fatalf("replay created %d rows / amount %d", count, amount)
	}
}

type fakeNotifier struct {
	calls [][]string
	err   error
}

func (f *fakeNotifier) NotifyImported(_ context.Context, _ string, ids []string) error {
	f.calls = append(f.calls, append([]string(nil), ids...))
	return f.err
}

func TestDeltaNotifierOnlyAfterCommittedDeltaImport(t *testing.T) {
	f := newSyncFixture(t)
	f.connect(t, "100")
	notifier := &fakeNotifier{}
	f.Service.Notifier = notifier
	f.Provider.RawByID = map[string]RawMessage{
		"backfill-1": {ID: "backfill-1", Raw: rawEmail("Pembayaran Berhasil!",
			livinBodyFor("10 Nov 2026 09:30:45"))},
	}
	f.Provider.Pages = []MessageList{{Messages: []MessageRef{{ID: "backfill-1"}}}}
	if _, err := f.Service.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(notifier.calls) != 0 {
		t.Fatalf("backfill called the delta notifier: %v", notifier.calls)
	}

	connection, err := f.Store.GetGmailConnection(context.Background(), f.Owner)
	if err != nil {
		t.Fatal(err)
	}
	f.Provider.HistoryPages = []HistoryPage{{MessageIDs: []string{"delta-1"}, LatestHistoryID: "950"}}
	f.Provider.RawByID["delta-1"] = RawMessage{ID: "delta-1",
		Raw: rawEmail("Pembayaran Berhasil!", livinBodyFor("20 Nov 2026 09:00:00"))}
	if err := f.Service.runDelta(context.Background(), connection, "access-1"); err != nil {
		t.Fatal(err)
	}
	if len(notifier.calls) != 1 || len(notifier.calls[0]) != 1 {
		t.Fatalf("delta notifier calls = %v", notifier.calls)
	}
	var storedID string
	if err := f.Store.DB.QueryRow(`SELECT id FROM transactions WHERE owner_id = ?
		AND amount_minor = 2_500_000 AND event_at_ms = ?`, f.Owner,
		time.Date(2026, 11, 20, 2, 0, 0, 0, time.UTC).UnixMilli()).Scan(&storedID); err != nil {
		t.Fatal(err)
	}
	if notifier.calls[0][0] != storedID {
		t.Fatalf("notifier id = %q, stored = %q", notifier.calls[0][0], storedID)
	}

	// Recovery-style replay passes notify=false; it must not call the seam even when it imports.
	f.Provider.RawByID["recovery-1"] = RawMessage{ID: "recovery-1",
		Raw: rawEmail("Pembayaran Berhasil!", livinBodyFor("21 Nov 2026 09:00:00"))}
	gate, err := f.Service.loadSourceGate(context.Background(), f.Owner)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Service.importHistoryMessages(context.Background(), connection, "access-1", gate,
		store.GmailSyncJob{ID: store.NewID("gsj")}, []string{"recovery-1"}, false); err != nil {
		t.Fatal(err)
	}
	if len(notifier.calls) != 1 {
		t.Fatalf("recovery called the delta notifier: %v", notifier.calls)
	}
}

// newActiveJagoFixture uses a read time after the audited transfer sample so the event falls inside
// the one-year retention window. The synthetic sender domain is injected only in the test database.
func newActiveJagoFixture(t *testing.T) (*syncFixture, store.GmailConnection) {
	t.Helper()
	f := newSyncFixture(t)
	f.Now = time.Date(2026, 12, 3, 6, 0, 0, 0, time.UTC)
	f.Service.Now = func() time.Time { return f.Now }
	return f, f.connect(t, "100")
}

func selectJagoBank(t *testing.T, f *syncFixture) {
	t.Helper()
	if _, _, err := f.Store.AddUserBank(context.Background(), f.Owner,
		store.BankSelection{CatalogID: "bank_jago"}); err != nil {
		t.Fatal(err)
	}
}

func setJagoSourceActive(t *testing.T, f *syncFixture, method string, active bool) {
	t.Helper()
	setFixtureDomains(t, f.Store, "bank_jago", "jago.com.example")
	flag := 0
	if active {
		flag = 1
	}
	if _, err := f.Store.DB.Exec(`UPDATE bank_import_sources SET active = ?
		WHERE catalog_id = 'bank_jago' AND method_code = ?`, flag, method); err != nil {
		t.Fatal(err)
	}
}

func TestSourceGateImportsJagoTransferWhenActiveSourceAndSenderMatch(t *testing.T) {
	f, connection := newActiveJagoFixture(t)
	selectJagoBank(t, f)
	setJagoSourceActive(t, f, store.MethodTransfer, true)

	candidate := candidateForRaw(t, f, loadV03FixtureRaw(t, "jago-transfer-outgoing-candidate.eml"),
		"synthetic-jago-transfer-import")
	if candidate.Status != "PARSED" {
		t.Fatalf("candidate = %+v", candidate)
	}
	jago := userBankID(t, f.Store, f.Owner, "bank_jago")
	if candidate.BankID != jago {
		t.Fatalf("bank = %q, want Jago %q", candidate.BankID, jago)
	}
	if candidate.MethodCode != store.MethodTransfer || candidate.AmountMinor != 7_500_000 {
		t.Fatalf("method/amount = %s/%d", candidate.MethodCode, candidate.AmountMinor)
	}
	if candidate.ParserVersion != TemplateJago {
		t.Fatalf("parser version = %q, want %q", candidate.ParserVersion, TemplateJago)
	}
	if candidate.Direction != "DEBIT" || candidate.Attributes["sourceDomain"] != "jago.com.example" {
		t.Fatalf("direction/attributes = %q/%#v", candidate.Direction, candidate.Attributes)
	}

	gate, err := f.Service.loadSourceGate(context.Background(), f.Owner)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Service.importHistoryMessages(context.Background(), connection, "access-1", gate,
		store.GmailSyncJob{ID: store.NewID("gsj")}, []string{"synthetic-jago-transfer-import"}, true); err != nil {
		t.Fatal(err)
	}
	var bankID, methodCode string
	var amount, eventAtMS int64
	if err := f.Store.DB.QueryRow(`SELECT COALESCE(bank_id, ''), COALESCE(method_code, ''),
		amount_minor, event_at_ms FROM transactions WHERE owner_id = ?`, f.Owner).
		Scan(&bankID, &methodCode, &amount, &eventAtMS); err != nil {
		t.Fatal(err)
	}
	if bankID != jago || methodCode != store.MethodTransfer || amount != 7_500_000 {
		t.Fatalf("stored bank=%q method=%q amount=%d", bankID, methodCode, amount)
	}
	wantEventAt := time.Date(2026, 11, 30, 16, 47, 0, 0, jakarta).UnixMilli()
	if eventAtMS != wantEventAt {
		t.Fatalf("eventAt = %d, want WIB timestamp %d", eventAtMS, wantEventAt)
	}
}

func TestSourceGateImportsJagoQRISWhenActiveSourceAndSenderMatch(t *testing.T) {
	f, connection := newActiveJagoFixture(t)
	selectJagoBank(t, f)
	// Test-only activation: migration 032 keeps the shared seed inactive.
	setJagoSourceActive(t, f, store.MethodQRIS, true)
	const messageID = "synthetic-jago-qris"
	candidate := candidateForRaw(t, f, loadV03FixtureRaw(t, "jago-qris-success.eml"), messageID)
	if candidate.Status != "PARSED" {
		t.Fatalf("candidate = %+v", candidate)
	}
	jago := userBankID(t, f.Store, f.Owner, "bank_jago")
	if candidate.BankID != jago || candidate.MethodCode != store.MethodQRIS ||
		candidate.AmountMinor != 4_500_000 {
		t.Fatalf("bank/method/amount = %q/%q/%d", candidate.BankID, candidate.MethodCode,
			candidate.AmountMinor)
	}
	if candidate.Direction != "DEBIT" || candidate.ParserVersion != TemplateJago {
		t.Fatalf("direction/parser = %q/%q", candidate.Direction, candidate.ParserVersion)
	}
	if candidate.Attributes["sourceDomain"] != "jago.com.example" {
		t.Fatalf("sourceDomain = %#v", candidate.Attributes["sourceDomain"])
	}

	gate, err := f.Service.loadSourceGate(context.Background(), f.Owner)
	if err != nil {
		t.Fatal(err)
	}
	for attempt := 0; attempt < 2; attempt++ {
		if _, err := f.Service.importHistoryMessages(context.Background(), connection, "access-1",
			gate, store.GmailSyncJob{ID: store.NewID("gsj")}, []string{messageID}, true); err != nil {
			t.Fatal(err)
		}
	}
	if got := f.transactionCount(t); got != 1 {
		t.Fatalf("QRIS replay transactions = %d, want 1", got)
	}
	var bankID, methodCode string
	var amount int64
	if err := f.Store.DB.QueryRow(`SELECT COALESCE(bank_id, ''), COALESCE(method_code, ''),
		amount_minor FROM transactions WHERE owner_id = ?`, f.Owner).
		Scan(&bankID, &methodCode, &amount); err != nil {
		t.Fatal(err)
	}
	if bankID != jago || methodCode != store.MethodQRIS || amount != 4_500_000 {
		t.Fatalf("stored bank=%q method=%q amount=%d", bankID, methodCode, amount)
	}
}

func TestSourceGateActiveJagoQRISSourceStillHoldsUnprovenVariants(t *testing.T) {
	cases := []struct {
		fixture string
		reason  string
	}{
		{"jago-qr-failed.eml", ReasonFailedStatus},
		{"jago-qr-explicit-older.eml", ReasonStatusUnproven},
		{"jago-payment-success-method-unknown.eml", ReasonUnsupportedMethod},
		{"jago-qris-failed-status.eml", ReasonFailedStatus},
		{"jago-qris-tip-nonzero.eml", ReasonFeeTotalMismatch},
		{"jago-qris-foreign-pan.eml", ReasonUnsupportedMethod},
	}
	for _, test := range cases {
		t.Run(test.fixture, func(t *testing.T) {
			f, connection := newActiveJagoFixture(t)
			selectJagoBank(t, f)
			setJagoSourceActive(t, f, store.MethodQRIS, true)
			messageID := "synthetic-jago-qris-held-" +
				strings.ReplaceAll(strings.TrimSuffix(test.fixture, ".eml"), "_", "-")
			candidate := candidateForRaw(t, f, loadV03FixtureRaw(t, test.fixture), messageID)
			if candidate.Status != "UNRESOLVED" || candidate.Reason != test.reason {
				t.Fatalf("candidate = %+v, want UNRESOLVED/%s", candidate, test.reason)
			}
			gate, err := f.Service.loadSourceGate(context.Background(), f.Owner)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := f.Service.importHistoryMessages(context.Background(), connection, "access-1",
				gate, store.GmailSyncJob{ID: store.NewID("gsj")}, []string{messageID}, true); err != nil {
				t.Fatal(err)
			}
			if got := f.transactionCount(t); got != 0 {
				t.Fatalf("held QRIS variant imported %d transactions", got)
			}
			var skipped int
			if err := f.Store.DB.QueryRow(`SELECT COUNT(*) FROM import_skipped WHERE owner_id = ?
				AND reason_code = ?`, f.Owner, test.reason).Scan(&skipped); err != nil {
				t.Fatal(err)
			}
			if skipped != 1 {
				t.Fatalf("%s skip rows = %d, want 1", test.reason, skipped)
			}
		})
	}
}

func TestSourceGateImportsJagoOpeningSentenceOnce(t *testing.T) {
	f, connection := newActiveJagoFixture(t)
	selectJagoBank(t, f)
	setJagoSourceActive(t, f, store.MethodTransfer, true)
	const messageID = "synthetic-jago-opening-sentence"
	candidate := candidateForRaw(t, f,
		loadV03FixtureRaw(t, "jago-transfer-opening-sentence.eml"), messageID)
	if candidate.Status != "PARSED" {
		t.Fatalf("candidate = %+v", candidate)
	}
	jago := userBankID(t, f.Store, f.Owner, "bank_jago")
	if candidate.BankID != jago || candidate.MethodCode != store.MethodTransfer ||
		candidate.AmountMinor != 7_500_000 {
		t.Fatalf("bank/method/amount = %q/%q/%d", candidate.BankID, candidate.MethodCode,
			candidate.AmountMinor)
	}
	if candidate.Direction != "DEBIT" || candidate.ParserVersion != TemplateJago {
		t.Fatalf("direction/parser = %q/%q", candidate.Direction, candidate.ParserVersion)
	}
	if candidate.Attributes["sourceDomain"] != "jago.com.example" {
		t.Fatalf("sourceDomain = %#v", candidate.Attributes["sourceDomain"])
	}
	gate, err := f.Service.loadSourceGate(context.Background(), f.Owner)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Service.importHistoryMessages(context.Background(), connection, "access-1", gate,
		store.GmailSyncJob{ID: store.NewID("gsj")}, []string{messageID}, true); err != nil {
		t.Fatal(err)
	}
	if got := f.transactionCount(t); got != 1 {
		t.Fatalf("transactions = %d, want 1", got)
	}
	var bankID, methodCode string
	var amount, eventAtMS int64
	if err := f.Store.DB.QueryRow(`SELECT COALESCE(bank_id, ''), COALESCE(method_code, ''),
		amount_minor, event_at_ms FROM transactions WHERE owner_id = ?`, f.Owner).
		Scan(&bankID, &methodCode, &amount, &eventAtMS); err != nil {
		t.Fatal(err)
	}
	if bankID != jago || methodCode != store.MethodTransfer || amount != 7_500_000 {
		t.Fatalf("stored bank=%q method=%q amount=%d", bankID, methodCode, amount)
	}
	wantEventAt := time.Date(2026, 11, 30, 16, 47, 0, 0, jakarta).UnixMilli()
	if eventAtMS != wantEventAt {
		t.Fatalf("eventAt = %d, want WIB timestamp %d", eventAtMS, wantEventAt)
	}
}

func TestSourceGateImportsJagoThankYouOpeningOnce(t *testing.T) {
	f, connection := newActiveJagoFixture(t)
	selectJagoBank(t, f)
	setJagoSourceActive(t, f, store.MethodTransfer, true)
	const messageID = "synthetic-jago-thank-you-opening"
	candidate := candidateForRaw(t, f,
		loadV03FixtureRaw(t, "jago-transfer-thank-you-opening.eml"), messageID)
	if candidate.Status != "PARSED" {
		t.Fatalf("candidate = %+v", candidate)
	}
	jago := userBankID(t, f.Store, f.Owner, "bank_jago")
	if candidate.BankID != jago || candidate.MethodCode != store.MethodTransfer ||
		candidate.AmountMinor != 7_500_000 {
		t.Fatalf("bank/method/amount = %q/%q/%d", candidate.BankID, candidate.MethodCode,
			candidate.AmountMinor)
	}
	if candidate.Direction != "DEBIT" || candidate.ParserVersion != TemplateJago {
		t.Fatalf("direction/parser = %q/%q", candidate.Direction, candidate.ParserVersion)
	}
	gate, err := f.Service.loadSourceGate(context.Background(), f.Owner)
	if err != nil {
		t.Fatal(err)
	}
	for attempt := 0; attempt < 2; attempt++ {
		if _, err := f.Service.importHistoryMessages(context.Background(), connection, "access-1",
			gate, store.GmailSyncJob{ID: store.NewID("gsj")}, []string{messageID}, true); err != nil {
			t.Fatal(err)
		}
	}
	if got := f.transactionCount(t); got != 1 {
		t.Fatalf("same message replay transactions = %d, want 1", got)
	}
	var bankID, methodCode string
	var amount, eventAtMS int64
	if err := f.Store.DB.QueryRow(`SELECT COALESCE(bank_id, ''), COALESCE(method_code, ''),
		amount_minor, event_at_ms FROM transactions WHERE owner_id = ?`, f.Owner).
		Scan(&bankID, &methodCode, &amount, &eventAtMS); err != nil {
		t.Fatal(err)
	}
	if bankID != jago || methodCode != store.MethodTransfer || amount != 7_500_000 {
		t.Fatalf("stored bank=%q method=%q amount=%d", bankID, methodCode, amount)
	}
	wantEventAt := time.Date(2026, 11, 30, 16, 47, 0, 0, jakarta).UnixMilli()
	if eventAtMS != wantEventAt {
		t.Fatalf("eventAt = %d, want WIB timestamp %d", eventAtMS, wantEventAt)
	}
}

func TestSourceGateJagoThankYouOwnAccountImportsNothing(t *testing.T) {
	f, connection := newActiveJagoFixture(t)
	selectJagoBank(t, f)
	setJagoSourceActive(t, f, store.MethodTransfer, true)
	const messageID = "synthetic-jago-thank-you-own-account"
	candidate := candidateForRaw(t, f,
		loadV03FixtureRaw(t, "jago-transfer-thank-you-own-account.eml"), messageID)
	if candidate.Status != "UNRESOLVED" || candidate.Reason != ReasonOwnAccountTransfer {
		t.Fatalf("own-account candidate = %+v", candidate)
	}
	gate, err := f.Service.loadSourceGate(context.Background(), f.Owner)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Service.importHistoryMessages(context.Background(), connection, "access-1", gate,
		store.GmailSyncJob{ID: store.NewID("gsj")}, []string{messageID}, true); err != nil {
		t.Fatal(err)
	}
	if got := f.transactionCount(t); got != 0 {
		t.Fatalf("own-account transfer imported %d transactions", got)
	}
	var skipped int
	if err := f.Store.DB.QueryRow(`SELECT COUNT(*) FROM import_skipped WHERE owner_id = ?
		AND reason_code = ?`, f.Owner, ReasonOwnAccountTransfer).Scan(&skipped); err != nil {
		t.Fatal(err)
	}
	if skipped != 1 {
		t.Fatalf("own_account_transfer skip rows = %d, want 1", skipped)
	}
}

func TestSourceGateJagoThankYouFooterImportsNothing(t *testing.T) {
	f, connection := newActiveJagoFixture(t)
	selectJagoBank(t, f)
	setJagoSourceActive(t, f, store.MethodTransfer, true)
	const messageID = "synthetic-jago-thank-you-footer"
	candidate := candidateForRaw(t, f,
		loadV03FixtureRaw(t, "jago-transfer-thank-you-footer.eml"), messageID)
	if candidate.Status != "UNRESOLVED" || candidate.Reason != ReasonStatusUnproven {
		t.Fatalf("footer candidate = %+v", candidate)
	}
	gate, err := f.Service.loadSourceGate(context.Background(), f.Owner)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Service.importHistoryMessages(context.Background(), connection, "access-1", gate,
		store.GmailSyncJob{ID: store.NewID("gsj")}, []string{messageID}, true); err != nil {
		t.Fatal(err)
	}
	if got := f.transactionCount(t); got != 0 {
		t.Fatalf("footer completion imported %d transactions", got)
	}
	var skipped int
	if err := f.Store.DB.QueryRow(`SELECT COUNT(*) FROM import_skipped WHERE owner_id = ?
		AND reason_code = ?`, f.Owner, ReasonStatusUnproven).Scan(&skipped); err != nil {
		t.Fatal(err)
	}
	if skipped != 1 {
		t.Fatalf("status_unproven skip rows = %d, want 1", skipped)
	}
}

func TestSourceGateHeldJagoVariantsImportNothing(t *testing.T) {
	opening := "Thank you for trusting Jago! " + jagoTransferComplete + " and here are the details:"
	cases := []struct {
		name    string
		subject string
		body    string
		reason  string
	}{
		{
			name:    "virtual account",
			subject: "You have made a transfer",
			body: opening + "\nFrom\nKantong Contoh\nTo\nVirtual Account 1234567890\n" +
				"Amount\nRp75.000\nTransaction Date\n30 November 2026 16:47 WIB",
			reason: ReasonVANotEligible,
		},
		{
			name:    "failed",
			subject: "Transfer Failed",
			body: "Transfer Failed\nFrom Kantong Contoh\nTo Penerima Contoh\n" +
				"Amount Rp75.000\nTransaction Date 30 November 2026 16:47 WIB",
			reason: ReasonFailedStatus,
		},
		{
			name:    "top up",
			subject: "You have made a top up",
			body: "Transaction Summary\nFrom Kantong Contoh\nTo Penerima Contoh\n" +
				"Amount Rp75.000\nTransaction Date 30 November 2026 16:47 WIB",
			reason: ReasonTopUpNotEligible,
		},
		{
			name:    "ambiguous amount",
			subject: "You have made a transfer",
			body: opening + "\nFrom\nKantong Contoh\nTo\nPenerima Contoh\n" +
				"Amount\nRp75.000\nAmount\nRp80.000\n" +
				"Transaction Date\n30 November 2026 16:47 WIB",
			reason: ReasonAmountAmbiguous,
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			f, connection := newActiveJagoFixture(t)
			selectJagoBank(t, f)
			setJagoSourceActive(t, f, store.MethodTransfer, true)
			messageID := "synthetic-jago-held-" + strings.ReplaceAll(test.name, " ", "-")
			raw := rawEmailFrom("Jago <fixture@jago.com.example>", test.subject, test.body)
			candidate := candidateForRaw(t, f, raw, messageID)
			if candidate.Status != "UNRESOLVED" || candidate.Reason != test.reason {
				t.Fatalf("candidate = %+v", candidate)
			}
			gate, err := f.Service.loadSourceGate(context.Background(), f.Owner)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := f.Service.importHistoryMessages(context.Background(), connection, "access-1",
				gate, store.GmailSyncJob{ID: store.NewID("gsj")}, []string{messageID}, true); err != nil {
				t.Fatal(err)
			}
			if got := f.transactionCount(t); got != 0 {
				t.Fatalf("held variant imported %d transactions", got)
			}
			var skipped int
			if err := f.Store.DB.QueryRow(`SELECT COUNT(*) FROM import_skipped WHERE owner_id = ?
				AND reason_code = ?`, f.Owner, test.reason).Scan(&skipped); err != nil {
				t.Fatal(err)
			}
			if skipped != 1 {
				t.Fatalf("%s skip rows = %d, want 1", test.reason, skipped)
			}
		})
	}
}

func TestSourceGateJagoOwnAccountImportsNothing(t *testing.T) {
	f, connection := newActiveJagoFixture(t)
	selectJagoBank(t, f)
	setJagoSourceActive(t, f, store.MethodTransfer, true)
	const messageID = "synthetic-jago-own-account"
	candidate := candidateForRaw(t, f,
		loadV03FixtureRaw(t, "jago-transfer-own-account.eml"), messageID)
	if candidate.Status != "UNRESOLVED" || candidate.Reason != ReasonOwnAccountTransfer {
		t.Fatalf("own-account candidate = %+v", candidate)
	}
	gate, err := f.Service.loadSourceGate(context.Background(), f.Owner)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Service.importHistoryMessages(context.Background(), connection, "access-1", gate,
		store.GmailSyncJob{ID: store.NewID("gsj")}, []string{messageID}, true); err != nil {
		t.Fatal(err)
	}
	if got := f.transactionCount(t); got != 0 {
		t.Fatalf("own-account transfer imported %d transactions", got)
	}
	var skipped int
	if err := f.Store.DB.QueryRow(`SELECT COUNT(*) FROM import_skipped WHERE owner_id = ?
		AND reason_code = ?`, f.Owner, ReasonOwnAccountTransfer).Scan(&skipped); err != nil {
		t.Fatal(err)
	}
	if skipped != 1 {
		t.Fatalf("own_account_transfer skip rows = %d, want 1", skipped)
	}
}

func TestSourceGateJagoCompletionFooterImportsNothing(t *testing.T) {
	f, connection := newActiveJagoFixture(t)
	selectJagoBank(t, f)
	setJagoSourceActive(t, f, store.MethodTransfer, true)
	const messageID = "synthetic-jago-completion-footer"
	candidate := candidateForRaw(t, f,
		loadV03FixtureRaw(t, "jago-transfer-completion-footer.eml"), messageID)
	if candidate.Status != "UNRESOLVED" || candidate.Reason != ReasonStatusUnproven {
		t.Fatalf("footer candidate = %+v", candidate)
	}
	gate, err := f.Service.loadSourceGate(context.Background(), f.Owner)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Service.importHistoryMessages(context.Background(), connection, "access-1", gate,
		store.GmailSyncJob{ID: store.NewID("gsj")}, []string{messageID}, true); err != nil {
		t.Fatal(err)
	}
	if got := f.transactionCount(t); got != 0 {
		t.Fatalf("footer completion imported %d transactions", got)
	}
	var skipped int
	if err := f.Store.DB.QueryRow(`SELECT COUNT(*) FROM import_skipped WHERE owner_id = ?
		AND reason_code = ?`, f.Owner, ReasonStatusUnproven).Scan(&skipped); err != nil {
		t.Fatal(err)
	}
	if skipped != 1 {
		t.Fatalf("status_unproven skip rows = %d, want 1", skipped)
	}
}

func TestSourceGateJagoTransferRequiresActiveMatchingSender(t *testing.T) {
	t.Run("inactive source", func(t *testing.T) {
		f, _ := newActiveJagoFixture(t)
		selectJagoBank(t, f)
		setJagoSourceActive(t, f, store.MethodTransfer, false)
		candidate := candidateForRaw(t, f,
			loadV03FixtureRaw(t, "jago-transfer-outgoing-candidate.eml"), "jago-inactive")
		if candidate.Status != "UNRESOLVED" || candidate.Reason != ReasonInactiveSource {
			t.Fatalf("inactive Jago transfer = %+v", candidate)
		}
	})
	t.Run("active source but bank not selected", func(t *testing.T) {
		f, _ := newActiveJagoFixture(t)
		setJagoSourceActive(t, f, store.MethodTransfer, true)
		candidate := candidateForRaw(t, f,
			loadV03FixtureRaw(t, "jago-transfer-outgoing-candidate.eml"), "jago-unselected")
		if candidate.Status != "UNRESOLVED" || candidate.Reason != ReasonBankNotSelected {
			t.Fatalf("unselected Jago transfer = %+v", candidate)
		}
	})
	t.Run("spoofed sender with matching body", func(t *testing.T) {
		f, _ := newActiveJagoFixture(t)
		selectJagoBank(t, f)
		setJagoSourceActive(t, f, store.MethodTransfer, true)
		raw := rawEmailFrom("Jago <fixture@jago.com.example.evil.example>",
			"You have made a transfer",
			jagoTransferComplete+"\nTo Penerima Contoh\nAmount Rp75.000\n"+
				"Transaction Date 30 November 2026 16:47 WIB")
		candidate := candidateForRaw(t, f, raw, "jago-spoofed")
		if candidate.Status != "UNRESOLVED" || candidate.Reason != ReasonUnverifiedSender {
			t.Fatalf("spoofed Jago transfer = %+v", candidate)
		}
	})
}

func TestJagoIncomingCreditNeverImports(t *testing.T) {
	f, connection := newActiveJagoFixture(t)
	selectJagoBank(t, f)
	setJagoSourceActive(t, f, store.MethodTransfer, true)
	raw := rawEmailFrom("Jago <fixture@jago.com.example>", "You have made a transfer",
		jagoTransferIncoming+"\nFrom Penerima Contoh\nTo Kantong Contoh\nAmount Rp75.000\n"+
			"Transaction Date 30 November 2026 16:47 WIB")
	candidate := candidateForRaw(t, f, raw, "synthetic-jago-incoming")
	if candidate.Status != "UNRESOLVED" || candidate.Reason != ReasonCreditNotEligible {
		t.Fatalf("incoming credit = %+v", candidate)
	}
	gate, err := f.Service.loadSourceGate(context.Background(), f.Owner)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Service.importHistoryMessages(context.Background(), connection, "access-1", gate,
		store.GmailSyncJob{ID: store.NewID("gsj")}, []string{"synthetic-jago-incoming"}, true); err != nil {
		t.Fatal(err)
	}
	if got := f.transactionCount(t); got != 0 {
		t.Fatalf("incoming credit imported %d transactions", got)
	}
}

func TestJagoTransferReplayUsesGmailMessageIdentity(t *testing.T) {
	f, connection := newActiveJagoFixture(t)
	selectJagoBank(t, f)
	setJagoSourceActive(t, f, store.MethodTransfer, true)
	raw := loadV03FixtureRaw(t, "jago-transfer-outgoing-candidate.eml")
	f.Provider.RawByID = map[string]RawMessage{
		"synthetic-jago-replay": {ID: "synthetic-jago-replay", Raw: raw},
		"synthetic-jago-copy":   {ID: "synthetic-jago-copy", Raw: raw},
	}
	gate, err := f.Service.loadSourceGate(context.Background(), f.Owner)
	if err != nil {
		t.Fatal(err)
	}
	importOne := func(id string) {
		t.Helper()
		if _, err := f.Service.importHistoryMessages(context.Background(), connection, "access-1",
			gate, store.GmailSyncJob{ID: store.NewID("gsj")}, []string{id}, true); err != nil {
			t.Fatal(err)
		}
	}

	importOne("synthetic-jago-replay")
	if got := f.transactionCount(t); got != 1 {
		t.Fatalf("first import transactions = %d, want 1", got)
	}
	// Without a printed reference, the opaque Gmail message identity is the replay key.
	importOne("synthetic-jago-replay")
	if got := f.transactionCount(t); got != 1 {
		t.Fatalf("same message replay transactions = %d, want 1", got)
	}
	// A resent copy with a new message identity looks like a new movement by design; this is the
	// documented limitation of a reference-less template.
	importOne("synthetic-jago-copy")
	if got := f.transactionCount(t); got != 2 {
		t.Fatalf("new message identity transactions = %d, want 2", got)
	}
	var sameMovement int
	if err := f.Store.DB.QueryRow(`SELECT COUNT(*) FROM transactions WHERE owner_id = ?
		AND amount_minor = 7500000 AND event_at_ms = ?`, f.Owner,
		time.Date(2026, 11, 30, 16, 47, 0, 0, jakarta).UnixMilli()).Scan(&sameMovement); err != nil {
		t.Fatal(err)
	}
	if sameMovement != 2 {
		t.Fatalf("identical amount/time rows = %d, want 2 for distinct message IDs", sameMovement)
	}
}

func TestJagoTransferFeeCountedOnceAtTotal(t *testing.T) {
	f, connection := newActiveJagoFixture(t)
	selectJagoBank(t, f)
	setJagoSourceActive(t, f, store.MethodTransfer, true)
	body := jagoTransferComplete + "\nFrom Kantong Contoh\nTo Penerima Contoh\n" +
		"Amount Rp100.000\nBiaya Transfer Rp2.500\nTotal Transaksi Rp102.500\n" +
		"Transaction Date 30 November 2026 16:47 WIB"
	raw := rawEmailFrom("Jago <fixture@jago.com.example>", "You have made a transfer", body)
	f.Provider.RawByID = map[string]RawMessage{
		"synthetic-jago-total": {ID: "synthetic-jago-total", Raw: raw},
	}
	gate, err := f.Service.loadSourceGate(context.Background(), f.Owner)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Service.importHistoryMessages(context.Background(), connection, "access-1", gate,
		store.GmailSyncJob{ID: store.NewID("gsj")}, []string{"synthetic-jago-total"}, true); err != nil {
		t.Fatal(err)
	}
	var count int
	var amount int64
	if err := f.Store.DB.QueryRow(`SELECT COUNT(*), COALESCE(MAX(amount_minor), 0)
		FROM transactions WHERE owner_id = ?`, f.Owner).Scan(&count, &amount); err != nil {
		t.Fatal(err)
	}
	if count != 1 || amount != 10_250_000 {
		t.Fatalf("transactions = %d, amount = %d; want one 10.250.000 row", count, amount)
	}
	var feeRows int
	if err := f.Store.DB.QueryRow(`SELECT COUNT(*) FROM transactions WHERE owner_id = ?
		AND amount_minor = 250000`, f.Owner).Scan(&feeRows); err != nil {
		t.Fatal(err)
	}
	if feeRows != 0 {
		t.Fatalf("fee was imported as a separate transaction")
	}
}

func TestActiveJagoTransferSourceStillHoldsGenericVariants(t *testing.T) {
	f, connection := newActiveJagoFixture(t)
	selectJagoBank(t, f)
	setJagoSourceActive(t, f, store.MethodTransfer, true)
	f.Provider.RawByID = map[string]RawMessage{
		"synthetic-jago-generic-transfer": {
			ID: "synthetic-jago-generic-transfer", Raw: loadV03FixtureRaw(t, "jago-transfer.eml")},
		"synthetic-jago-generic-payment": {
			ID: "synthetic-jago-generic-payment", Raw: loadV03FixtureRaw(t, "jago-payment.eml")},
	}
	gate, err := f.Service.loadSourceGate(context.Background(), f.Owner)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Service.importHistoryMessages(context.Background(), connection, "access-1", gate,
		store.GmailSyncJob{ID: store.NewID("gsj")}, []string{"synthetic-jago-generic-transfer", "synthetic-jago-generic-payment"}, true); err != nil {
		t.Fatal(err)
	}
	if got := f.transactionCount(t); got != 0 {
		t.Fatalf("active TRANSFER source imported %d generic Jago rows", got)
	}
	rows, err := f.Store.DB.Query(`SELECT reason_code FROM import_skipped WHERE owner_id = ?
		ORDER BY candidate_ordinal`, f.Owner)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	reasons := []string{}
	for rows.Next() {
		var reason string
		if err := rows.Scan(&reason); err != nil {
			t.Fatal(err)
		}
		reasons = append(reasons, reason)
	}
	if len(reasons) != 2 || reasons[0] != ReasonStatusUnproven ||
		reasons[1] != ReasonUnsupportedMethod {
		t.Fatalf("generic variant skip reasons = %v", reasons)
	}
}

// The inline layouts added for the 3 December 2026 audit must reach the database with the same
// bank/method/amount as their stacked counterparts, and a replay must stay one row.
func TestSourceGateImportsInlineVariantsOnce(t *testing.T) {
	cases := []struct {
		name     string
		fixture  string
		catalog  string
		domain   string
		method   string
		amount   int64
		merchant string
	}{
		{"mandiri bi fast inline", "mandiri-bi-fast-inline.eml", "bank_mandiri",
			"bankmandiri.co.id.example", store.MethodBIFast, 10_250_000,
			"Penerima Contoh Bank Contoh"},
		{"bri qris inline", "bri-qris-inline.eml", "bank_bri", "bri.co.id.example",
			store.MethodQRIS, 5_500_000, "Toko Contoh"},
		{"bri same-bank inline", "bri-transfer-sesama-inline.eml", "bank_bri",
			"bri.co.id.example", store.MethodTransfer, 9_000_000, "Penerima Contoh"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			f := newSyncFixture(t)
			f.connect(t, "100")
			if _, _, err := f.Store.AddUserBank(context.Background(), f.Owner,
				store.BankSelection{CatalogID: test.catalog}); err != nil {
				t.Fatal(err)
			}
			setFixtureDomains(t, f.Store, test.catalog, test.domain)
			messageID := "inline-" + strings.ReplaceAll(test.name, " ", "-")
			raw := loadV03FixtureRaw(t, test.fixture)
			candidate := candidateForRaw(t, f, raw, messageID)
			if candidate.Status != "PARSED" || candidate.MethodCode != test.method ||
				candidate.AmountMinor != test.amount ||
				candidate.MerchantLabel != test.merchant {
				t.Fatalf("candidate = %+v, want PARSED/%s/%d/%q", candidate, test.method,
					test.amount, test.merchant)
			}
			gate, err := f.Service.loadSourceGate(context.Background(), f.Owner)
			if err != nil {
				t.Fatal(err)
			}
			connection, err := f.Store.GetGmailConnection(context.Background(), f.Owner)
			if err != nil {
				t.Fatal(err)
			}
			for attempt := 0; attempt < 2; attempt++ {
				if _, err := f.Service.importHistoryMessages(context.Background(), connection,
					"access-1", gate, store.GmailSyncJob{ID: store.NewID("gsj")},
					[]string{messageID}, true); err != nil {
					t.Fatal(err)
				}
			}
			var count int
			var total int64
			if err := f.Store.DB.QueryRow(`SELECT COUNT(*), COALESCE(SUM(amount_minor), 0)
				FROM transactions WHERE owner_id = ?`, f.Owner).Scan(&count, &total); err != nil {
				t.Fatal(err)
			}
			if count != 1 || total != test.amount {
				t.Fatalf("replay rows/total = %d/%d, want 1/%d", count, total, test.amount)
			}
		})
	}
}

// A delta replay of an already imported message must increment only the duplicate counter; the
// ledger row and its amount stay unchanged.
func TestDeltaReplayKeepsCountersAndTotal(t *testing.T) {
	f := newSyncFixture(t)
	connection := f.connect(t, "100")
	if _, _, err := f.Store.AddUserBank(context.Background(), f.Owner,
		store.BankSelection{CatalogID: "bank_bri"}); err != nil {
		t.Fatal(err)
	}
	setFixtureDomains(t, f.Store, "bank_bri", "bri.co.id.example")
	raw := loadV03FixtureRaw(t, "bri-qris.eml")
	f.Provider.RawByID = map[string]RawMessage{
		"bri-delta-replay": {ID: "bri-delta-replay", Raw: raw},
	}
	f.Provider.HistoryPages = []HistoryPage{
		{MessageIDs: []string{"bri-delta-replay"}, LatestHistoryID: "950"},
		{MessageIDs: []string{"bri-delta-replay"}, LatestHistoryID: "951"},
	}
	deltaCounts := func() (seen, imported, duplicates int) {
		t.Helper()
		if err := f.Store.DB.QueryRow(`SELECT seen_count, imported_count, duplicate_count
			FROM gmail_sync_jobs WHERE owner_id = ? AND kind = 'DELTA'
			ORDER BY rowid DESC LIMIT 1`, f.Owner).Scan(&seen, &imported, &duplicates); err != nil {
			t.Fatal(err)
		}
		return seen, imported, duplicates
	}

	if err := f.Service.runDelta(context.Background(), connection, "access-1"); err != nil {
		t.Fatal(err)
	}
	if seen, imported, duplicates := deltaCounts(); seen != 1 || imported != 1 || duplicates != 0 {
		t.Fatalf("first delta counts = seen %d imported %d duplicates %d", seen, imported,
			duplicates)
	}
	connection, err := f.Store.GetGmailConnection(context.Background(), f.Owner)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Service.runDelta(context.Background(), connection, "access-1"); err != nil {
		t.Fatal(err)
	}
	if seen, imported, duplicates := deltaCounts(); seen != 1 || imported != 0 || duplicates != 1 {
		t.Fatalf("replay delta counts = seen %d imported %d duplicates %d", seen, imported,
			duplicates)
	}
	var count int
	var total int64
	if err := f.Store.DB.QueryRow(`SELECT COUNT(*), COALESCE(SUM(amount_minor), 0)
		FROM transactions WHERE owner_id = ?`, f.Owner).Scan(&count, &total); err != nil {
		t.Fatal(err)
	}
	if count != 1 || total != 5_500_000 {
		t.Fatalf("replay ledger = %d rows / %d total, want 1/5500000", count, total)
	}
}

// Coverage is reported per selected bank, not per owner/month. One backfill scan that imports a
// Mandiri row and a BRI row must leave both bank summaries COMPLETE with their own counts.
func TestBackfillTracksCoverageForEachSelectedBank(t *testing.T) {
	f := newSyncFixture(t)
	f.connect(t, "100")
	if _, _, err := f.Store.AddUserBank(context.Background(), f.Owner,
		store.BankSelection{CatalogID: "bank_bri"}); err != nil {
		t.Fatal(err)
	}
	setFixtureDomains(t, f.Store, "bank_mandiri", "bankmandiri.co.id.example")
	setFixtureDomains(t, f.Store, "bank_bri", "bri.co.id.example")
	f.Provider.Pages = []MessageList{{Messages: []MessageRef{
		{ID: "coverage-mandiri"}, {ID: "coverage-bri"},
	}}}
	f.Provider.RawByID = map[string]RawMessage{
		"coverage-mandiri": {ID: "coverage-mandiri",
			Raw: loadV03FixtureRaw(t, "mandiri-qris.eml")},
		"coverage-bri": {ID: "coverage-bri", Raw: loadV03FixtureRaw(t, "bri-qris.eml")},
	}
	if _, err := f.Service.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := f.transactionCount(t); got != 2 {
		t.Fatalf("transactions = %d, want 2", got)
	}
	for _, catalog := range []string{"bank_mandiri", "bank_bri"} {
		bankID := userBankID(t, f.Store, f.Owner, catalog)
		summary, err := f.Store.ComputeSummaryForBank(context.Background(), f.Owner, "2026-11",
			bankID, f.Now)
		if err != nil {
			t.Fatal(err)
		}
		if summary.Coverage != "COMPLETE" || summary.TransactionCount != 1 {
			t.Fatalf("%s coverage = %s count=%d, want COMPLETE/1", catalog, summary.Coverage,
				summary.TransactionCount)
		}
	}
}
