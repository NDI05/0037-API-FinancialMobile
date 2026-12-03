# Kesiapan backend untuk Android — Finance Mobile v0.3

**Tanggal:** 3 Desember 2026 WIB
**Branch:** `feat/finance-mobile-v03`, baseline `d708c2a`
**Lingkup:** gate profil rilis Google-only, identitas/onboarding/bank, Gmail delta, coverage BRI/Mandiri,
Jago TRANSFER terisolasi, FCM server, audit OI-25 read-only, dan kontrak runtime OpenAPI/Swagger.
Tidak ada data produksi, database pemilik, atau mailbox nyata yang diubah.

Dokumen ini tidak memuat secret, alamat email nyata, ID transaksi/message ID, atau nominal data
pemilik. Semua angka di bawah berasal dari fixture sintetis atau hitungan agregat snapshot.

## 1. Perubahan kode

| Area | Perubahan | Bukti |
| --- | --- | --- |
| Profil rilis | `Auth.PasswordEnabled`; `APP_ENV=production` wajib `GOOGLE_SSO_ENABLED=true` dan menolak `AUTH_PASSWORD_ENABLED=true`. `POST /v1/accounts` dan `POST /v1/sessions` menjawab `404 not_found` saat password dimatikan. | `internal/config/config.go`, `internal/httpapi/handlers_auth.go`, `auth_profile_test.go` |
| Counter delta | `importHistoryMessages` mengembalikan agregat `seen/imported/duplicate/skipped`; `runDelta` dan replay pascapemulihan mencheckpoint angka itu ke `gmail_sync_jobs`. Sebelumnya impor sukses tercatat `0/0/0/0`. | `internal/gmail/worker.go`, `TestPollingDeltaRunsAfterInterval` |
| Kontrak | OpenAPI menandai rute password sebagai development/UAT dan mendokumentasikan `404` profil rilis. `.env.example`, README, kontrak SSO, dan template deploy diperbarui. | `openapi.json`, `README.md`, `GOOGLE_SSO_CONTRACT.md`, `bootstrap.sh` |

Catatan: `AUTH_PASSWORD_ENABLED` default `true` hanya untuk development/test/UAT. Pada
`APP_ENV=production` default-nya `false` dan nilai `true` membuat startup gagal.

## 2. Gate identitas dan sesi

### 2.1 Profil rilis runtime

Server `APP_ENV=production` dijalankan pada port lokal dengan secret sintetis dan Google Web Client
ID. Hasil:

| Pemeriksaan | Hasil |
| --- | --- |
| `POST /v1/accounts` | `404 not_found` |
| `POST /v1/sessions` (password) | `404 not_found` |
| `GET /v1/auth/google/nonce` | `200`, nonce 43 karakter + `expiresAt` |
| `GET /openapi.json` | `200`, 48 path / 61 operasi |

Tes konfigurasi: `TestReleaseProfileIsGoogleOnly` menolak password di produksi dan menolak profil
tanpa Google SSO. Tes HTTP: `TestReleaseProfileHidesPasswordSurface` memastikan tidak ada akun yang
terbuat dan tidak ada sesi yang diterbitkan saat rute password disembunyikan.

### 2.2 Identitas, onboarding, dan bank

Suite HTTP PASS:

- `TestGoogleOnboardingScopeGateAndCompletion` — sesi Google baru hanya boleh mengakses rute
  onboarding-safe; fitur finance/Gmail menjawab `403 onboarding_required`; completion menukar scope
  sesi yang sama menjadi `full` tanpa membuat family refresh kedua.
- `TestPasswordLoginRemainsFullSession`, `TestLegacyLinkedGoogleAccountWithoutCompletionEntersOnboarding`,
  `TestOnboardingSessionCanLogout`.
- `TestBankCatalogSearchAliasHTTP` — pencarian alias (contoh `bca` menemukan entri kanonik).
- `TestUserBankManagementAndOwnerIsolationHTTP` — isolasi bank antar-owner, rename `Bank Lain`,
  arsip dengan riwayat utuh, dan penolakan arsip bank aktif terakhir.
