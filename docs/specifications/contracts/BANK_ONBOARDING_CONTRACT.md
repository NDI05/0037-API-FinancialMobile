# Bank Onboarding Contract

> Status: implemented on branch `feat/fm-data` (basis `main` `dda75ba`). Migrations `023`–`029` preserve data from `022`; `025` rebuilds `summaries` without dropping rows. Finance Mobile v0.3 SRS §3.1–3.2, FR-01–05/81–87/92/95, dan DR-01/06/08 menjadi acuan perilaku.

Dokumen ini menjelaskan identitas onboarding, katalog bank terkurasi, pemilihan bank pemilik, dan
penguncian rute berdasarkan scope sesi. Semua route terlindungi mengambil `ownerID` dari sesi
terautentikasi; body tidak pernah boleh memuat `ownerId`.

## Scope sesi

| Scope | Arti | Akses |
| --- | --- | --- |
| `onboarding` | Identitas Google baru / pendaftaran belum selesai | Hanya route onboarding-safe |
| `full` | Pendaftaran selesai | Seluruh route finance, Gmail, AI, dan penghapusan |

Access token membawa claim `scope`. `authenticate` membandingkan claim itu dengan
`auth_sessions.scope` di database; ketidakcocokan menghasilkan `401 session_stale`. Token lama
tanpa `scope` ditolak. Migrasi `023` memberi seluruh sesi lama default `full`.

### Route onboarding-safe (`authed`)

- `GET /v1/me`
- `GET /v1/banks/catalog`
- `GET /v1/me/banks`
- `POST /v1/me/banks`
- `PATCH /v1/me/banks/{bankId}` (arsip ditolak selama scope `onboarding`)
- `GET /v1/onboarding/status`
- `POST /v1/onboarding/complete`
- `POST /v1/auth/google/link`
- `DELETE /v1/sessions`
- `GET /v1/fingerprint-key`

Route finance/Gmail/AI/penghapusan memakai `authedFull`; scope `onboarding` mendapat
`403 onboarding_required`. Gmail baru dapat dihubungkan setelah bank pertama tersimpan.

## Katalog bank

### `GET /v1/banks/catalog?q=&limit=&cursor=`

- `q` mencocokkan `display_name`, `stable_code`, dan alias tanpa membedakan huruf besar/kecil.
- `limit` 1–100, default 50. `cursor` adalah offset halaman; cursor tidak valid → `400 invalid_request`.
- Hanya entri `active = 1` yang tampil. Sumber data adalah snapshot terkurasi `bank_catalog`
  (bukan panggilan remote saat pemilih dibuka).
- `importSupport` diturunkan dari baris `bank_import_sources` yang aktif, terpisah dari pemilihan bank.

`200`:

```json
{
  "items": [{
    "id": "bank_mandiri",
    "stableCode": "MANDIRI",
    "displayName": "Bank Mandiri",
    "aliases": ["mandiri", "bank mandiri", "livin", "livin by mandiri"],
    "catalogRevision": 1,
    "active": true,
    "importSupport": {"manual": true, "qris": true, "transfer": false, "biFast": true}
  }],
  "nextCursor": null
}
```

## Bank pemilik

Bentuk bank:

```json
{
  "bankId": "ub_...",
  "catalogId": "bank_mandiri",
  "stableCode": "MANDIRI",
  "displayName": "Bank Mandiri",
  "customName": null,
  "labelSnapshot": "Bank Mandiri",
  "selectedAt": "2026-12-02T10:00:00Z",
  "archivedAt": null,
  "isActive": true,
  "importSupport": {"manual": true, "qris": true, "transfer": false, "biFast": true}
}
```

Bank kustom (`Bank Lain`) memakai `catalogId: null`, `stableCode: null`,
`displayName = customName`, dan `importSupport` hanya `manual: true`.

### `GET /v1/me/banks?includeArchived=false`

`200 {"items":[...]}`. Default hanya bank aktif.

### `POST /v1/me/banks`

