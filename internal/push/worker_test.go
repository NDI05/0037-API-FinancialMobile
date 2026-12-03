package push

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/pam/recap/backend-go/internal/store"
)

type fakeDeliveryStore struct {
	due       []store.DueNotificationDelivery
	sent      []string
	failed    []failedCall
	claimed   map[string]bool
	sentCalls int
}

type failedCall struct {
	eventID   string
	deviceID  string
	retryAt   *time.Time
	permanent bool
}

func (f *fakeDeliveryStore) DueNotificationDeliveries(_ context.Context, _ time.Time,
	_ int) ([]store.DueNotificationDelivery, error) {
	return f.due, nil
}

func (f *fakeDeliveryStore) ClaimNotificationDelivery(_ context.Context, _ string, eventID,
	deviceID string, _ time.Time) (bool, error) {
	key := eventID + "/" + deviceID
	if f.claimed == nil {
		f.claimed = map[string]bool{}
	}
	if f.claimed[key] {
		return false, nil
	}
	f.claimed[key] = true
	return true, nil
}

func (f *fakeDeliveryStore) MarkNotificationDeliverySent(_ context.Context, _ string, eventID,
	deviceID, _ string, _ time.Time) error {
	f.sentCalls++
	f.sent = append(f.sent, eventID+"/"+deviceID)
	return nil
}

func (f *fakeDeliveryStore) MarkNotificationDeliveryFailed(_ context.Context, _ string, eventID,
	deviceID string, retryAt *time.Time, permanent bool, _ time.Time) error {
	f.failed = append(f.failed, failedCall{eventID: eventID, deviceID: deviceID, retryAt: retryAt,
		permanent: permanent})
	return nil
}

type fakeSender struct {
	notifications []Notification
	tokens        []string
	err           error
}

func (f *fakeSender) Send(_ context.Context, token string, notification Notification) (string, error) {
	f.tokens = append(f.tokens, token)
	f.notifications = append(f.notifications, notification)
	if f.err != nil {
		return "", f.err
	}
	return "projects/test/messages/1", nil
}

