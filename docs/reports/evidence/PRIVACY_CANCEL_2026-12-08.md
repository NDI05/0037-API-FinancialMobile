# Pembatalan request penghapusan workspace (Privacy) — 8 Desember 2026

Branch: `work/sprint5-privacy-cancel`
Basis: `bafb011` (`docs(sprint-5): record the 202 gate and the sweep residuals`)
Lingkup: backend Go Finance Mobile, worktree terisolasi, SQLite sementara
Status: **siap ditinjau — belum dijalankan pada UAT**

## 1. Konteks dan keputusan pemilik

Akun UAT berstatus `ACTIVE` dan memiliki satu request penghapusan `PENDING` sejak
**6 Desember 2026 17:41 WIB** (`2026-12-06T10:41:00Z`). Guard backend menolak pekerjaan Gmail
selama request itu `PENDING`. Sweep sengaja **OFF** dan tetap OFF.

Keputusan pemilik **8 Desember 2026**: request tersebut **bukan** niat menghapus data. Pemilik
ingin **mempertahankan akun** dan **membatalkan request**. Keputusan ini mengotorisasi
**persiapan** saja, bukan eksekusi pada UAT.

Dua masalah tetap terpisah:

1. `PENDING` menutup guard Gmail. Pembatalan request membuka guard itu.
2. DELTA pernah gagal `history_expired` sebelum request dibuat. Pembatalan **tidak**
   memperbaiki riwayat Gmail; pemulihan DELTA/backfill tetap pekerjaan terpisah.

## 2. Batas keselamatan

- Tidak ada koneksi, baca, atau tulis ke database UAT/produksi pada lane ini.
- Tidak ada `pam-sweep --once`, `DELETION_SWEEP_ENABLED=true`, atau endpoint sweep.
- Tidak ada penghapusan transaksi, perubahan request menjadi `COMPLETED`, atau pencabutan
  koneksi/token Gmail.
- Semua percobaan memakai database SQLite sekali pakai di
  `/private/var/folders/8l/n4m_jl991dx892sxytfby8fh0000gn/T/opencode/privacy-probe/`.
- Tidak ada file lane lain yang diubah (`.github/**`, `internal/gmail/**`,
  `internal/httpapi/handlers_gmail.go`).

## 3. IMPACT — baris yang berubah dan yang tidak berubah

### 3.1 Baris yang berubah

Tepat **satu** baris `deletion_requests` dengan predicate `id = <REQUEST_ID>` **dan**
`owner_id = <OWNER_ID>`:

| Kolom | Sebelum | Sesudah |
| --- | --- | --- |
| `state` | `PENDING` | `CANCELLED` |
| `cancelled_at` | `NULL` | timestamp eksekusi (UTC) |
| `cancel_reason` | `NULL` | kode alasan, mis. `owner-requested` |
| `cancelled_by` | `NULL` | owner id aktor yang disetujui |
| `completed_at` | `NULL` | tetap `NULL` |
| `aggregates_deleted` | `0` | tetap `0` |
| `receipt_hash`, `requested_at`, `sla_days`, `created_at` | ada | tidak berubah |

Tepat **satu** baris `admin_audit` baru, ditulis dalam transaksi yang sama:

- `action = 'deletion.request.cancel'`
- `actor_owner_id = <ACTOR_OWNER_ID>`, `target_owner_id = <OWNER_ID>`
- `metadata_json` memuat `requestId`, `reason`, `fromState`, `toState`, `cancelledAt`.
  Tidak ada email, token, isi transaksi, atau nominal.
- `created_at` = timestamp eksekusi.

Tidak ada baris lain yang ditulis. `users.status` tetap `ACTIVE`; `users.revision` tidak berubah.
Kontrak `DeletionRequest.state` di `internal/httpapi/openapi.json` diperluas menjadi
`PENDING | COMPLETED | CANCELLED`; receipt yang sudah ada tetap dapat dibaca dan akan menampilkan
state `CANCELLED` tanpa field finansial baru.

### 3.2 Yang tidak berubah

