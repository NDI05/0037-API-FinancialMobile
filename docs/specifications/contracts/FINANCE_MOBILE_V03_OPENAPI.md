# Finance Mobile v0.3 — OpenAPI dan Swagger UI

**Tanggal:** 4 Desember 2026 WIB
Kontrak runtime v0.3 diperiksa pada branch `feat/finance-mobile-v03` di kandidat fungsional
`4c776dc`, lalu diverifikasi ulang pada branch `feat/finance-mobile-live-closure` di SHA kode
final `9ee246a82536f10957e72f376885d09e923ebe4c` (runtime `003b924`; commit terakhir hanya
menambah tes rescan Agustus). Host uji tersedia secara lokal dan host UAT; bukti final ada di
[`QA_RELEASE_READINESS_2026-12-04.md`](../../reports/evidence/QA_RELEASE_READINESS_2026-12-04.md)
dan [`LIVE_CLOSURE_2026-12-03.md`](../../reports/evidence/LIVE_CLOSURE_2026-12-03.md).

## Lokasi

| Artefak | Lokasi |
| --- | --- |
| Spesifikasi OpenAPI 3.0.3 (sumber kebenaran) | [`internal/httpapi/openapi.json`](../../../internal/httpapi/openapi.json) |
| Penyaji dokumen | `GET /openapi.json` |
| Swagger UI | `GET /docs` |
| Uji kesesuaian route | `TestOpenAPICoversActualRoutes` di `internal/httpapi/openapi_test.go` |
| Uji dokumen dan UI | `TestOpenAPIDocumentAndSwaggerUIAreServed` |

Spesifikasi di-embed ke binary dengan `//go:embed openapi.json`, sehingga dokumen yang disajikan selalu berasal dari build yang sama. Contoh di dalamnya sintetis; tidak ada token, email nyata, nominal produksi, atau Gmail message ID.

## Membuka Swagger dan menguji backend

Server uji final pada 4 Desember 2026 menggunakan `http://127.0.0.1:18123` (binary final
`28959f24dfe51af00f16373eee683b04956f4f22f5a7352aa0b6d63d8e6606bf` pada salinan schema 35).
`/healthz`, `/readyz`, `/docs`, dan `/openapi.json` merespons HTTP 200 saat diperiksa. Untuk
mengirim request ke instance ini, atur base URL klien HTTP ke `http://127.0.0.1:18123`. Kontrak
OpenAPI memakai URL relatif `/`. Tombol **Try it out** mengikuti host dan port instance yang
menyajikan Swagger.

```bash
api_base=http://127.0.0.1:18123
curl -fsS "$api_base/readyz"
curl -fsS "$api_base/openapi.json" -o /tmp/finance-mobile-openapi.json
```

Untuk menjalankan instance development terpisah, gunakan basis data SQLite baru
dari branch fitur. Contoh ini memakai port 8080.

```bash
qa_dir=$(mktemp -d)
APP_ENV=development DATABASE_URL="file:$qa_dir/finance-mobile.db" PORT=8080 \
  ./scripts/go.sh run ./cmd/api
```

