# QA kesiapan rilis Finance Mobile v0.3 — 4 Desember 2026

**Tanggal:** 4 Desember 2026 WIB
**Branch:** `feat/finance-mobile-live-closure`
**Baseline:** `b203ced2be4a096e827399dd9f5799326049d9b2`
**SHA kode yang diuji:** `73fcea3a7f886f8d1c487a411e57ba4a8b3f3b14`
**SHA branch yang di-push/CI:** `02ef1ba8490c4d04a83ac58a2c2d6fdf28484c4e`
**Lingkungan:** macOS lokal, Go 1.27.4, SQLite sementara, port smoke `18105`
**Sifat verifikasi:** dijalankan inline oleh lane SE setelah subagen QA terkena batas kuota.
Ini bukan auditor independen; bukti mentah dan perintah reproduksi disertakan agar dapat
diverifikasi ulang.

Dokumen ini hanya memuat agregat. Tidak ada email mentah, alamat email, message ID, nominal
individu, nama merchant, nomor rekening, token, kredensial, atau PII.

## 1. Ringkasan gate

| Gate | Hasil | Bukti ringkas |
| --- | --- | --- |
| `gofmt` | **PASS** | Tidak ada file yang perlu diformat. |
| `git diff --check` | **PASS** | Tidak ada whitespace error. |
| `go build ./...` | **PASS** | Seluruh paket terbangun. |
| `go vet ./...` | **PASS** | Tidak ada temuan vet. |
| `go test ./... -count=1` | **PASS** | 14 paket uji lulus; `cmd/*` tanpa test. |
| Migrasi fresh | **PASS** | 35 migrasi, 34 katalog, 7 source, 7 aktif, Jago QRIS/TRANSFER aktif. |
| Upgrade `034`→`035` | **PASS** | Job legacy dipertahankan, scope bank unik, duplikat ditolak, boot kedua no-op. |
| OpenAPI/Swagger | **PASS** | Test OpenAPI lulus; `/openapi.json` dan `/docs` 200; hash repo = served. |
| Smoke runtime | **PASS** | `/healthz`, `/readyz`, `/openapi.json`, `/docs` 200 pada port `18105`. |
| Jago live | **PASS teknis** | 8 QRIS/129.550.000 dan 16 TRANSFER/930.511.900; private matching 8/8, 16/16. |
| FCM AC11 | **PASS** | Foreground/background/closed, opt-out, izin, replay, restart, klaim paralel. |
| Tap FR-106 | **PASS dengan catatan** | Action `OPEN_TRANSACTIONS` terekam live; layar Transaksi terverifikasi. |
| DELTA email asli | **BLOCKED** | Siklus kosong `0/0/0/0`; belum ada email bank baru. |
| QRIS bertip positif | **BLOCKED** | Parser menahan; belum ada bukti total debit. |
| Push/CI | **PASS** | `02ef1ba` di-push; run `47173045060` PASS (`go vet`, `go test`, `go build`). |
| Merge/deploy | **NOT RUN** | Menunggu otorisasi pemilik. |

## 2. Build, vet, dan test

Dijalankan pada `73fcea3`:

```
gofmt -l cmd internal          -> kosong
git diff --check               -> bersih
go build ./...                 -> PASS
go vet ./...                   -> PASS
go test ./... -count=1         -> PASS
```

Hasil paket:

| Paket | Hasil |
| --- | --- |
| `internal/analysis` | PASS |
| `internal/audit` | PASS |
| `internal/auth` | PASS |
| `internal/categoryllm` | PASS |
| `internal/config` | PASS |
| `internal/crypto` | PASS |
| `internal/finance` | PASS |
| `internal/gmail` | PASS |
| `internal/httpapi` | PASS |
| `internal/llm` | PASS |
| `internal/push` | PASS |
| `internal/retention` | PASS |
| `internal/store` | PASS |

Tes Jago terarah: 34 tes top-level, 93 PASS, 0 FAIL, 1 SKIP
(`TestJagoRealSampleParses`, karena `PAM_JAGO_SAMPLE` tidak diset; sampel asli dicakup private
matching live).

## 3. Migrasi

### 3.1 Fresh

