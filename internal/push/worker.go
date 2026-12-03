package push

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/pam/recap/backend-go/internal/store"
)

// DeliveryStore is the durable side of the worker. The concrete implementation is store.Store.
type DeliveryStore interface {
	DueNotificationDeliveries(ctx context.Context, now time.Time,
		limit int) ([]store.DueNotificationDelivery, error)
	MarkNotificationDeliverySent(ctx context.Context, ownerID, eventID, deviceID,
		providerRef string, now time.Time) error
	MarkNotificationDeliveryFailed(ctx context.Context, ownerID, eventID, deviceID string,
		retryAt *time.Time, permanent bool, now time.Time) error
}

// Worker drains notification_deliveries with bounded retries. It never creates events and never
// reads transaction details: the message is derived only from the event's tx_count.
type Worker struct {
	Store       DeliveryStore
	Sender      Sender
	Log         *slog.Logger
	Interval    time.Duration
	MaxAttempts int
	Limit       int
	Now         func() time.Time
}

type DrainResult struct {
	Sent      int
	Retried   int
	Cancelled int
}

// Run drains immediately and then on the configured interval until the context is cancelled.
func (w *Worker) Run(ctx context.Context) {
	interval := w.Interval
	if interval <= 0 {
		interval = 30 * time.Second
	}
	w.drainLogged(ctx)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			w.drainLogged(ctx)
		}
	}
}

func (w *Worker) drainLogged(ctx context.Context) {
	result, err := w.Drain(ctx)
	if err != nil {
		w.logger().Warn("notification delivery drain failed", "error", err.Error())
		return
	}
	if result.Sent > 0 || result.Retried > 0 || result.Cancelled > 0 {
		w.logger().Info("notification delivery drain",
			"sent", result.Sent, "retried", result.Retried, "cancelled", result.Cancelled)
	}
}

// Drain processes one due batch. A single failed send does not stop the batch; the first error is
// returned after every due delivery has been attempted.
func (w *Worker) Drain(ctx context.Context) (DrainResult, error) {
	if w.Store == nil || w.Sender == nil {
		return DrainResult{}, errors.New("push worker is not configured")
	}
	limit := w.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	now := w.now()
	deliveries, err := w.Store.DueNotificationDeliveries(ctx, now, limit)
	if err != nil {
		return DrainResult{}, err
	}
	result := DrainResult{}
	var firstErr error
	for _, delivery := range deliveries {
		notification := NotificationForCount(delivery.TxCount)
		notification.Data = map[string]string{
			"type":    "DELTA",
			"eventId": delivery.EventID,
		}
		providerRef, sendErr := w.Sender.Send(ctx, delivery.PushToken, notification)
		if sendErr == nil {
			if err := w.Store.MarkNotificationDeliverySent(ctx, delivery.OwnerID, delivery.EventID,
				delivery.DeviceID, providerRef, now); err != nil && firstErr == nil {
				firstErr = err
			}
			result.Sent++
			continue
		}
		if firstErr == nil {
			firstErr = sendErr
		}
		permanent := IsPermanent(sendErr) || delivery.Attempts+1 >= w.maxAttempts()
		if permanent {
			if err := w.Store.MarkNotificationDeliveryFailed(ctx, delivery.OwnerID,
				delivery.EventID, delivery.DeviceID, nil, true, now); err != nil && firstErr == nil {
				firstErr = err
			}
			result.Cancelled++
			continue
		}
		retryAt := now.Add(retryBackoff(delivery.Attempts))
		if err := w.Store.MarkNotificationDeliveryFailed(ctx, delivery.OwnerID, delivery.EventID,
			delivery.DeviceID, &retryAt, false, now); err != nil && firstErr == nil {
			firstErr = err
		}
		result.Retried++
	}
	return result, firstErr
}

// NotificationForCount is the locked-screen contract: one row may say "new transaction", several
// rows may say only the count. It never receives a transaction, amount or merchant.
func NotificationForCount(txCount int) Notification {
	if txCount <= 1 {
		return Notification{Title: "Transaksi baru tercatat", Body: "Transaksi baru tercatat."}
	}
	return Notification{Title: "Transaksi baru tercatat",
		Body: fmt.Sprintf("%d transaksi baru tercatat.", txCount)}
}

func retryBackoff(attempts int) time.Duration {
	if attempts < 0 {
		attempts = 0
	}
	if attempts > 6 {
		attempts = 6
	}
	backoff := time.Minute << attempts
	if backoff > time.Hour {
		return time.Hour
	}
	return backoff
}

func (w *Worker) maxAttempts() int {
	if w.MaxAttempts <= 0 {
		return 5
	}
	return w.MaxAttempts
}

func (w *Worker) now() time.Time {
	if w.Now != nil {
		return w.Now()
	}
	return time.Now()
}

func (w *Worker) logger() *slog.Logger {
	if w.Log != nil {
		return w.Log
	}
	return slog.Default()
}
