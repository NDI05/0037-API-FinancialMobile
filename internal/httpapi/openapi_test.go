package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// openAPIDoc is the parsed subset the contract tests need.
type openAPIDoc struct {
	OpenAPI string `json:"openapi"`
	Info    struct {
		Title   string `json:"title"`
		Version string `json:"version"`
	} `json:"info"`
	Security []map[string][]string `json:"security"`
	Tags     []struct {
		Name string `json:"name"`
	} `json:"tags"`
	Paths      map[string]map[string]json.RawMessage `json:"paths"`
	Components struct {
		Schemas    map[string]json.RawMessage `json:"schemas"`
		Parameters map[string]json.RawMessage `json:"parameters"`
		Responses  map[string]json.RawMessage `json:"responses"`
	} `json:"components"`
}

var httpMethods = map[string]bool{"get": true, "post": true, "put": true, "patch": true,
	"delete": true, "head": true, "options": true}

func loadOpenAPI(t *testing.T) (openAPIDoc, []byte) {
	t.Helper()
	raw, err := os.ReadFile("openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc openAPIDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("openapi.json is not valid JSON: %v", err)
	}
	return doc, raw
}

// TestOpenAPISpecIsWellFormed checks the properties OpenAPI tooling and Android codegen rely on:
// unique operation ids, resolvable refs, declared tags, responses, and no null enum values.
func TestOpenAPISpecIsWellFormed(t *testing.T) {
	doc, raw := loadOpenAPI(t)
	if !strings.HasPrefix(doc.OpenAPI, "3.0.") {
		t.Fatalf("openapi = %q, want 3.0.x", doc.OpenAPI)
	}
	if doc.Info.Title == "" || doc.Info.Version == "" {
		t.Fatal("info.title and info.version are required")
	}
	if len(doc.Paths) == 0 {
		t.Fatal("paths is empty")
	}
	declaredTags := map[string]bool{}
	for _, tag := range doc.Tags {
		declaredTags[tag.Name] = true
	}
	if len(doc.Security) == 0 {
		t.Fatal("global bearer security is not declared")
	}

	var all map[string]any
	if err := json.Unmarshal(raw, &all); err != nil {
		t.Fatal(err)
	}
	for _, ref := range gatherRefs(all) {
		if !refExists(all, ref) {
			t.Fatalf("unresolved $ref %s", ref)
		}
	}
	if enumContainsNull(all) {
		t.Fatal("an enum contains null; use nullable:true instead")
	}

	operationIDs := map[string]string{}
	for path, operations := range doc.Paths {
		if !strings.HasPrefix(path, "/") {
			t.Fatalf("path %q must start with /", path)
		}
		for method, rawOperation := range operations {
			if !httpMethods[method] {
				continue
			}
			var operation struct {
				OperationID string                     `json:"operationId"`
				Tags        []string                   `json:"tags"`
				Responses   map[string]json.RawMessage `json:"responses"`
				Parameters  []map[string]any           `json:"parameters"`
			}
			if err := json.Unmarshal(rawOperation, &operation); err != nil {
				t.Fatalf("%s %s: %v", method, path, err)
			}
			where := method + " " + path
			if operation.OperationID == "" {
				t.Fatalf("%s: missing operationId", where)
			}
			if previous, seen := operationIDs[operation.OperationID]; seen {
				t.Fatalf("duplicate operationId %q in %s and %s", operation.OperationID, previous, where)
			}
			operationIDs[operation.OperationID] = where
			if len(operation.Tags) == 0 {
				t.Fatalf("%s: missing tag", where)
			}
			for _, tag := range operation.Tags {
				if !declaredTags[tag] {
					t.Fatalf("%s: undeclared tag %q", where, tag)
				}
			}
			if len(operation.Responses) == 0 {
				t.Fatalf("%s: missing responses", where)
			}
			for status := range operation.Responses {
				if len(status) != 3 || status[0] < '1' || status[0] > '5' {
					t.Fatalf("%s: invalid response key %q", where, status)
				}
			}
			seenParams := map[string]bool{}
			for _, parameter := range operation.Parameters {
				name, _ := parameter["name"].(string)
				in, _ := parameter["in"].(string)
				if name == "" || in == "" {
					// A $ref parameter is resolved by the ref walk above.
					continue
				}
				key := in + ":" + name
				if seenParams[key] {
					t.Fatalf("%s: duplicate parameter %s", where, key)
				}
				seenParams[key] = true
				if in == "path" && parameter["required"] != true {
					t.Fatalf("%s: path parameter %s must be required", where, name)
				}
			}
		}
	}

	// The Android retry contract depends on these two writes being explicitly idempotent.
	for _, path := range []string{"/v1/transactions", "/v1/analyses"} {
		if !hasRequiredHeaderParam(doc, path, "post", "Idempotency-Key") {
			t.Fatalf("POST %s must document a required Idempotency-Key header", path)
		}
	}
	// Paginated lists must document both limit and cursor.
	for _, path := range []string{"/v1/transactions", "/v1/categories", "/v1/banks/catalog"} {
		if !hasQueryParam(doc, path, "get", "limit") || !hasQueryParam(doc, path, "get", "cursor") {
			t.Fatalf("GET %s must document limit and cursor", path)
		}
	}
}

