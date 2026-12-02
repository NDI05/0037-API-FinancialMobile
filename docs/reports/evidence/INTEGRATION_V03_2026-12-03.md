# Integrasi backend Finance Mobile v0.3 — laporan akhir

**Tanggal:** 3 Desember 2026 WIB
**Branch integrasi:** `feat/finance-mobile-v03`
**HEAD verifikasi kode:** `0a90719` (merge QA `25537bc` dan tindak lanjut Data `0a90719`); dokumen handoff OpenAPI ditambahkan setelahnya tanpa perubahan runtime.
**Status:** backend lokal/synthetic **PASS**; gate provider, Android, staging, produksi, merge ke `main`, dan deploy **NOT RUN**.

Laporan ini merangkum integrasi empat lane. Matriks requirement terperinci ada di [`QA_ACCEPTANCE_2026-12-03.md`](QA_ACCEPTANCE_2026-12-03.md); skema ada di [`ERD_DATA_DICTIONARY_V03.md`](../../architecture/ERD_DATA_DICTIONARY_V03.md).

## 1. Urutan merge

| Urutan | Lane | Commit lane | Merge di integrasi | Isi |
| --- | --- | --- | --- | --- |
| 1 | Data & Identity | `e3f6ecf` + tindak lanjut `fec0c8f` | `18a23f7`, `0a90719` | Migrasi `023`–`029`, katalog 34 bank, onboarding atomik, scope sesi, trigger bank, tabel notifikasi |
| 2 | Gmail Integration | `965cba4` | `7fc37fb` | Gate pengirim/sumber, parser Mandiri/BRI, Jago nonaktif, bank/method pada impor, notifier delta-only |
| 3 | Domain API | `5b6566e` | `2042ca2` | Bank pada transaksi, ringkasan per bank, analisis per bank, reauth Google, preferensi/perangkat notifikasi |
| 4 | QA & Documentation | `1959ca2` (+`f13b160`) | `25537bc` | Acceptance Daftar/Login/bank/deletion, FR-53 throttle, OpenAPI + Swagger UI, traceability, ERD |

Tidak ada merge ke `main`. Tidak ada deployment, migrasi produksi, atau perubahan database nyata.

## 2. Verifikasi akhir

Dijalankan dari worktree `fm-integration` pada `0a90719`:

| Perintah | Hasil |
| --- | --- |
| `go build ./...` | PASS |
| `go vet ./...` | PASS |
| `go test ./... -count=1` | PASS — 11 paket berisi test |
| `go test ./internal/store -run 'TestFreshDatabase...|TestUpgradeFrom022...' -v` | PASS |
| `npx @redocly/cli lint internal/httpapi/openapi.json` | PASS — 0 error, 23 warning advisory |
| Swagger UI `/docs` di browser lokal | PASS — 61 operasi, 0 console error |

Bukti migrasi pada integrasi:

```text
fresh: migrations=29 catalogActive=34 importSourcesActive=5 foreignKeys=clean
upgrade: migrations=29 transactions=2 amountMinor=6912 banked=0 methoded=0 summaries=1 userBanks=0 legacyAccountsWithoutBanks=2 foreignKeys=clean
```

Test tambahan yang lulus di integrasi: `TestBankWritesBlockedDuringDeletion`, `TestPendingDeletionBlocksBankWrites`, `TestQADaftarGateAndIdempotentCompletion`, `TestQABankOwnershipIsolation`, `TestQADeletionBlocksFinanceAndReceipt`, `TestQAFR53GoogleLoginRateLimit`, `TestOpenAPICoversActualRoutes`.

## 3. Deliverable

