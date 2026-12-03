# QA kesiapan rilis Finance Mobile v0.3 — 4 Desember 2026

**Tanggal:** 4 Desember 2026 WIB
**Branch:** `feat/finance-mobile-live-closure`
**Baseline:** `b203ced2be4a096e827399dd9f5799326049d9b2`
**SHA runtime yang diuji:** `003b924a` (fix metadata merchant manual) + `9ee246a8` (tes rescan Agustus)
**SHA branch final:** `9ee246a82536f10957e72f376885d09e923ebe4c`
**SHA Android yang diuji:** `1154741217efba6499e3f74682e036d43ade49d0`
**CI branch fitur:** run `47193966397` PASS (`go vet`, `go test`, `go build`)
**Lingkungan:** macOS lokal, Go 1.27.4, SQLite; HP fisik Xiaomi `21061119AG`
(Android 13/API 33); backend lokal port `18121`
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
| Upgrade `033`→`035` | **PASS** | Backup UAT schema 33 naik ke 35; data lama tetap; `integrity_check=ok`. |
| Upgrade `034`→`035` | **PASS** | Job legacy dipertahankan, scope bank unik, duplikat ditolak, boot kedua no-op. |
| OpenAPI/Swagger | **PASS** | Test OpenAPI lulus; `/openapi.json` dan `/docs` 200; hash repo = served. |
| Smoke binary final | **PASS** | `/healthz`, `/readyz`, `/openapi.json`, `/docs` 200 pada port `18123`. |
| Jago live | **PASS teknis** | 8 QRIS/129.550.000 dan 16 TRANSFER/930.511.900; private matching 8/8, 16/16. |
| Rescan retensi Agustus | **PASS** | Tes bank-scoped mencapai 2026-08; salinan UAT memuat 2026-08 di target. |
| UAT fisik Xiaomi | **PASS** | Daftar/login/consent/bank/transaksi/edit/hapus/cari/filter/sesi berakhir. |
| FR-106 | **PASS** | Background dan cold start membuka layar Transaksi dari action yang sama. |
| FCM AC11 lokal | **PASS** | Foreground/background/closed, opt-out, izin, replay, restart, klaim paralel. |
| FCM host UAT | **BLOCKED** | `FCM_ENABLED`/kredensial pengirim/registrasi perangkat belum tersedia di host. |
| DELTA email asli | **PASS siklus kosong / BLOCKED impor baru** | Siklus `0/0/0/0`; belum ada email bank baru. |
| QRIS bertip positif | **PASS penolakan** | Parser `UNRESOLVED`/`FeeTotalMismatch`, nominal 0, tidak ada baris dibuat. |
| Push/CI | **PASS** | `9ee246a` di-push; run `47193966397` PASS. |
| Merge/deploy | **NOT RUN** | Menunggu otorisasi pemilik. |

## 2. Build, vet, dan test

Dijalankan pada `9ee246a` (runtime sama dengan `003b924`; commit terakhir hanya menambah tes
rescan Agustus):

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

Tes penutupan tambahan:

- `TestManualTransactionMerchantIsEditableMetadata` PASS — transaksi `MANUAL` boleh mengubah atau
  mengosongkan `merchantLabel` tanpa fingerprint/sourceRef.
- `TestBankRescanReachesOldestRetainedMonth` PASS — rescan bank-scoped mencapai bulan retensi
  tertua (`2026-08`), hanya memindai bank yang diaktifkan, dan tidak menimpa state bank lain.
- `TestDeltaReplayKeepsCountersAndTotal`, `TestRecoveryResumesFromCheckpoint`,
  `TestBankRescanResumesSameJobAcrossRestart` PASS.
- `TestJagoQRISNonZeroTipIsHeldNotGuessed` PASS — tip positif tetap `UNRESOLVED`, nominal 0.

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

### 3.2 Upgrade backup UAT schema 33 → 35

Backup pra-migrasi:

| Item | Nilai |
| --- | --- |
| File | `/var/lib/pam-api/backups/pre-035-20261203T190142Z.db` (salinan lokal di luar Git) |
| Schema | 33 |
| Tabel | 45 |
| Baris | 5.833 |
| `integrity_check` | `ok` |
| SHA-256 | `6749315ed962fd660a70470d1702ba83dac0a4636c0f481a02a19c9edbc81db8` |

Hasil upgrade pada salinan:

- Schema 35, `integrity_check=ok`.
- Data lama tidak berubah: `transactions=1619`, `users=4`, `import_jobs=79`, `user_banks=0`.
- Total nominal transaksi sebelum dan sesudah sama.
- 2 koneksi Gmail: `history_cursor` dan `sync_state` identik sebelum/sesudah.
- 827 job DELTA dipertahankan.
- 2 job BACKFILL Agustus tetap `COMPLETE`.
- Kedua source Jago menjadi `active=1`; source lain tidak berubah.
- Boot kedua: 35 migrasi, tidak ada perubahan data, `integrity_check=ok`.

