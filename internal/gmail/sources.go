package gmail

import (
	"context"
	"net/mail"
	"regexp"
	"sort"
	"strings"

	"github.com/pam/recap/backend-go/internal/store"
)

// senderDomainPattern accepts ordinary DNS labels. It is applied to the From header domain and to
// source rows before either can enter a Gmail search query.
var senderDomainPattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?` +
	`(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)+$`)

// sourceGate is the per-owner snapshot of bank_import_sources joined to selected user_banks. It is
// the only place that decides which bank a notification belongs to: the From domain is matched to
// an active source row, and the parsed method must match that same row. Body text, display name,
// destination bank, merchant and alias never influence the source bank.
type sourceGate struct {
	byDomain     map[string][]store.OwnerImportSource
	queryDomains []string
}

type senderResolution struct {
	Domain          string
	TemplateVersion string
	Active          []store.OwnerImportSource
	All             []store.OwnerImportSource
}

type gatedParse struct {
	Parsed          ParsedNotification
	BankID          string
	MethodCode      string
	TemplateVersion string
	SourceDomain    string
}

func (s *Service) loadSourceGate(ctx context.Context, ownerID string) (*sourceGate, error) {
	sources, err := s.Store.ListOwnerImportSources(ctx, ownerID)
	if err != nil {
		return nil, err
	}
	return newSourceGate(sources), nil
}

func newSourceGate(sources []store.OwnerImportSource) *sourceGate {
	gate := &sourceGate{byDomain: map[string][]store.OwnerImportSource{}}
	activeDomains := map[string]bool{}
	for _, source := range sources {
		for _, domain := range source.SenderDomains {
			domain = normalizeSenderDomain(domain)
			if !senderDomainPattern.MatchString(domain) {
				continue
			}
			gate.byDomain[domain] = append(gate.byDomain[domain], source)
			if source.Active && source.BankID != "" {
				activeDomains[domain] = true
			}
		}
	}
	for domain := range activeDomains {
		gate.queryDomains = append(gate.queryDomains, domain)
	}
	sort.Strings(gate.queryDomains)
	return gate
}

func (g *sourceGate) eligible() bool { return g != nil && len(g.queryDomains) > 0 }

// bankIDs returns the distinct selected owner banks with at least one active source. It is the
// scan scope recorded on the import job so coverage can be reported per bank.
func (g *sourceGate) bankIDs() []string {
	if g == nil {
		return nil
	}
	seen := map[string]bool{}
	ids := make([]string, 0, len(g.byDomain))
	for _, sources := range g.byDomain {
		for _, source := range sources {
			if source.Active && source.BankID != "" && !seen[source.BankID] {
				seen[source.BankID] = true
				ids = append(ids, source.BankID)
			}
		}
	}
	sort.Strings(ids)
	return ids
}

// onlyBank narrows the gate to one selected owner bank. A bank-scoped rescan must not query or
// attribute another bank's sender even though the full gate contains it: the same snapshot drives
// both the Gmail search domains and the post-fetch source check.
func (g *sourceGate) onlyBank(bankID string) *sourceGate {
	scoped := &sourceGate{byDomain: map[string][]store.OwnerImportSource{}}
	if g == nil || bankID == "" {
		return scoped
	}
	activeDomains := map[string]bool{}
	for domain, sources := range g.byDomain {
		for _, source := range sources {
			if source.BankID != bankID {
				continue
			}
			scoped.byDomain[domain] = append(scoped.byDomain[domain], source)
			if source.Active {
				activeDomains[domain] = true
			}
		}
	}
	for domain := range activeDomains {
		scoped.queryDomains = append(scoped.queryDomains, domain)
	}
	sort.Strings(scoped.queryDomains)
	return scoped
}

// queryFilter is the verified-sender half of every Gmail search. It contains only domains that are
// active and linked to a selected bank, so a Jago sender or an unselected bank never enters the
// query at all.
func (g *sourceGate) queryFilter() string {
	if !g.eligible() {
		return ""
	}
	parts := make([]string, 0, len(g.queryDomains))
	for _, domain := range g.queryDomains {
		parts = append(parts, "from:"+domain)
	}
	if len(parts) == 1 {
		return parts[0]
	}
	return "(" + strings.Join(parts, " OR ") + ")"
}

// resolveSender maps a From header to the source row's template version. It returns a stable reason
// instead of a guessed bank when the domain is unknown, the source is inactive, or the owner never
// selected that bank.
func (g *sourceGate) resolveSender(from string) (senderResolution, string) {
	domain, ok := parseSenderDomain(from)
	if !ok {
		return senderResolution{}, ReasonUnverifiedSender
	}
	matches := g.lookup(domain)
	if len(matches) == 0 {
		return senderResolution{}, ReasonUnverifiedSender
	}
	activeSelected := make([]store.OwnerImportSource, 0, len(matches))
	for _, source := range matches {
		if source.Active && source.BankID != "" {
			activeSelected = append(activeSelected, source)
		}
	}
	if len(activeSelected) == 0 {
		for _, source := range matches {
			if source.Active {
				return senderResolution{}, ReasonBankNotSelected
			}
		}
		return senderResolution{}, ReasonInactiveSource
	}
	templates := map[string]bool{}
	for _, source := range activeSelected {
		templates[source.TemplateVersion] = true
	}
	if len(templates) != 1 {
		return senderResolution{}, ReasonAmbiguousTemplate
	}
	template := activeSelected[0].TemplateVersion
	all := make([]store.OwnerImportSource, 0, len(matches))
	for _, source := range matches {
		if source.TemplateVersion == template {
			all = append(all, source)
		}
	}
	return senderResolution{Domain: domain, TemplateVersion: template, Active: activeSelected,
		All: all}, ""
}

// lookup walks parent domains so a notification from mail.bri.co.id still matches the allowlisted
// bri.co.id. It never matches an unrelated suffix: bankmandiri.co.id.evil.example only walks to
// evil.example and finds nothing.
func (g *sourceGate) lookup(domain string) []store.OwnerImportSource {
	for {
		if matches, ok := g.byDomain[domain]; ok && len(matches) > 0 {
			return matches
		}
		index := strings.Index(domain, ".")
		if index < 0 {
			return nil
		}
		domain = domain[index+1:]
	}
}

func (r senderResolution) matchMethod(method string) (store.OwnerImportSource, string) {
	if method == "" {
		return store.OwnerImportSource{}, ReasonUnsupportedMethod
	}
	for _, source := range r.Active {
		if source.MethodCode == method {
			return source, ""
		}
	}
	for _, source := range r.All {
		if source.MethodCode != method {
			continue
		}
		if !source.Active {
			return store.OwnerImportSource{}, ReasonInactiveSource
		}
		if source.BankID == "" {
			return store.OwnerImportSource{}, ReasonBankNotSelected
		}
	}
	return store.OwnerImportSource{}, ReasonUnsupportedMethod
}

// parseWithGate applies the source gate before and after the template parser. The parser may prove a
// method, but only the source row may prove the bank.
func (g *sourceGate) parseWithGate(decoded DecodedMessage) gatedParse {
	resolution, reason := g.resolveSender(decoded.From)
	if reason != "" {
		return gatedParse{Parsed: ParsedNotification{Status: "UNRESOLVED", Reason: reason,
			Description: truncate(sanitize(decoded.Subject), 200)}}
	}
	parsed := parseTemplate(resolution.TemplateVersion, decoded)
	if parsed.Status != "PARSED" {
		return gatedParse{Parsed: parsed, TemplateVersion: resolution.TemplateVersion,
			SourceDomain: resolution.Domain}
	}
	switch parsed.Direction {
	case "DEBIT":
	case "CREDIT":
		parsed.Status, parsed.Reason = "UNRESOLVED", ReasonCreditNotEligible
	default:
		parsed.Status, parsed.Reason = "UNRESOLVED", ReasonDirectionUnproven
	}
	if parsed.Status != "PARSED" {
		return gatedParse{Parsed: parsed, TemplateVersion: resolution.TemplateVersion,
			SourceDomain: resolution.Domain}
	}
	source, reason := resolution.matchMethod(parsed.MethodCode)
	if reason != "" {
		return gatedParse{Parsed: ParsedNotification{Status: "UNRESOLVED", Reason: reason,
			Description: parsed.Description}, TemplateVersion: resolution.TemplateVersion,
			SourceDomain: resolution.Domain}
	}
	return gatedParse{Parsed: parsed, BankID: source.BankID, MethodCode: source.MethodCode,
		TemplateVersion: resolution.TemplateVersion, SourceDomain: resolution.Domain}
}

func parseSenderDomain(from string) (string, bool) {
	addresses, err := mail.ParseAddressList(from)
	if err != nil || len(addresses) != 1 {
		return "", false
	}
	address := strings.TrimSpace(addresses[0].Address)
	at := strings.LastIndex(address, "@")
	if at <= 0 || at == len(address)-1 {
		return "", false
	}
	domain := normalizeSenderDomain(address[at+1:])
	if !senderDomainPattern.MatchString(domain) {
		return "", false
	}
	return domain, true
}

func normalizeSenderDomain(domain string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(domain)), ".")
}