- `TestOnboardingSessionCannotArchiveBank`.
- `TestGoogleSSODisabledAnswers503`, `TestGoogleSSOLoginRejectsBadTokensAndNonces`,
  `TestGoogleLinkAndLoginFlow`, `TestGoogleLinkConflictDoesNotTouchOtherAccount`.
- `TestDeletionReauthRequiresLinkedGoogleIdentity` — penghapusan akun tertaut Google memerlukan
  identitas Google yang sama; identitas lain ditolak.

### 2.3 Runtime HTTP lokal

Server development terisolasi: `http://127.0.0.1:18094` (hanya lokal, bukan URL publik).
Database SQLite baru bermigrasi 32.

| Pemeriksaan | Hasil |
| --- | --- |
| `/healthz`, `/readyz` | `200` |
| `/openapi.json`, `/docs` | `200`; 48 path / 61 operasi; Swagger UI memuat `/openapi.json` |
| Register + login password (dev) | `201`; sesi `full`, `registrationRequired=false` |
| `POST /v1/transactions` tanpa `bankId` + `Idempotency-Key` | `400 bank_required` |
| `POST /v1/me/banks` katalog | `201`; replay pilihan sama `200` dengan `bankId` identik |
| `POST /v1/me/banks` `Bank Lain` | `201`; `catalogId=null`, label kustom |
| `PATCH` rename bank kustom | `200` |
| Rename bank katalog | `400 invalid_bank_selection` (hanya bank kustom yang boleh diganti nama) |
| Arsip bank kustom saat masih ada bank aktif | `200` |
| Arsip bank aktif terakhir | `409 last_active_bank` |
| Login ulang | Bank tetap ada; `registrationRequired=false`; tidak ada onboarding ulang |
| `GET /v1/onboarding/status` | `registrationCompletedAt` terisi; bank aktif terlihat |
| `GET /v1/auth/google/nonce` saat SSO mati | `503 google_sso_disabled` |
| `GET /v1/gmail/status` saat Gmail mati | `503 gmail_disabled` |

Contoh payload kanonis ada di
[`BANK_ONBOARDING_CONTRACT.md`](../../specifications/contracts/BANK_ONBOARDING_CONTRACT.md) dan
[`GOOGLE_SSO_CONTRACT.md`](../../specifications/contracts/GOOGLE_SSO_CONTRACT.md).

## 3. Gmail

### 3.1 Live OAuth

Koneksi Gmail owner A pada salinan database UAT masih ada dan `GET /v1/gmail/status` menjawab
`connected=true`. Setelah bank Mandiri+BRI ditambahkan lewat HTTP pada salinan itu, sync nyata
berakhir `sync_state=error`, `last_error_code=needs_reauth` di dalam beberapa detik. Artinya status
dan alur OAuth dapat dibaca, tetapi refresh token testing-mode tidak dapat dipakai untuk membaca
mailbox lagi.

**Status:** BLOCKED — perlu consent ulang pemilik dengan OAuth client yang sama. Tidak ada email
baru yang dibaca dan tidak ada data pemilik yang diubah.

### 3.2 Delta fake-provider end-to-end

Fixture memakai raw EML Mandiri BI-FAST valid (bukan body sintetis), pada database baru:

| Tahap | Transaksi | Nominal total | Counter DELTA |
| --- | --- | --- | --- |
| Baseline 1 email | 1 | Rp102.500 (pokok Rp100.000 + biaya Rp2.500) | — |
| Satu email baru + sync manual | 2 | Rp230.000 | `seen=1, imported=1, duplicate=0` |
| Replay sync | 2 | Rp230.000 | `seen=1, imported=0, duplicate=1` |

Import job per bulan juga mencatat `matched=1/imported=1` lalu `matched=1/duplicate=1`. Perbaikan
counter membuat `gmail_sync_jobs` konsisten dengan `import_jobs`; tes regresi memeriksa kedua tahap
dan memastikan replay tidak menambah baris.