### 3.3 Upgrade `034`→`035`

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
- Binary final: `/private/tmp/fm-candidate-final`, SHA-256
  `28959f24dfe51af00f16373eee683b04956f4f22f5a7352aa0b6d63d8e6606bf`.
- Smoke pada port `18123`:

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

## 6. UAT perangkat fisik Xiaomi

**Perangkat:** Xiaomi `21061119AG`, Android 13/API 33, USB fisik.
**APK uji:** package `com.pam.recap.xiaomi.debug`, dibangun terpisah agar tidak menimpa
`com.pam.recap.debug` milik pemilik. SHA-256
`7a6329be40e7e9f572496976b8a64c2f3e53274d5b0c82b15bc08e28bbe1c470`.
**Backend:** binary kandidat pada `127.0.0.1:18121`, dihubungkan dengan `adb reverse`;
`GMAIL_ENABLED=false`, `FCM_ENABLED=false`, `LLM_PROVIDER=fake`.

| Skenario | Hasil | Bukti ringkas |
| --- | --- | --- |
| Registrasi akun UAT | PASS | Akun baru dibuat dan login berhasil. |
| Consent tanpa Gmail | PASS | Alur lanjut tanpa menghubungkan kotak masuk. |
| Tambah Bank Jago | PASS | Bank aktif dan muncul di Ringkasan/Transaksi. |
| Dua transaksi manual sintetis | PASS | Ringkasan menampilkan total agregat; detail terbuka. |
| Analisis AI fake | PASS | Hasil analisis tampil tanpa provider nyata. |
| Izin notifikasi | PASS | Permintaan izin muncul dan dapat diterima. |
| Edit transaksi | PASS setelah fix | PATCH 200; revisi naik; deskripsi baru tersimpan. |
| Hapus transaksi | PASS setelah fix | DELETE 204; baris hilang; revisi naik; `deleted_at` terisi. |
| Pencarian positif/negatif | PASS | “Uji” menemukan baris; “TidakAda” menampilkan empty-state. |
| Filter Pengeluaran/Pemasukan | PASS | Filter menyaring daftar sesuai arah. |
| Empty-state | PASS | Copy “Tidak ada transaksi yang cocok”. |
| Pergantian akun | PASS | Akun kedua hanya melihat transaksinya; akun pertama kembali melihat 2 baris. |
| Sesi berakhir | PASS setelah fix | Refresh 401 → sesi lokal dibersihkan → welcome/SignIn; data pemilik lama tidak tampil. |
| FR-106 background | PASS | `am start -a com.pam.recap.action.OPEN_TRANSACTIONS` membuka Transaksi. |
| FR-106 cold start | PASS | Action yang sama membuka Transaksi setelah proses ditutup. |

Defect yang ditemukan dan diperbaiki:

1. **Edit transaksi manual gagal `500`.** Aplikasi selalu mengirim `merchantLabel` (kosong) saat
   menyimpan deskripsi; backend memperlakukannya sebagai *merchant repair* dan menolak transaksi
   `MANUAL`. Perbaikan: backend memperlakukan `merchantLabel` transaksi manual sebagai metadata
   biasa; Android hanya mengirim label + fingerprint bila merchant benar-benar berubah. Tes
   regresi backend dan Android ditambahkan.
2. **Sesi backend berakhir menyisakan shell lama.** Refresh 401 membersihkan token tetapi tidak
   mengakhiri sesi lokal, sehingga layar tetap terbuka dengan error. Perbaikan: `expire()`
   membersihkan token dan mengakhiri sesi lokal; gate kembali ke SignIn.
3. **Copy empty-state menyebut email.** Diubah menjadi “Tidak ada transaksi yang cocok”.

## 7. FCM dan FR-106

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
- Tap FR-106: action `OPEN_TRANSACTIONS` membuka layar Transaksi; pada HP fisik diuji untuk
  background dan cold start.

Batas host UAT:

- `FCM_ENABLED=true`, kredensial pengirim, dan registrasi perangkat belum tersedia di host.
- Dua koneksi Gmail host berstatus `ACTIVE` dengan `needs_reauth`; impor Gmail/DELTA live di host
  belum dapat dijalankan sampai pemilik menghubungkan ulang.
- Bukti AC11 lokal dan intent FR-106 tidak membuktikan pengiriman FCM dari host UAT.

## 8. DELTA, QRIS bertip, dan rescan Agustus

- DELTA pada salinan live: siklus kosong `0/0/0/0` `COMPLETE`; jumlah transaksi/total tetap.
- Tidak ada email bank asli baru selama jendela uji; **BLOCKED impor DELTA live**.
- QRIS bertip positif: parser menahan sebagai `UNRESOLVED`/`FeeTotalMismatch`, nominal 0, dan
  tidak membuat baris. Ini adalah perilaku yang diminta (“tetap ditolak”); **PASS penolakan**.
  Bukti struk/mutasi total debit tetap tidak tersedia, sehingga keputusan produk untuk menerima
  tip positif tidak diambil.
