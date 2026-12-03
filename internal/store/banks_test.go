package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

func testBankDigest() PasswordDigest {
	return PasswordDigest{Salt: []byte("salt"), Hash: []byte("hash"),
		KDF: "scrypt:N=32768,r=8,p=1"}
}

func newOnboardingAccount(t *testing.T, s *Store, ctx context.Context, email string) Account {
	t.Helper()
	account, err := s.CreateAccount(ctx, email, "Onboarding", testBankDigest(), time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.ExecContext(ctx, `UPDATE users SET registration_completed_at = NULL
		WHERE owner_id = ?`, account.OwnerID); err != nil {
		t.Fatal(err)
	}
	account.RegistrationCompletedAt = nil
	return account
}

func newOnboardingSession(t *testing.T, s *Store, ctx context.Context, ownerID string) string {
	t.Helper()
	sessionID, err := s.CreateAuthSession(ctx, ownerID, "fam_test", "onboarding",
		time.Now().UTC(), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return sessionID
}

func TestBankCatalogSearchCaseInsensitiveAndImportSupport(t *testing.T) {
	s, ctx := newSSOStore(t)
	items, _, err := s.ListBankCatalog(ctx, "LIVIN", 10, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].ID != "bank_mandiri" {
		t.Fatalf("LIVIN search = %#v", items)
	}
	support := items[0].ImportSupport
	if !support.Manual || !support.QRIS || !support.BIFast || support.Transfer {
		t.Fatalf("mandiri support = %#v", support)
	}

	items, _, err = s.ListBankCatalog(ctx, "brimo", 10, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].ID != "bank_bri" {
		t.Fatalf("brimo search = %#v", items)
	}
	if !items[0].ImportSupport.QRIS || !items[0].ImportSupport.Transfer ||
		!items[0].ImportSupport.BIFast {
		t.Fatalf("BRI support = %#v", items[0].ImportSupport)
	}

	items, _, err = s.ListBankCatalog(ctx, "JAGO", 10, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].ID != "bank_jago" {
		t.Fatalf("jago search = %#v", items)
	}
	if !items[0].ImportSupport.Manual || items[0].ImportSupport.QRIS ||
		!items[0].ImportSupport.Transfer || items[0].ImportSupport.BIFast {
		t.Fatalf("jago support must be manual + TRANSFER only (QRIS still unproven): %#v",
			items[0].ImportSupport)
	}

	// Inactive catalog rows never reach the picker, even when the alias matches.
	if _, err := s.DB.ExecContext(ctx, `UPDATE bank_catalog SET active = 0 WHERE id = 'bank_btpn'`); err != nil {
		t.Fatal(err)
	}
	items, _, err = s.ListBankCatalog(ctx, "jenius", 10, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 0 {
		t.Fatalf("inactive bank reached the catalog: %#v", items)
	}

	// stable code search is case-insensitive too.
	items, _, err = s.ListBankCatalog(ctx, "mandiri", 10, "")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, item := range items {
		if item.StableCode == "MANDIRI" {
			found = true
		}
	}
	if !found {
		t.Fatalf("stable code search missed MANDIRI: %#v", items)
	}

	// Paging never repeats or drops an entry.
	first, next, err := s.ListBankCatalog(ctx, "", 5, "")
	if err != nil || len(first) != 5 || next == "" {
		t.Fatalf("first page len=%d next=%q err=%v", len(first), next, err)
	}
	second, _, err := s.ListBankCatalog(ctx, "", 5, next)
	if err != nil || len(second) != 5 {
		t.Fatalf("second page len=%d err=%v", len(second), err)
	}
	seen := map[string]bool{}
	for _, item := range append(first, second...) {
		if seen[item.ID] {
			t.Fatalf("duplicate catalog id %s across pages", item.ID)
		}
		seen[item.ID] = true
	}
	if _, _, err := s.ListBankCatalog(ctx, "", 5, "not-a-cursor"); !errors.Is(err, ErrInvalidCursor) {
		t.Fatalf("invalid cursor err = %v", err)
	}
}

func TestAddUserBankIsIdempotentAndOwnerScoped(t *testing.T) {
	s, ctx := newSSOStore(t)
	ownerA, err := s.CreateAccount(ctx, "owner-a@example.test", "A", testBankDigest(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	ownerB, err := s.CreateAccount(ctx, "owner-b@example.test", "B", testBankDigest(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	first, created, err := s.AddUserBank(ctx, ownerA.OwnerID,
		BankSelection{CatalogID: "bank_mandiri"})
	if err != nil || !created {
		t.Fatalf("add catalog created=%v err=%v", created, err)
	}
	second, created, err := s.AddUserBank(ctx, ownerA.OwnerID,
		BankSelection{CatalogID: "bank_mandiri"})
	if err != nil || created || second.BankID != first.BankID {
		t.Fatalf("retry = %#v created=%v err=%v, want same %s", second, created, err, first.BankID)
	}
	if first.DisplayName != "Bank Mandiri" || first.LabelSnapshot != "Bank Mandiri" ||
		first.StableCode != "MANDIRI" || first.ImportSupport.Transfer {
		t.Fatalf("catalog bank = %#v", first)
	}
	// The schema owns the catalog/custom XOR invariant even if a future write path bypasses Go.
	if _, err := s.DB.ExecContext(ctx, `UPDATE user_banks SET custom_name = 'both'
		WHERE owner_id = ? AND bank_id = ?`, ownerA.OwnerID, first.BankID); err == nil {
		t.Fatal("catalog bank accepted a custom name")
	}
	custom, created, err := s.AddUserBank(ctx, ownerA.OwnerID,
		BankSelection{CustomName: "  Koperasi Contoh  "})
	if err != nil || !created || custom.DisplayName != "Koperasi Contoh" ||
		custom.CatalogID != "" || custom.ImportSupport.QRIS || !custom.ImportSupport.Manual {
		t.Fatalf("custom bank = %#v created=%v err=%v", custom, created, err)
	}
	if _, _, err := s.AddUserBank(ctx, ownerA.OwnerID, BankSelection{}); !errors.Is(err,
		ErrInvalidBankSelection) {
		t.Fatalf("empty selection err = %v", err)
	}
	if _, _, err := s.AddUserBank(ctx, ownerA.OwnerID,
		BankSelection{CatalogID: "bank_mandiri", CustomName: "both"}); !errors.Is(err,
		ErrInvalidBankSelection) {
		t.Fatalf("both selection err = %v", err)
	}
	if _, _, err := s.AddUserBank(ctx, ownerA.OwnerID,
		BankSelection{CatalogID: "bank_does_not_exist"}); !errors.Is(err,
		ErrInvalidBankSelection) {
		t.Fatalf("unknown catalog err = %v", err)
	}
	if _, _, err := s.AddUserBank(ctx, ownerA.OwnerID,
		BankSelection{CustomName: strings.Repeat("x", 81)}); !errors.Is(err,
		ErrInvalidBankSelection) {
		t.Fatalf("long custom err = %v", err)
	}

	// Owner B may not read or mutate owner A's bank.
	if _, err := s.GetUserBank(ctx, ownerB.OwnerID, first.BankID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-owner get err = %v", err)
	}
	if _, err := s.UpdateUserBank(ctx, ownerB.OwnerID, first.BankID, nil, boolPtr(true)); !errors.Is(err,
		ErrNotFound) {
		t.Fatalf("cross-owner update err = %v", err)
	}
	banks, err := s.ListUserBanks(ctx, ownerA.OwnerID, false)
	if err != nil || len(banks) != 2 {
		t.Fatalf("owner A banks = %#v err=%v", banks, err)
	}
	banks, err = s.ListUserBanks(ctx, ownerB.OwnerID, true)
	if err != nil || len(banks) != 0 {
		t.Fatalf("owner B banks = %#v err=%v", banks, err)
	}
}

func boolPtr(value bool) *bool { return &value }
func stringPtr(value string) *string {
	return &value
}

func TestUpdateUserBankRenamesCustomAndGuardsLastActive(t *testing.T) {
	s, ctx := newSSOStore(t)
	account, err := s.CreateAccount(ctx, "archive@example.test", "A", testBankDigest(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	mandiri, _, err := s.AddUserBank(ctx, account.OwnerID, BankSelection{CatalogID: "bank_mandiri"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateUserBank(ctx, account.OwnerID, mandiri.BankID, nil, boolPtr(true)); !errors.Is(err,
		ErrLastActiveBank) {
		t.Fatalf("last bank archive err = %v", err)
	}
	bca, _, err := s.AddUserBank(ctx, account.OwnerID, BankSelection{CatalogID: "bank_bca"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateUserBank(ctx, account.OwnerID, mandiri.BankID, nil, boolPtr(true)); err != nil {
		t.Fatalf("archive with two banks: %v", err)
	}
	banks, err := s.ListUserBanks(ctx, account.OwnerID, false)
	if err != nil || len(banks) != 1 || banks[0].BankID != bca.BankID {
		t.Fatalf("active banks = %#v err=%v", banks, err)
	}
	banks, err = s.ListUserBanks(ctx, account.OwnerID, true)
	if err != nil || len(banks) != 2 {
		t.Fatalf("all banks = %#v err=%v", banks, err)
	}
	custom, _, err := s.AddUserBank(ctx, account.OwnerID, BankSelection{CustomName: "Koperasi Lama"})
	if err != nil {
		t.Fatal(err)
	}
	renamed, err := s.UpdateUserBank(ctx, account.OwnerID, custom.BankID,
		stringPtr("Koperasi Baru"), nil)
	if err != nil || renamed.DisplayName != "Koperasi Baru" ||
		renamed.LabelSnapshot != "Koperasi Baru" {
		t.Fatalf("rename = %#v err=%v", renamed, err)
	}
	if _, err := s.UpdateUserBank(ctx, account.OwnerID, bca.BankID,
		stringPtr("not allowed"), nil); !errors.Is(err, ErrInvalidBankSelection) {
		t.Fatalf("catalog rename err = %v", err)
	}
	// Re-adding an archived catalog bank reuses the bank id and unarchives it.
	restored, created, err := s.AddUserBank(ctx, account.OwnerID,
		BankSelection{CatalogID: "bank_mandiri"})
	if err != nil || created || restored.BankID != mandiri.BankID || !restored.IsActive() {
		t.Fatalf("restore = %#v created=%v err=%v", restored, created, err)
	}
}

func TestPendingDeletionBlocksBankWrites(t *testing.T) {
	s, ctx := newSSOStore(t)
	account := newOnboardingAccount(t, s, ctx, "deleting-bank@example.test")
	sessionID := newOnboardingSession(t, s, ctx, account.OwnerID)
	now := time.Now().UTC()
	if _, err := s.DB.ExecContext(ctx, `INSERT INTO deletion_requests
		(id, owner_id, state, sla_days, requested_at, created_at)
		VALUES ('del-bank-1', ?, 'PENDING', 30, ?, ?)`,
		account.OwnerID, nowString(now), nowString(now)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.AddUserBank(ctx, account.OwnerID,
		BankSelection{CatalogID: "bank_mandiri"}); !errors.Is(err, ErrDeletionInProgress) {
		t.Fatalf("add during deletion err = %v", err)
	}
	if _, err := s.CompleteOnboarding(ctx, account.OwnerID, sessionID, []BankSelection{
		{CatalogID: "bank_mandiri"},
	}, now); !errors.Is(err, ErrDeletionInProgress) {
		t.Fatalf("complete during deletion err = %v", err)
	}
	// Seed a bank directly so the update guard can be reached without AddUserBank.
	if _, err := s.DB.ExecContext(ctx, `INSERT INTO user_banks
		(owner_id, bank_id, catalog_id, label_snapshot, selected_at, updated_at)
		VALUES (?, 'ub_del_1', 'bank_mandiri', 'Bank Mandiri', ?, ?)`,
		account.OwnerID, nowString(now), nowString(now)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateUserBank(ctx, account.OwnerID, "ub_del_1", nil, boolPtr(true)); !errors.Is(err,
		ErrDeletionInProgress) {
		t.Fatalf("update during deletion err = %v", err)
	}
}

func TestCompleteOnboardingIsAtomicAndIdempotent(t *testing.T) {
	s, ctx := newSSOStore(t)
	account := newOnboardingAccount(t, s, ctx, "onboarding@example.test")
	sessionID := newOnboardingSession(t, s, ctx, account.OwnerID)
	now := time.Now().UTC().Truncate(time.Second)

	if _, err := s.CompleteOnboarding(ctx, account.OwnerID, sessionID, nil, now); !errors.Is(err,
		ErrOnboardingBankRequired) {
		t.Fatalf("zero banks err = %v", err)
	}
	// The second selection is invalid, so the first one must not be written either.
	if _, err := s.CompleteOnboarding(ctx, account.OwnerID, sessionID, []BankSelection{
		{CatalogID: "bank_mandiri"}, {CatalogID: "bank_unknown"},
	}, now); !errors.Is(err, ErrInvalidBankSelection) {
		t.Fatalf("invalid second selection err = %v", err)
	}
	banks, err := s.ListUserBanks(ctx, account.OwnerID, true)
	if err != nil || len(banks) != 0 {
		t.Fatalf("partial banks after failure = %#v err=%v", banks, err)
	}
	completed, _, err := s.RegistrationCompleted(ctx, account.OwnerID)
	if err != nil || completed {
		t.Fatalf("registration completed after failure = %v err=%v", completed, err)
	}
	scope, err := s.SessionScope(ctx, account.OwnerID, sessionID)
	if err != nil || scope != "onboarding" {
		t.Fatalf("session scope after failure = %q err=%v", scope, err)
	}

	result, err := s.CompleteOnboarding(ctx, account.OwnerID, sessionID, []BankSelection{
		{CatalogID: "bank_mandiri"}, {CustomName: "Koperasi Contoh"},
	}, now)
	if err != nil || len(result.Banks) != 2 || !result.CompletedAt.Equal(now) {
		t.Fatalf("complete = %#v err=%v", result, err)
	}
	scope, err = s.SessionScope(ctx, account.OwnerID, sessionID)
	if err != nil || scope != "full" {
		t.Fatalf("session scope after complete = %q err=%v", scope, err)
	}

	// Replay returns the same timestamp and never duplicates the bank rows.
	replay, err := s.CompleteOnboarding(ctx, account.OwnerID, sessionID, []BankSelection{
		{CatalogID: "bank_mandiri"},
	}, now.Add(time.Hour))
	if err != nil || len(replay.Banks) != 2 || !replay.CompletedAt.Equal(now) {
		t.Fatalf("replay = %#v err=%v", replay, err)
	}
	var count int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM user_banks WHERE owner_id = ?`,
		account.OwnerID).Scan(&count); err != nil || count != 2 {
		t.Fatalf("bank rows = %d err=%v, want 2", count, err)
	}
	emptyReplay, err := s.CompleteOnboarding(ctx, account.OwnerID, sessionID, nil, now.Add(2*time.Hour))
	if err != nil || len(emptyReplay.Banks) != 2 || !emptyReplay.CompletedAt.Equal(now) {
		t.Fatalf("empty replay = %#v err=%v", emptyReplay, err)
	}
}

func TestCompleteOnboardingRollsBackWhenSessionIsMissing(t *testing.T) {
	s, ctx := newSSOStore(t)
	account := newOnboardingAccount(t, s, ctx, "rollback-onboarding@example.test")
	now := time.Now().UTC().Truncate(time.Second)
	if _, err := s.CompleteOnboarding(ctx, account.OwnerID, "sess_missing",
		[]BankSelection{{CatalogID: "bank_mandiri"}}, now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing session err = %v", err)
	}
	banks, err := s.ListUserBanks(ctx, account.OwnerID, true)
	if err != nil || len(banks) != 0 {
		t.Fatalf("banks after rollback = %#v err=%v", banks, err)
	}
	completed, _, err := s.RegistrationCompleted(ctx, account.OwnerID)
	if err != nil || completed {
		t.Fatalf("registration after rollback = %v err=%v", completed, err)
	}
}

func TestCompleteOnboardingConcurrentRequestsConverge(t *testing.T) {
	s, ctx := newSSOStore(t)
	account := newOnboardingAccount(t, s, ctx, "race-onboarding@example.test")
	sessionID := newOnboardingSession(t, s, ctx, account.OwnerID)
	now := time.Now().UTC().Truncate(time.Second)

	var wg sync.WaitGroup
	results := make([]OnboardingResult, 2)
	errs := make([]error, 2)
	for index := 0; index < 2; index++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			results[index], errs[index] = s.CompleteOnboarding(ctx, account.OwnerID, sessionID,
				[]BankSelection{{CatalogID: "bank_mandiri"}}, now)
		}(index)
	}
	wg.Wait()
	for index, err := range errs {
		if err != nil {
			t.Fatalf("completion %d err = %v", index, err)
		}
		if len(results[index].Banks) != 1 || !results[index].CompletedAt.Equal(now) {
			t.Fatalf("completion %d = %#v", index, results[index])
		}
	}
	var count int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM user_banks WHERE owner_id = ?`,
		account.OwnerID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("bank rows=%d, want 1", count)
	}
}

func TestBankWritesBlockedDuringDeletion(t *testing.T) {
	s, ctx := newSSOStore(t)
	account, err := s.CreateAccount(ctx, "deletion-bank@example.test", "D", testBankDigest(),
		time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	bank, _, err := s.AddUserBank(ctx, account.OwnerID, BankSelection{CatalogID: "bank_mandiri"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateOrGetDeletion(ctx, account.OwnerID, "receipt-hash", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.AddUserBank(ctx, account.OwnerID,
		BankSelection{CatalogID: "bank_bca"}); !errors.Is(err, ErrDeletionInProgress) {
		t.Fatalf("add during deletion err = %v", err)
	}
	if _, err := s.UpdateUserBank(ctx, account.OwnerID, bank.BankID, stringPtr("Baru"), nil); !errors.Is(err,
		ErrDeletionInProgress) {
		t.Fatalf("update during deletion err = %v", err)
	}
}

func TestTransactionBankTriggersFailClosed(t *testing.T) {
	s, ctx := newSSOStore(t)
	ownerA, err := s.CreateAccount(ctx, "trigger-a@example.test", "A", testBankDigest(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	ownerB, err := s.CreateAccount(ctx, "trigger-b@example.test", "B", testBankDigest(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	bankA, _, err := s.AddUserBank(ctx, ownerA.OwnerID, BankSelection{CatalogID: "bank_mandiri"})
	if err != nil {
		t.Fatal(err)
	}
	bankB, _, err := s.AddUserBank(ctx, ownerB.OwnerID, BankSelection{CatalogID: "bank_bca"})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := insertEmailTransaction(ctx, s, ownerB.OwnerID, bankA.BankID, "tx_cross_owner",
		now); err == nil || !strings.Contains(err.Error(), "transaction_bank_owner_mismatch") {
		t.Fatalf("cross-owner bank insert err = %v", err)
	}
	if err := insertManualTransaction(ctx, s, ownerB.OwnerID, "", "tx_manual_no_bank",
		now); err == nil || !strings.Contains(err.Error(), "manual_bank_required") {
		t.Fatalf("manual without bank err = %v", err)
	}
	if err := insertEmailTransaction(ctx, s, ownerB.OwnerID, bankB.BankID, "tx_owner_b",
		now); err != nil {
		t.Fatalf("valid email insert: %v", err)
	}
	if _, err := s.DB.ExecContext(ctx, `UPDATE transactions SET bank_id = ? WHERE owner_id = ?
		AND id = ?`, bankA.BankID, ownerB.OwnerID, "tx_owner_b"); err == nil ||
		!strings.Contains(err.Error(), "transaction_bank_owner_mismatch") {
		t.Fatalf("cross-owner bank update err = %v", err)
	}
	// Relabelling an EMAIL row as MANUAL without a bank is rejected too (migration 029).
	if _, err := s.DB.ExecContext(ctx, `UPDATE transactions SET source = 'MANUAL', bank_id = NULL
		WHERE owner_id = ? AND id = ?`, ownerB.OwnerID, "tx_owner_b"); err == nil ||
		!strings.Contains(err.Error(), "manual_bank_required") {
		t.Fatalf("manual update without bank err = %v", err)
	}
	if err := insertEmailTransactionWithMethod(ctx, s, ownerB.OwnerID, bankB.BankID,
		"tx_bad_method", now, "CASH"); err == nil ||
		!strings.Contains(err.Error(), "invalid_method_code") {
		t.Fatalf("invalid method err = %v", err)
	}
	if err := ValidateTransactionMethodCode("QRIS"); err != nil {
		t.Fatal(err)
	}
	if err := ValidateTransactionMethodCode("CASH"); !errors.Is(err, ErrInvalidMethodCode) {
		t.Fatalf("Go method guard err = %v", err)
	}
	if err := ValidateTransactionMethodCode(""); err != nil {
		t.Fatalf("legacy empty method err = %v", err)
	}
}

func insertEmailTransaction(ctx context.Context, s *Store, ownerID, bankID, id string,
	now time.Time) error {
	return insertEmailTransactionWithMethod(ctx, s, ownerID, bankID, id, now, "")
}

func insertEmailTransactionWithMethod(ctx context.Context, s *Store, ownerID, bankID, id string,
	now time.Time, method string) error {
	fingerprint := sha256.Sum256([]byte("fixture|" + ownerID + "|" + id))
	_, err := s.DB.ExecContext(ctx, `INSERT INTO transactions
		(id, owner_id, direction, source, amount_minor, currency, event_at_ms, month_id,
		 fingerprint, category_origin, sensitive_ciphertext, sensitive_iv, sensitive_tag,
		 key_version, bank_id, method_code, created_at, updated_at)
		VALUES (?, ?, 'DEBIT', 'EMAIL', 1000, 'IDR', ?, ?, ?, 'IMPORTED', x'01', x'02', x'03',
		        1, ?, ?, ?, ?)`,
		id, ownerID, now.UnixMilli(), monthIDFor(now), hex.EncodeToString(fingerprint[:])[:32],
		nullableString(bankID), nullableString(method), nowString(now), nowString(now))
	return err
}

func insertManualTransaction(ctx context.Context, s *Store, ownerID, bankID, id string,
	now time.Time) error {
	fingerprint := sha256.Sum256([]byte("manual|" + ownerID + "|" + id))
	_, err := s.DB.ExecContext(ctx, `INSERT INTO transactions
		(id, owner_id, direction, source, amount_minor, currency, event_at_ms, month_id,
		 fingerprint, category_origin, sensitive_ciphertext, sensitive_iv, sensitive_tag,
		 key_version, bank_id, created_at, updated_at)
		VALUES (?, ?, 'DEBIT', 'MANUAL', 1000, 'IDR', ?, ?, ?, 'USER', x'01', x'02', x'03',
		        1, ?, ?, ?)`,
		id, ownerID, now.UnixMilli(), monthIDFor(now), hex.EncodeToString(fingerprint[:])[:32],
		nullableString(bankID), nowString(now), nowString(now))
	return err
}

func TestCountLegacyAccountsWithoutBanks(t *testing.T) {
	s, ctx := newSSOStore(t)
	if count, err := s.CountLegacyAccountsWithoutBanks(ctx); err != nil || count != 0 {
		t.Fatalf("empty count = %d err=%v", count, err)
	}
	ownerA, err := s.CreateAccount(ctx, "legacy-a@example.test", "A", testBankDigest(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateAccount(ctx, "legacy-b@example.test", "B", testBankDigest(), time.Now()); err != nil {
		t.Fatal(err)
	}
	count, err := s.CountLegacyAccountsWithoutBanks(ctx)
	if err != nil || count != 2 {
		t.Fatalf("legacy count = %d err=%v, want 2", count, err)
	}
	if _, _, err := s.AddUserBank(ctx, ownerA.OwnerID, BankSelection{CatalogID: "bank_bri"}); err != nil {
		t.Fatal(err)
	}
	count, err = s.CountLegacyAccountsWithoutBanks(ctx)
	if err != nil || count != 1 {
		t.Fatalf("after selection count = %d err=%v, want 1", count, err)
	}
}

func TestOnboardingStatusReportsRequired(t *testing.T) {
	s, ctx := newSSOStore(t)
	account := newOnboardingAccount(t, s, ctx, "status@example.test")
	status, err := s.OnboardingStatus(ctx, account.OwnerID)
	if err != nil || !status.RegistrationRequired || status.CompletedAt != nil || len(status.Banks) != 0 {
		t.Fatalf("initial status = %#v err=%v", status, err)
	}
	sessionID := newOnboardingSession(t, s, ctx, account.OwnerID)
	if _, err := s.CompleteOnboarding(ctx, account.OwnerID, sessionID, []BankSelection{
		{CatalogID: "bank_bni"},
	}, time.Now()); err != nil {
		t.Fatal(err)
	}
	status, err = s.OnboardingStatus(ctx, account.OwnerID)
	if err != nil || status.RegistrationRequired || status.CompletedAt == nil || len(status.Banks) != 1 {
		t.Fatalf("completed status = %#v err=%v", status, err)
	}
	if _, err := s.OnboardingStatus(ctx, "u_missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing owner status err = %v", err)
	}
}

// OI-33: a bank referenced by a transaction may be archived without rewriting history, a custom
// "Bank Lain" name stays editable, and the last active bank cannot be archived.
func TestOI33ArchiveKeepsReferencedHistoryAndCustomRename(t *testing.T) {
	s, ctx := newSSOStore(t)
	now := time.Now().UTC()
	account, err := s.CreateAccount(ctx, "oi33@example.test", "OI-33", testBankDigest(), now)
	if err != nil {
		t.Fatal(err)
	}
	custom, _, err := s.AddUserBank(ctx, account.OwnerID,
		BankSelection{CustomName: "Koperasi Lama"})
	if err != nil {
		t.Fatal(err)
	}
	mandiri, _, err := s.AddUserBank(ctx, account.OwnerID, BankSelection{CatalogID: "bank_mandiri"})
	if err != nil {
		t.Fatal(err)
	}
	tx, err := s.CreateTransaction(ctx, account.OwnerID, TransactionInput{
		Direction: "DEBIT", Source: "MANUAL", BankID: custom.BankID, AmountMinor: 4_500_000,
		EventAt: now, Description: "riwayat koperasi",
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	renamed, err := s.UpdateUserBank(ctx, account.OwnerID, custom.BankID,
		stringPtr("Koperasi Baru"), nil)
	if err != nil || renamed.DisplayName != "Koperasi Baru" {
		t.Fatalf("rename = %#v err=%v", renamed, err)
	}
	archived, err := s.UpdateUserBank(ctx, account.OwnerID, custom.BankID, nil, boolPtr(true))
	if err != nil || archived.ArchivedAt == nil {
		t.Fatalf("archive referenced bank = %#v err=%v", archived, err)
	}
	history, err := s.GetTransaction(ctx, account.OwnerID, tx.ID)
	if err != nil {
		t.Fatal(err)
	}
	if history.BankID != custom.BankID || history.AmountMinor != 4_500_000 {
		t.Fatalf("history rewritten: %#v", history)
	}
	summary, err := s.ComputeSummaryForBank(ctx, account.OwnerID, monthIDFor(now),
		custom.BankID, now)
	if err != nil || summary.TransactionCount != 1 || summary.GrossOutflowMinor != 4_500_000 {
		t.Fatalf("archived bank summary = %+v err=%v", summary, err)
	}
	// Mandiri is now the last active bank.
	if _, err := s.UpdateUserBank(ctx, account.OwnerID, mandiri.BankID, nil,
		boolPtr(true)); !errors.Is(err, ErrLastActiveBank) {
		t.Fatalf("last active bank archive err = %v", err)
	}
}
