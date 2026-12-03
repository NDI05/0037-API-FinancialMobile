package store

import (
	"testing"
	"time"
)

func TestNotificationDeliveriesDecryptTokenAndTrackRetryState(t *testing.T) {
	s, ctx := newSSOStore(t)
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	account, err := s.CreateAccount(ctx, "push@example.test", "Push", testBankDigest(), now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpsertNotificationPreferences(ctx, account.OwnerID, true, "notice-v1", now); err != nil {
		t.Fatal(err)
	}
	device, err := s.RegisterDevice(ctx, account.OwnerID, "install-1", "ANDROID", "push-token-1", now)
	if err != nil {
		t.Fatal(err)
	}
	bank, _, err := s.AddUserBank(ctx, account.OwnerID, BankSelection{CatalogID: "bank_mandiri"})
	if err != nil {
		t.Fatal(err)
	}
	tx, err := s.CreateTransaction(ctx, account.OwnerID, TransactionInput{
		Direction: "DEBIT", Source: "MANUAL", BankID: bank.BankID, AmountMinor: 2_500_000,
		EventAt: now, Description: "manual",
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.NotifyImported(ctx, account.OwnerID, []string{tx.ID}); err != nil {
		t.Fatal(err)
	}
	due, err := s.DueNotificationDeliveries(ctx, now, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(due) != 1 || due[0].PushToken != "push-token-1" || due[0].TxCount != 1 {
		t.Fatalf("due = %+v", due)
	}
	if err := s.MarkNotificationDeliverySent(ctx, account.OwnerID, due[0].EventID,
		device.ID, "projects/demo/messages/1", now); err != nil {
		t.Fatal(err)
	}
	var eventState string
	if err := s.DB.QueryRow(`SELECT state FROM notification_events WHERE owner_id = ? AND id = ?`,
		account.OwnerID, due[0].EventID).Scan(&eventState); err != nil {
		t.Fatal(err)
	}
	if eventState != "SENT" {
		t.Fatalf("event state = %s, want SENT", eventState)
	}
	if remaining, err := s.DueNotificationDeliveries(ctx, now, 10); err != nil || len(remaining) != 0 {
		t.Fatalf("sent delivery still due: %+v err=%v", remaining, err)
	}

	tx2, err := s.CreateTransaction(ctx, account.OwnerID, TransactionInput{
		Direction: "DEBIT", Source: "MANUAL", BankID: bank.BankID, AmountMinor: 3_500_000,
		EventAt: now.Add(time.Minute), Description: "manual 2",
	}, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.NotifyImported(ctx, account.OwnerID, []string{tx2.ID}); err != nil {
		t.Fatal(err)
	}
	due, err = s.DueNotificationDeliveries(ctx, now.Add(time.Minute), 10)
	if err != nil || len(due) != 1 {
		t.Fatalf("second due = %+v err=%v", due, err)
	}
	retryAt := now.Add(5 * time.Minute)
	if err := s.MarkNotificationDeliveryFailed(ctx, account.OwnerID, due[0].EventID,
		due[0].DeviceID, &retryAt, false, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if retry, err := s.DueNotificationDeliveries(ctx, now.Add(2*time.Minute), 10); err != nil ||
		len(retry) != 0 {
		t.Fatalf("retry delivered early: %+v err=%v", retry, err)
	}
	if retry, err := s.DueNotificationDeliveries(ctx, retryAt, 10); err != nil || len(retry) != 1 {
		t.Fatalf("retry not due at %s: %+v err=%v", retryAt, retry, err)
	}
	if err := s.MarkNotificationDeliveryFailed(ctx, account.OwnerID, due[0].EventID,
		due[0].DeviceID, nil, true, retryAt); err != nil {
		t.Fatal(err)
	}
	if err := s.DB.QueryRow(`SELECT state FROM notification_events WHERE owner_id = ? AND id = ?`,
		account.OwnerID, due[0].EventID).Scan(&eventState); err != nil {
		t.Fatal(err)
	}
	if eventState != "CANCELLED" {
		t.Fatalf("cancelled event state = %s", eventState)
	}
}
