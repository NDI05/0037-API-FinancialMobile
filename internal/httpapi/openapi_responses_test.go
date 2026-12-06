package httpapi

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/pam/recap/backend-go/internal/store"
)

// TestOpenAPIResourcesCoverEveryHandlerField closes the shallow-body gap: the page envelope test
// only checks top-level keys, so a field added to transactionJSON/categoryJSON could silently stay
// undocumented. This walks the real serializer maps against the component schema.
func TestOpenAPIResourcesCoverEveryHandlerField(t *testing.T) {
	doc, _ := loadOpenAPI(t)
	for _, tc := range []struct {
		name   string
		schema string
		body   map[string]any
	}{
		{"transaction", "Transaction", transactionJSON(store.Transaction{})},
		{"category", "Category", categoryJSON(store.Category{})},
	} {
		schema := openAPISchema(t, doc, tc.schema)
		properties, _ := schema["properties"].(map[string]any)
		for field := range tc.body {
			if _, ok := properties[field]; !ok {
				t.Fatalf("%s response field %q is missing from the %s schema", tc.name, field, tc.schema)
			}
		}
	}
}

// openAPISchema resolves a named component schema so a contract test can compare it with a real
// response body instead of only asserting that the JSON document parses.
func openAPISchema(t *testing.T, doc openAPIDoc, name string) map[string]any {
	t.Helper()
	raw, ok := doc.Components.Schemas[name]
	if !ok {
		t.Fatalf("component schema %q is missing", name)
	}
	var schema map[string]any
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatalf("schema %s: %v", name, err)
	}
	return schema
}

func resolveOpenAPISchema(t *testing.T, doc openAPIDoc, raw any) map[string]any {
	t.Helper()
	schema, ok := raw.(map[string]any)
	if !ok {
		return nil
	}
	if ref, ok := schema["$ref"].(string); ok {
		name := strings.TrimPrefix(ref, "#/components/schemas/")
		if name == ref {
			t.Fatalf("unsupported schema ref %q", ref)
		}
		return openAPISchema(t, doc, name)
	}
	return schema
}

// operationResponseSchema returns the resolved 200/201/202 JSON schema an operation documents.
func operationResponseSchema(t *testing.T, doc openAPIDoc, path, method, status string) map[string]any {
	t.Helper()
	operation := operationAt(doc, path, method)
	if operation == nil {
		t.Fatalf("%s %s is not documented", method, path)
	}
	responses, _ := operation["responses"].(map[string]any)
	response, ok := responses[status].(map[string]any)
	if !ok {
		t.Fatalf("%s %s has no %s response", method, path, status)
	}
	if ref, ok := response["$ref"].(string); ok {
		name := strings.TrimPrefix(ref, "#/components/responses/")
		raw, found := doc.Components.Responses[name]
		if name == ref || !found {
			t.Fatalf("%s %s %s has an unresolved response ref %q", method, path, status, ref)
		}
		if err := json.Unmarshal(raw, &response); err != nil {
			t.Fatalf("%s %s %s response ref: %v", method, path, status, err)
		}
	}
	content, _ := response["content"].(map[string]any)
	media, _ := content["application/json"].(map[string]any)
	schema, ok := media["schema"].(map[string]any)
	if !ok {
		t.Fatalf("%s %s %s has no JSON schema", method, path, status)
	}
	resolved := resolveOpenAPISchema(t, doc, schema)
	if resolved == nil {
		t.Fatalf("%s %s %s schema is not an object", method, path, status)
	}
	return resolved
}

func requiredFields(schema map[string]any) []string {
	raw, _ := schema["required"].([]any)
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		if name, ok := item.(string); ok {
			out = append(out, name)
		}
	}
	return out
}

// assertBodyMatchesSchema fails on an undocumented response field or a missing required field.
// It compares the real handler output with the same schema Android codegen reads.
func assertBodyMatchesSchema(t *testing.T, schema map[string]any, body map[string]any, where string) {
	t.Helper()
	properties, _ := schema["properties"].(map[string]any)
	for key := range body {
		if _, declared := properties[key]; !declared {
			t.Fatalf("%s: response field %q is not in the OpenAPI schema", where, key)
		}
	}
	for _, key := range requiredFields(schema) {
		if _, present := body[key]; !present {
			t.Fatalf("%s: required field %q missing from response", where, key)
		}
	}
}

func queryParameter(t *testing.T, doc openAPIDoc, path, method, name string) map[string]any {
	t.Helper()
	operation := operationAt(doc, path, method)
	parameters, _ := operation["parameters"].([]any)
	for _, raw := range parameters {
		parameter := resolvedParameter(doc, raw.(map[string]any))
		if parameter["in"] == "query" && parameter["name"] == name {
			return parameter
		}
	}
	return nil
}