- Rescan retensi: salinan UAT memiliki 2 job BACKFILL Agustus `COMPLETE`; simulasi target dengan
  bank Jago aktif mengembalikan 13 bulan termasuk `2026-08`. Tes
  `TestBankRescanReachesOldestRetainedMonth` membuktikan scan bank-scoped berjalan untuk Agustus,
  hanya memindai Jago, dan mempertahankan state Mandiri.

## 9. Keamanan dan PII

- Dokumen bukti hanya memuat agregat; tidak ada email mentah, message ID, nominal individu,
  nama merchant, nomor rekening, token, key, atau PII.
- Salinan database dan token berada di `/tmp` atau `/private/tmp` dengan permission terbatas,
  di luar Git.
- Payload FCM hanya `type=DELTA` dan `eventId`; tidak ada nominal/merchant.
- Listener Gmail asli `18090` dan database aktif tidak diubah.
- APK uji memakai package terpisah; data `com.pam.recap.debug` milik pemilik tidak dihapus.

## 10. Host UAT dan delivery

| Item | Nilai |
| --- | --- |
| Host UAT | `pam-70-153-86-163.sslip.io` |
| SHA host terakhir | `24d22ec` |
| Schema host | 33 |
| OpenAPI host | hash sama dengan repo |
| Merge `main` | NOT RUN |
| Deploy `deploy-host` | NOT RUN |
| Migrasi host | NOT RUN |
| CI branch fitur | PASS — run `47193966397` pada `9ee246a` |

Workflow:

- `.github/workflows/ci.yml` berjalan pada push `main` dan `feat/**`.
- `.github/workflows/deploy-host.yml` hanya pada push `main` non-dokumen.

Push branch fitur hanya memicu CI, bukan deploy. Merge ke `main` dan deploy host memerlukan
otorisasi pemilik terpisah.

## 11. Temuan, risiko, dan batas

1. **DELTA live belum terbukti** — belum ada email bank asli baru. Siklus kosong PASS, tetapi
   impor DELTA live tetap BLOCKED sampai ada email nyata.
2. **FCM host UAT belum aktif** — host belum memiliki `FCM_ENABLED=true`, kredensial pengirim,
   dan registrasi perangkat. AC11 lokal PASS tidak menggantikan bukti host.
3. **Gmail host perlu reauth** — dua koneksi host berstatus `ACTIVE` dengan `needs_reauth`.
4. **QRIS bertip positif** — perilaku penolakan PASS; bukti total debit live tidak tersedia dan
   tidak diperlukan selama keputusan produk tetap menolak.
5. **Rescan Agustus** — PASS pada tes dan simulasi salinan UAT; rescan live host menunggu Gmail
   host aktif dan otorisasi migrasi.
6. **Verifikasi bukan auditor independen** — dijalankan inline setelah subagen QA terkena batas
   kuota. Bukti mentah dan perintah reproduksi tersedia untuk audit ulang.
7. **CI sudah PASS** — run `47193966397` pada `9ee246a` lulus `go vet`, `go test`, dan
   `go build`.
8. **Merge/deploy belum diotorisasi** — tidak ada perubahan pada `main`, host, atau data produksi.

## 12. Status penutupan

Kandidat `9ee246a` (runtime `003b924` + tes rescan Agustus; Android `1154741`; CI run
`47193966397` PASS) **layak diajukan** untuk merge/deploy dengan catatan:

- Semua gate statis dan runtime lokal PASS.
- Jago live dan FCM AC11 lokal PASS pada salinan/emulator; UAT fisik Xiaomi PASS.
- DELTA email asli dan FCM/Gmail host tetap BLOCKED dan harus dicatat sebagai batas bukti, bukan
  kegagalan kode.
- Merge/deploy menunggu otorisasi pemilik dengan SHA final dan lingkungan tujuan.

## 13. Perintah reproduksi ringkas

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

# Rescan bank-scoped termasuk Agustus
./scripts/go.sh test ./internal/gmail \
  -run 'TestBankRescanReachesOldestRetainedMonth|TestLateBankActivationSchedulesScopedRescanOnce|TestBankRescanResumesSameJobAcrossRestart' \
  -count=1

# Smoke runtime
./scripts/go.sh build -o /tmp/pam-api ./cmd/api
APP_ENV=development PORT=18105 DATABASE_URL="file:/tmp/pam-smoke.db" \
DATA_ENCRYPTION_KEY="$(openssl rand -base64 32)" DATA_KEY_VERSION=1 \
JWT_SECRET="final-smoke-jwt-secret-at-least-32-characters" \
JWT_ISSUER=pam-api JWT_AUDIENCE=pam-android /tmp/pam-api
```

```bash
# Android
cd pam-app
./gradlew :app:testDebugUnitTest --no-daemon
./gradlew :app:assembleDebug --no-daemon
```
