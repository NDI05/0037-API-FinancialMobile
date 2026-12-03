# ERD dan data dictionary — Finance Mobile v0.3

**Tanggal:** 3 Desember 2026 WIB
**Status:** target skema pada branch integrasi `feat/finance-mobile-v03`; **belum merge ke `main` dan belum diterapkan ke database produksi**.
**Sumber:** migrasi `internal/store/migrations/001.sql`–`033.sql`, diverifikasi dengan membuka database SQLite kosong melalui `store.Open` lalu memeriksa `sqlite_master`, `PRAGMA table_info`, `PRAGMA foreign_key_list`, dan `PRAGMA foreign_key_check`. Migrasi `033` menambahkan pemulihan notifikasi delta dan klaim pengiriman; jalur upgrade `032`→`033` diuji tanpa event retroaktif.

Dokumen ini mencatat bentuk skema, bukan izin merge/deploy. Nama, email, nominal, dan contoh di sini sintetis.

## 1. ERD inti

```mermaid
erDiagram
  users ||--o{ auth_sessions : owns
  users ||--o{ google_identities : links
  users ||--o{ user_banks : selects
  bank_catalog ||--o{ user_banks : catalogs
  bank_catalog ||--o{ bank_import_sources : supports
  users ||--o{ transactions : owns
  categories ||--o{ transactions : classifies
  users ||--o{ summaries : stores
  user_banks ||--o{ summaries : scopes
  users ||--o{ analyses : requests
  users ||--o{ import_jobs : runs
  import_jobs ||--o{ import_batches : batches
  users ||--o{ gmail_connections : connects
  users ||--o{ notification_preferences : opts_in
  users ||--o{ device_registrations : registers
  notification_events ||--o{ notification_event_transactions : contains
  transactions ||--o{ notification_event_transactions : referenced
  notification_events ||--o{ notification_deliveries : delivers
  device_registrations ||--o{ notification_deliveries : target

  users {
    text owner_id PK
    text email UK
    text registration_completed_at
  }
  bank_catalog {
    text id PK
    text stable_code UK
    text display_name
    int active
  }
  user_banks {
    text owner_id PK,FK
    text bank_id PK
    text catalog_id FK
    text custom_name
    text label_snapshot
    text archived_at
  }
  bank_import_sources {
    text id PK
    text catalog_id FK
    text method_code
    text template_version
    int active
  }
  transactions {
    text id PK
    text owner_id FK
    text category_id FK
    text bank_id
    text method_code
    int amount_minor
    text month_id
    text fingerprint
  }
  summaries {
    text id PK
    text owner_id FK
    text bank_id FK
    text month_id
    int input_revision
  }
  analyses {
    text id PK
    text owner_id
    text bank_id
    text month_id
    text idempotency_key UK
  }
  notification_events {
    text id PK
    text owner_id FK
    text event_key UK
    text origin
  }
  device_registrations {
    text id PK
    text owner_id FK
    text install_id UK
  }
```

`transactions.bank_id` sengaja **tidak** memakai FK deklaratif karena SQLite tidak dapat menambah composite FK lewat `ALTER TABLE`; kepemilikan bank ditegakkan trigger insert/update (lihat §4). `analyses.bank_id` juga belum memiliki FK; ia hanya indeks dan divalidasi di store.

## 2. Data dictionary — entitas baru/changed

### `bank_catalog`

| Kolom | Tipe | Null | Aturan |
| --- | --- | --- | --- |
| `id` | TEXT | tidak | PK, mis. `bank_mandiri` |
| `stable_code` | TEXT | tidak | UNIQUE, identitas durabel, mis. `MANDIRI` |
| `display_name` | TEXT | tidak | Nama tampilan |
| `aliases` | TEXT | tidak | JSON array, `json_valid` |
| `active` | INTEGER | tidak | 0/1, default 1 |
| `catalog_revision` | INTEGER | tidak | Revisi katalog |
| `created_at`, `updated_at` | TEXT | tidak | ISO-8601 UTC |

Seed migrasi `023`: **34 entri aktif**. Pencarian memakai `idx_bank_catalog_active_name` dan `idx_bank_catalog_active_code` (case-insensitive). Entri nonaktif tidak pernah dikembalikan API.

### `user_banks`

| Kolom | Tipe | Null | Aturan |
| --- | --- | --- | --- |
| `owner_id` | TEXT | tidak | FK `users.owner_id` ON DELETE CASCADE, bagian PK |
| `bank_id` | TEXT | tidak | ID stabil `ub_...`, bagian PK |
| `catalog_id` | TEXT | ya | FK `bank_catalog.id`; NULL hanya untuk “Bank Lain” |
| `custom_name` | TEXT | ya | 1–80 karakter setelah trim; wajib jika `catalog_id` NULL |
| `label_snapshot` | TEXT | tidak | Nama saat dipilih; tidak berubah saat rename/arsip |
| `selected_at`, `updated_at` | TEXT | tidak | ISO-8601 UTC |
| `archived_at` | TEXT | ya | NULL = aktif |