### 3.3 Backfill dan replay

Backfill satu email yang sama menghasilkan satu transaksi dan cursor berpindah ke history ID baru.
Replay tidak menambah transaksi. Backfill/recovery tetap tidak memanggil notifier delta
(`TestDeltaNotifierOnlyAfterCommittedDeltaImport`).

## 4. Coverage bank

Fixture gabungan pada database baru: 4 email → 4 transaksi, total **Rp310.000**.

| Bank | Metode | Jumlah baris | Nominal |
| --- | --- | --- | --- |
| BRI | QRIS | 1 | Rp55.000 |
| BRI | TRANSFER (sesama BRI) | 1 | Rp90.000 |
| BRI | BI_FAST (antarbank) | 1 | Rp62.500 (Rp60.000 + Rp2.500) |
| Mandiri | BI_FAST | 1 | Rp102.500 (Rp100.000 + Rp2.500) |

Replay seluruh halaman history: `seen=4, imported=0, duplicate=4`, total tetap Rp310.000 dan tidak
ada baris baru. Biaya tidak pernah menjadi transaksi kedua.

**Status live:** BRI QRIS/transfer/BI-FAST dan Mandiri BI-FAST dari mailbox berotorisasi **NOT RUN**.
Bukti di atas adalah fixture sintetis, bukan klaim email nyata.

## 5. Jago TRANSFER terisolasi

Database uji baru; setelah migrasi 32, hanya `bank_jago` metode `TRANSFER` yang diaktifkan lewat SQL
di database uji. `QRIS` tetap `active=0`. Database bersama, database UAT asli, dan produksi tidak
disentuh.

| Tahap | Hasil |
| --- | --- |
| Backfill 2 email (sukses + rekening sendiri) | 1 transaksi `TRANSFER` Rp75.000; 1 skip `own_account_transfer` |
| Counter job backfill | `seen=2, imported=1, skipped=1` |
| Delta replay #1 | `seen=2, imported=0, duplicate=1, skipped=1`; total tetap 1 transaksi |
| Delta replay #2 | Sama; tidak ada baris baru |
| Source Jago QRIS | Tetap `active=0` |

Hold migrasi `032` tetap berlaku. Aktivasi Jago live memerlukan keputusan pemilik terpisah.

## 6. FCM server

Suite `internal/push`, `internal/store`, `internal/httpapi`, dan `internal/gmail` PASS:

| Perilaku | Bukti |
| --- | --- |
| Event hanya dibuat untuk batch delta yang sudah commit | `TestDeltaNotifierOnlyAfterCommittedDeltaImport` |
| Satu event + satu delivery per batch; retry tidak menduplikasi | `TestNotificationPreferencesDevicesAndDeltaEvents` |
| Preferensi default mati; opt-in wajib `noticeVersion`; opt-out menghentikan event baru | test yang sama |
| Device idempoten per `(owner, installId)`; token tidak dikembalikan | test yang sama |
| Worker mengirim payload hanya berisi jumlah transaksi | `TestDrainSendsCountOnlyNotification`, `TestNotificationForCountNeverCarriesFinancialDetail` |
| Retry transien berbatas dan pembatalan permanen | `TestDrainSchedulesBoundedRetryForTransientFailure`, `TestDrainCancelsPermanentFailureAndExhaustedAttempts` |
| FCM HTTP v1 mengembalikan provider ref; token permanen diklasifikasi | `TestFCMSenderPostsNotificationAndReturnsProviderRef`, `TestFCMSenderClassifiesPermanentTokenFailures` |
| Service account JWT ditukar dan di-cache; kredensial rusak ditolak | `TestServiceAccountTokenSourceExchangesAndCachesAssertion`, `TestServiceAccountTokenSourceRejectsMalformedCredentials` |
| Delivery store mendekripsi token dan melacak status retry | `TestNotificationDeliveriesDecryptTokenAndTrackRetryState` |