Body: `{"catalogId":"bank_mandiri"}` **atau** `{"customName":"Koperasi Contoh"}`. Persis satu field
harus diisi; nama kustom 1–80 karakter setelah trim. Operasi idempoten: pilihan katalog yang sama
atau label kustom yang sama mengembalikan baris yang sama (`200`), pilihan baru `201`. Menambahkan
kembali bank yang diarsipkan memakai `bankId` lama dan mengaktifkannya kembali.

### `PATCH /v1/me/banks/{bankId}`

Body: `{"customName":"Nama Baru"}` dan/atau `{"archived":true|false}`. Hanya bank kustom yang boleh
diganti namanya. Bank milik pemilik lain menjawab `404 not_found` (tidak membedakan “tidak ada” dan
“milik orang lain”). Sesi `onboarding` tidak boleh mengarsipkan bank
(`403 onboarding_required`). Mengarsipkan bank aktif terakhir dari akun yang sudah menyelesaikan
pendaftaran menjawab `409 last_active_bank`.

## Onboarding

### `GET /v1/onboarding/status`

`200`:

```json
{"registrationRequired": true, "registrationCompletedAt": null, "banks": []}
```

### `POST /v1/onboarding/complete`

Body:

```json
{
  "banks": [{"catalogId": "bank_mandiri"}, {"customName": "Koperasi Contoh"}],
  "gmailChoice": "SKIP"
}
```

`gmailChoice` opsional (`CONNECT`/`SKIP`) dan **bukan** consent Gmail atau AI. Consent tetap dicatat
terpisah lewat alur Gmail setelah masuk Beranda.

`200`:

```json
{
  "registrationCompleted": true,
  "registrationCompletedAt": "2026-12-02T10:05:00Z",
  "sessionScope": "full",
  "accessToken": "...",
  "accessExpiresAt": "2026-12-02T10:20:00Z",
  "banks": [ ... ]
}
```

- Seluruh pilihan divalidasi lebih dulu; bank, timestamp pendaftaran, dan scope sesi ditulis dalam
  **satu transaksi**. Pilihan kedua yang tidak valid membatalkan pilihan pertama.
- Minimal satu bank pada penyelesaian pertama; nol bank → `400 onboarding_bank_required`.
- Katalog tidak dikenal/nonaktif, nama kustom kosong/terlalu panjang, atau dua field sekaligus →
  `400 invalid_bank_selection`.
- Request ulang setelah sukses mengembalikan timestamp dan daftar bank yang sama tanpa duplikasi,
  serta menerbitkan access token `full` baru untuk sesi yang sama.
- Refresh token tidak berubah dan tidak dibuat ulang. Sesudah scope naik, access token `onboarding`
  lama menjadi `401 session_stale`; klien harus memakai access token dari respons ini.

## Respons sesi

`POST /v1/auth/google`:

- Identitas baru: akun dibuat dengan `registration_completed_at = NULL`; respons menambahkan
  `registrationRequired: true`, `sessionScope: "onboarding"`, `registrationCompletedAt: null`,
  `banks: []`, tetap dengan `googleLinked: true`.
- Identitas tertaut: scope mengikuti status pendaftaran akun. Akun yang sudah selesai mendapat
  `registrationRequired: false`, `sessionScope: "full"`, timestamp, dan ringkasan bank aktif.
- Akun Google lama yang tertaut sebelum migrasi tetap `NULL` dan masuk onboarding pada login
  berikutnya (lihat bagian legacy).

`POST /v1/sessions` (password) tetap login normal: `registrationRequired: false`,
`sessionScope: "full"`, `registrationCompletedAt` terisi, dan `banks` berisi bank aktif (bisa kosong).
Akun password lama yang belum punya timestamp diselesaikan pada login ini tanpa mengarang bank.

`POST /v1/sessions/refresh` mempertahankan scope dari baris sesi dan menambahkan `sessionScope`.
Refresh token onboarding tetap menghasilkan access token onboarding sampai pendaftaran selesai.

`GET /v1/me` menambahkan `registrationRequired`, `registrationCompletedAt`, `sessionScope`, dan
`bankCount`.

## Error

