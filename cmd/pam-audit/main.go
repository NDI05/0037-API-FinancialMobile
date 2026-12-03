// pam-audit runs read-only reconciliation reports against an isolated Finance Mobile SQLite
// snapshot. It never migrates, writes, or connects to a remote database.
package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pam/recap/backend-go/internal/audit"
	_ "modernc.org/sqlite"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	dbPath := flag.String("db", "", "path to an isolated SQLite snapshot (opened read-only)")
	report := flag.String("report", "oi25", "report to run: oi25")
	devKey := flag.Bool("dev-key", false,
		"use the public development data key (local snapshots only)")
	flag.Parse()
	if strings.TrimSpace(*dbPath) == "" {
		return errors.New("usage: pam-audit -db <isolated-sqlite-snapshot> [-report oi25]")
	}
	if *report != "oi25" {
		return fmt.Errorf("unknown report %q (supported: oi25)", *report)
	}
	key, err := dataKey(*devKey)
	if err != nil {
		return err
	}
	absolute, err := filepath.Abs(*dbPath)
	if err != nil {
		return err
	}
	if _, err := os.Stat(absolute); err != nil {
		return fmt.Errorf("snapshot: %w", err)
	}
	db, err := openReadOnly(absolute)
	if err != nil {
		return err
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	result, err := audit.RunOI25(ctx, db, key)
	if err != nil {
		return err
	}
	encoded, err := result.Marshal()
	if err != nil {
		return err
	}
	fmt.Println(string(encoded))
	return nil
}

func dataKey(dev bool) ([]byte, error) {
	raw := strings.TrimSpace(os.Getenv("DATA_ENCRYPTION_KEY"))
	if raw != "" {
		decoded, err := base64.StdEncoding.DecodeString(raw)
		if err != nil || len(decoded) != 32 {
			return nil, errors.New("DATA_ENCRYPTION_KEY must be base64 for exactly 32 bytes")
		}
		return decoded, nil
	}
	if !dev {
		return nil, errors.New("DATA_ENCRYPTION_KEY is required; use -dev-key only for a local snapshot " +
			"that was created with the public development key")
	}
	sum := sha256.Sum256([]byte("pam-dev-data-key"))
	return sum[:], nil
}

func openReadOnly(path string) (*sql.DB, error) {
	dsn := "file:" + filepath.ToSlash(path) + "?mode=ro&_pragma=query_only(1)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("open snapshot read-only: %w", err)
	}
	// Belt and braces: mode=ro already refuses writes, and the pragma blocks a stray statement
	// even if the driver ignores the URI parameter.
	if _, err := db.ExecContext(ctx, `PRAGMA query_only = ON`); err != nil {
		db.Close()
		return nil, fmt.Errorf("enforce query_only: %w", err)
	}
	return db, nil
}