**Status live:** BLOCKED/NOT RUN. Tidak ada service account FCM backend, token perangkat sah, atau
`google-services.json`; Firebase `pam-recap` belum memiliki aplikasi Android. Tidak ada klaim
pengiriman nyata.

## 7. Audit OI-25 read-only

`cmd/pam-audit -report oi25` dijalankan pada salinan snapshot schema 32 dengan mode read-only
(`mode=ro`, `query_only=ON`). Dua run identik:

| Metrik | Nilai |
| --- | --- |
| Baris `EMAIL` dipindai | 1.655 |
| Kandidat koreksi | 0 |
| Baris dikecualikan | 0 |
| Baris legacy tanpa bank | 1.665 |
| Grup `bank_id` NULL | 6 |
| Summary/analisis terdampak | 0 / 0 |
| Perubahan data | 0; SHA-256 file DB sama sebelum/sesudah |

Tidak ada bank yang ditebak dan tidak ada histori yang dikoreksi. Koreksi data nyata, bila nanti
diperlukan, harus berupa migrasi idempoten terpisah dengan otorisasi pemilik.

## 8. Migrasi dan verifikasi build

| Pemeriksaan | Hasil |
| --- | --- |
| Migrasi baru pada sesi ini | Tidak ada |
| Fresh database | 32 migrasi; 5 source impor aktif; Jago TRANSFER/QRIS inactive |
| Upgrade `022 → 32` dan `029 → 32` | PASS pada bukti sebelumnya; data/transaksi dipertahankan |
| `go build ./...` | PASS |
| `go vet ./...` | PASS |
| `go test ./... -count=1` | PASS seluruh paket (analysis, audit, auth, categoryllm, config, crypto, finance, gmail, httpapi, llm, push, retention, store) |
| OpenAPI | 48 path / 61 operasi; tes route/spec dan Swagger PASS |

## 9. Endpoint utama untuk Android

| Metode | Path | Catatan |
| --- | --- | --- |
| `GET` | `/v1/auth/google/nonce` | Nonce sekali pakai sebelum meminta ID token |
| `POST` | `/v1/auth/google` | Body `{idToken, nonce}`; sesi baru bisa `onboarding` |
| `POST` | `/v1/auth/google/link` | Menautkan identitas Google ke sesi |
| `POST` | `/v1/sessions/refresh` | Rotasi refresh family |
| `DELETE` | `/v1/sessions` | Logout dan cabut sesi |
| `GET` | `/v1/me` | Profil, `bankCount`, scope, status pendaftaran |
| `GET` | `/v1/onboarding/status` | Status dan bank yang sudah dipilih |
| `POST` | `/v1/onboarding/complete` | Body `{banks:[...], gmailChoice:"CONNECT"\|"SKIP"}` |
| `GET` | `/v1/banks/catalog?q=&limit=&cursor=` | Katalog terkurasi + alias |
| `GET`/`POST` | `/v1/me/banks` | Daftar/tambah bank; kustom memakai `customName` |
| `PATCH` | `/v1/me/banks/{bankId}` | Rename bank kustom atau arsip |
| `GET` | `/v1/transactions?monthId=&bankId=` | Daftar transaksi |
| `POST` | `/v1/transactions` | Wajib `Idempotency-Key`; manual wajib `bankId` |
| `GET`/`PUT` | `/v1/summaries/{monthID}?bankId=` | Ringkasan per bank |
| `GET`/`POST` | `/v1/analyses` | Analisis per bank |
| `GET` | `/v1/gmail/status` | Status koneksi dan `needs_reauth` |
| `POST` | `/v1/gmail/connect/start` | URL consent; butuh bank pertama |
| `POST` | `/v1/gmail/sync` | Sync manual; bisa coalesced |
| `GET`/`POST` | `/v1/me/devices` | Registrasi token FCM |
| `GET`/`PUT` | `/v1/me/notification-preferences` | Opt-in + `noticeVersion` |

Contoh request/response lengkap ada di kontrak dan Swagger. Semua rute terlindungi memakai
`Authorization: Bearer <accessToken>`; `ownerId` tidak pernah dikirim di body.