Constraint: XOR `catalog_id`/`custom_name`; UNIQUE `(owner_id, catalog_id)` parsial; indeks `(owner_id, archived_at, selected_at)`. Bank yang diarsipkan tetap dapat dibaca untuk riwayat; guard “bank aktif terakhir” dan larangan arsip saat onboarding ada di store, bukan CHECK.

### `bank_import_sources`

| Kolom | Tipe | Null | Aturan |
| --- | --- | --- | --- |
| `id` | TEXT | tidak | PK |
| `catalog_id` | TEXT | tidak | FK `bank_catalog.id` |
| `method_code` | TEXT | tidak | `QRIS`, `TRANSFER`, `BI_FAST` |
| `sender_domains` | TEXT | tidak | JSON array domain pengirim terverifikasi |
| `template_version` | TEXT | tidak | Versi parser/templat |
| `active` | INTEGER | tidak | 0/1, default 0 |
| `evidence_ref` | TEXT | ya | Rujukan bukti aktivasi |
| `activated_at` | TEXT | ya | Waktu aktivasi |
| `created_at`, `updated_at` | TEXT | tidak | ISO-8601 UTC |

UNIQUE `(catalog_id, method_code, template_version)`. Seed aktif = **5**: Mandiri QRIS + BI_FAST (`gmail-livin-v3`), BRI QRIS + TRANSFER + BI_FAST (`gmail-bri-v1`). Jago QRIS + TRANSFER (`gmail-jago-v1`) ada dengan `active=0` karena bukti fixture ambigu.

### `users` (kolom baru)

| Kolom | Tipe | Null | Aturan |
| --- | --- | --- | --- |
| `registration_completed_at` | TEXT | ya | NULL = onboarding Daftar belum selesai |

Kolom lama tidak berubah. Migrasi `028` mengisi timestamp untuk akun password legacy; akun yang memiliki `google_identities` tetapi belum menyelesaikan Daftar tetap NULL. Indeks parsial `idx_users_onboarding_incomplete` mempercepat audit akun tanpa bank.

### `auth_sessions` (kolom baru)

| Kolom | Tipe | Null | Aturan |
| --- | --- | --- | --- |
| `scope` | TEXT | tidak | `onboarding`/`full`, default `full` |

Sesi `onboarding` hanya boleh mengakses route onboarding-safe. Sesi `full` diperlukan untuk finance, Gmail, AI, notifikasi, dan penghapusan. Indeks `(owner_id, scope)`.

### `transactions` (kolom baru dan trigger)

| Kolom | Tipe | Null | Aturan |
| --- | --- | --- | --- |
| `bank_id` | TEXT | ya | Bank pemilik; NULL untuk baris legacy yang tidak dapat dibuktikan |
| `method_code` | TEXT | ya | `QRIS`/`TRANSFER`/`BI_FAST`; CHECK via trigger |
| `notification_eligible` | INTEGER | tidak | 0/1, default **0**; hanya DEBIT yang baru diimpor batch DELTA. Penanda durable agar event yang gagal ditulis dapat direkonsiliasi setelah restart. Backfill, recovery, replay, impor manual, dan CREDIT selalu 0 |

Kolom lama tetap: `amount_minor > 0`, `currency='IDR'`, `month_id` 7 karakter, `fingerprint` 32 karakter, UNIQUE `(owner_id, fingerprint)`, FK kategori dan refund. Indeks baru `(owner_id, bank_id, month_id, deleted_at, event_at_ms DESC, id)` dan indeks parsial `(owner_id, created_at, id) WHERE notification_eligible = 1` untuk backlog notifikasi. Baris legacy otomatis 0 sehingga migrasi tidak pernah memunculkan notifikasi retroaktif.

### `summaries` (dibangun ulang)

| Kolom | Tipe | Null | Aturan |
| --- | --- | --- | --- |
| `bank_id` | TEXT | ya | NULL = ringkasan legacy all-bank |
| `owner_id`, `bank_id` | — | — | FK komposit ke `user_banks(owner_id, bank_id)` |
| `month_id`, `input_revision`, ciphertext | — | tidak | Sama seperti sebelumnya |

UNIQUE expression `(owner_id, COALESCE(bank_id,''), month_id)` mempertahankan satu baris legacy dan satu baris per bank. Baris legacy tidak diubah; ciphertext disalin apa adanya.

### `analyses` (kolom baru)

