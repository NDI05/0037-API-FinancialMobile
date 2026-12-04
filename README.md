# Finance Mobile — API

Backend Go untuk autentikasi Google, pencatatan transaksi per bank, dan impor notifikasi transaksi dari Gmail.

[Repositori Android](https://github.com/NDI05/0037_FinancialMobile) · [Swagger UAT](https://pam-70-153-86-163.sslip.io/docs)

## Cakupan

- Kelola bank, transaksi, kategori, ringkasan, dan analisis melalui REST API.
- Catat pemasukan secara manual. Impor Gmail membaca notifikasi QRIS dan transfer keluar yang berhasil pada format bank yang didukung.
- Jalankan sinkronisasi Gmail dan antrean notifikasi sesuai konfigurasi lingkungan.

## Pratinjau Swagger

<img src="docs/operations/assets/swagger-ringkasan.png" alt="Swagger UI Finance Mobile v0.3 dari server lokal" width="810">

## Teknologi

Go 1.27.4, SQLite untuk pengembangan lokal, dan libSQL/Turso untuk lingkungan terkonfigurasi. Kontrak HTTP memakai OpenAPI 3.0.3.

<a id="menjalankan-server"></a>

## Mulai cepat

Dengan Go tersedia, jalankan dari root repo.

```bash
finance_mobile_dev_dir="$(mktemp -d)"
APP_ENV=development PORT=8080 DATABASE_URL="file:$finance_mobile_dev_dir/finance-mobile.db" \
  GMAIL_ENABLED=false FCM_ENABLED=false LLM_PROVIDER=fake CATEGORY_LLM_ENABLED=false \
  ./scripts/go.sh run ./cmd/api
```

Buka [Swagger lokal](http://localhost:8080/docs) atau cek readiness.

```bash
curl -fsS http://localhost:8080/readyz
```

Contoh kelompok endpoint Transaksi pada Swagger lokal.

<img src="docs/operations/assets/swagger-transaksi.png" alt="Endpoint daftar, tambah, baca, ubah, dan hapus transaksi di Swagger" width="810">

## Pengujian

```bash
./scripts/go.sh build ./...
./scripts/go.sh vet ./...
./scripts/go.sh test ./... -count=1
```

Lihat lingkungan dan hasil uji pada [laporan kesiapan rilis](docs/reports/evidence/QA_RELEASE_READINESS_2026-12-04.md).

## Dokumentasi

| Kebutuhan | Rujukan |
|---|---|
| Endpoint dan contoh permintaan | [Kontrak API](docs/specifications/contracts/FINANCE_MOBILE_V03_OPENAPI.md) · [OpenAPI JSON](internal/httpapi/openapi.json) |
| Konfigurasi layanan | [Contoh konfigurasi](.env.example) · [Gmail](docs/operations/GMAIL_API_SETUP.md) · [FCM](docs/operations/FCM_DELIVERY.md) |
| Deployment | [Panduan host](docs/operations/FREE_HOST_DEPLOYMENT.md) |
| Pengujian berkelanjutan | [Workflow CI](.github/workflows/ci.yml) |
| Operasi dan arsitektur | [Peta operasi](docs/operations/README.md) · [Peta arsitektur](docs/architecture/README.md) |

## Progres mingguan

| Minggu (WIB) | Ringkasan |
|---|---|
| 16–22 Nov 2026 | Fondasi Go, autentikasi, transaksi, dan impor. |
| 23–29 Nov 2026 | Repo API dipisahkan. Gmail OAuth, polling, retensi, dan Google SSO dikembangkan. |
| 30 Nov–6 Des 2026 | API v0.3 dideploy ke UAT. DELTA email asli dan FCM host lulus pada bukti UAT yang ditinjau QA. |

[Lihat progres harian](docs/reports/progress/PROGRESS.md).

## Ringkasan sprint

| Tahap | Status |
|---|---|
| Data, domain, dan integrasi | Skema 35 dan kontrak v0.3 tersedia di UAT menurut bukti rilis. |
| QA operasional | Impor historis Jago terverifikasi untuk sampel yang cocok. DELTA dan FCM lulus verifikasi data dan delivery. Uji UI AC11/FR-106 pada perangkat direkam oleh lead dan ditinjau QA. |

[Lihat status lengkap sprint](docs/reports/sprints/SPRINTS.md).

## Kontribusi

Gunakan [aturan repo](AGENTS.md) untuk alur kerja. Catat hasil pengujian dan perubahan pada [indeks sprint](docs/reports/sprints/SPRINTS.md). Laporkan masalah melalui [GitHub Issues](https://github.com/NDI05/0037-API-FinancialMobile/issues).