## 10. Aturan sesi dan konfigurasi Android minimum

- Access token: default 900 detik, batas config 60–900 detik.
- Refresh token: default 30 hari; refresh merotasi family dan sesi lama tidak dapat dipakai ulang.
- Scope: `onboarding` hanya untuk rute onboarding-safe; rute lain menjawab `403 onboarding_required`.
  Setelah completion, scope sesi yang sama menjadi `full` (tanpa family refresh kedua).
- Token kedaluwarsa/claim tidak cocok: `401`; sesi yang dicabut: `401 session_stale`/`unauthorized`.
- Semua penulisan transaksi memerlukan `Idempotency-Key`.
- Base URL Android: `http://127.0.0.1:18094` hanya untuk UAT lokal; URL HTTPS publik belum tersedia.
- Google: Web Client ID backend dipakai Android sebagai `serverClientId`; alur nonce → ID token →
  `POST /v1/auth/google`.
- Gmail: redirect backend dan deep link `pam://gmail/connected` (lihat kontrak Gmail).
- FCM: `google-services.json` Android, project ID + service account backend, izin notifikasi runtime.
- Release build: `AUTH_PASSWORD_ENABLED=false`, `GOOGLE_SSO_ENABLED=true`, access TTL ≤900 detik.

## 11. Matriks status

| Item | Status | Catatan |
| --- | --- | --- |
| Gate rilis Google-only | PASS | Tes config/HTTP + runtime produksi 404 |
| Identitas/onboarding/bank HTTP | PASS | Suite + runtime lokal |
| Google SSO/link/reauth | PASS | Verifier/JWKS uji; login perangkat nyata NOT RUN |
| Gmail delta + counter | PASS | Fake provider; 1 email baru → 1 transaksi, replay duplikat |
| Gmail live | BLOCKED | `needs_reauth`; perlu consent ulang pemilik |
| Coverage BRI/Mandiri | PASS (fixture) | 4 email → Rp310.000; live NOT RUN |
| Jago TRANSFER | PASS (DB uji) | Hanya TRANSFER aktif di DB uji; QRIS tetap inactive |
| FCM server | PASS (fake/httptest) | Event/queue/retry/provider ref; live BLOCKED |
| OI-25 read-only | PASS | 0 kandidat, 0 perubahan, dua run identik |
| Build/vet/test | PASS | `go test ./... -count=1` |
| OpenAPI/Swagger runtime | PASS | 48 path / 61 operasi |
| Fresh/upgrade migrasi 32 | PASS | Tidak ada migrasi baru |
| URL backend publik | NOT RUN | Butuh deploy + otorisasi pemilik |
| Android device UAT | NOT RUN | Lane terpisah; butuh perangkat dan backend publik |
| Merge/deploy/data produksi | BLOCKED | Menunggu otorisasi pemilik |

## 12. Perintah verifikasi

```bash
cd .worktrees/fm-integration
go build ./...
go vet ./...
go test ./... -count=1
go test ./internal/gmail -run TestPollingDeltaRunsAfterInterval -count=1 -v
go test ./internal/push -count=1 -v
go run ./cmd/pam-audit -db <snapshot-schema-32> -report oi25
```

## 13. Batas bukti

- Semua bukti Gmail/BRI/BI-FAST/Jago di atas memakai fixture sintetis dan database uji terisolasi,
  bukan mailbox atau data pemilik.
- Salinan database UAT hanya dibaca; tidak ada perubahan pada database asli.
- Jago TRANSFER tidak diaktifkan pada database bersama/produksi; `032` tetap menahan Jago.
- FCM tidak mengirim notifikasi nyata karena tidak ada service account dan token perangkat sah.
- URL `127.0.0.1:18094` bersifat sementara dan tidak dapat diakses Android perangkat fisik.
- Merge, deploy, aktivasi Jago live, koreksi OI-25, dan perubahan data produksi memerlukan
  otorisasi pemilik terpisah.
