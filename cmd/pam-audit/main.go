// pam-audit prints a read-only JSON report for the OI-25 legacy amount question and the legacy
// bankless transaction inventory. It has no apply mode and never migrates or writes the database.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/pam/recap/backend-go/internal/config"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	dbPath := flag.String("db", "", "path to an isolated, already-migrated SQLite database")
	flag.Parse()
	if *dbPath == "" {
		return errors.New("usage: pam-audit -db <path-to-sqlite-db>")
	}
	// The data key is read through the normal configuration loader so the command uses the same
	// DATA_ENCRYPTION_KEY/DATA_KEY_VERSION as the API. No credential is printed.
	cfg, err := config.Load(nil)
	if err != nil {
		return fmt.Errorf("configuration: %w", err)
	}
	db, err := OpenReadOnly(*dbPath)
	if err != nil {
		return fmt.Errorf("open read-only database: %w", err)
	}
	defer db.Close()
	report, err := RunAudit(context.Background(), db, cfg.DataKey, cfg.KeyVersion, time.Now())
	if err != nil {
		return fmt.Errorf("audit: %w", err)
	}
	encoded, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(os.Stdout, string(encoded))
	return err
}
