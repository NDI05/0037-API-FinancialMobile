package httpapi

import (
	"net/http"
	"testing"
)

func requireStatus(t *testing.T, got, want int, body map[string]any) {
	t.Helper()
	if got != want {
		t.Fatalf("status = %d, want %d: %#v", got, want, body)
	}
}

func TestGoogleOnboardingScopeGateAndCompletion(t *testing.T) {
	h := newGoogleHarness(t)
	nonce := h.nonce(t)
	status, session := h.googleLogin(t, h.tokenFor(t, "onboarding-sub", nonce, nil), nonce)
	requireStatus(t, status, http.StatusOK, session)
	if session["googleLinked"] != true || session["registrationRequired"] != true ||
		session["sessionScope"] != "onboarding" || session["registrationCompletedAt"] != nil {
		t.Fatalf("new identity session = %#v", session)
	}
	if banks, ok := session["banks"].([]any); !ok || len(banks) != 0 {
		t.Fatalf("new identity banks = %#v", session["banks"])
	}
	onboardingAccess := session["accessToken"].(string)

	status, me := h.request("GET", "/v1/me", onboardingAccess, nil)
	requireStatus(t, status, http.StatusOK, me)
	if me["registrationRequired"] != true || me["sessionScope"] != "onboarding" ||
		me["bankCount"] != float64(0) || me["registrationCompletedAt"] != nil {
		t.Fatalf("onboarding me = %#v", me)
	}
	status, me = h.request("GET", "/v1/onboarding/status", onboardingAccess, nil)
	requireStatus(t, status, http.StatusOK, me)
	if me["registrationRequired"] != true || len(me["banks"].([]any)) != 0 {
		t.Fatalf("onboarding status = %#v", me)
	}

	// A finance route is closed before the first bank is saved.
	status, body := h.request("GET", "/v1/categories", onboardingAccess, nil)
	requireStatus(t, status, http.StatusForbidden, body)
	if body["code"] != "onboarding_required" {
		t.Fatalf("onboarding route error = %#v", body)
	}
	// Onboarding-safe routes stay available.
	status, body = h.request("GET", "/v1/banks/catalog?q=mandiri", onboardingAccess, nil)
	requireStatus(t, status, http.StatusOK, body)
	if len(body["items"].([]any)) == 0 {
		t.Fatalf("catalog while onboarding = %#v", body)
	}

	status, body = h.request("POST", "/v1/onboarding/complete", onboardingAccess,
		map[string]any{"banks": []any{}})
	requireStatus(t, status, http.StatusBadRequest, body)
	if body["code"] != "onboarding_bank_required" {
		t.Fatalf("empty complete = %#v", body)
	}

	// The second selection is invalid, so neither bank and no completion may be stored.
	status, body = h.request("POST", "/v1/onboarding/complete", onboardingAccess,
		map[string]any{"banks": []any{
			map[string]any{"catalogId": "bank_mandiri"},
			map[string]any{"catalogId": "bank_missing"},
		}})
	requireStatus(t, status, http.StatusBadRequest, body)
	if body["code"] != "invalid_bank_selection" {
		t.Fatalf("invalid selection = %#v", body)
	}
	status, body = h.request("GET", "/v1/onboarding/status", onboardingAccess, nil)
	requireStatus(t, status, http.StatusOK, body)
	if body["registrationRequired"] != true || len(body["banks"].([]any)) != 0 {
		t.Fatalf("state after failed complete = %#v", body)
	}

	status, completed := h.request("POST", "/v1/onboarding/complete", onboardingAccess,
		map[string]any{
			"banks": []any{
				map[string]any{"catalogId": "bank_mandiri"},
				map[string]any{"customName": "Koperasi Contoh"},
			},
			"gmailChoice": "SKIP",
		})
	requireStatus(t, status, http.StatusOK, completed)
	if completed["registrationCompleted"] != true || completed["sessionScope"] != "full" ||
		completed["registrationCompletedAt"] == nil || completed["accessToken"] == nil {
		t.Fatalf("complete response = %#v", completed)
	}
	banks := completed["banks"].([]any)
	if len(banks) != 2 {
		t.Fatalf("completed banks = %#v", banks)
	}
	fullAccess := completed["accessToken"].(string)

	// The onboarding token is stale as soon as the session row becomes full.
	status, body = h.request("GET", "/v1/categories", onboardingAccess, nil)
	requireStatus(t, status, http.StatusUnauthorized, body)
	if body["code"] != "session_stale" {
		t.Fatalf("stale onboarding token = %#v", body)
	}
	status, body = h.request("GET", "/v1/categories", fullAccess, nil)
	requireStatus(t, status, http.StatusOK, body)

	// Replaying completion returns the same state and timestamp, no duplicate banks.
	firstCompletedAt := completed["registrationCompletedAt"]
	status, replay := h.request("POST", "/v1/onboarding/complete", fullAccess,
		map[string]any{"banks": []any{map[string]any{"catalogId": "bank_mandiri"}}})
	requireStatus(t, status, http.StatusOK, replay)
	if replay["registrationCompletedAt"] != firstCompletedAt ||
		len(replay["banks"].([]any)) != 2 || replay["sessionScope"] != "full" {
		t.Fatalf("replay = %#v", replay)
	}

	status, me = h.request("GET", "/v1/me", fullAccess, nil)
	requireStatus(t, status, http.StatusOK, me)
	if me["registrationRequired"] != false || me["sessionScope"] != "full" ||
		me["bankCount"] != float64(2) || me["registrationCompletedAt"] == nil {
		t.Fatalf("completed me = %#v", me)
	}

	// A later Google login for the same owner is a full login, not onboarding.
	nonce = h.nonce(t)
	status, login := h.googleLogin(t, h.tokenFor(t, "onboarding-sub", nonce, nil), nonce)
	requireStatus(t, status, http.StatusOK, login)
	if login["registrationRequired"] != false || login["sessionScope"] != "full" ||
		login["registrationCompletedAt"] == nil || len(login["banks"].([]any)) != 2 {
		t.Fatalf("post-onboarding google login = %#v", login)
	}
	status, refreshed := h.request("POST", "/v1/sessions/refresh", "",
		map[string]any{"refreshToken": login["refreshToken"]})
	requireStatus(t, status, http.StatusOK, refreshed)
	if refreshed["sessionScope"] != "full" {
		t.Fatalf("refresh scope = %#v", refreshed)
	}
}

