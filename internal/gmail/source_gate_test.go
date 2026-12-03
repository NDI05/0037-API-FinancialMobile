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
	t.Run("inactive BCA source", func(t *testing.T) {
		f := newSyncFixture(t)
		f.connect(t, "100")
		if _, _, err := f.Store.AddUserBank(context.Background(), f.Owner,
			store.BankSelection{CatalogID: "bank_bca"}); err != nil {
			t.Fatal(err)
		}
		// Jago TRANSFER is active after migration 031, so this test uses a synthetic inactive
		// catalog source that no activation change can turn on.
		if _, err := f.Store.DB.Exec(`INSERT INTO bank_import_sources
			(id, catalog_id, method_code, sender_domains, template_version, active, created_at,
			 updated_at)
			VALUES ('src_test_bca_inactive', 'bank_bca', 'TRANSFER', '["bca.co.id.example"]',
			        'gmail-bca-v1', 0, ?, ?)`,
			f.Now.Format(time.RFC3339Nano), f.Now.Format(time.RFC3339Nano)); err != nil {
			t.Fatal(err)
		}
		candidate := candidateForRaw(t, f, rawEmailFrom("BCA <no-reply@bca.co.id.example>",
			"Pembayaran Berhasil!", livinDebitBody), "bca-inactive")
		if candidate.Status != "UNRESOLVED" || candidate.Reason != ReasonInactiveSource {
			t.Fatalf("inactive BCA = %+v", candidate)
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
		{"only manual-only bank selected", func(t *testing.T, f *syncFixture) {
			if _, err := f.Store.DB.Exec(`DELETE FROM user_banks WHERE owner_id = ?`,
				f.Owner); err != nil {
				t.Fatal(err)
			}
			// BCA has no seeded import source, so it stays manual-only even after Jago TRANSFER
			// activation.
			if _, _, err := f.Store.AddUserBank(context.Background(), f.Owner,
				store.BankSelection{CatalogID: "bank_bca"}); err != nil {
				t.Fatal(err)
			}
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
		store.BankSelection{CatalogID: "bank_bca"}); err != nil {
		t.Fatal(err)
	}
	// BCA has no seeded source; this synthetic row stays inactive so the gate rejects the sender
	// before either backfill or delta can import it. Mandiri remains selected, keeping the gate
	// eligible and making the shared-gate assertion meaningful.
	if _, err := f.Store.DB.Exec(`INSERT INTO bank_import_sources
		(id, catalog_id, method_code, sender_domains, template_version, active, created_at,
		 updated_at)
		VALUES ('src_test_bca_inactive_gate', 'bank_bca', 'TRANSFER', '["bca.co.id.example"]',
		        'gmail-bca-v1', 0, ?, ?)`,
		f.Now.Format(time.RFC3339Nano), f.Now.Format(time.RFC3339Nano)); err != nil {
		t.Fatal(err)
	}
	bcaRaw := rawEmailFrom("BCA <no-reply@bca.co.id.example>", "Pembayaran Berhasil!",
		livinDebitBody)

	f.Provider.Pages = []MessageList{{Messages: []MessageRef{{ID: "bca-b"}}}}
	f.Provider.RawByID = map[string]RawMessage{"bca-b": {ID: "bca-b", Raw: bcaRaw}}
	if _, err := f.Service.importMonthPages(context.Background(), connection, "access-1",
		"2026-11", "", "gate", "", func(pageProgress) error { return nil }); err != nil {
		t.Fatal(err)
	}
	f.Provider.HistoryPages = []HistoryPage{{MessageIDs: []string{"bca-d"}, LatestHistoryID: "950"}}
	f.Provider.RawByID["bca-d"] = RawMessage{ID: "bca-d", Raw: bcaRaw}
	if err := f.Service.runDelta(context.Background(), connection, "access-1"); err != nil {
		t.Fatal(err)
	}
	if got := f.transactionCount(t); got != 0 {
		t.Fatalf("inactive BCA imported %d transactions", got)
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
	if err := f.Service.importHistoryMessages(context.Background(), connection, "access-1", gate,
		[]string{"recovery-1"}, false); err != nil {
		t.Fatal(err)
	}
	if len(notifier.calls) != 1 {
		t.Fatalf("recovery called the delta notifier: %v", notifier.calls)
	}
}
