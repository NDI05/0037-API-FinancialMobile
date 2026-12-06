package main

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pam/recap/backend-go/internal/config"
	"github.com/pam/recap/backend-go/internal/store"
)

func sweepTestEnv(t *testing.T) map[string]string {
	t.Helper()
	return map[string]string{
		"APP_ENV":      "development",
		"DATABASE_URL": "file:" + filepath.Join(t.TempDir(), "sweep-command.db"),
	}
}

func openSweepTestStore(t *testing.T, env map[string]string) *store.Store {
	t.Helper()
	cfg, err := config.Load(env)
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(context.Background(), cfg.Database)
	if err != nil {
		t.Fatal(err)
	}
	return store.New(db, cfg.DataKey, cfg.KeyVersion)
}

func seedSweepCommandOwner(t *testing.T, env map[string]string) string {
	t.Helper()
	data := openSweepTestStore(t, env)
	defer data.Close()
	now := time.Date(2026, 12, 6, 3, 0, 0, 0, time.UTC)
	account, err := data.CreateAccount(context.Background(), "cmd-sweep@example.test", "Uji",
		store.PasswordDigest{Salt: []byte("salt"), Hash: []byte("hash"), KDF: "test"}, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := data.CreateOrGetDeletion(context.Background(), account.OwnerID, "receipt-cmd",
		now); err != nil {
		t.Fatal(err)
	}
	return account.OwnerID
}

func TestRunSweepDryRunThenOnceIsAggregateAndIdempotent(t *testing.T) {
	env := sweepTestEnv(t)
	owner := seedSweepCommandOwner(t, env)

	var out bytes.Buffer
	if err := runSweep([]string{"--dry-run"}, env, &out); err != nil {
		t.Fatal(err)
	}
	var report sweepReport
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatalf("dry-run output %q: %v", out.String(), err)
	}
	if report.Mode != "dry-run" || report.PendingRequests != 1 || report.PendingOwners != 1 ||
		report.Completed != nil || report.RemainingRequests != 1 ||
		report.OldestRequestedAt == nil {
		t.Fatalf("dry-run report = %+v", report)
	}
	if strings.Contains(out.String(), owner) || strings.Contains(out.String(), "cmd-sweep") {
		t.Fatalf("dry-run output leaked identity: %s", out.String())
	}
	data := openSweepTestStore(t, env)
	t.Cleanup(func() { _ = data.Close() })
	var status, state string
	if err := data.DB.QueryRow(`SELECT status FROM users WHERE owner_id = ?`, owner).
		Scan(&status); err != nil {
		t.Fatal(err)
	}
	if err := data.DB.QueryRow(`SELECT state FROM deletion_requests WHERE owner_id = ?`, owner).
		Scan(&state); err != nil {
		t.Fatal(err)
	}
	if status != "ACTIVE" || state != "PENDING" {
		t.Fatalf("dry-run changed state: user=%s request=%s", status, state)
	}

	out.Reset()
	if err := runSweep([]string{"--once"}, env, &out); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatalf("once output %q: %v", out.String(), err)
	}
	if report.Mode != "once" || report.Completed == nil || *report.Completed != 1 ||
		report.RemainingRequests != 0 || report.RemainingOwners != 0 {
		t.Fatalf("once report = %+v", report)
	}
	if err := data.DB.QueryRow(`SELECT status FROM users WHERE owner_id = ?`, owner).
		Scan(&status); err != nil {
		t.Fatal(err)
	}
	if err := data.DB.QueryRow(`SELECT state FROM deletion_requests WHERE owner_id = ?`, owner).
		Scan(&state); err != nil {
		t.Fatal(err)
	}
	if status != "DELETED" || state != "COMPLETED" {
		t.Fatalf("after once: user=%s request=%s", status, state)
	}
	if err := data.Close(); err != nil {
		t.Fatal(err)
	}

	out.Reset()
	if err := runSweep([]string{"--once"}, env, &out); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if report.Completed == nil || *report.Completed != 0 || report.PendingRequests != 0 {
		t.Fatalf("replay report = %+v", report)
	}
}

func TestRunSweepRequiresExactlyOneMode(t *testing.T) {
	cases := [][]string{
		nil,
		{"--once", "--dry-run"},
		{"--unknown"},
		{"--once", "extra"},
	}
	for _, args := range cases {
		t.Run(strings.Join(args, "_"), func(t *testing.T) {
			var out bytes.Buffer
			if err := runSweep(args, map[string]string{"APP_ENV": "development"}, &out); err == nil {
				t.Fatalf("args %v accepted", args)
			}
		})
	}
}