// TestOpenAPITransactionsDayContractMatchesHandler proves the documented day parameter and page
// envelope are the ones the handler actually serves, including the 400 shape for a bad day.
func TestOpenAPITransactionsDayContractMatchesHandler(t *testing.T) {
	doc, _ := loadOpenAPI(t)
	day := queryParameter(t, doc, "/v1/transactions", "get", "day")
	if day == nil {
		t.Fatal("GET /v1/transactions does not document day")
	}
	if day["required"] == true {
		t.Fatal("day must stay optional")
	}
	schema, _ := day["schema"].(map[string]any)
	if schema["type"] != "string" || schema["pattern"] == nil {
		t.Fatalf("day schema = %#v, want a patterned string", schema)
	}

	h := newHarness(t)
	pinRetentionClock(h)
	h.register("openapi-day@example.test")
	token, _ := h.login("openapi-day@example.test")
	ownerID := h.ownerIDOf("openapi-day@example.test")
	food := h.category(token, "food")
	seedTransaction(h, ownerID, food, "DEBIT", "contract-day", 1_000,
		time.Date(2026, 11, 13, 4, 0, 0, 0, time.UTC))
	seedTransaction(h, ownerID, food, "DEBIT", "contract-other-day", 1_000,
		time.Date(2026, 11, 14, 4, 0, 0, 0, time.UTC))

	status, body := h.request("GET", "/v1/transactions?month=2026-11&day=2026-11-13", token, nil)
	if status != 200 {
		t.Fatalf("day page = %d %#v", status, body)
	}
	pageSchema := operationResponseSchema(t, doc, "/v1/transactions", "get", "200")
	assertBodyMatchesSchema(t, pageSchema, body, "GET /v1/transactions 200")
	if got := len(body["items"].([]any)); got != 1 {
		t.Fatalf("day page returned %d rows, want 1", got)
	}
	search := body["search"].(map[string]any)
	if search["scanned"] != float64(1) || search["truncated"] != false {
		t.Fatalf("search envelope = %#v", search)
	}

	status, body = h.request("GET", "/v1/transactions?month=2026-11&day=2026-11-31", token, nil)
	if status != 400 || body["code"] != "invalid_request" {
		t.Fatalf("invalid day = %d %#v, want 400 invalid_request", status, body)
	}
	errorSchema := operationResponseSchema(t, doc, "/v1/transactions", "get", "400")
	assertBodyMatchesSchema(t, errorSchema, body, "GET /v1/transactions 400")
}

// TestOpenAPIRegisterResponseMatchesHandler pins the 201 body to the account identity the handler
// returns: no tokens, nullable displayName, and the exact documented fields.
func TestOpenAPIRegisterResponseMatchesHandler(t *testing.T) {
	doc, _ := loadOpenAPI(t)
	operation := operationAt(doc, "/v1/accounts", "post")
	responses := operation["responses"].(map[string]any)
	created := responses["201"].(map[string]any)
	content := created["content"].(map[string]any)
	media := content["application/json"].(map[string]any)
	ref, _ := media["schema"].(map[string]any)["$ref"].(string)
	if ref != "#/components/schemas/AccountCreated" {
		t.Fatalf("POST /v1/accounts 201 ref = %q, want AccountCreated", ref)
	}

	h := newHarness(t)
	status, body := h.request("POST", "/v1/accounts", "", map[string]any{
		"email": "openapi-register@example.test", "password": testPassword, "displayName": "",
	})
	if status != 201 {
		t.Fatalf("register = %d %#v", status, body)
	}
	schema := operationResponseSchema(t, doc, "/v1/accounts", "post", "201")
	assertBodyMatchesSchema(t, schema, body, "POST /v1/accounts 201")
	if _, leaked := body["accessToken"]; leaked {
		t.Fatal("register must not return a session token")
	}
	if body["displayName"] != nil {
		t.Fatalf("empty displayName = %#v, want null", body["displayName"])
	}
}