| Item | Nilai |
| --- | ---: |
| Migrasi | 35 |
| Katalog bank | 34 |
| Source impor | 7 |
| Source aktif | 7 |
| Jago QRIS | `active=1` |
| Jago TRANSFER | `active=1` |

### 3.2 Upgrade `034`→`035`

Test `TestUpgradeFrom034PreservesLegacyBackfillAndAddsBankScope` PASS:

- Job BACKFILL legacy tanpa `bank_id` tetap ada dan tetap menjadi scope all-bank.
- Job bank-scoped untuk owner/bulan yang sama dapat dibuat.
- Duplikat bank-scoped dan duplikat all-bank ditolak indeks unik.
- Indeks `idx_gmail_sync_jobs_backfill_scope` ada.
- Boot kedua tetap 35 migrasi dan tidak mengubah data.

Test `TestBankBackfillScopeIsUniqueAndCoverageDriven` juga PASS untuk pemilihan bulan berdasarkan
coverage terminal per bank.

## 4. OpenAPI dan smoke runtime

- Test OpenAPI di `internal/httpapi` PASS.
- Hash `internal/httpapi/openapi.json`:
  `8c47632b837b7fc79fdff11b30ebf575e82385826e413762fd10f3e850001739`.
- Smoke pada port `18105`:

| Endpoint | Status |
| --- | ---: |
| `/healthz` | 200 |
| `/readyz` | 200 |
| `/openapi.json` | 200 |
| `/docs` | 200 |

- Hash OpenAPI yang disajikan sama dengan file repo.
- Database smoke: schema 35, katalog 34, 7 source, 7 aktif, Jago 2 aktif.

## 5. Verifikasi Jago (read-only)

Ringkasan dari [`LIVE_JAGO_ACTIVATION_2026-12-04.md`](LIVE_JAGO_ACTIVATION_2026-12-04.md):

- Salinan schema 33 → 35; source Jago aktif hanya di salinan.
- 8 QRIS Desember = 129.550.000 minor; job bank 18/8/0/10 `COMPLETE`.
- 16 TRANSFER November = 930.511.900 minor; job bank 87/16/0/71 `COMPLETE`.
- Riwayat retensi Oktober/September ikut ditemukan; total salinan 1.048 transaksi.
- Cursor DELTA identik dengan sumber; agregat Mandiri/BRI tidak berubah.
- Private matching 8/8 dan 16/16; 0 unmatched/extra/amount/meta error.
- Replay/restart tidak menambah baris atau job kedua.
- Pengecualian Jago PASS; QRIS tip nonnol ditahan.

## 6. Verifikasi FCM (read-only)

Ringkasan dari [`LIVE_FCM_AC11_2026-12-04.md`](LIVE_FCM_AC11_2026-12-04.md):

- Foreground, background, dan closed normal menampilkan notifikasi generik channel
  `pam_transaction_new`.
- Force-stop: delivery `SENT`, tidak ada notification record (perilaku platform).
- Multi-transaksi: satu notifikasi “2 transaksi baru tercatat”.
- Opt-out: transaksi masuk, event/delivery tidak dibuat.
- Izin ditolak: event/delivery `SENT`, notifikasi tidak tampil.
- Replay: transaksi/event/delivery tidak bertambah; DELTA `seen=1/imported=0/duplicate=1`.
- Restart: `PENDING`→`SENT` satu percobaan.
- Klaim paralel: hanya satu pengiriman.
- Tap FR-106: SystemUI meluncurkan `com.pam.recap.action.OPEN_TRANSACTIONS`; action yang sama
  membuka layar Transaksi setelah sesi valid. Verifikasi visual satu tarikan terganggu
  force-stop sesi paralel.

## 7. DELTA dan QRIS bertip

- DELTA pada salinan live: siklus kosong `0/0/0/0` `COMPLETE`; jumlah transaksi/total tetap.
- Tidak ada email bank asli baru selama jendela uji; **BLOCKED impor DELTA live**.
- QRIS bertip positif: parser menahan; belum ada struk/mutasi yang membuktikan total debit;
  **BLOCKED**. QRIS tip nol yang sudah diaudit tetap dapat diimpor.