| Deliverable | Lokasi | Status |
| --- | --- | --- |
| Traceability matrix | [`QA_ACCEPTANCE_2026-12-03.md`](QA_ACCEPTANCE_2026-12-03.md) | Selesai; PASS/PARTIAL/NOT RUN eksplisit |
| ERD dan data dictionary | [`../../architecture/ERD_DATA_DICTIONARY_V03.md`](../../architecture/ERD_DATA_DICTIONARY_V03.md) | Selesai dari migrasi `001`–`029` |
| Rencana identitas proyek | [`../../architecture/PROJECT_IDENTITY_PLAN_V03.md`](../../architecture/PROJECT_IDENTITY_PLAN_V03.md) | Inventaris selesai; **tidak ada perubahan applicationId/namespace/label/deep link/JWT** |
| Daftar migrasi | `internal/store/migrations/001.sql`–`029.sql`; ringkasan di ERD §2 | Selesai |
| Build/recovery | [`QA_ACCEPTANCE_2026-12-03.md`](QA_ACCEPTANCE_2026-12-03.md) §6 | Selesai |
| OpenAPI | `internal/httpapi/openapi.json`; [`../../specifications/contracts/FINANCE_MOBILE_V03_OPENAPI.md`](../../specifications/contracts/FINANCE_MOBILE_V03_OPENAPI.md) | Selesai |
| Swagger UI | `GET /docs`; `GET /openapi.json`; lokal `http://localhost:8080/docs` | PASS lokal |
| Bukti Gmail | [`GMAIL_IMPORT_2026-12-03.md`](GMAIL_IMPORT_2026-12-03.md) | Synthetic PASS; live NOT RUN |
| Bukti Domain | [`DOMAIN_API_2026-12-03.md`](DOMAIN_API_2026-12-03.md) | Backend PASS; provider/device NOT RUN |
| Bukti Data | [`DATA_IDENTITY_2026-12-02.md`](DATA_IDENTITY_2026-12-02.md) | Migrasi dan onboarding PASS |
| Integrasi Android | `pam-app` `536c94e` tidak diubah; endpoint lama tetap | Kompilasi/UAT NOT RUN |

## 4. Gate

| Gate | Status |
| --- | --- |
| Build/vet/test Go | PASS |
| Fresh install dan upgrade `022` | PASS |
| Contract test dan Swagger | PASS |
| Daftar/Login/bank/deletion lokal | PASS |
| Android smoke | NOT RUN — Android Studio/emulator tidak tersedia, `adb devices` kosong |
| Google/Gmail live | NOT RUN — kredensial dan akun uji belum tersedia |
| Azure AI | NOT RUN — konfigurasi/biaya belum tersedia |
| FCM delivery | NOT RUN — transport belum diimplementasikan |
| Turso staging | NOT RUN — URL/token/snapshot belum tersedia |
| Produksi/merge `main`/deploy | NOT RUN — menunggu otorisasi pemilik |

## 5. Keputusan pemilik yang masih terbuka

1. **OI-25** — perlakuan biaya transfer.
2. **OI-33** — bank terarsip, nama kustom, dan aturan bank aktif terakhir.
3. **Data legacy tanpa bank** — 2 akun/2 transaksi pada fixture; perlu keputusan pemetaan atau edit manual. Tidak ada tebakan otomatis.
4. **Jago** — bukti tambahan sebelum source diaktifkan.
5. **Provider** — konfigurasi Google/Gmail/Azure/FCM, plafon biaya, dan perangkat UAT.
6. **Identitas produk** — label tetap `PAM` atau menjadi `Finance Mobile`; keputusan package/deep link/JWT dan inkonsistensi `JWT_ISSUER` ada di [rencana identitas](../../architecture/PROJECT_IDENTITY_PLAN_V03.md). Tidak ada rename yang dijalankan.

## 6. Batas klaim

Laporan ini tidak menyatakan fitur sudah diterima produk, sudah di-UAT di perangkat, sudah berjalan di Turso/produksi, atau sudah boleh di-merge. Semua klaim hanya berlaku pada branch `feat/finance-mobile-v03` di lingkungan lokal/synthetic dengan data uji.