// TestOpenAPIDeletionReceiptMatchesHandler checks the receipt integer and the fields a real
// deletion lifecycle returns, not just the schema text.
func TestOpenAPIDeletionReceiptMatchesHandler(t *testing.T) {
	doc, _ := loadOpenAPI(t)
	h := newHarness(t)
	h.register("openapi-deletion@example.test")
	token, _ := h.login("openapi-deletion@example.test")

	status, created := h.request("POST", "/v1/deletion-requests", token, map[string]any{
		"confirmation": "DELETE_WORKSPACE", "password": testPassword,
	})
	if status != 202 {
		t.Fatalf("create deletion = %d %#v", status, created)
	}
	receipt, _ := created["receiptToken"].(string)
	if receipt == "" {
		t.Fatalf("deletion response has no receiptToken: %#v", created)
	}
	status, body := h.request("GET", "/v1/deletion-receipts/"+receipt, "", nil)
	if status != 200 {
		t.Fatalf("receipt = %d %#v", status, body)
	}
	schema := operationResponseSchema(t, doc, "/v1/deletion-receipts/{token}", "get", "200")
	assertBodyMatchesSchema(t, schema, body, "GET /v1/deletion-receipts/{token} 200")
	if _, ok := body["aggregatesDeleted"].(float64); !ok {
		t.Fatalf("aggregatesDeleted must be numeric, got %#v", body["aggregatesDeleted"])
	}

}

// TestOpenAPICategoryContractsMatchHandlers exercises the documented job, enqueue and drain
// responses against real handler output, and guards the retry semantics stated in the document.
func TestOpenAPICategoryContractsMatchHandlers(t *testing.T) {
	doc, _ := loadOpenAPI(t)
	h := newCategoryHarness(t, &stubCategory{})
	h.register("openapi-category@example.test")
	token, _ := h.login("openapi-category@example.test")
	grantConsent(t, h, token)
	txID := classifyBody(t, h, token, "BAKSO UJI", "QRIS", "e"+strings.Repeat("0", 31))

	status, jobsBody := h.request("POST", "/v1/category-jobs", token,
		map[string]any{"transactionIds": []string{txID}})
	if status != 200 {
		t.Fatalf("create jobs = %d %#v", status, jobsBody)
	}
	jobsSchema := operationResponseSchema(t, doc, "/v1/category-jobs", "post", "200")
	assertBodyMatchesSchema(t, jobsSchema, jobsBody, "POST /v1/category-jobs 200")
	jobs := jobsBody["jobs"].([]any)
	if len(jobs) != 1 {
		t.Fatalf("jobs = %#v", jobs)
	}
	jobSchema := openAPISchema(t, doc, "CategoryJob")
	assertBodyMatchesSchema(t, jobSchema, jobs[0].(map[string]any), "CategoryJob")

	jobID := jobs[0].(map[string]any)["id"].(string)
	status, jobBody := h.request("GET", "/v1/category-jobs/"+jobID, token, nil)
	if status != 200 {
		t.Fatalf("get job = %d %#v", status, jobBody)
	}
	assertBodyMatchesSchema(t, jobSchema, jobBody, "GET /v1/category-jobs/{id} 200")

	// A second, still-uncategorized row makes the enqueue and drain responses non-trivial.
	pendingID := classifyBody(t, h, token, "TOKO BARU", "QRIS", "f"+strings.Repeat("0", 31))
	status, enqueueBody := h.request("POST", "/v1/category-jobs/enqueue", token,
		map[string]any{"transactionIds": []string{pendingID}})
	if status != 200 {
		t.Fatalf("enqueue = %d %#v", status, enqueueBody)
	}
	enqueueSchema := operationResponseSchema(t, doc, "/v1/category-jobs/enqueue", "post", "200")
	assertBodyMatchesSchema(t, enqueueSchema, enqueueBody, "POST /v1/category-jobs/enqueue 200")

	status, drainBody := h.request("POST", "/v1/category-jobs/drain", token, nil)
	if status != 200 {
		t.Fatalf("drain = %d %#v", status, drainBody)
	}
	drainSchema := operationResponseSchema(t, doc, "/v1/category-jobs/drain", "post", "200")
	assertBodyMatchesSchema(t, drainSchema, drainBody, "POST /v1/category-jobs/drain 200")
	state := drainBody["state"].(string)
	enum, _ := drainSchema["properties"].(map[string]any)["state"].(map[string]any)["enum"].([]any)
	allowed := map[string]bool{}
	for _, value := range enum {
		allowed[fmt.Sprint(value)] = true
	}
	if !allowed[state] {
		t.Fatalf("drain state %q is not documented: %v", state, enum)
	}

	// The queue endpoints never spend themselves into a 429; only the manual classify path
	// documents budget_exhausted.
	if _, exists := operationAt(doc, "/v1/category-jobs/drain", "post")["responses"].(map[string]any)["429"]; exists {
		t.Fatal("drain never returns 429 and must not document it")
	}
	if _, exists := operationAt(doc, "/v1/category-jobs", "post")["responses"].(map[string]any)["429"]; !exists {
		t.Fatal("manual classify must document budget_exhausted 429")
	}
}