- **Transaksi, kategori, lampiran, ringkasan, analisis, anggaran, impor, job kategori, dan
  notifikasi** tidak disentuh. Tidak ada `DELETE` pada tabel finansial.
- **`gmail_connections` dan token terenkripsi** tidak disentuh. Refresh token, history cursor,
  watch, dan sync state tetap. Tidak ada panggilan Google.
- **`gmail_sync_jobs`, `gmail_push_events`, `gmail_oauth_states`** tidak disentuh.
- **Owner lain** tidak disentuh. Request `PENDING` owner lain tetap `PENDING`.
- **`bank_catalog` dan `bank_import_sources`** tidak disentuh.
- **Sweep** tidak dijalankan dan tidak diaktifkan.
- **Sesi lama tetap revoked.** Request `202` sudah mencabut `auth_sessions`/`refresh_tokens`;
  pembatalan tidak menghidupkan kembali token lama. Pemilik harus login ulang setelah cancel.
- **Sinkronisasi Gmail tidak otomatis berjalan.** Guard hanya melihat tidak ada `PENDING`;
  worker/push tetap perlu memicu job. Masalah `history_expired` tetap terpisah.

### 3.3 Rollback pembatalan

Pembatalan tidak menghapus data, jadi rollback bukan restore data.

- Jika pemilik berubah pikiran dan tetap ingin menghapus workspace: submit
  `DELETE_WORKSPACE` lagi dari aplikasi. API membuat **request baru** `PENDING` (id baru);
  request `CANCELLED` tetap terminal. Jangan mengubah `CANCELLED` menjadi `PENDING` lewat SQL.
- Jika command dijalankan pada request yang salah: tidak ada data finansial yang hilang. Request
  yang salah tetap `CANCELLED` dan audited; request yang benar dapat diproses terpisah, atau
  pemilik mengajukan request baru. `admin_audit` bersifat append-only dan tidak diedit/dihapus.
- `CANCELLED` tidak pernah diproses sweep. `pendingRequests` hanya menghitung `PENDING`.

## 4. Prosedur operasi (template, placeholder)

Jalankan hanya dari host yang berwenang, dengan environment database yang sama seperti API.
Jangan menaruh kredensial di command line atau dokumen.

```bash
cd /opt/pam-api
set -a; . /etc/pam/pam-api.env; set +a

export OWNER_ID='<OWNER_ID>'
export REQUEST_ID='<REQUEST_ID>'
export ACTOR_OWNER_ID='<ACTOR_OWNER_ID>'

# A. Preflight read-only: status owner, target, umur, Gmail, audit.
#    Hanya SELECT; tidak ada mode tulis.
/opt/pam-api/pam-privacy audit \
  --owner "$OWNER_ID" \
  --request "$REQUEST_ID"

# B. WAJIB dry-run. Tanpa --apply, command tidak menulis apa pun.
/opt/pam-api/pam-privacy cancel \
  --owner "$OWNER_ID" \
  --request "$REQUEST_ID" \
  --actor "$ACTOR_OWNER_ID" \
  --reason owner-requested \
  --dry-run

# C. Hanya setelah otorisasi tertulis pemilik:
/opt/pam-api/pam-privacy cancel \
  --owner "$OWNER_ID" \
  --request "$REQUEST_ID" \
  --actor "$ACTOR_OWNER_ID" \
  --reason owner-requested \
  --apply

# D. Post-check read-only.
/opt/pam-api/pam-privacy audit \
  --owner "$OWNER_ID" \
  --request "$REQUEST_ID"
```

Di UAT, gunakan binary dari rilis committed
(`/opt/pam-api/releases/<release-id>/operator/pam-privacy`) dan sidecar `.sha256`; jangan
menyalinnya ke `/opt/pam-api/pam-privacy` atau membuat unit systemd. Untuk pengujian lokal, build
dari branch ini (bukan dari `main`):

```bash
./scripts/go.sh build -o bin/pam-privacy ./cmd/pam-privacy
```

Command memakai `store.OpenExisting`; **tidak** menjalankan migrasi. Migrasi `036` harus sudah
diterapkan oleh API/deploy. Dry-run melaporkan `schemaReady:false` dan menolak apply bila kolom
`cancelled_at`/`cancel_reason`/`cancelled_by` belum ada.

