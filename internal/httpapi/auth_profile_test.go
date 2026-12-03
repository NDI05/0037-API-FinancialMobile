package httpapi

import (
	"net/http"
	"testing"

	"github.com/pam/recap/backend-go/internal/llm"
)

// TestReleaseProfileHidesPasswordSurface is the HTTP half of the Google-only release gate: the
// routes stay documented for development Swagger, but a profile with AUTH_PASSWORD_ENABLED=false
// must answer 404 without creating an account or issuing a session.
func TestReleaseProfileHidesPasswordSurface(t *testing.T) {
	h := newHarnessWithConfig(t, &llm.Fake{Scenario: "valid"},
		map[string]string{"AUTH_PASSWORD_ENABLED": "false"})

	status, body := h.request("POST", "/v1/accounts", "", map[string]any{
		"email": "release-register@example.test", "password": testPassword,
		"displayName": "Release",
	})
	requireStatus(t, status, http.StatusNotFound, body)
	if body["code"] != "not_found" {
		t.Fatalf("register on release profile = %#v", body)
	}

	status, body = h.request("POST", "/v1/sessions", "", map[string]any{
		"email": "release-register@example.test", "password": testPassword,
	})
	requireStatus(t, status, http.StatusNotFound, body)
	if body["code"] != "not_found" {
		t.Fatalf("login on release profile = %#v", body)
	}

	var accounts int
	if err := h.store.DB.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&accounts); err != nil {
		t.Fatal(err)
	}
	if accounts != 0 {
		t.Fatalf("release profile created %d password accounts", accounts)
	}
}