// TestOpenAPICoversActualRoutes fails when server.go gains or loses a route without the contract
// being updated. /docs and /openapi.json are documentation endpoints and are excluded from the API
// surface check, though both are tested below.
func TestOpenAPICoversActualRoutes(t *testing.T) {
	doc, _ := loadOpenAPI(t)
	source, err := os.ReadFile("server.go")
	if err != nil {
		t.Fatal(err)
	}
	routePattern := regexp.MustCompile(`mux\.Handle(?:Func)?\("([A-Z]+) ([^"]+)"`)
	actual := map[string]bool{}
	for _, match := range routePattern.FindAllStringSubmatch(string(source), -1) {
		key := strings.ToLower(match[1]) + " " + match[2]
		if match[2] == "/docs" || match[2] == "/openapi.json" {
			continue
		}
		actual[key] = true
	}
	spec := map[string]bool{}
	for path, operations := range doc.Paths {
		for method := range operations {
			if httpMethods[method] {
				spec[strings.ToLower(method)+" "+path] = true
			}
		}
	}
	var missing, extra []string
	for key := range actual {
		if !spec[key] {
			missing = append(missing, key)
		}
	}
	for key := range spec {
		if !actual[key] {
			extra = append(extra, key)
		}
	}
	sort.Strings(missing)
	sort.Strings(extra)
	if len(missing) > 0 || len(extra) > 0 {
		t.Fatalf("OpenAPI drift\nroutes missing from spec: %v\nspec operations that do not exist: %v",
			missing, extra)
	}
}

func TestOpenAPIDocumentAndSwaggerUIAreServed(t *testing.T) {
	h := newHarness(t)
	response, err := http.Get(h.server.URL + "/openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("openapi status = %d", response.StatusCode)
	}
	if contentType := response.Header.Get("Content-Type"); !strings.HasPrefix(contentType, "application/json") {
		t.Fatalf("openapi content-type = %q", contentType)
	}
	var served struct {
		OpenAPI string `json:"openapi"`
		Servers []struct {
			URL string `json:"url"`
		} `json:"servers"`
	}
	if err := json.Unmarshal(body, &served); err != nil {
		t.Fatalf("served spec is not JSON: %v", err)
	}
	if served.OpenAPI != "3.0.3" {
		t.Fatalf("served spec version = %s", served.OpenAPI)
	}
	if len(served.Servers) != 1 || served.Servers[0].URL != "/" {
		t.Fatalf("Swagger must send requests to the same host and port: %+v", served.Servers)
	}

	response, err = http.Get(h.server.URL + "/docs")
	if err != nil {
		t.Fatal(err)
	}
	page, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("docs status = %d", response.StatusCode)
	}
	if !strings.Contains(string(page), `url: "/openapi.json"`) ||
		!strings.Contains(string(page), "SwaggerUIBundle") {
		t.Fatal("docs page does not mount Swagger UI on /openapi.json")
	}
}