| Kolom | Tipe | Null | Aturan |
| --- | --- | --- | --- |
| `bank_id` | TEXT | ya | Opsional; NULL = analisis all-bank legacy |

Indeks `(owner_id, bank_id, month_id)`. Cache/idempotensi memakai `bank_id` bersama snapshot dan dependency hash. Tidak ada FK baru.

### `notification_preferences`

| Kolom | Tipe | Null | Aturan |
| --- | --- | --- | --- |
| `owner_id` | TEXT | tidak | PK, FK users ON DELETE CASCADE |
| `enabled` | INTEGER | tidak | 0/1, default **0** |
| `notice_version` | TEXT | tidak | Default `''`; wajib saat mengaktifkan |
| `updated_at` | TEXT | tidak | ISO-8601 UTC |

### `device_registrations`

| Kolom | Tipe | Null | Aturan |
| --- | --- | --- | --- |
| `id` | TEXT | tidak | PK |
| `owner_id` | TEXT | tidak | FK users ON DELETE CASCADE |
| `install_id` | TEXT | tidak | UNIQUE `(owner_id, install_id)` |
| `platform` | TEXT | tidak | Hanya `ANDROID` |
| `push_token_ciphertext/iv/tag/key_version` | BLOB/INTEGER | ya | Semua NULL atau semua terisi |
| `active_at`, `revoked_at` | TEXT | tidak/ya | Siklus hidup instalasi |

Token push disegel dan tidak pernah dikembalikan API.

### `notification_events`

| Kolom | Tipe | Null | Aturan |
| --- | --- | --- | --- |
| `id` | TEXT | tidak | PK |
| `owner_id` | TEXT | tidak | FK users ON DELETE CASCADE |
| `event_key` | TEXT | tidak | UNIQUE `(owner_id, event_key)`; hash ID transaksi terurut |
| `origin` | TEXT | tidak | Hanya `DELTA` |
| `tx_count` | INTEGER | tidak | `> 0` |
| `state` | TEXT | tidak | `PENDING`/`SENT`/`CANCELLED` |
| `committed_at`, `created_at` | TEXT | tidak | Hanya dibuat setelah batch delta commit |

### `notification_event_transactions`

PK `(owner_id, event_id, tx_id)`; FK ke `notification_events` dan `transactions`, keduanya ON DELETE CASCADE. Menjaga agar event tidak merujuk transaksi pemilik lain.

### `notification_deliveries`

PK `(owner_id, event_id, device_id)`; state `PENDING`/`SENT`/`FAILED`/`CANCELLED`; `attempts >= 0`; FK ke event dan device ON DELETE CASCADE. Indeks `(state, next_retry_at)` untuk retry. Migrasi `033` menambahkan `claimed_until` (TEXT, nullable): lease 5 menit yang membuat tepat satu worker mengirim satu delivery saat drain paralel; lease kedaluwarsa kembali menjadi retry at-least-once. Transport FCM sudah diimplementasikan sebagai opt-in (`FCM_ENABLED`); tanpa service account/device token, backend hanya menyimpan baris `PENDING` dan pengiriman live berstatus NOT RUN.

### Pemulihan notifikasi delta (migrasi `033`)

- `transactions.notification_eligible` ditulis di transaksi insert yang sama dengan baris delta. Jika penulisan event/antrean setelah commit gagal, penanda tetap ada.
- `ReconcileNotificationBacklog` membaca baris ber-penanda yang belum tertaut event, lalu memanggil `NotifyImported` yang idempoten. Penanda dihapus dalam transaksi event yang sama; kegagalan/rollback menyisakan penanda untuk percobaan berikutnya.
- Rekonsiliasi berjalan di awal `gmail.Service.RunOnce` dan `push.Worker.Drain`, sehingga pulih setelah restart tanpa menunggu mailbox due.
- Hanya DELTA yang menghasilkan event. Backfill, recovery, replay, impor manual, dan CREDIT tidak pernah diberi penanda; keputusan ini menjaga FR-105/BR-11/NFR-34.
- Event yang sudah tertaut tidak dibuatkan event kedua; `NotifyImported` melewati ID yang sudah ter-link dan `notification_deliveries` memakai PK `(owner_id, event_id, device_id)`.

## 3. Entitas pendukung yang tidak berubah bentuk

