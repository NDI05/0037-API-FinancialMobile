# Finance Mobile v0.3 — OpenAPI dan Swagger UI

**Tanggal:** 3 Desember 2026 WIB
**Status:** kontrak runtime pada branch integrasi `feat/finance-mobile-v03`; belum merge ke `main`, belum deploy.

## Lokasi

| Artefak | Lokasi |
| --- | --- |
| Spesifikasi OpenAPI 3.0.3 (sumber kebenaran) | [`internal/httpapi/openapi.json`](../../../internal/httpapi/openapi.json) |
| Penyaji dokumen | `GET /openapi.json` |
| Swagger UI | `GET /docs` |
| Uji kesesuaian route | `TestOpenAPICoversActualRoutes` di `internal/httpapi/openapi_test.go` |
| Uji dokumen dan UI | `TestOpenAPIDocumentAndSwaggerUIAreServed` |

Spesifikasi di-embed ke binary dengan `//go:embed openapi.json`, sehingga dokumen yang disajikan selalu berasal dari build yang sama. Contoh di dalamnya sintetis; tidak ada token, email nyata, nominal produksi, atau Gmail message ID.

## Menjalankan secara lokal

```bash
DATABASE_URL="file:/tmp/pam-openapi.db" PORT=8080 ./scripts/go.sh run ./cmd/api
```

Lalu buka:

- Swagger UI: <http://localhost:8080/docs>
- Dokumen JSON: <http://localhost:8080/openapi.json>
- Health: <http://localhost:8080/healthz>

Gunakan tombol **Authorize** dan isi bearer access token dari `POST /v1/sessions` atau `POST /v1/auth/google`. Endpoint internal memakai header `X-Internal-Token`, bukan bearer sesi.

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

Peringatan Redocly tidak mengubah kontrak: lisensi, deskripsi tag, server lokal, dan beberapa operasi health/internal yang memang tidak punya 4xx/2xx umum. Peringatan tersebut dicatat agar tidak diklaim sebagai validasi sempurna.

## Batas

- Spesifikasi mencakup route runtime, request/response utama, status error yang relevan, autentikasi bearer, idempotensi, dan paginasi. Skema beberapa endpoint legacy (import job, category job, Gmail) masih berupa objek generik karena responsnya belum distabilkan menjadi schema penuh.
- Swagger UI memuat aset dari CDN `swagger-ui-dist@5.17.14`. Dokumen JSON tetap lokal; tampilan interaktif memerlukan akses CDN.
- Dokumen dan UI belum diverifikasi pada host produksi. URL di atas hanya untuk lokal/QA.
- Kontrak ini tidak mengubah otorisasi merge, deploy, atau migrasi database.