func TestOpenAPIGmailDisconnectResponseMatchesHandler(t *testing.T) {
	doc, _ := loadOpenAPI(t)
	var operation struct {
		Responses map[string]struct {
			Content map[string]struct {
				Schema struct {
					Required   []string                     `json:"required"`
					Properties map[string]map[string]string `json:"properties"`
				} `json:"schema"`
			} `json:"content"`
		} `json:"responses"`
	}
	if err := json.Unmarshal(doc.Paths["/v1/gmail/disconnect"]["post"], &operation); err != nil {
		t.Fatal(err)
	}
	if _, exists := operation.Responses["204"]; exists {
		t.Fatal("disconnect returns a JSON body, not HTTP 204")
	}
	schema := operation.Responses["200"].Content["application/json"].Schema
	if len(schema.Required) != 1 || schema.Required[0] != "disconnected" || schema.Properties["disconnected"]["type"] != "boolean" {
		t.Fatalf("HTTP 200 must declare a required disconnected boolean: %+v", schema)
	}
}

func gatherRefs(value any) []string {
	var refs []string
	switch typed := value.(type) {
	case map[string]any:
		for key, child := range typed {
			if key == "$ref" {
				if ref, ok := child.(string); ok {
					refs = append(refs, ref)
				}
				continue
			}
			refs = append(refs, gatherRefs(child)...)
		}
	case []any:
		for _, child := range typed {
			refs = append(refs, gatherRefs(child)...)
		}
	}
	return refs
}

func refExists(document any, ref string) bool {
	if !strings.HasPrefix(ref, "#/") {
		return true // External refs are out of scope for this document.
	}
	current := document
	for _, segment := range strings.Split(strings.TrimPrefix(ref, "#/"), "/") {
		segment = strings.ReplaceAll(strings.ReplaceAll(segment, "~1", "/"), "~0", "~")
		object, ok := current.(map[string]any)
		if !ok {
			return false
		}
		current, ok = object[segment]
		if !ok {
			return false
		}
	}
	return true
}

func enumContainsNull(value any) bool {
	switch typed := value.(type) {
	case map[string]any:
		for key, child := range typed {
			if key == "enum" {
				if values, ok := child.([]any); ok {
					for _, item := range values {
						if item == nil {
							return true
						}
					}
				}
			}
			if enumContainsNull(child) {
				return true
			}
		}
	case []any:
		for _, child := range typed {
			if enumContainsNull(child) {
				return true
			}
		}
	}
	return false
}

func operationAt(doc openAPIDoc, path, method string) map[string]any {
	operations, ok := doc.Paths[path]
	if !ok {
		return nil
	}
	raw, ok := operations[method]
	if !ok {
		return nil
	}
	var operation map[string]any
	_ = json.Unmarshal(raw, &operation)
	return operation
}

func resolvedParameter(doc openAPIDoc, parameter map[string]any) map[string]any {
	ref, _ := parameter["$ref"].(string)
	if !strings.HasPrefix(ref, "#/components/parameters/") {
		return parameter
	}
	name := strings.TrimPrefix(ref, "#/components/parameters/")
	raw, ok := doc.Components.Parameters[name]
	if !ok {
		return nil
	}
	var resolved map[string]any
	_ = json.Unmarshal(raw, &resolved)
	return resolved
}

func hasRequiredHeaderParam(doc openAPIDoc, path, method, name string) bool {
	operation := operationAt(doc, path, method)
	for _, rawParameter := range operation["parameters"].([]any) {
		parameter := resolvedParameter(doc, rawParameter.(map[string]any))
		if parameter["in"] == "header" && parameter["name"] == name && parameter["required"] == true {
			return true
		}
	}
	return false
}

func hasQueryParam(doc openAPIDoc, path, method, name string) bool {
	operation := operationAt(doc, path, method)
	for _, rawParameter := range operation["parameters"].([]any) {
		parameter := resolvedParameter(doc, rawParameter.(map[string]any))
		if parameter["in"] == "query" && parameter["name"] == name {
			return true
		}
	}
	return false
}
