package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// OwnerImportSource is one bank_import_sources row joined to the owner's selected bank. BankID is
// empty when the owner has not selected that catalog bank (or archived it); Active is the source
// capability flag, never the bank selection. The Gmail source gate needs both facts separately so
// it can tell an inactive template apart from a bank the owner never selected.
type OwnerImportSource struct {
	SourceID        string
	CatalogID       string
	BankID          string
	MethodCode      string
	SenderDomains   []string
	TemplateVersion string
	Active          bool
}

// ListOwnerImportSources returns every seeded import source with the owner's selected bank, if any.
// It deliberately does not filter by active or by selection: callers must distinguish
// inactive_source from bank_not_selected instead of collapsing both into "not eligible".
func (s *Store) ListOwnerImportSources(ctx context.Context, ownerID string) ([]OwnerImportSource, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT bis.id, bis.catalog_id, COALESCE(ub.bank_id, ''),
		bis.method_code, bis.sender_domains, bis.template_version, bis.active
		FROM bank_import_sources bis
		LEFT JOIN user_banks ub
			ON ub.owner_id = ? AND ub.catalog_id = bis.catalog_id AND ub.archived_at IS NULL
		ORDER BY bis.catalog_id, bis.method_code, bis.template_version, bis.id`, ownerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	sources := []OwnerImportSource{}
	for rows.Next() {
		var source OwnerImportSource
		var domainsJSON string
		var active int
		if err := rows.Scan(&source.SourceID, &source.CatalogID, &source.BankID,
			&source.MethodCode, &domainsJSON, &source.TemplateVersion, &active); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(domainsJSON), &source.SenderDomains); err != nil {
			return nil, fmt.Errorf("bank import source %s sender_domains: %w", source.SourceID, err)
		}
		source.Active = active == 1
		domains := source.SenderDomains[:0]
		for _, domain := range source.SenderDomains {
			domain = strings.ToLower(strings.TrimSpace(domain))
			if domain != "" {
				domains = append(domains, domain)
			}
		}
		source.SenderDomains = domains
		sources = append(sources, source)
	}
	return sources, rows.Err()
}
