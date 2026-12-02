# Finance Mobile widget contract

**Status:** backend data source implemented; widget rendering remains an Android-side surface.
**Android reference:** `pam-app/app/src/main/java/com/pam/recap/data/widget/` (`WidgetSnapshot`,
`WidgetSnapshotStore`, `PamSummaryWidget`, `HomeSurfaceCoordinator`).

## Data source

One widget instance represents **one owner-selected bank**. It reads:

`GET /v1/summaries/{monthId}?bankId={selectedBankId}`

| Widget field | Backend field | Rule |
| --- | --- | --- |
| `ownerId` | session owner | Never shared across accounts; invalidated on logout/account switch. |
| `bank` | `bankId` | The owner-scoped `ub_...` id of the selected bank, not a catalog id. |
| `monthId` | `monthId` | The current Asia/Jakarta month. |
| `transactionCount` | `transactionCount` | Integer count of the bank's active rows in the month. |
| `updatedAtEpochMs` | `generatedAt` | Convert the RFC3339 timestamp to epoch milliseconds. |
| `confirmed` | response received | `true` only after the server answered for that owner/bank/month. |
| `status` | derived | `AVAILABLE` when confirmed with a count, `EMPTY` when confirmed with zero, `OFFLINE` when a cached snapshot is shown after a failed refresh, `ERROR` on a rejected request, `LOADING` while refreshing. |

`transactionCount: 0` means the server confirmed zero rows. A missing/uncached value must render as
"Ringkasan belum tersedia", never as zero.

## Privacy and storage

- No amount, merchant, account number, email, token, or transaction id is copied into widget state.
- The snapshot lives in app-private storage and is keyed by owner + bank + month.
- Logout, session expiry, and account switch clear or invalidate the snapshot before the widget is
  redrawn, so one owner's count cannot appear for another.
- A widget must not read the Gmail cache, notification payloads, or sealed backend fields directly.
- When a bank is archived, its historical summary may still render. The picker must not offer it
  for a new widget; an existing widget may keep the archived bank id until the user reconfigures.

## Refresh triggers

Refresh once per session readiness, app foreground, and `FinanceRefreshBus` invalidation. A refresh
is idempotent and must not create a backend write. If the request fails, keep the last confirmed
snapshot only as `OFFLINE` with its original `updatedAtEpochMs`; never advance the timestamp.

## Compatibility note

The current Android `WidgetBank` enum hard-codes Mandiri/Jago/BRI preview ids. It must map the
selected `user_banks.bankId` to that enum for display only; the backend id remains the source of
truth. Banks outside the enum use a bounded custom label from `labelSnapshot` and must not be
silently folded into Mandiri.