`--reason` adalah kode huruf kecil `[a-z0-9._-]{3,64}` (contoh: `owner-requested`,
`uat-recovery`, `request-created-in-error`). Operator wajib memakai kode yang disetujui dan tidak
menempelkan PII; regex ini membatasi bentuk, tetapi tidak menolak string yang seluruhnya angka.

### 4.1 Predicate compare-and-set

```sql
UPDATE deletion_requests
SET state = 'CANCELLED',
    cancelled_at = ?,
    cancel_reason = ?,
    cancelled_by = ?,
    completed_at = NULL
WHERE id = ?
  AND owner_id = ?
  AND state = 'PENDING';
```

Command mewajibkan tepat **1** baris terpengaruh. Bila 0 baris: state berubah/`COMPLETED` →
ditolak, atau sudah `CANCELLED` → replay no-op. Tidak ada mode bulk, wildcard, atau filter owner
saja. Request id **dan** owner id selalu berpasangan.

### 4.2 Preflight SQL read-only

Query ini tidak menulis dan tidak memilih email/token. Ganti `:owner_id` dan `:request_id`
dengan nilai out-of-band.

```sql
SELECT u.status AS owner_status,
       dr.state,
       dr.requested_at,
       dr.completed_at,
       ROUND((julianday('now') - julianday(dr.requested_at)) * 24, 2) AS age_hours,
       (SELECT COUNT(*) FROM deletion_requests p
         WHERE p.owner_id = dr.owner_id AND p.state = 'PENDING') AS pending_count,
       (SELECT COUNT(*) FROM deletion_requests p
         WHERE p.owner_id = dr.owner_id AND p.state = 'PENDING' AND p.id <> dr.id) AS other_pending,
       (SELECT COUNT(*) FROM gmail_connections g
         WHERE g.owner_id = dr.owner_id AND g.state = 'ACTIVE') AS active_gmail_connections,
       (SELECT g.last_sync_at FROM gmail_connections g
         WHERE g.owner_id = dr.owner_id) AS last_sync_at
FROM deletion_requests dr
JOIN users u ON u.owner_id = dr.owner_id
WHERE dr.id = :request_id
  AND dr.owner_id = :owner_id;
```

Expected preflight: `owner_status = ACTIVE`, `state = PENDING`, `pending_count = 1`,
`other_pending = 0`, dan `active_gmail_connections = 1`. `other_pending = 0` adalah bukti
target satu-satunya request `PENDING` yang terpengaruh.

State count tambahan:

```sql
SELECT state, COUNT(*) FROM deletion_requests
WHERE owner_id = :owner_id
GROUP BY state;
```

Expected: satu baris `PENDING` (target), tanpa `PENDING` lain.

Gmail read-only:

```sql
SELECT state, last_sync_at, last_success_at, last_attempt_at, sync_requested_at,
       (refresh_token_ciphertext IS NOT NULL) AS has_refresh_token
FROM gmail_connections
WHERE owner_id = :owner_id;
```

Expected: `state = ACTIVE`, `has_refresh_token = 1`, timestamp sync terakhir tetap seperti
sebelum cancel. Tidak ada email atau ciphertext yang dipilih.

## 5. Output yang diharapkan (probe sintetis, bukan UAT)

Probe memakai dua owner sintetis. Owner A memiliki request `PENDING`, satu transaksi, dan satu
koneksi Gmail dengan token. Owner B memiliki request `PENDING` terpisah dan tidak disentuh.
Semua id pada bagian ini sudah dihapus.

Preflight audit (sebelum cancel):

