# Finance Mobile v0.3 — domain API contract

**Status:** implemented on `feat/fm-domain` (basis integration `7fc37fb`).
**Scope:** bank dimension on transactions, per-bank summaries, bank-scoped AI analysis,
Google reauthentication for deletion, notification preferences/devices, and the delta-only
notification event seam. Gmail import, onboarding, and bank selection are documented separately in
[GMAIL_API_CONTRACT.md](GMAIL_API_CONTRACT.md) and [BANK_ONBOARDING_CONTRACT.md](BANK_ONBOARDING_CONTRACT.md).

All routes below require a full-scope bearer session (`authedFull`). A valid onboarding session is
refused with `403 onboarding_required`. Unknown or foreign bank ids are refused with the same
`400 invalid_bank_selection` response, so the API cannot be used to enumerate another owner's banks.

## Bank ownership rules

- `bankId` is the owner-scoped id returned by `POST/GET /v1/me/banks` (`ub_...`), never the catalog id.
- A new `MANUAL` transaction must carry an owned, **active** bank. The database trigger
  `trg_transactions_manual_bank_insert` and the Go write path both fail closed.
- An `EMAIL` row may omit a bank only when the importer could not prove one. Imported rows attach
  the owner bank proved by the verified sender source.
- Archived banks remain readable for history. They cannot receive new transactions, but per-bank
  summaries and analyses over their historical rows remain available.
- A bank id supplied for another owner, or a catalog id used where a `bankId` is required, returns
  `400 invalid_bank_selection`.
- `methodCode` is one of `QRIS`, `TRANSFER`, `BI_FAST` or `null` for a legacy row whose method was
  never proven.

## Transactions

`GET /v1/transactions?month=YYYY-MM&bankId=ub_...` — `bankId` is optional; omit it for the legacy
all-bank list. The cursor is bound to the full filter set including `bankId`, so reusing a cursor
with another bank is `400 invalid_cursor`.

```json
{
  "items": [
    {
      "id": "tx_...",
      "bankId": "ub_...",
      "methodCode": "QRIS",
      "source": "MANUAL",
      "direction": "DEBIT",
      "amountMinor": 55000,
      "currency": "IDR",
      "eventAt": "2026-11-10T04:00:00Z",
      "monthId": "2026-11",
      "revision": 0
    }
  ],
  "nextCursor": null,
  "search": {"scanned": 1, "truncated": false}
}
```

`POST /v1/transactions` accepts `bankId` and `methodCode` in addition to the existing fields.

| Condition | Status | `code` |
| --- | --- | --- |
| `MANUAL` without `bankId` | 400 | `bank_required` |
| bank not owned / archived / foreign | 400 | `invalid_bank_selection` |
| method not in the reviewed set | 400 | `invalid_method_code` |
| valid request | 201 | — |
| exact idempotent replay | 200 | — |

`PATCH /v1/transactions/{id}` accepts optional `bankId` and `methodCode`. Changing a manual row to
an archived or foreign bank is rejected; leaving the current archived bank in place is allowed.
`GET /v1/transactions/{id}` returns the same `bankId`/`methodCode` fields.

## Summaries

`GET /v1/summaries/{YYYY-MM}?bankId=ub_...`

- Omitting `bankId` keeps the legacy all-bank aggregate (`bankId: null`).
- A per-bank aggregate uses exactly the same deterministic `finance.Compute` rules over the rows
  whose `bank_id` matches.
- `previousMonth` compares the same bank scope with the previous Asia/Jakarta month. It is `null`
  when that month is outside the retention window.

```json
{
  "monthId": "2026-11",
  "bankId": "ub_...",
  "inputRevision": 3,
  "coverage": "PARTIAL",
  "grossInflowMinor": 0,
  "grossOutflowMinor": 100000,
  "netMinor": -100000,
  "classifiedIncomeMinor": 0,
  "classifiedExpenseMinor": 100000,
  "transactionCount": 1,
  "categoryTotals": [],
  "previousMonth": {
    "monthId": "2026-10",
    "netMinor": -25000,
    "classifiedIncomeMinor": 0,
    "classifiedExpenseMinor": 25000,
    "transactionCount": 1
  },
  "freshness": "CURRENT",
  "generatedAt": "2026-12-03T00:00:00Z"
}
```