func TestPasswordLoginRemainsFullSession(t *testing.T) {
	h := newHarness(t)
	h.register("password-full@example.test")
	status, body := h.request("POST", "/v1/sessions", "", map[string]any{
		"email": "password-full@example.test", "password": testPassword,
	})
	requireStatus(t, status, http.StatusCreated, body)
	if body["registrationRequired"] != false || body["sessionScope"] != "full" ||
		body["registrationCompletedAt"] == nil {
		t.Fatalf("password login = %#v", body)
	}
	if banks, ok := body["banks"].([]any); !ok || len(banks) != 0 {
		t.Fatalf("password login banks = %#v", body["banks"])
	}
	status, body = h.request("GET", "/v1/categories", body["accessToken"].(string), nil)
	requireStatus(t, status, http.StatusOK, body)
}

func TestLegacyLinkedGoogleAccountWithoutCompletionEntersOnboarding(t *testing.T) {
	h := newGoogleHarness(t)
	h.register("legacy-google@example.test")
	access, _ := h.login("legacy-google@example.test")

	// Link a Google identity through the onboarding-safe route, then simulate a pre-migration row
	// that has an identity but no completion timestamp.
	nonce := h.nonce(t)
	status, body := h.link(t, access, h.tokenFor(t, "legacy-linked-sub", nonce, nil), nonce)
	requireStatus(t, status, http.StatusOK, body)
	if _, err := h.store.DB.Exec(`UPDATE users SET registration_completed_at = NULL
		WHERE email = ?`, "legacy-google@example.test"); err != nil {
		t.Fatal(err)
	}

	nonce = h.nonce(t)
	status, session := h.googleLogin(t, h.tokenFor(t, "legacy-linked-sub", nonce, nil), nonce)
	requireStatus(t, status, http.StatusOK, session)
	if session["registrationRequired"] != true || session["sessionScope"] != "onboarding" ||
		session["registrationCompletedAt"] != nil {
		t.Fatalf("legacy linked google session = %#v", session)
	}
	if banks, ok := session["banks"].([]any); !ok || len(banks) != 0 {
		t.Fatalf("legacy linked google banks = %#v", session["banks"])
	}
	status, completed := h.request("POST", "/v1/onboarding/complete",
		session["accessToken"].(string),
		map[string]any{"banks": []any{map[string]any{"catalogId": "bank_bca"}}})
	requireStatus(t, status, http.StatusOK, completed)
	if completed["sessionScope"] != "full" || len(completed["banks"].([]any)) != 1 {
		t.Fatalf("legacy linked completion = %#v", completed)
	}
}