```json
{"mode":"audit","ownerFound":true,"ownerStatus":"ACTIVE","schemaReady":true,"pendingRequestCount":1,"requestStateCounts":{"PENDING":1},"requests":[{"state":"PENDING","requestedAt":"2026-12-06T10:41:00Z","completedAt":null,"cancelledAt":null,"cancelReason":null,"ageHours":50.60,"ageDays":2.11}],"targetFound":true,"target":{"state":"PENDING","requestedAt":"2026-12-06T10:41:00Z","completedAt":null,"cancelledAt":null,"cancelReason":null,"ageHours":50.60,"ageDays":2.11},"targetIsOnlyPending":true,"gmail":{"connected":true,"state":"ACTIVE","syncState":"idle","hasRefreshToken":true,"hasHistoryCursor":false,"watchExpiresAt":null,"lastAttemptAt":null,"lastSuccessAt":"2026-12-04T15:28:00Z","lastSyncAt":"2026-12-04T15:28:00Z","syncRequestedAt":null,"lastJobKind":null,"lastJobState":null,"lastJobUpdatedAt":null,"lastJobFinishedAt":null},"cancelAuditCount":0,"lastCancelAuditAt":null}
```

Dry-run wajib (tidak menulis):

```json
{"mode":"dry-run","schemaReady":true,"requestFound":true,"previousState":"PENDING","requestState":"PENDING","wouldCancel":true,"changed":false,"alreadyCancelled":false,"auditRowsAdded":0,"cancelledAt":null}
```

Apply (hanya setelah otorisasi):

```json
{"mode":"apply","schemaReady":true,"requestFound":true,"previousState":"PENDING","requestState":"CANCELLED","wouldCancel":false,"changed":true,"alreadyCancelled":false,"auditRowsAdded":1,"cancelledAt":"2026-12-08T13:17:11.913155Z"}
```

Replay apply (idempoten, tidak menulis audit kedua):

```json
{"mode":"apply","schemaReady":true,"requestFound":true,"previousState":"CANCELLED","requestState":"CANCELLED","wouldCancel":false,"changed":false,"alreadyCancelled":true,"auditRowsAdded":0,"cancelledAt":"2026-12-08T13:17:11.913155Z"}
```

Post-check: `pendingRequestCount = 0`, `requestStateCounts = {"CANCELLED":1}`,
`targetIsOnlyPending = false`, `cancelAuditCount = 1`, `gmail.state = ACTIVE`,
`gmail.lastSyncAt` tidak berubah, dan owner B masih `PENDING`.

## 6. Bukti pengujian isolasi

Perintah dijalankan pada 8 Desember 2026 di worktree bersih. Tidak ada database UAT.

```text
$ ./scripts/go.sh vet ./...
(no output; exit 0)

$ ./scripts/go.sh test ./... -count=1
?   github.com/pam/recap/backend-go/cmd/api	[no test files]
?   github.com/pam/recap/backend-go/cmd/pam-admin	[no test files]
?   github.com/pam/recap/backend-go/cmd/pam-audit	[no test files]
ok  github.com/pam/recap/backend-go/cmd/pam-privacy	0.393s
ok  github.com/pam/recap/backend-go/cmd/sweep	0.472s
ok  github.com/pam/recap/backend-go/internal/analysis	0.381s
ok  github.com/pam/recap/backend-go/internal/audit	0.472s
ok  github.com/pam/recap/backend-go/internal/auth	0.762s
ok  github.com/pam/recap/backend-go/internal/categoryllm	0.134s
ok  github.com/pam/recap/backend-go/internal/config	0.086s
ok  github.com/pam/recap/backend-go/internal/crypto	0.088s
ok  github.com/pam/recap/backend-go/internal/finance	0.080s
ok  github.com/pam/recap/backend-go/internal/gmail	7.579s
ok  github.com/pam/recap/backend-go/internal/httpapi	32.417s
ok  github.com/pam/recap/backend-go/internal/llm	0.380s
ok  github.com/pam/recap/backend-go/internal/push	0.420s
ok  github.com/pam/recap/backend-go/internal/retention	0.075s
ok  github.com/pam/recap/backend-go/internal/store	7.585s
```

Tes baru yang membuktikan acceptance:

