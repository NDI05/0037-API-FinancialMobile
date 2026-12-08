# Backend Finance Mobile

Repositori layanan Go untuk Finance Mobile. Kode aplikasi ada di `cmd/` dan `internal/`; dokumen produk, kontrak, operasi, dan laporan dipisahkan di `docs/`.

- Proyek Android: [NDI05/0037_FinancialMobile](https://github.com/NDI05/0037_FinancialMobile)
- Register revisi Android: [SRS dan keputusan produk](https://github.com/NDI05/0037_FinancialMobile/blob/main/docs/product/SRS_PROJECT_REVISION_REGISTER.md) · kandidat SRS v0.8: [DOCX](https://github.com/NDI05/0037_FinancialMobile/blob/main/docs/specifications/PAM_SRS_v0.8_Personal_Finance.docx) / [PDF](https://github.com/NDI05/0037_FinancialMobile/blob/main/docs/specifications/PAM_SRS_v0.8_Personal_Finance.pdf)
- Kontrak endpoint yang dipelihara: [Gmail API](docs/specifications/contracts/GMAIL_API_CONTRACT.md) dan [Google SSO](docs/specifications/contracts/GOOGLE_SSO_CONTRACT.md)
- Riwayat kerja: [progres](docs/reports/progress/PROGRESS.md) · [sprint](docs/reports/sprints/SPRINTS.md)

## Backend Finance Mobile v0.3

Branch `feat/finance-mobile-v03` pada kandidat fungsional `4c776dc` sudah diverifikasi untuk
pengujian HTTP lokal. SRS Finance Mobile v0.3 di workspace Android menjadi acuan produk. Dokumen
lama di bawah membantu menelusuri riwayat pengembangan.

- [Mulai menguji API dan Swagger](docs/specifications/contracts/FINANCE_MOBILE_V03_OPENAPI.md)
- [Bukti validasi final kandidat `4c776dc`](docs/reports/evidence/FINAL_VALIDATION_4c776dc_2026-12-03.md)
- [Bukti kesiapan backend v0.3](docs/reports/evidence/BACKEND_ANDROID_READINESS_2026-12-03.md)
- [Bukti pengujian Gmail langsung sebelumnya](docs/reports/evidence/LIVE_VALIDATION_V03_2026-12-03.md)

Branch fitur v0.3 menjalankan perilaku berikut:

- Profil rilis (`APP_ENV=production`) mewajibkan `GOOGLE_SSO_ENABLED=true` dan menolak `AUTH_PASSWORD_ENABLED=true`. `POST /v1/accounts` dan `POST /v1/sessions` menjawab `404` pada profil rilis; jalur email/kata sandi hanya tersedia di development/test/UAT untuk kompatibilitas.
- Penghapusan workspace meminta reautentikasi Google dari identitas yang sama untuk akun tertaut. Fallback password hanya berlaku untuk akun legacy pada profil non-Google-only.
- Transaksi, ringkasan, dan analisis memiliki dimensi bank pilihan (`bankId`); katalog bank, pengelolaan bank pemilik, coverage impor per bank, dan event notifikasi delta tersedia di backend. Widget Android belum termasuk tahap backend ini.
- Sinkronisasi Gmail berjalan dengan polling sebagai default; Pub/Sub tersedia hanya sebagai mode rollback opt-in. Transport FCM bersifat opt-in dan tidak mengklaim pengiriman tanpa service account.

Dokumen konsolidasi API v0.4 lama adalah draf review historis, disimpan di [arsip](docs/archive/legacy/API_CONTRACT_v0.4_REVIEW_DRAFT.md); dokumen itu bukan kontrak lengkap runtime saat ini.

## Progres mingguan (Weekly Progress)

Ringkasan milestone mingguan; rincian dan status historis ada di [laporan sprint](docs/reports/sprints/SPRINTS.md). Riwayat awal sebagian direkonstruksi dari Git.

- **16–22 November 2026:** fondasi backend Go (auth, transaksi, kategori, dan job impor) serta batas privasi/provenance awal; contoh milestone [d26923e](https://github.com/NDI05/0037-Backend-Financial/commit/d26923e) dan [6d9be5a](https://github.com/NDI05/0037-Backend-Financial/commit/6d9be5a).
- **23–29 November 2026:** repo Go berdiri sendiri pada [327d876](https://github.com/NDI05/0037-Backend-Financial/commit/327d876); Gmail polling, SSO, retensi, koreksi satuan nominal, dan CI/deploy host dengan rollback diteruskan, termasuk [d42d7c4](https://github.com/NDI05/0037-Backend-Financial/commit/d42d7c4) dan [54618f9](https://github.com/NDI05/0037-Backend-Financial/commit/54618f9) (25 Nov WIB). Catatan implementasi tidak berarti SRS berikutnya sudah diterapkan.
- **30 November 2026:** dokumentasi dipisahkan per area, peran, progres, dan sprint. Tidak ada gate deploy/UAT yang diulang dalam pekerjaan dokumentasi ini.

## Mulai lokal

Go **1.27.4**. Pilih GOROOT yang sudah ada, atau gunakan toolchain di `.toolchain/go` bila tersedia. `scripts/go.sh` memilih `PAM_GOROOT`, lalu `.toolchain/go`, lalu `go` pada `PATH`.

```bash
export PAM_GOROOT=/path/to/go1.27.4
./scripts/go.sh version
```

### Build, test, vet

```bash
./scripts/go.sh build ./...
./scripts/go.sh vet ./...
./scripts/go.sh test ./... -count=1
./scripts/go.sh test -race ./...
./scripts/go.sh build -o bin/pam-api ./cmd/api
```

CI menjalankan vet dan test pada push/PR melalui [`.github/workflows/ci.yml`](.github/workflows/ci.yml).

### Menjalankan server

```bash
cp .env.example .env
# Isi .env hanya dengan konfigurasi lokal; jangan commit.
set -a; . ./.env; set +a
./scripts/go.sh run ./cmd/api
```

`DATABASE_URL` dapat memakai `file:...` untuk SQLite lokal atau `libsql://...` untuk Turso. `DATABASE_AUTH_TOKEN` dibaca dari environment privat. Jangan memasukkannya ke APK, Git, log, atau laporan. Untuk UAT lokal, port umum adalah `18090`; periksa `APP_ENV` dan `PORT` di profil yang dipakai.

- Liveness: `GET /healthz`
- Kesiapan database: `GET /readyz`
- OpenAPI 3.0.3: `GET /openapi.json` (sumber: [`internal/httpapi/openapi.json`](internal/httpapi/openapi.json))
- Swagger UI lokal: <http://localhost:8080/docs>
- Detail konfigurasi: [`.env.example`](.env.example) dan [panduan Gmail](docs/operations/GMAIL_API_SETUP.md)

## Integrasi Gmail dan SSO

Gmail memakai Gmail API dengan scope baca saja (`gmail.readonly`). Mode `polling` adalah default dan membaca delta secara berkala selama proses backend berjalan. Backfill memakai jendela maksimum 12 bulan. Sinkron manual menambahkan pekerjaan durable; ia tidak menjalankan impor sinkron di request. Pub/Sub/`users.watch` hanya aktif bila `GMAIL_MODE=push` dan konfigurasi terkait tersedia.

Google SSO memverifikasi ID token dan menerbitkan sesi Finance Mobile. Profil rilis bersifat Google-only: `APP_ENV=production` menolak konfigurasi tanpa Google SSO dan menolak `AUTH_PASSWORD_ENABLED=true`; rute password lama menjawab `404`. Profil development/test dapat mempertahankan `AUTH_PASSWORD_ENABLED=true` untuk fixture dan UAT. Perilaku terbaru dan keterbatasan per endpoint tercatat di [kontrak SSO](docs/specifications/contracts/GOOGLE_SSO_CONTRACT.md) dan [kontrak Gmail](docs/specifications/contracts/GMAIL_API_CONTRACT.md).

## Deploy

- Docker: [`Dockerfile`](Dockerfile)
- Render Blueprint: [`render.yaml`](render.yaml)
- Ubuntu VM dengan systemd + Caddy: [`docs/operations/FREE_HOST_DEPLOYMENT.md`](docs/operations/FREE_HOST_DEPLOYMENT.md)
- Workflow deploy host: [`.github/workflows/deploy-host.yml`](.github/workflows/deploy-host.yml)

Push yang hanya berisi perubahan Markdown, `docs/**`, `README.md`, atau `AGENTS.md` tidak menjalankan deploy otomatis. Manual dispatch tetap tersedia. Deploy nyata, migrasi database, dan perubahan kredensial memerlukan operasi terpisah dan bukti pada profil tujuan. Laporan UAT lama tetap snapshot bertanggal; cek kondisi aktual sebelum bertindak.

## Peta dokumentasi

| Area | Lokasi |
|---|---|
| Mandat PM, SE, QA, auditor | [`docs/agents/`](docs/agents/README.md) |
| Product scope dan CR | [`docs/product/`](docs/product/README.md) |
| Kontrak dan spesifikasi | [`docs/specifications/`](docs/specifications/README.md) |
| Arsitektur | [`docs/architecture/`](docs/architecture/README.md) |
| Setup dan operasi | [`docs/operations/`](docs/operations/README.md) |
| Progres, sprint, delivery, review, evidence | [`docs/reports/`](docs/reports/README.md) |
| Draft dan catatan historis | [`docs/archive/`](docs/archive/README.md) |

## Struktur source

```text
cmd/api                  bootstrap HTTP service
cmd/pam-admin            CLI ops legacy; bukan API produk
cmd/pam-privacy          audit read-only dan pembatalan satu request hapus (dry-run default)
internal/config          environment dan pemeriksaan konfigurasi
internal/auth            password, JWT, refresh, Google identity
internal/store           database/sql, query, dan migrations
internal/httpapi         route, middleware, handler, validation
internal/gmail           Gmail API, parser Livin, polling worker
internal/categoryllm     Azure Foundry classifier dan kontrol budget
internal/analysis        snapshot analisis
internal/retention       kebijakan jendela retensi
internal/finance         kalkulasi deterministik
fixtures/interop         fixture sintetis kompatibilitas format
scripts                  launcher Go dan smoke script
```

## Data dan rahasia

- Simpan OAuth secrets, refresh token, JWT/encryption keys, token Turso, dan kredensial Azure di environment privat atau secret manager.
- Jangan simpan email penuh, PAN, nomor referensi, Gmail message ID mentah, atau isi email di log/dokumen.
- `fixtures/interop/` berisi fixture sintetis. Jangan menaruh ekspor transaksi asli ke repository.