func TestDrainSendsCountOnlyNotification(t *testing.T) {
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	deliveries := &fakeDeliveryStore{due: []store.DueNotificationDelivery{{
		OwnerID: "owner-1", EventID: "ntf_1", DeviceID: "dev_1", TxCount: 3, PushToken: "token-1",
	}}}
	sender := &fakeSender{}
	worker := &Worker{Store: deliveries, Sender: sender, Now: func() time.Time { return now }}
	result, err := worker.Drain(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if result.Sent != 1 || deliveries.sentCalls != 1 {
		t.Fatalf("result = %+v, sent calls = %d", result, deliveries.sentCalls)
	}
	if len(sender.notifications) != 1 || sender.tokens[0] != "token-1" {
		t.Fatalf("sender = %+v tokens=%v", sender.notifications, sender.tokens)
	}
	notification := sender.notifications[0]
	if notification.Title != "3 transaksi baru tercatat" ||
		notification.Body != "Buka Finance Mobile untuk melihat transaksi" {
		t.Fatalf("notification = %+v", notification)
	}
	for _, forbidden := range []string{"Rp", "100.000", "Merchant", "@"} {
		if strings.Contains(notification.Title+notification.Body, forbidden) {
			t.Fatalf("notification leaks %q: %+v", forbidden, notification)
		}
	}
	if notification.Data["eventId"] != "ntf_1" || notification.Data["type"] != "DELTA" {
		t.Fatalf("data = %#v", notification.Data)
	}
}

func TestDrainSchedulesBoundedRetryForTransientFailure(t *testing.T) {
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	deliveries := &fakeDeliveryStore{due: []store.DueNotificationDelivery{{
		OwnerID: "owner-1", EventID: "ntf_1", DeviceID: "dev_1", TxCount: 1,
		PushToken: "token-1", Attempts: 1,
	}}}
	worker := &Worker{Store: deliveries, Sender: &fakeSender{err: errors.New("unavailable")},
		Now: func() time.Time { return now }, MaxAttempts: 5}
	result, err := worker.Drain(context.Background())
	if err == nil {
		t.Fatal("expected the send error")
	}
	if result.Retried != 1 || len(deliveries.failed) != 1 {
		t.Fatalf("result = %+v, failed = %+v", result, deliveries.failed)
	}
	call := deliveries.failed[0]
	if call.permanent || call.retryAt == nil || !call.retryAt.Equal(now.Add(2*time.Minute)) {
		t.Fatalf("retry = %+v", call)
	}
}

func TestDrainCancelsPermanentFailureAndExhaustedAttempts(t *testing.T) {
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	t.Run("permanent", func(t *testing.T) {
		deliveries := &fakeDeliveryStore{due: []store.DueNotificationDelivery{{
			OwnerID: "owner-1", EventID: "ntf_1", DeviceID: "dev_1", TxCount: 1,
			PushToken: "token-1",
		}}}
		worker := &Worker{Store: deliveries,
			Sender: &fakeSender{err: PermanentError{Err: errors.New("unregistered")}},
			Now:    func() time.Time { return now }}
		result, _ := worker.Drain(context.Background())
		if result.Cancelled != 1 || len(deliveries.failed) != 1 ||
			!deliveries.failed[0].permanent || deliveries.failed[0].retryAt != nil {
			t.Fatalf("result = %+v, failed = %+v", result, deliveries.failed)
		}
	})
	t.Run("exhausted", func(t *testing.T) {
		deliveries := &fakeDeliveryStore{due: []store.DueNotificationDelivery{{
			OwnerID: "owner-1", EventID: "ntf_1", DeviceID: "dev_1", TxCount: 1,
			PushToken: "token-1", Attempts: 4,
		}}}
		worker := &Worker{Store: deliveries, Sender: &fakeSender{err: errors.New("unavailable")},
			Now: func() time.Time { return now }, MaxAttempts: 5}
		result, _ := worker.Drain(context.Background())
		if result.Cancelled != 1 || len(deliveries.failed) != 1 ||
			!deliveries.failed[0].permanent {
			t.Fatalf("result = %+v, failed = %+v", result, deliveries.failed)
		}
	})
}

// Two workers can list the same due delivery. The atomic claim lets exactly one send; the loser
// skips the row instead of double-delivering the same event to the device.
func TestDrainSkipsDeliveryAlreadyClaimedByAnotherWorker(t *testing.T) {
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	deliveries := &fakeDeliveryStore{due: []store.DueNotificationDelivery{{
		OwnerID: "owner-1", EventID: "ntf_1", DeviceID: "dev_1", TxCount: 1, PushToken: "token-1",
	}}}
	sender := &fakeSender{}
	first := &Worker{Store: deliveries, Sender: sender, Now: func() time.Time { return now }}
	second := &Worker{Store: deliveries, Sender: sender, Now: func() time.Time { return now }}

	firstResult, err := first.Drain(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if firstResult.Sent != 1 || len(sender.notifications) != 1 {
		t.Fatalf("first drain = %+v sends=%d", firstResult, len(sender.notifications))
	}
	secondResult, err := second.Drain(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if secondResult.Sent != 0 || len(sender.notifications) != 1 {
		t.Fatalf("second drain = %+v sends=%d, want no duplicate", secondResult,
			len(sender.notifications))
	}
}

func TestNotificationForCountNeverCarriesFinancialDetail(t *testing.T) {
	if got := NotificationForCount(1); got.Title != "Transaksi baru tercatat" ||
		got.Body != "Buka Finance Mobile untuk melihat detail" {
		t.Fatalf("single = %+v", got)
	}
	if got := NotificationForCount(7); got.Title != "7 transaksi baru tercatat" ||
		got.Body != "Buka Finance Mobile untuk melihat transaksi" {
		t.Fatalf("multi = %+v", got)
	}
}