| Tabel | Peran | Catatan v0.3 |
| --- | --- | --- |
| `google_identities` | Pemetaan issuer+subject ke owner | UNIQUE owner; dasar reauth Google |
| `consents` | Gmail/AI consent per purpose | Tidak berubah; dicek sebelum impor/AI |
| `import_jobs`, `import_batches` | Batch impor legacy | Tidak punya dimensi bank; `coverage` tetap owner/bulan |
| `gmail_connections`, `gmail_sync_jobs` | OAuth, token tersegel, backfill/delta | Tidak berubah; sumber bank ditentukan `bank_import_sources` |
| `categories` | Kategori owner | Transaksi hanya boleh merujuk kategori owner yang sama |
| `deletion_requests` | Status dan receipt penghapusan | Sesi dicabut saat request dibuat |
| `month_revisions` | Revisi data per bulan | Dipakai summary/analysis freshness |

## 4. Trigger integritas bank

| Trigger | Waktu | Efek |
| --- | --- | --- |
| `trg_transactions_bank_owner_insert` | BEFORE INSERT | Tolak `bank_id` yang bukan milik `owner_id` (`transaction_bank_owner_mismatch`) |
| `trg_transactions_bank_owner_update` | BEFORE UPDATE owner/bank | Tolak pemindahan ke bank pemilik lain |
| `trg_transactions_manual_bank_insert` | BEFORE INSERT | `source='MANUAL'` wajib `bank_id` (`manual_bank_required`) |
| `trg_transactions_manual_bank_update` | BEFORE UPDATE source/bank | EMAIL yang diubah menjadi MANUAL juga wajib bank |
| `trg_transactions_method_code_insert/update` | BEFORE INSERT/UPDATE | Tolak method di luar tiga nilai |

Error trigger dipetakan handler menjadi `400 bank_required`, `400 invalid_bank_selection`, atau `400 invalid_method_code`, bukan 500.

## 5. Siklus hidup data

1. **Daftar/onboarding.** `POST /v1/onboarding/complete` menulis minimal satu `user_banks`, mengisi `registration_completed_at`, dan menaikkan scope sesi ke `full` dalam satu transaksi. Replay mengembalikan timestamp yang sama; kegagalan me-rollback seluruh tulisan.
2. **Bank.** Bank dapat ditambah/diarsipkan lewat Settings. `bank_id` dan `label_snapshot` tidak berubah saat rename/arsip. Bank aktif terakhir tidak boleh diarsipkan setelah pendaftaran selesai (default konservatif OI-33). Bank terarsip tetap dapat dibaca untuk riwayat.
3. **Transaksi.** Baris baru `MANUAL` wajib bank aktif milik owner. Baris `EMAIL` hanya mendapat bank jika sumber dan pemilik terverifikasi. Baris lama tanpa bukti tetap `bank_id NULL`; tidak ada backfill tebakan.
4. **Ringkasan/analisis.** Ringkasan disimpan per `(owner, bank, bulan)`; baris legacy `NULL` dipertahankan. Analisis menyimpan `bank_id` dan dependency hash; permintaan tanpa bank tetap all-bank.
5. **Penghapusan.** FK `ON DELETE CASCADE` membersihkan sesi, identitas Google, bank, transaksi, ringkasan, perangkat, dan event notifikasi saat owner dihapus. Sweep penghapusan juga menyentuh tabel legacy yang dipertahankan (`attachments`, `budget_limits`, `budget_plans`).
6. **Retensi.** Sweep retensi default report-only; delete memerlukan `RETENTION_DELETE_ENABLED` dan konfirmasi. Baris di luar jendela 12 bulan + bulan parsial tertua tidak disentuh sampai mode delete diaktifkan.

## 6. Tabel legacy yang dipertahankan

`budget_plans`, `budget_limits`, `attachments` (hasil rename `attachments_v2`), `admin_invitations`, `admin_audit`, `sessions`, dan `account_keys` tetap ada. Route aktif untuk budget, lampiran, dan admin sudah dihapus (404), tetapi store dan data lama belum dihapus karena audit penggunaan/retensi/recovery belum selesai. `account_keys` masih dipakai autentikasi password; `sessions` adalah sisa skema lama dan tidak dipakai jalur baru.

## 7. Data legacy tanpa bank

Pada fixture upgrade `022` (2 transaksi, total 6.912 minor), hasil migrasi:

| Ukuran | Nilai |
| --- | --- |
| Transaksi | 2 |
| Total `amount_minor` | 6.912 (tidak berubah) |
| `bank_id` terisi | 0 |
| `method_code` terisi | 0 |
| Ringkasan legacy | 1, ciphertext identik, `bank_id NULL` |
| `user_banks` hasil migrasi | 0 (tidak ada tebakan) |
| Akun tanpa bank | 2 |
| `PRAGMA foreign_key_check` | bersih |

Rencana penanganan untuk PM: tampilkan data legacy sebagai “tanpa bank”, minta pengguna memilih bank saat mengedit (bukan menebak dari merchant/destination), dan catat jumlah baris yang masih NULL pada laporan operasional. Keputusan pemetaan massal belum diambil.