Buka [Swagger UI](http://localhost:8080/docs) atau [OpenAPI JSON](http://localhost:8080/openapi.json).
Gunakan **Authorize** dengan access token dari profil uji yang dipakai. Rute internal
memakai header `X-Internal-Token`. Untuk rute pengguna, owner selalu ditentukan dari sesi.

## Alur dan contoh permintaan

### Daftar Google, Login, dan bank

1. Panggil `GET /v1/auth/google/nonce`, lalu gunakan nonce itu saat meminta ID token lewat Google.
2. Kirim `POST /v1/auth/google` dengan body `{"idToken":"<ID-token-Google>","nonce":"<nonce>"}`.
   ID token Google digunakan pada langkah ini. Respons API berisi token sesi Finance Mobile.
3. Untuk identitas baru, respons memuat `registrationRequired: true` dan `sessionScope: "onboarding"`.
   Baca katalog lewat `GET /v1/banks/catalog?q=mandiri`. Rute fitur terlindungi menolak sesi
   ini dengan `403 onboarding_required`.
4. Kirim `POST /v1/onboarding/complete` dengan Bearer access token dan minimal satu bank.
   Gunakan salah satu bentuk per entri, seperti contoh berikut.

```json
{
  "banks": [
    {"catalogId": "bank_mandiri"},
    {"customName": "Bank Contoh"}
  ],
  "gmailChoice": "SKIP"
}
```

Respons `200` berisi `sessionScope: "full"`, access token baru dan daftar bank.
Gunakan access token baru untuk request berikutnya. Refresh token tetap sama pada langkah
completion. Login Google ulang setelah completion mengembalikan sesi `full` dan
`registrationRequired: false`. Access token default 900 detik. Refresh token default
30 hari dan dirotasi saat `POST /v1/sessions/refresh`.

| Uji | Hasil yang diharapkan |
| --- | --- |
| Selesaikan Daftar tanpa pilihan bank | `400 onboarding_bank_required` |
| Pakai access token onboarding lama setelah completion | `401 session_stale` |
| Arsipkan bank aktif terakhir | `409 last_active_bank` |
| Panggil `POST /v1/accounts` atau `POST /v1/sessions` pada profil rilis | `404 not_found` |

Profil backend rilis memakai `APP_ENV=production`, `GOOGLE_SSO_ENABLED=true` dan
`AUTH_PASSWORD_ENABLED=false`. Jalur email/kata sandi tersedia untuk profil development
yang mengizinkannya. Jalur itu bisa dipakai untuk smoke test API, dengan bukti Google
Sign-In dan onboarding diuji terpisah.

### Transaksi dan ringkasan

- Dapatkan `bankId` milik akun dari `GET /v1/me/banks`. `catalogId` dipakai saat memilih bank dari katalog.
- `POST /v1/transactions` memakai Bearer access token, satu `Idempotency-Key` per transaksi,
  dan `bankId` aktif untuk transaksi manual. Gunakan kunci dan payload yang sama saat mengulang request.
- Nilai API memakai `amountMinor`. Untuk IDR pada implementasi ini, Rp55.000 dikirim sebagai
  `5500000`. Untuk impor transfer yang memenuhi syarat, nominal transaksi mencakup pokok
  dan biaya yang didebit, dihitung satu kali.
- `GET /v1/transactions?month=2026-12&bankId=<bankId>` dan
  `GET /v1/summaries/2026-12?bankId=<bankId>` memeriksa transaksi serta ringkasan bank yang sama.

Contoh body transaksi manual dengan nilai sintetis. Ganti `bankId` dengan ID bank dari
akun uji dan gunakan tanggal yang valid untuk lingkungan uji.

```json
{
  "direction": "DEBIT",
  "source": "MANUAL",
  "bankId": "<bankId>",
  "amountMinor": 5500000,
  "currency": "IDR",
  "eventAt": "2026-12-02T10:00:00+07:00",
  "description": "Belanja contoh"
}
```

Transaksi tersimpan pertama kali dengan `201 Created`. Replay yang cocok mengembalikan
`200 OK` dengan header `Idempotency-Replayed: true`. Jika `bankId` belum diisi,
transaksi manual ditolak dengan `400 bank_required`.

### Gmail dan notifikasi

Mulai izin browser dengan `POST /v1/gmail/connect/start` setelah sesi `full`.
Gunakan Google OAuth `gmail.readonly`. Callback HTTP kembali ke backend melalui
`GET /v1/gmail/connect/callback`. Aplikasi Android menangani hasil melalui
`pam://gmail/connected?status=...`. Untuk verifikasi backend, cek `GET /v1/gmail/status`
sesudah callback. Jika koneksi membutuhkan persetujuan ulang, ulangi alur izin Google.
`POST /v1/gmail/sync` menjadwalkan pekerjaan secara asinkron. Periksa status dan
hasil transaksi setelah worker berjalan.

| Cakupan | Bukti saat ini |
| --- | --- |
| OAuth Gmail | Koneksi `18090` `ACTIVE`/`idle` tanpa reauth; private matching Jago memakai mailbox live yang sama. |
| Mandiri QRIS | Backfill dan replay pernah lulus pada Gmail live. Uji terbaru membutuhkan consent ulang. |
| Mandiri BI-FAST dan BRI QRIS/TRANSFER/BI_FAST | Impor dan replay lulus dengan fixture. Uji mailbox live masih terbuka. |
| Jago QRIS | 8 baris Desember 2026 (total agregat 129.550.000 minor), replay 18/0/8/10, private matching 8/8. Migrasi `034` mengaktifkan source (`active=1`) pada kandidat dan host UAT setelah deploy. Tip positif ditolak sebagai `UNRESOLVED`/`FeeTotalMismatch`, nominal 0; bukti total debit live belum tersedia. |
| Jago TRANSFER | 16 baris November 2026 (total agregat 930.511.900 minor), replay 87/0/16/71, private matching 16/16, OI-25 dan pengecualian PASS. Migrasi `034` mengaktifkan source (`active=1`) pada kandidat dan host UAT setelah deploy. |
| DELTA | Tiga job baru `0/0/0/0` `COMPLETE` dalam 31 menit observasi; 971 transaksi tetap. Impor dari email bank asli belum terbukti (siklus kosong). |
| FCM | Pengiriman live dari fixture Gmail sintetis: 3 event `DELTA`, 3 delivery `SENT` dengan provider ref, notifikasi generik tampil di channel `pam_transaction_new`. Replay, restart, retry, dan klaim paralel PASS. Pemicu email bank asli belum terbukti. Host UAT belum mengaktifkan FCM (`FCM_ENABLED`, kredensial pengirim, registrasi perangkat). |
| Host UAT | `https://pam-70-153-86-163.sslip.io` menjalankan `main` `6e61da0` (kode `9ee246a`) setelah deploy run `47260611852`; schema 35; health/readiness/OpenAPI/docs 200 dan OpenAPI identik dengan repo. Data host tetap 1.619 transaksi/4 user/79 import job/0 bank; Jago 2/2 aktif; 2 job Agustus `COMPLETE`. Dua koneksi Gmail host `ACTIVE` dengan `needs_reauth`; FCM host belum aktif (`FCM_ENABLED` tidak diset). |

Kontrak terperinci tersedia di [Google SSO](GOOGLE_SSO_CONTRACT.md),
[Bank dan onboarding](BANK_ONBOARDING_CONTRACT.md), serta [Gmail API](GMAIL_API_CONTRACT.md).
Lihat [bukti kesiapan terbaru](../../reports/evidence/BACKEND_ANDROID_READINESS_2026-12-03.md)
dan [bukti Gmail live sebelumnya](../../reports/evidence/LIVE_VALIDATION_V03_2026-12-03.md).

## Validasi yang dijalankan

| Pemeriksaan | Hasil |
| --- | --- |
| JSON parse dan struktur OpenAPI 3.0.3 | PASS |
| `npx @redocly/cli lint internal/httpapi/openapi.json` | PASS; 0 error, 23 warning advisory (license/tag description/server localhost/4xx) |
| Operation ID unik, tag terdeklarasi, `$ref` terselesaikan, enum tanpa `null` | PASS |
| Route + method di `server.go` sama dengan `paths` | PASS (48 path, seluruh route runtime) |
| `POST /v1/transactions` dan `POST /v1/analyses` mendokumentasikan `Idempotency-Key` wajib | PASS |
| List transaksi/kategori/katalog mendokumentasikan `limit` + `cursor` | PASS |
| `/openapi.json` mengembalikan JSON 3.0.3 | PASS |
| `/docs` memuat Swagger UI dan memanggil `/openapi.json` | PASS; 61 operasi dirender di browser |
| 3 test OpenAPI pada `9ee246a` | PASS |
| Smoke binary final `18123`: `/healthz`, `/readyz`, `/openapi.json`, `/docs` | 200 pada keempat endpoint |
| Hash OpenAPI repo vs served pada `9ee246a` | Identik — `8c47632b837b7fc79fdff11b30ebf575e82385826e413762fd10f3e850001739` |
| Host UAT pasca-deploy (run `47260611852`) | `/healthz`, `/readyz`, `/docs`, `/openapi.json` 200; hash sama; schema 35 |
| Verifikasi DB host read-only (run `47261721412`) | Schema 35; `integrity=ok`; Jago 2/2 aktif; data host tidak berubah; binary host sama dengan build bersih `6e61da0` |

Peringatan Redocly tidak mengubah kontrak: lisensi, deskripsi tag, server lokal, dan beberapa operasi health/internal yang memang tidak punya 4xx/2xx umum. Peringatan tersebut dicatat agar tidak diklaim sebagai validasi sempurna.

## Batas

- Spesifikasi mencakup route runtime, request/response utama, status error yang relevan, autentikasi bearer, idempotensi, dan paginasi. Skema beberapa endpoint legacy (import job, category job, Gmail) masih berupa objek generik karena responsnya belum distabilkan menjadi schema penuh.
- Swagger UI memuat aset dari CDN `swagger-ui-dist@5.17.14`. Dokumen JSON tetap lokal; tampilan interaktif memerlukan akses CDN.
- Dokumen dan UI interaktif belum diuji end-to-end pada host produksi. Endpoint `/docs` dan `/openapi.json` host UAT merespons 200 dan hash OpenAPI sama dengan repo. Host UAT `pam-70-153-86-163.sslip.io` sudah menjalankan `main` `6e61da0` (kode `9ee246a`) dengan schema 35; merge/deploy/migrasi PASS pada 4 Desember 2026.
- Otorisasi merge, deploy, dan migrasi diberikan pemilik pada 4 Desember 2026 dan sudah dijalankan. Kontrak ini sendiri tidak menambah otorisasi baru.