`PUT /v1/summaries/{YYYY-MM}?bankId=ub_...` stores the client aggregate for that bank only. If
`payload.bankId` is present it must equal the query value. `GET` returns the stored payload as
`payload` and its freshness for the same scope. Each bank has its own stored row; the all-bank row
and per-bank rows never overwrite each other.

## Analyses

`POST /v1/analyses` adds an optional top-level `bankId` (not inside `payload`). The server builds the
canonical aggregate from rows of that bank, includes `bankId` in the provider payload, and caches
the result under `(owner, month, bank, revision, prompt, provider, model, snapshot, consent,
dependency)`.

`GET /v1/analyses/{YYYY-MM}?bankId=ub_...` returns the latest analysis for that bank. Both request
and response include `bankId` (`null` for the legacy all-bank analysis). A request without `bankId`
keeps the old all-bank behavior; it does not return another bank's analysis.

```json
{
  "monthId": "2026-11",
  "bankId": "ub_...",
  "inputRevision": 2,
  "currentRevision": 2,
  "freshness": "CURRENT",
  "status": "AVAILABLE",
  "promptVersion": "analysis-v1",
  "observations": [],
  "suggestions": [],
  "limitations": []
}
```

The idempotency request hash includes `bankId`, so the same key used for another bank is
`409 idempotency_conflict`.

## Account deletion reauthentication

`POST /v1/deletion-requests` still requires `confirmation: "DELETE_WORKSPACE"` and a receipt.

- Owner has a linked Google identity and Google SSO is configured: `googleIdToken` and
  `googleNonce` are required. The token must verify and resolve to the **same** linked
  `(issuer, subject)`. A password alone is `400 reauth_required`; a different identity is
  `403 reauth_failed`.
- Owner has no linked Google identity (legacy/password account), or Google SSO is not configured:
  the existing password reauthentication remains.
- The nonce is single-use and is consumed before verification, so a replay cannot succeed.

## Notification preferences and devices

Notifications are opt-in and default off.

`GET /v1/me/notification-preferences`

```json
{"enabled": false, "noticeVersion": "", "updatedAt": null}
```

`PUT /v1/me/notification-preferences` with `{"enabled": true, "noticeVersion": "notice-v1"}`.
Enabling with an empty or over-64-character notice version is `400 invalid_request`.

`POST /v1/me/devices` with `{"installId":"...", "platform":"ANDROID", "pushToken":"..."}`.
`installId` is 1–128 characters; `platform` is `ANDROID`; `pushToken` is optional and at most 4096
characters. Registration is idempotent per `(owner, installId)`: the same device id is returned,
the token is replaced, and a revoked install is reactivated.

```json
{
  "deviceId": "dev_...",
  "installId": "install-1",
  "platform": "ANDROID",
  "hasPushToken": true,
  "activeAt": "2026-12-03T00:00:00Z",
  "revokedAt": null
}
```

`GET /v1/me/devices` lists registrations newest first. `DELETE /v1/me/devices/{deviceId}` sets
`revokedAt` and answers `204`; an unknown or foreign device is `404 not_found`.

The push token is sealed with the owner data key. No endpoint ever returns the token.

### Delta-only events

The Gmail worker calls the backend notifier only after a **delta** batch commits. Backfill,
recovery, and manual scans never call it. When the owner is opted in, the notifier creates one
`notification_events` row (`origin = DELTA`), links the committed transaction ids, and creates one
`PENDING` delivery per active device with a stored token. The event key is the hash of the sorted
transaction ids, so a retried notification creates nothing twice. When the owner is opted out no
event is created. The API does not claim that FCM transport is implemented or verified; transport
and provider credentials remain a separate integration gate.

## Widget data source

The widget is a client surface, not a new backend entity. It reads the per-bank summary response
above and keeps the copy only in app-private storage. See
[WIDGET_CONTRACT.md](WIDGET_CONTRACT.md) for the field mapping and privacy rules.