func TestOnboardingSessionCanLogout(t *testing.T) {
	h := newGoogleHarness(t)
	nonce := h.nonce(t)
	status, session := h.googleLogin(t, h.tokenFor(t, "logout-onboarding-sub", nonce, nil), nonce)
	requireStatus(t, status, http.StatusOK, session)
	access := session["accessToken"].(string)
	status, body := h.request("DELETE", "/v1/sessions", access, nil)
	requireStatus(t, status, http.StatusNoContent, body)
	status, body = h.request("GET", "/v1/onboarding/status", access, nil)
	requireStatus(t, status, http.StatusUnauthorized, body)
	if body["code"] != "session_stale" {
		t.Fatalf("logged-out onboarding token = %#v", body)
	}
}

func TestBankCatalogSearchAliasHTTP(t *testing.T) {
	h := newHarness(t)
	h.register("catalog@example.test")
	access, _ := h.login("catalog@example.test")
	status, body := h.request("GET", "/v1/banks/catalog?q=LIVIN", access, nil)
	requireStatus(t, status, http.StatusOK, body)
	items := body["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("LIVIN items = %#v", items)
	}
	entry := items[0].(map[string]any)
	if entry["id"] != "bank_mandiri" || entry["stableCode"] != "MANDIRI" {
		t.Fatalf("LIVIN entry = %#v", entry)
	}
	support := entry["importSupport"].(map[string]any)
	if support["manual"] != true || support["qris"] != true || support["biFast"] != true ||
		support["transfer"] != false {
		t.Fatalf("LIVIN support = %#v", support)
	}
	if body["nextCursor"] != nil {
		t.Fatalf("single result nextCursor = %#v", body["nextCursor"])
	}
	// Stable-code search and a paged result also work over HTTP.
	status, body = h.request("GET", "/v1/banks/catalog?q=MANDIRI&limit=1", access, nil)
	requireStatus(t, status, http.StatusOK, body)
	if len(body["items"].([]any)) == 0 {
		t.Fatalf("MANDIRI items = %#v", body)
	}
}