| HTTP | Code | Kondisi |
| --- | --- | --- |
| 400 | `onboarding_bank_required` | `banks` kosong saat pendaftaran belum selesai |
| 400 | `invalid_bank_selection` | Katalog tidak aktif/tidak ada, kustom tidak valid, dua field sekaligus |
| 403 | `onboarding_required` | Sesi onboarding memanggil route full atau mengarsipkan bank |
| 404 | `not_found` | Bank tidak ada atau milik pemilik lain; sesi hilang |
| 409 | `last_active_bank` | Arsip bank aktif terakhir setelah pendaftaran selesai |
| 401 | `session_stale` | Scope token ≠ scope sesi, sesi dicabut/kedaluwarsa, atau role berubah |

## Migrasi dan data legacy

| Versi | Isi |
| --- | --- |
| `023` | `users.registration_completed_at`, `auth_sessions.scope`, katalog 33 bank, `user_banks`, `bank_import_sources` |
| `024` | `transactions.bank_id`, `transactions.method_code`, index bank/bulan, trigger owner/manual/method |
| `025` | Rebuild `summaries` dengan `bank_id` nullable + unique expression index; `analyses.bank_id` |
| `026` | Preferensi notifikasi, registrasi perangkat, event, relasi event-transaksi, delivery |
| `027` | Index pencarian katalog, status onboarding, dan isolasi pemilik |
| `028` | Backfill `registration_completed_at` untuk akun password lama tanpa identitas Google |
| `029` | Trigger yang menolak perubahan baris menjadi `MANUAL` tanpa bank |

- Transaksi lama **tidak** diberi bank tebakan; `bank_id` dan `method_code` tetap `NULL`. Ringkasan
  dan analisis lama juga tetap `NULL`.
- Akun password lama tanpa identitas Google dianggap selesai agar login lama tidak berubah. Akun
  yang punya identitas Google tetap `NULL` agar login Google berikutnya melewati pemilihan bank
  eksplisit; tidak ada bank yang ditebak dari riwayat transaksi.
- Trigger `024` menolak transaksi `MANUAL` tanpa bank, bank milik pemilik lain, dan method di luar
  `QRIS`/`TRANSFER`/`BI_FAST` (atau `NULL` legacy). Trigger `029` menutup jalur update yang mengubah
  baris menjadi `MANUAL` tanpa bank. Validasi Go setara tersedia lewat
  `store.ValidateTransactionMethodCode`.
- `store.CountLegacyAccountsWithoutBanks` hanya alat audit/evidence.

## OI-33 — arsip bank aktif terakhir

Status produk OI-33 belum final. Default konservatif yang diterapkan: akun yang sudah menyelesaikan
pendaftaran **tidak boleh** mengarsipkan bank aktif terakhirnya (`409 last_active_bank`). Sesi
onboarding tidak boleh mengarsipkan bank sama sekali. Perubahan keputusan OI-33 cukup mengubah guard
di `UpdateUserBank`/handler; skema tidak perlu berubah.

## Dukungan impor

| Bank | QRIS | TRANSFER | BI_FAST | Status |
| --- | --- | --- | --- | --- |
| Mandiri | aktif | belum | aktif | Bukti parser Livin (`gmail-livin-v3`) |
| BRI | aktif | aktif | aktif | Fixture + gerbang parser (`gmail-bri-v1`) |
| Jago | **nonaktif** | **nonaktif** | belum | Fixture ambigu: tidak ada penanda QRIS dan tidak ada penanda sukses/referensi eksplisit pada transfer |

Dukungan impor tidak pernah diaktifkan oleh pemilihan bank. Baris `bank_import_sources` disimpan
terpisah dan hanya domain pengirim produksi (`bankmandiri.co.id`, `bri.co.id`, `jago.com`) yang
di-seed; domain fixture `.example` hanya boleh masuk lewat konfigurasi parser di test.

## Isolasi pemilik

- Semua query bank memakai `owner_id` dari sesi.
- `user_banks` memakai PK `(owner_id, bank_id)` dan unique parsial `(owner_id, catalog_id)`.
- Trigger transaksi memeriksa `user_banks(owner_id, bank_id)` untuk insert dan update
  `owner_id`/`bank_id`; pelanggaran → `transaction_bank_owner_mismatch`.
- Tidak ada route yang menerima `ownerId` dari body.
