package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/pam/recap/backend-go/internal/retention"
)

// dayListFixture pins the retention clock and creates one owner with a usable bank so list tests
// can insert rows through the same write path production uses.
type dayListFixture struct {
	s      *Store
	ctx    context.Context
	owner  string
	bankID string
}

func newDayListFixture(t *testing.T, now time.Time) dayListFixture {
	t.Helper()
	s, ctx := newSSOStore(t)
	s.Now = func() time.Time { return now }
	account, err := s.CreateAccount(ctx, "day-list@example.test", "Day", testBankDigest(), now)
	if err != nil {
		t.Fatal(err)
	}
	bank, _, err := s.AddUserBank(ctx, account.OwnerID, BankSelection{CatalogID: "bank_mandiri"})
	if err != nil {
		t.Fatal(err)
	}
	return dayListFixture{s: s, ctx: ctx, owner: account.OwnerID, bankID: bank.BankID}
}

func (f dayListFixture) insert(t *testing.T, eventAt time.Time, amount int64) string {
	t.Helper()
	row, err := f.s.CreateTransaction(f.ctx, f.owner, TransactionInput{
		Direction: "DEBIT", BankID: f.bankID, AmountMinor: amount, Currency: "IDR",
		EventAt: eventAt, Description: "day fixture",
	}, eventAt)
	if err != nil {
		t.Fatal(err)
	}
	return row.ID
}

func listDay(t *testing.T, f dayListFixture, day, cursor string, limit int) TransactionPage {
	t.Helper()
	page, err := f.s.ListTransactions(f.ctx, f.owner, "2026-11", day, "", "", "", "", "", limit, cursor)
	if err != nil {
		t.Fatalf("list day %q cursor %q: %v", day, cursor, err)
	}
	return page
}

// TestListTransactionsDayUsesWIBHalfOpenRange proves the day is a WIB calendar date: rows at
// 00:00 WIB are included, rows at 24:00 WIB (the next day) are not, and the month filter still
// applies around the day.
func TestListTransactionsDayUsesWIBHalfOpenRange(t *testing.T) {
	now := time.Date(2026, 11, 24, 6, 0, 0, 0, time.UTC) // 13:00 WIB
	f := newDayListFixture(t, now)
	events := []time.Time{
		time.Date(2026, 11, 12, 16, 59, 59, 0, time.UTC), // 12 Nov 23:59:59 WIB
		time.Date(2026, 11, 12, 17, 0, 0, 0, time.UTC),   // 13 Nov 00:00:00 WIB
		time.Date(2026, 11, 13, 4, 10, 0, 0, time.UTC),   // 13 Nov 11:10 WIB
		time.Date(2026, 11, 13, 16, 59, 59, 0, time.UTC), // 13 Nov 23:59:59 WIB
		time.Date(2026, 11, 13, 17, 0, 0, 0, time.UTC),   // 14 Nov 00:00 WIB
	}
	wantIDs := map[string]bool{}
	for i, eventAt := range events {
		id := f.insert(t, eventAt, int64(1_000+i))
		if i == 1 || i == 2 || i == 3 {
			wantIDs[id] = true
		}
	}

	page := listDay(t, f, "2026-11-13", "", 50)
	if len(page.Items) != 3 {
		t.Fatalf("day 13 returned %d rows, want 3", len(page.Items))
	}
	for _, item := range page.Items {
		if !wantIDs[item.ID] {
			t.Fatalf("day 13 included %s outside the WIB day", item.ID)
		}
	}
	nextDay := listDay(t, f, "2026-11-14", "", 50)
	if len(nextDay.Items) != 1 || nextDay.Items[0].EventAt.UTC() != time.Date(2026, 11, 13, 17, 0, 0, 0, time.UTC) {
		t.Fatalf("day 14 rows = %#v", nextDay.Items)
	}
	if all := listDay(t, f, "", "", 50); len(all.Items) != len(events) {
		t.Fatalf("unfiltered month returned %d rows, want %d", len(all.Items), len(events))
	}
}

func TestListTransactionsDayRejectsInvalidPeriods(t *testing.T) {
	now := time.Date(2026, 11, 24, 6, 0, 0, 0, time.UTC)
	f := newDayListFixture(t, now)
	cases := []struct {
		name  string
		month string
		day   string
		want  error
	}{
		{"malformed", "2026-11", "13-11-2026", nil},
		{"normalized-date", "2026-11", "2026-11-31", nil},
		{"outside-month", "2026-11", "2026-10-31", nil},
		{"future-day", "2026-11", "2026-11-25", nil},
		// The boundary month 2025-11 is partially retained (window start 2025-11-24), so the
		// month itself is valid while this day is entirely before the window.
		{"before-retention", "2025-11", "2025-11-01", retention.ErrOutsideRetention},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := f.s.ListTransactions(f.ctx, f.owner, tc.month, tc.day, "", "", "", "", "", 50, "")
			if err == nil {
				t.Fatalf("month=%s day=%s accepted", tc.month, tc.day)
			}
			if tc.want != nil && !errors.Is(err, tc.want) {
				t.Fatalf("error = %v, want %v", err, tc.want)
			}
		})
	}
}

// TestListTransactionsDayPaginationIsCompleteAndCursorScoped proves pagination over one day
// returns every row exactly once and that a cursor cannot be replayed against another day.
func TestListTransactionsDayPaginationIsCompleteAndCursorScoped(t *testing.T) {
	now := time.Date(2026, 11, 24, 6, 0, 0, 0, time.UTC)
	f := newDayListFixture(t, now)
	base := time.Date(2026, 11, 13, 1, 0, 0, 0, time.UTC)
	const rows = 7
	for i := 0; i < rows; i++ {
		f.insert(t, base.Add(time.Duration(i)*time.Minute), int64(2_000+i))
	}

	seen := map[string]bool{}
	cursor := ""
	pages := 0
	for {
		page := listDay(t, f, "2026-11-13", cursor, 3)
		pages++
		for _, item := range page.Items {
			if seen[item.ID] {
				t.Fatalf("row %s repeated across day pages", item.ID)
			}
			seen[item.ID] = true
		}
		if page.NextCursor == "" {
			break
		}
		cursor = page.NextCursor
		if pages > rows {
			t.Fatal("day pagination did not terminate")
		}
	}
	if len(seen) != rows {
		t.Fatalf("walked %d of %d day rows", len(seen), rows)
	}

	if _, err := f.s.ListTransactions(f.ctx, f.owner, "2026-11", "2026-11-14", "", "", "", "", "", 3, cursor); !errors.Is(err, ErrInvalidCursor) {
		t.Fatalf("cursor reused for another day: %v", err)
	}
	if _, err := f.s.ListTransactions(f.ctx, f.owner, "2026-11", "", "", "", "", "", "", 3, cursor); !errors.Is(err, ErrInvalidCursor) {
		t.Fatalf("cursor reused without day: %v", err)
	}
}