func TestUserBankManagementAndOwnerIsolationHTTP(t *testing.T) {
	h := newHarness(t)
	h.register("banks-a@example.test")
	h.register("banks-b@example.test")
	accessA, _ := h.login("banks-a@example.test")
	accessB, _ := h.login("banks-b@example.test")

	status, mandiri := h.request("POST", "/v1/me/banks", accessA,
		map[string]any{"catalogId": "bank_mandiri"})
	requireStatus(t, status, http.StatusCreated, mandiri)
	mandiriID := mandiri["bankId"].(string)
	if mandiri["catalogId"] != "bank_mandiri" || mandiri["displayName"] != "Bank Mandiri" ||
		mandiri["isActive"] != true {
		t.Fatalf("mandiri = %#v", mandiri)
	}
	status, again := h.request("POST", "/v1/me/banks", accessA,
		map[string]any{"catalogId": "bank_mandiri"})
	requireStatus(t, status, http.StatusOK, again)
	if again["bankId"] != mandiriID {
		t.Fatalf("idempotent add = %#v, want %s", again, mandiriID)
	}
	status, body := h.request("PATCH", "/v1/me/banks/"+mandiriID, accessA,
		map[string]any{"archived": true})
	requireStatus(t, status, http.StatusConflict, body)
	if body["code"] != "last_active_bank" {
		t.Fatalf("last bank archive = %#v", body)
	}

	status, bca := h.request("POST", "/v1/me/banks", accessA,
		map[string]any{"catalogId": "bank_bca"})
	requireStatus(t, status, http.StatusCreated, bca)
	status, archived := h.request("PATCH", "/v1/me/banks/"+mandiriID, accessA,
		map[string]any{"archived": true})
	requireStatus(t, status, http.StatusOK, archived)
	if archived["archivedAt"] == nil || archived["isActive"] != false {
		t.Fatalf("archived = %#v", archived)
	}
	status, listing := h.request("GET", "/v1/me/banks", accessA, nil)
	requireStatus(t, status, http.StatusOK, listing)
	if len(listing["items"].([]any)) != 1 {
		t.Fatalf("active banks = %#v", listing)
	}
	status, listing = h.request("GET", "/v1/me/banks?includeArchived=true", accessA, nil)
	requireStatus(t, status, http.StatusOK, listing)
	if len(listing["items"].([]any)) != 2 {
		t.Fatalf("all banks = %#v", listing)
	}

	// Foreign banks are indistinguishable from missing ones.
	status, body = h.request("PATCH", "/v1/me/banks/"+mandiriID, accessB,
		map[string]any{"archived": true})
	requireStatus(t, status, http.StatusNotFound, body)
	status, body = h.request("GET", "/v1/me/banks", accessB, nil)
	requireStatus(t, status, http.StatusOK, body)
	if len(body["items"].([]any)) != 0 {
		t.Fatalf("owner B banks = %#v", body)
	}

	customBody := map[string]any{"customName": "Koperasi Contoh"}
	status, custom := h.request("POST", "/v1/me/banks", accessA, customBody)
	requireStatus(t, status, http.StatusCreated, custom)
	if custom["catalogId"] != nil || custom["stableCode"] != nil ||
		custom["displayName"] != "Koperasi Contoh" ||
		custom["importSupport"].(map[string]any)["manual"] != true ||
		custom["importSupport"].(map[string]any)["qris"] != false {
		t.Fatalf("custom bank = %#v", custom)
	}
	status, renamed := h.request("PATCH", "/v1/me/banks/"+custom["bankId"].(string), accessA,
		map[string]any{"customName": "Koperasi Baru"})
	requireStatus(t, status, http.StatusOK, renamed)
	if renamed["displayName"] != "Koperasi Baru" || renamed["labelSnapshot"] != "Koperasi Baru" {
		t.Fatalf("renamed custom = %#v", renamed)
	}
	status, body = h.request("PATCH", "/v1/me/banks/"+bca["bankId"].(string), accessA,
		map[string]any{"customName": "not allowed"})
	requireStatus(t, status, http.StatusBadRequest, body)
	if body["code"] != "invalid_bank_selection" {
		t.Fatalf("catalog rename = %#v", body)
	}
	status, body = h.request("POST", "/v1/me/banks", accessA,
		map[string]any{"catalogId": "bank_missing"})
	requireStatus(t, status, http.StatusBadRequest, body)
	if body["code"] != "invalid_bank_selection" {
		t.Fatalf("unknown catalog = %#v", body)
	}
}

func TestOnboardingSessionCannotArchiveBank(t *testing.T) {
	h := newGoogleHarness(t)
	nonce := h.nonce(t)
	status, session := h.googleLogin(t, h.tokenFor(t, "archive-during-onboarding", nonce, nil), nonce)
	requireStatus(t, status, http.StatusOK, session)
	access := session["accessToken"].(string)
	status, bank := h.request("POST", "/v1/me/banks", access,
		map[string]any{"catalogId": "bank_bri"})
	requireStatus(t, status, http.StatusCreated, bank)
	status, body := h.request("PATCH", "/v1/me/banks/"+bank["bankId"].(string), access,
		map[string]any{"archived": true})
	requireStatus(t, status, http.StatusForbidden, body)
	if body["code"] != "onboarding_required" {
		t.Fatalf("onboarding archive = %#v", body)
	}
}