| Tes | Bukti |
| --- | --- |
| `TestCancelDeletionKeepsDataAndUnblocksGmail` | `PENDING → CANCELLED`, `cancelled_at`/reason/actor terisi, satu audit row, owner tetap `ACTIVE`; transaksi, kategori, koneksi Gmail, dan refresh token tetap; `HasPendingDeletion=false`, `OwnerWritable=true`, `GetGmailConnection`/`ListActiveGmailConnections` kembali terlihat, `EnsureGmailDeltaJob` berhasil; replay tidak menulis audit kedua; owner B tetap `PENDING`. |
| `TestCancelDeletionRefusesWrongStateAndWrongOwner` | Request `COMPLETED` ditolak; request id dengan owner lain `ErrNotFound`; dry-run tetap `PENDING` dan tidak menulis audit. |
| `TestCancelDeletionRefusesNonAdminActorAndMultiplePending` | Aktor non-admin yang bukan owner ditolak; dua request `PENDING` ditolak agar guard tidak tetap tertutup. |
| `TestPrivacyAuditIsReadOnlyAndPIIFree` | Audit hanya SELECT; output tidak memuat owner id, request id, email, atau token; `lastSyncAt`/`hasRefreshToken` terbaca. |
| `TestPrivacyCancelDryRunApplyAndReplay` | Dry-run tidak mengubah state/audit; apply menulis satu audit; replay `alreadyCancelled` tanpa tulisan kedua. |
| `TestPrivacyCancelRejectsConflictingFlagsAndUnknownTarget` | `--dry-run --apply` dan request id tak dikenal ditolak tanpa perubahan. |

Fresh/upgrade yang ada berakhir di **36** migrasi. Preservasi baris `deletion_requests` lama
dibuktikan oleh `TestPrivacySchemaReports35Then36WithoutPII` (9 Desember 2026) dan harness
independen 9 Desember 2026; tidak ada tes repo khusus bernama `036_deletion_requests_cancelled`.
Migrasi menyalin seluruh baris lama apa adanya dan hanya menambah state `CANCELLED` serta kolom
`cancelled_at`, `cancel_reason`, `cancelled_by`.

## 7. Verifikasi R-08

`pam-sweep --dry-run` hanya dijalankan pada database probe terisolasi. Tidak ada `--once`.

```text
$ DATABASE_URL=file:<isolated>/r08-privacy.db APP_ENV=development \
    ./scripts/go.sh run ./cmd/sweep --dry-run
{"mode":"dry-run","pendingRequests":1,"pendingOwners":1,"oldestRequestedAt":"2026-12-06T11:00:00Z","remainingRequests":1,"remainingOwners":1}
```

Probe berisi satu request `PENDING` (owner B) dan satu request `CANCELLED` (owner A), sehingga
agregat hanya menghitung owner B yang masih `PENDING`. Ini membuktikan sweep tidak memproses
`CANCELLED` dan tidak ada owner yang terhapus. `DELETION_SWEEP_ENABLED` tetap `false`.

Verifikasi baris probe setelah cancel:

```text
owner A: CANCELLED | cancelled_at terisi | completed_at NULL | audit 1
owner B: PENDING   | cancelled_at NULL    | completed_at NULL | audit 0
transactions = 1 (tidak berubah)
gmail connection dengan refresh token = 1 (tidak berubah)
```

## 7.1 Temuan rendah (9 Desember 2026)

- Replay `CANCELLED` mengembalikan `alreadyCancelled` sebelum validasi aktor/reason; tidak ada
  tulisan dan audit tidak berubah, tetapi operator tidak diberi tahu bahwa aktor/reason tidak akan
  pernah tercatat.
- `schemaReady=false` juga muncul bila owner tidak ditemukan; rencana eksekusi wajib memeriksa
  `ownerFound=true` lebih dulu.
- Regex reason membatasi bentuk slug, tetapi belum menolak string yang seluruhnya angka; gunakan
  kode yang disetujui dan jangan menempelkan PII.
- Bila baris hilang antara SELECT dan UPDATE, error SQL mentah muncul, bukan `ErrNotFound`.
- Migrasi 036 membangun ulang tabel dalam satu transaksi; aman untuk tabel UAT kecil, tetapi
  menahan write lock selama penyalinan pada tabel besar.

## 8. Gate

> **Deploy DONE 9 Des 2026; command cancel belum dijalankan — requires owner approval.**