## 8. Keamanan dan PII

- Dokumen bukti hanya memuat agregat; tidak ada email mentah, message ID, nominal individu,
  nama merchant, nomor rekening, token, key, atau PII.
- Salinan database dan token berada di `/tmp` atau `/private/tmp` dengan permission terbatas,
  di luar Git.
- Payload FCM hanya `type=DELTA` dan `eventId`; tidak ada nominal/merchant.
- Listener Gmail asli `18090` PID `28465` dan database aktif tidak diubah.

## 9. Host UAT dan delivery

| Item | Nilai |
| --- | --- |
| Host UAT | `pam-70-153-86-163.sslip.io` |
| SHA host terakhir | `24d22ec` |
| OpenAPI host | hash sama dengan repo |
| Merge `main` | NOT RUN |
| Deploy `deploy-host` | NOT RUN |
| Migrasi host | NOT RUN |
| CI branch fitur | PASS — run `47173045060` pada `02ef1ba` |

Workflow:

- `.github/workflows/ci.yml` berjalan pada push `main` dan `feat/**`.
- `.github/workflows/deploy-host.yml` hanya pada push `main` non-dokumen.

Push branch fitur hanya memicu CI, bukan deploy. Merge ke `main` dan deploy host memerlukan
otorisasi pemilik terpisah.

## 10. Temuan, risiko, dan batas

1. **DELTA live belum terbukti** — belum ada email bank asli baru. Siklus kosong PASS, tetapi
   impor DELTA live tetap BLOCKED sampai ada email nyata.
2. **QRIS bertip belum terbukti** — parser menahan tip nonnol; keputusan produk menunggu bukti
   total debit.
3. **Rescan retensi Agustus belum selesai** — worker dihentikan saat bulan 2026-08 `RUNNING`;
   scheduler akan melanjutkan. Tidak memengaruhi target Des/Nov.
4. **Tap FR-106 terverifikasi terpisah** — intent live terekam, layar Transaksi diverifikasi
   dengan action yang sama; sesi paralel melakukan force-stop tepat setelah tap.
5. **Verifikasi bukan auditor independen** — dijalankan inline setelah subagen QA terkena batas
   kuota. Bukti mentah dan perintah reproduksi tersedia untuk audit ulang.
6. **CI sudah PASS** — run `47173045060` pada `02ef1ba` lulus `go vet`, `go test`, dan
   `go build`; commit dokumentasi lanjutan tidak mengubah kode.
7. **Merge/deploy belum diotorisasi** — tidak ada perubahan pada `main`, host, atau data produksi.

## 11. Status penutupan

Kandidat `73fcea3` (branch `02ef1ba`, CI run `47173045060` PASS) **layak diajukan** untuk
merge/deploy dengan catatan:

- Semua gate statis dan runtime lokal PASS.
- Jago dan FCM live PASS pada salinan/emulator.
- DELTA email asli dan QRIS bertip tetap BLOCKED dan harus dicatat sebagai batas bukti, bukan
  kegagalan kode.
- Merge/deploy menunggu otorisasi pemilik dengan SHA final dan lingkungan tujuan.

## 12. Perintah reproduksi ringkas

```bash
# Gate statis dan suite penuh
gofmt -l cmd internal
git diff --check
./scripts/go.sh build ./...
./scripts/go.sh vet ./...
./scripts/go.sh test ./... -count=1

# Migrasi dan OpenAPI
./scripts/go.sh test ./internal/store -run 'TestFresh|TestUpgrade|TestSchema' -count=1
./scripts/go.sh test ./internal/httpapi -run 'TestOpenAPI' -count=1

# Smoke runtime
./scripts/go.sh build -o /tmp/pam-api ./cmd/api
APP_ENV=development PORT=18105 DATABASE_URL="file:/tmp/pam-smoke.db" \
DATA_ENCRYPTION_KEY="$(openssl rand -base64 32)" DATA_KEY_VERSION=1 \
JWT_SECRET="final-smoke-jwt-secret-at-least-32-characters" \
JWT_ISSUER=pam-api JWT_AUDIENCE=pam-android /tmp/pam-api
```