Deploy sudah dijalankan; command cancel belum dieksekusi pada UAT. Angka UAT (jumlah `PENDING`,
status owner, timestamp sync) harus diverifikasi ulang dengan preflight read-only sebelum apply.
Jangan menyalin identifier dari dokumen ini; gunakan nilai yang diberikan out-of-band.

**AWAITING OWNER APPROVAL for UAT execution** — status ini **superseded** oleh §8.2: pemilik
mengeksekusi pembatalan pada 9 Desember 2026 pukul 15.45 WIB. Satu keputusan yang perlu diotorisasi:
menyetujui deploy migrasi `036` bersama branch ini ke UAT dan menjalankan **satu** command
`pam-privacy cancel --owner <OWNER_ID> --request <REQUEST_ID> --actor <ACTOR_OWNER_ID>
--reason owner-requested --apply` setelah dry-run di atas ditinjau. Otorisasi ini tidak mencakup
sweep, penghapusan data, atau pencabutan token Gmail.

### 8.1 Deploy 9 Desember 2026

Deploy kandidat kode `7a574f6` (merge `73bc085`) berhasil pada 9 Desember 2026, workflow run
`48252147904`, release ID
`73bc08596966936de5dee3c0fe666931564f2da3-48252147904-1`. Binary operator tersedia di
`/opt/pam-api/releases/73bc08596966936de5dee3c0fe666931564f2da3-48252147904-1/operator/pam-privacy`
(SHA-256 `5079df0b…994a`). API siap dan `/openapi.json` host cocok dengan kandidat.

Schema `036` belum diverifikasi eksplisit karena `/etc/pam/pam-api.env` tidak terbaca akun deploy
(`schema_check=skipped reason=env_unreadable`); operator harus menjalankan `pam-privacy schema
--require 36` sebelum audit. `cancel --apply` tetap **AWAITING OWNER APPROVAL** dan belum
dijalankan; audit/dry-run read-only juga belum dijalankan. **Superseded:** §8.2 mencatat eksekusi
nyata 9 Desember 2026, schema 36 terverifikasi, dan audit live.

### 8.2 Eksekusi dan audit live 9 Desember 2026

Bagian ini menggantikan status “AWAITING OWNER APPROVAL” di atas. Pemilik mengeksekusi pembatalan
pada 9 Desember 2026 pukul 15.45 WIB; angka di bawah diukur langsung dari host UAT melalui SSH
read-only dan binary operator rilis `73bc085…-48252147904-1`.

```text
$ pam-privacy schema --require 36
{"schemaVersion":36,"appliedCount":36,"deletionRequestsTable":true,
 "cancellationColumns":true,"migration036Applied":true,"readyForCancel":true}
```

```text
$ pam-privacy audit --owner <OWNER> --request <REQUEST>
ownerFound=true, ownerStatus=ACTIVE, schemaReady=true
pendingRequestCount=0, requestStateCounts={"CANCELLED":1}
cancelledAt=2026-12-09T08:45:41Z (15:45:41 WIB), completedAt=null
cancelReason=owner-requested, cancelAuditCount=1
gmail.state=ACTIVE, gmail.syncState=idle, gmail.lastSuccessAt=2026-12-09T11:05:54Z
```

Request dibuat pada 6 Desember 2026 pukul 17.41 WIB, sehingga usia request saat audit adalah
3,02 hari. `completedAt` tetap kosong dan tidak ada agregat yang dihapus. Ini adalah eksekusi nyata
di UAT, berbeda dari probe sintetis §5 (`cancelledAt` 8 Desember 2026).

`pam-deletion-sweep.timer` dan service-nya `inactive`; `DELETION_SWEEP_ENABLED` tidak ada di
`/etc/pam/pam-api.env` maupun unit, sehingga nilai efektifnya adalah default kode `false`. Tidak
ada request `PENDING`, dan sweep tidak dijalankan.

Status gate R-08 live: **PASS** untuk pembatalan, audit, schema 36, akun utama aktif, dan sweep
OFF. Gate `COMPLETED` dengan akun Google uji kosong tetap terpisah dan belum dijalankan.
