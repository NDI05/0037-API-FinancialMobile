# QA kesiapan rilis Finance Mobile v0.3 — 4 Desember 2026

**Tanggal:** 4 Desember 2026 WIB
**Branch:** `feat/finance-mobile-live-closure` (merged ke `main` `6e61da0`)
**Baseline:** `b203ced2be4a096e827399dd9f5799326049d9b2`
**SHA runtime yang diuji:** `003b924a` (fix metadata merchant manual) + `9ee246a8` (tes rescan Agustus)
**SHA branch final:** `9ee246a82536f10957e72f376885d09e923ebe4c`
**SHA Android yang diuji (UAT lokal awal):** `1154741217efba6499e3f74682e036d43ade49d0`
**Android saat verifikasi host §14:** HEAD `4d7b4f2`; Xiaomi `21061119AG` via wireless debugging;
APK terpasang SHA-256 `30638e10…fd94` (tanpa config Firebase).
**CI branch fitur:** run `47193966397` PASS (`go vet`, `go test`, `go build`)
**Merge/deploy:** PASS — `main` `24d22ec..6e61da0`; deploy run `47260611852`
(`workflow_dispatch`) pada `6e61da0`; migrasi host `034`–`035` diterapkan
**Verifikasi host:** schema 35; Jago 2/2 aktif; data dan agregat host tidak berubah;
backup pra-migrasi tersedia dan hash-nya cocok
**Lingkungan:** macOS lokal, Go 1.27.4, SQLite; HP fisik Xiaomi `21061119AG`
(Android 13/API 33); backend lokal port `18121`
**Sifat verifikasi:** bagian §1–§13 dijalankan inline oleh lane SE setelah subagen QA terkena
batas kuota. Bagian §14 adalah verifikasi ulang **QA independen** pada 4 Desember 2026
07:23Z–07:45Z. Bukti mentah dan perintah reproduksi disertakan agar dapat diverifikasi ulang.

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
| Merge `main` | **PASS** | Fast-forward `24d22ec..6e61da0`; `main` sekarang `6e61da0`. |
| Deploy host | **PASS** | Run `47260611852` (`workflow_dispatch`) pada `6e61da0`; `deployed_ok`, endpoint publik 200. |
| Migrasi host `034`–`035` | **PASS** | Schema host 35; `bank_id` + indeks scope ada; Jago 2/2 aktif. |
| Verifikasi host pasca-deploy | **PASS** | Data host tetap 1.619 transaksi/4 user/79 import job/0 bank; 827 job DELTA; 2 job Agustus `COMPLETE`; `integrity=ok`. |
| Binary host | **PASS** | SHA-256 `b29ba17b…e4fc2f` sama dengan build bersih `6e61da0` (14.672.032 byte). |
| Backup pra-migrasi host | **PASS** | `pre-035-20261203T190142Z.db` ada; SHA-256 `6749315e…1db8`; 1 backup. |
| FCM host | **BLOCKED** | `FCM_ENABLED` tidak diset dan tidak ada kredensial pengirim/registrasi perangkat. |
| Gmail host | **BLOCKED** | `GMAIL_ENABLED=true`, tetapi 2 koneksi `ACTIVE` dengan `needs_reauth`. |

> **Pembaruan verifikasi host, 4 Desember 2026 (QA independen).** Baris di atas adalah catatan
> historis pagi 4 Desember. Verifikasi ulang pada 07:23Z–07:45Z mengubah gate Gmail tester, Jago
> host, replay, DELTA, dan FCM. Rincian, agregat, dan bukti ada di §14. **Status final bukti lead
> per 11:57Z ada di §14.13: DELTA email asli dan FCM host + AC11/FR-106 PASS, menunggu verdict QA
> independen.**

| Gate host (4 Des 2026) | Status terbaru | Bukti ringkas |
| --- | --- | --- |
| Gmail tester | **PASS** | `connected=true`, `needs_reauth=false`, 39 job BACKFILL `COMPLETE`, progres 13/13 bulan. |
| Jago QRIS host | **PASS** (46 email ditahan) | 102 baris / 1.778.565.900; 102/102 cocok; 102/102 tip nol. |
| Jago Transfer host | **PASS** (3 email tidak diimpor) | 160 baris / 14.880.421.400; 160/160 cocok; tanpa baris biaya. |
| Replay | **PASS** no-growth; duplikat Jago sampel baru **PASS** | `POST /v1/gmail/sync` 202; replay final `imported=0/duplicate=5`; total tetap 1.260 / 52.299.671.000 (snapshot 11:57Z). 46 QRIS/3 transfer ditahan belum diuji ulang. |
| DELTA email asli | **PASS bukti lead + QA** | Tiga QRIS dipulihkan dan waktu dikoreksi; email Mandiri QRIS baru masuk tepat satu baris; replay `imported=0`. Rincian §14.13. |
| FCM host | **PASS bukti lead + QA**; AC11/FR-106 **PASS bukti lead, ditinjau QA** | 3 key `FCM_*`; 1 device aktif; 3 event/3 delivery `SENT` (snapshot 11:57Z; 4/4 setelah email 12:03Z); foreground/background/killed, tap Transaksi, opt-out, replay. Rincian §14.13. |

> Pembaruan 11:32Z–11:57Z: dua blocker pagi sudah ditutup dengan bukti lead. Verdict QA
> independen atas deploy/pemulihan/AC11 masih pending; lihat §14.13.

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

- Per 11:32Z host sudah memuat 3 key `FCM_*`, 1 device aktif, dan preferensi `enabled=true`;
  AC11/FR-106 PASS bukti lead (§14.13).
- Koneksi tester sudah sehat; koneksi `ya***` milik owner lain masih `needs_reauth` dan di luar
  uji. Impor Gmail tester berjalan; DELTA live diuji di §14.7 dan §14.13.
- Bukti AC11 lokal dan intent FR-106 kini dilengkapi pengiriman FCM nyata dari host UAT ke Xiaomi
  (§14.13).

## 8. DELTA, QRIS bertip, dan rescan Agustus

- DELTA pada salinan live: siklus kosong `0/0/0/0` `COMPLETE`; jumlah transaksi/total tetap.
- Jendela uji awal tidak menemukan email bank baru; **BLOCKED impor DELTA live** pada saat itu.
  Verifikasi §14.7 kemudian menemukan email bank 06:16–06:28Z dan satu QRIS Mandiri yang tidak
  masuk ledger; status gate menjadi **FAIL** pada saat itu. Setelah fix/deploy/pemulihan, status
  menjadi **PASS bukti lead** (§14.13): tiga QRIS dipulihkan, email baru masuk tepat satu baris,
  dan replay `imported=0`.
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

Otorisasi pemilik diterima pada 4 Desember 2026 untuk merge ke `main`, deploy ke host UAT, dan
migrasi `034`–`035` pada kode `9ee246a`.

| Item | Nilai |
| --- | --- |
| Host UAT | `pam-70-153-86-163.sslip.io` |
| Merge `main` | PASS — fast-forward `24d22ec..6e61da0` |
| SHA `main` yang dideploy | `6e61da0` (kode `9ee246a` + dokumen) |
| Deploy `deploy-host` | PASS — run `47260611852` (`workflow_dispatch`, 2m03s) |
| Binary host | SHA-256 `b29ba17b…e4fc2f`, 14.672.032 byte; sama dengan build bersih `6e61da0` |
| Schema host | 35 |
| Migrasi host | PASS — `034` dan `035` diterapkan saat startup |
| OpenAPI host | 200; hash `8c47632b837b7fc79fdff11b30ebf575e82385826e413762fd10f3e850001739` sama dengan repo |
| Endpoint publik | `/healthz`, `/readyz`, `/docs`, `/openapi.json` 200 |
| Service | `pam-api` aktif; journal restart 1; error 0; panic 0 |
| Backup pra-migrasi | `pre-035-20261203T190142Z.db` ada; SHA-256 `6749315e…1db8`; 1 backup |
| CI branch fitur | PASS — run `47193966397` pada `9ee246a` |

### 10.1 Verifikasi host pasca-deploy

Verifikasi read-only dijalankan melalui SSH Actions run `47261721412` pada branch operasi
sementara yang sudah dihapus. Helper hanya menjalankan SELECT/PRAGMA dan tidak menulis database.
Database host adalah libSQL remote; kredensial dibaca dari environment proses dan tidak dicetak.

| Item | Nilai host |
| --- | ---: |
| `schema_migrations` / versi terakhir | 35 / 35 |
| `integrity_check` | `ok` |
| Transaksi | 1.619 |
| User | 4 |
| Import job | 79 |
| Bank pengguna | 0 |
| Koneksi Gmail | 2 `ACTIVE`, 2 `needs_reauth` |
| Job DELTA | 827 (826 `COMPLETE`, 1 `NEEDS_REAUTH`) |
| Job BACKFILL | 27 `COMPLETE` |
| Job BACKFILL Agustus | 2 `COMPLETE` |
| Source impor | 7 total, 7 aktif |
| Source Jago | 2 total, 2 aktif |
| Kolom `gmail_sync_jobs.bank_id` | ada |
| Indeks `idx_gmail_sync_jobs_backfill_scope` | ada |
| Registrasi perangkat / preferensi notifikasi | 0 / 0 |
| `FCM_ENABLED` | tidak diset |
| Kredensial FCM | tidak ada (`FCM_PROJECT_ID`, `FCM_CREDENTIALS_JSON`, token) |
| `GMAIL_ENABLED` | `true` |

Angka host sama dengan backup pra-migrasi yang diverifikasi: 1.619 transaksi, 4 user, 79 import
job, 0 bank, 827 job DELTA, dan 2 job BACKFILL Agustus. Tidak ada kehilangan atau duplikasi data
setelah migrasi.

Workflow:

- `.github/workflows/ci.yml` berjalan pada push `main` dan `feat/**`.
- `.github/workflows/deploy-host.yml` hanya pada push `main` non-dokumen dan mendukung
  `workflow_dispatch`.
- Commit `6e61da0` memakai `[skip ci]`, sehingga push ke `main` tidak membuat run CI/deploy
  otomatis. Deploy dijalankan manual dengan `gh workflow run deploy-host.yml --ref main` setelah
  otorisasi pemilik.

Tidak ada rollback yang dijalankan. Jika diperlukan, rollback binary memakai
`/opt/pam-api/pam-api.prev`; pemulihan database memakai backup pra-migrasi di atas.

## 11. Temuan, risiko, dan batas

1. **DELTA live PASS bukti lead** — setelah deploy parser fix, pemulihan tiga QRIS, koreksi
   waktu, dan email Mandiri QRIS baru, replay final `imported=0`; rincian §14.13.
2. **FCM host UAT PASS bukti lead** — 3 key `FCM_*`, 1 device aktif, 3 event/3 delivery `SENT`
   (snapshot 11:57Z; 4/4 setelah email 12:03Z), AC11/FR-106 di Xiaomi; rincian §14.13. Verdict QA
   independen: delivery host terverifikasi, perilaku UI AC11/FR-106 tetap bukti lead.
3. **Gmail host** — tester sehat; koneksi `ya***` milik owner lain masih `needs_reauth` dan di
   luar uji.
4. **QRIS bertip positif** — perilaku penolakan PASS; bukti total debit live tidak tersedia dan
   tidak diperlukan selama keputusan produk tetap menolak.
5. **Rescan Agustus** — PASS pada tes dan simulasi salinan UAT. Migrasi host sudah diterapkan;
   rescan live host menunggu Gmail host dihubungkan ulang karena dua koneksi masih `needs_reauth`.
6. **Verifikasi bukan auditor independen** — dijalankan inline setelah subagen QA terkena batas
   kuota. Bukti mentah dan perintah reproduksi tersedia untuk audit ulang.
7. **CI sudah PASS** — run `47193966397` pada `9ee246a` lulus `go vet`, `go test`, dan
   `go build`.
8. **Merge/deploy sudah PASS** — `main` `6e61da0` dideploy melalui run `47260611852`; host schema
   35 dan data tidak berubah. Blocker DELTA email asli dan FCM host sudah ditutup dengan bukti
   lead (§14.13); sisa verdict QA independen dan reauth koneksi `ya***` di luar uji.
9. **Deploy manual** — `6e61da0` memakai `[skip ci]`, sehingga push ke `main` tidak memicu
   workflow; deploy dijalankan dengan `workflow_dispatch` setelah otorisasi pemilik.

## 12. Status penutupan

Rilis `9ee246a` (runtime `003b924` + tes rescan Agustus; Android `1154741`; CI run
`47193966397` PASS) sudah di-merge ke `main` (`6e61da0`) dan dideploy ke host UAT pada
4 Desember 2026. Deploy run `47260611852` PASS.

- Semua gate statis dan runtime lokal PASS.
- Jago live dan FCM AC11 lokal PASS pada salinan/emulator; UAT fisik Xiaomi PASS.
- Host UAT schema 35; migrasi `034`–`035` diterapkan; Jago 2/2 aktif; data host tidak berubah;
  endpoint publik 200; OpenAPI hash sama dengan repo.
- DELTA email asli dan FCM host + AC11/FR-106 **PASS bukti lead + QA** (§14.13); QA
  mengonfirmasi data/delivery, sedangkan perilaku UI AC11/FR-106 tetap bukti lead yang ditinjau.
  Koneksi `ya***` di luar uji. Rincian dan bukti ada di §14; ini bukan kegagalan deploy.
- Tidak ada rollback yang dijalankan. Backup pra-migrasi tersedia; langkah deploy menyalin binary
  lama ke `/opt/pam-api/pam-api.prev` sebelum memasang binary baru.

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
# Host UAT pasca-deploy
host=https://pam-70-153-86-163.sslip.io
for path in healthz readyz docs openapi.json; do curl -fsS "$host/$path" >/dev/null; done
curl -fsS "$host/openapi.json" | shasum -a 256
gh run view 47260611852
```

Verifikasi database host memakai helper read-only pada branch operasi sementara (run
`47261721412`) karena host memakai libSQL remote; helper hanya SELECT/PRAGMA dan kredensial tidak
dicetak. Branch operasi sudah dihapus setelah verifikasi.

```bash
# Android
cd pam-app
./gradlew :app:testDebugUnitTest --no-daemon
./gradlew :app:assembleDebug --no-daemon
```

## 14. Verifikasi host lanjutan — 4 Desember 2026 (QA independen)

**Waktu verifikasi:** 2026-12-04T07:23Z–07:45Z (UTC).
**Host:** `https://pam-70-153-86-163.sslip.io`.
**Sifat:** QA independen, bukan lane SE. Bukti dibaca ulang dari endpoint publik, DB host
read-only, Gmail read-only, dan artefak Android. Tidak ada perubahan env, service, bank, kursor,
job, atau data; tidak ada commit/push. Angka di bawah agregat; tidak ada email penuh, message ID,
nominal individu, merchant, deskripsi, token, atau key.

> **Snapshot historis 07:23Z–07:45Z.** Seluruh angka di §14.1–§14.12 adalah kondisi sebelum
> perbaikan dan deploy pada 11:32Z. Status terkini, termasuk koreksi waktu, replay, FCM, dan
> AC11/FR-106, ada di §14.13. Jangan memakai angka di bagian historis sebagai status sekarang.

### 14.1 Lingkungan dan artefak (snapshot 07:23Z)

| Item | Nilai |
| --- | --- |
| `/healthz` / `/readyz` | 200 / 200; `uptimeSeconds` hardcoded `0`, bukan penanda restart |
| OpenAPI | SHA-256 `8c47632b837b7fc79fdff11b30ebf575e82385826e413762fd10f3e850001739`; sama dengan repo |
| Schema DB | 35 (`schema_migrations` versi 35) |
| Binary host | SHA-256 `b29ba17ba78f75134e48a21df8409a78bf13771d75b175e4065b3897b0e4fc2f`; `vcs.revision=6e61da0`; `vcs.time=2026-12-03T20:21:36Z` |
| Service | `pam-api` aktif; start `2026-12-04T03:39:46Z`; `NRestarts=0` |
| Backend HEAD | `6a002b7` (worktree `fm-live-closure`) |
| Android HEAD | `4d7b4f2` (`main`) |
| User / transaksi global / transaksi tester | 4 / 1.997 / 1.255 |
| Koneksi Gmail | 2; tester sehat, koneksi `ya***` (owner lain) `needs_reauth`, di luar uji |
| Device / event / delivery / preference | 1 total, 0 aktif, 1 revoked / 0 / 0 / 0 |

**Batas retensi API.** `/v1/transactions` mengembalikan 1.248 baris / 52.191.921.000 untuk tester,
sedangkan DB menyimpan 1.255 / 52.244.871.000. Selisih 7 baris legacy (1 November 2025 + 6 awal
Desember 2025; 52.950.000 minor) berada di luar jendela retensi satu tahun yang di-clamp API,
bukan data hilang. Jago dan Mandiri tidak terpengaruh.

### 14.2 Status gate

| Gate | Status | Dasar |
| --- | --- | --- |
| Lingkungan, OpenAPI, schema, binary | **PASS** | Hash OpenAPI dan binary cocok; schema 35; service aktif. |
| Gmail tester | **PASS** | `connected=true`, `needs_reauth=false`, `sync_state=idle`, 39 job BACKFILL `COMPLETE`, 13/13 bulan. |
| Jago QRIS host | **PASS** (46 email ditahan) | 102 baris / 1.778.565.900; 102/102 cocok; 102/102 tip nol; semua `PRINCIPAL`. |
| Jago Transfer host | **PASS** (3 email tidak diimpor) | 160 baris / 14.880.421.400; 160/160 cocok; tanpa baris biaya/ganda. |
| Replay no-growth | **PASS** | `POST /v1/gmail/sync` 202; job `0/0/0/0`; total tidak berubah. |
| Duplikat Jago same-scope | **NOT RUN** | Tidak boleh reset kursor/ubah job terminal. |
| Dedupe Mandiri same-scope | **PASS** | 12 rescan; `seen=1.392`, `imported=110`, `duplicate=811`, `skipped=471`. |
| Konsistensi Mandiri | **PASS** (baris lama) | BI_FAST 104 / 28.034.502.500 dan QRIS 12 / 161.063.200 tidak berubah. |
| DELTA siklus kosong | **PASS** | 5 job `0/0/0/0`; tidak ada email bank setelah baseline. |
| DELTA cakupan impor live | **PASS (bukti lead + QA)** | Tiga QRIS Mandiri tertinggal dipulihkan dan waktu transaksi dikoreksi ke body email; replay `seen=21`, `imported=0`, `duplicate=5`, total tetap 1.260 / 52.299.671.000 (snapshot 11:57Z). Email Mandiri QRIS baru 11:56:07Z masuk tepat satu baris; email berikutnya 12:03:48Z juga tepat satu baris (total 1.261 / 52.299.671.100). Rincian §14.13. |
| FCM host | **PASS (bukti lead + QA)** | 3 key `FCM_*`, project `pam-recap`, 1 device aktif, preferensi `enabled=true`, 3 event / 3 delivery `SENT` (snapshot 11:57Z; 4/4 setelah email 12:03Z). |
| AC11 foreground/background/killed host | **PASS (bukti lead)** | Foreground 11:45:36Z, background 11:46:06Z, killed 11:50:06Z; opt-out menahan delivery, opt-in melanjutkan. Rincian §14.13. |
| FR-106 host | **PASS (bukti lead)** | Tap notifikasi background membuka layar Transaksi; routing `OPEN_TRANSACTIONS` dari proses mati juga membuka layar Transaksi. |

> Status **PASS (bukti lead)** di atas berasal dari pengujian lead pada 11:32Z–11:57Z. Verifikasi
> QA independen (read-only) pada 12:05Z–12:20Z mengonfirmasi binary, OpenAPI, skema, env FCM,
> empat baris target, replay, job, agregat, APK, dan 4/4 delivery `SENT`. QA **tidak** menjalankan
> ulang perilaku UI AC11/FR-106 karena batas read-only; bagian itu tetap bukti lead yang ditinjau,
> bukan hasil uji ulang independen. QA juga menemukan email baru `12:03:52Z` yang menambah tepat
> satu baris; angka snapshot `11:57Z` karena itu diberi label.

### 14.3 Agregat sebelum/sesudah

Nilai minor IDR; tidak ada nominal individual.

| Titik | Mandiri BI_FAST | Mandiri QRIS | Jago QRIS | Jago TRANSFER | Legacy | Total |
| --- | --- | --- | --- | --- | --- | --- |
| Sebelum Jago (snapshot lane 05:26Z) | 104 / 28.034.502.500 | 12 / 161.063.200 | 0 | 0 | 877 / 7.390.318.000 | 993 / 35.585.883.700 |
| Sesudah Jago (DB host) | 104 / 28.034.502.500 | 12 / 161.063.200 | 102 / 1.778.565.900 | 160 / 14.880.421.400 | 877 / 7.390.318.000 | 1.255 / 52.244.871.000 |
| Sesudah replay + DELTA (07:23Z) | 104 / 28.034.502.500 | 12 / 161.063.200 | 102 / 1.778.565.900 | 160 / 14.880.421.400 | 877 / 7.390.318.000 | 1.255 / 52.244.871.000 |
| Tampak via API (retensi) | 104 / 28.034.502.500 | 12 / 161.063.200 | 102 / 1.778.565.900 | 160 / 14.880.421.400 | 870 / 7.337.368.000 | 1.248 / 52.191.921.000 |

### 14.4 Jago QRIS

- DB dan API: 102 baris / 1.778.565.900; seluruhnya `amountBasis=PRINCIPAL`, tanpa
  `principalMinor`/`feeMinor`/`totalMinor`, parser `gmail-jago-v1`, arah `DEBIT`, tidak deleted,
  102 fingerprint unik, tanpa baris metode lain.
- Email: 727 pesan Jago dalam 13 bulan; 197 kandidat QRIS; 148 sukses. Audit lane mencocokkan
  102/102 baris ke 102 email sukses berbeda, 0 baris DB tersisa.
- Tip nol diverifikasi ulang: 148/148 email sukses tip nol (138 literal `Rp 0`, 10 nilai `0`
  tanpa prefiks), 0 tip positif, 0 tip tak terbaca.
- 46 email sukses tidak diimpor dengan alasan `event_time_missing`: April 4, September 19,
  November 23. Ini cakupan template yang ditahan, bukan baris hilang; klaim yang benar adalah
  **102/148 email sukses terimpor**, bukan semua email sukses.

### 14.5 Jago Transfer

- DB dan API: 160 baris / 14.880.421.400; seluruhnya `PRINCIPAL`, tanpa fee/total, parser
  `gmail-jago-v1`, arah `DEBIT`, tidak deleted, 160 fingerprint unik, tanpa baris metode lain.
- Email: 163 kandidat/penanda sukses; audit lane mencocokkan 160/160, 0 baris DB tersisa.
  Pencarian Gmail independen menemukan 0 email dengan `Biaya`/`Fee`/`Total`; tidak ada baris
  biaya terpisah dan pokok tidak dihitung dua kali.
- 3 email tidak diimpor. Audit lane menyebut 2 transfer ke rekening sendiri dan 1 ditahan.
  Catatan: reason parser `own_account_transfer` berjumlah 0; reason Jago Desember 2025 yang
  tercatat adalah `outside_retention` 2, `unsafe_merchant` 1, `failed_status` 1, dan
  `unsupported_method` 12. Jadi label “self-transfer” adalah heuristik audit, bukan reason
  parser. Tidak ada bukti biaya hilang atau pokok ganda.

**Batas metode.** Pencocokan 1:1 email↔baris memakai multiset (nominal, menit) dari audit lane,
bukan pemetaan message-ID/`source_ref_hash`. Verifikasi independen menutup agregat, jumlah,
atribut, tip nol, ketiadaan fee, dan nol residu; bukan bukti setiap message-ID tersimpan.

### 14.6 Replay

- `POST /v1/gmail/sync` pada `2026-12-04T07:23:15Z` → **202**, `queued=true`,
  `coalesced=false`.
- Job `DELTA` selesai `07:23:48Z`: `seen=0`, `imported=0`, `duplicate=0`, `skipped=0`,
  `pages_done=1`.
- Agregat tetap 1.255 / 52.244.871.000; tidak ada baris baru.
- Dedupe same-scope Mandiri: 12 job, `seen=1.392`, `imported=110`, `duplicate=811`,
  `skipped=471` — persis seperti laporan lane. Constraint `UNIQUE(owner_id, fingerprint)`
  menjadi lapisan terakhir.
- Jalur duplikat spesifik Jago tetap **NOT RUN** karena tidak boleh memundurkan kursor atau
  mengubah job terminal.

### 14.7 DELTA dan temuan pra-baseline (snapshot 07:23Z)

- Baseline `2026-12-04T06:35:28Z`. Lima job DELTA (`06:35`, `06:50`, `07:06`, `07:21`, `07:23`)
  semuanya `0/0/0/0`; empat job pertama dalam ~46 menit, tiga di antaranya dalam ±31 menit.
- Tidak ada email bank setelah baseline: email bank terakhir `06:28:12Z`; tidak ada transaksi
  baru setelah `07:23:15Z`; total tidak berubah.
- **Temuan baru.** Tiga email bank masuk pada `06:16–06:28Z`, sebelum baseline. Satu di antaranya
  notifikasi QRIS Mandiri pada `06:26:15Z` dengan template `Pembayaran Berhasil`, field
  `Penerima`/`Merchant`/`Customer PAN`, nominal positif, dan tanggal transaksi `2026-12-04`.
  Berdasarkan `inferDirection`, parser akan mengklasifikasikannya `DEBIT` karena tidak ada
  penanda incoming (`menerima`/`diterima`/`dana masuk`). Tidak ada baris dengan
  nominal/tanggal itu di seluruh 1.255 transaksi tester — termasuk pencocokan skala major, x100,
  dan baris terhapus. Job `06:27:47` sudah berjalan setelah email dan memakai `period_start`
  `2026-12-02`, tetapi tetap `seen=0`; job `06:35` memulai `period_start` `06:27:48`, 93 detik
  setelah email. Ini bukan sekadar batas jendela; penyebabnya belum dijelaskan.
- Tiga `import_job` bulan `2026-12` yang berdekatan dengan job DELTA berstatus `EMPTY`,
  `error_code=configuration`, `counters_json={}`. Ini observasi sekunder yang perlu diperiksa
  bersama temuan di atas.
- Status: **FAIL** untuk gate DELTA email asli. Lima siklus kosong PASS, tetapi satu email bank
  asli (QRIS Mandiri `06:26:15Z`) tidak masuk ledger. Jangan klaim impor DELTA live PASS sampai
  miss ini dijelaskan dan satu email bank baru benar-benar masuk.
- **Tindak lanjut:** akar masalah ditemukan di adapter history Gmail dan sudah diperbaiki di
  worktree; lihat §14.12. Host masih memakai binary lama, jadi status gate belum berubah sampai
  deploy dan pemulihan diotorisasi.

### 14.8 Konsistensi Mandiri

- BI_FAST 104 / 28.034.502.500 dan QRIS 12 / 161.063.200 identik dengan snapshot sebelum Jago,
  sesudah Jago, dan sesudah replay.
- Tidak ada baris Mandiri yang dibuat selama jendela backfill Jago `05:26:11–05:40:15Z`;
  tidak ada baris Jago yang deleted atau memakai parser selain `gmail-jago-v1`.
- Legacy 877 / 7.390.318.000 tidak berubah.
- **Caveat:** notifikasi QRIS Mandiri `06:26:15Z` di §14.7 adalah transaksi Mandiri baru yang
  belum masuk. Konsistensi baris lama PASS, tetapi kelengkapan ledger Mandiri belum PASS; ini
  gap DELTA, bukan efek samping Jago.

### 14.9 FCM host

> **Status historis 07:45Z.** Bagian ini mencatat kondisi sebelum konfigurasi FCM. Per 11:32Z host
> sudah memuat 3 key `FCM_*`, 1 device aktif, preferensi `enabled=true`, dan 3 event / 3 delivery
> `SENT` (4/4 setelah email 12:03Z); hasil AC11/FR-106 ada di §14.13.

- `/etc/pam/pam-api.env`: 0 key `FCM_ENABLED`, 0 `FCM_PROJECT_ID`, 0
  `FCM_CREDENTIALS_JSON`, 0 `FCM_ACCESS_TOKEN*`.
- `device_registrations`: 1 total, 0 aktif, 1 revoked. `GET /v1/me/devices` mengembalikan
  1 item revoked, bukan array kosong; 0 perangkat aktif.
- `notification_events=0`, `notification_deliveries=0`, `notification_preferences=0`; API
  preferensi `enabled=false`, `noticeVersion=""`.
- Firebase: project `pam-recap` ada; satu app Android `com.pam.recap.debug`.
- Xiaomi `21061119AG` terhubung via wireless debugging; APK terpasang
  `com.pam.recap.debug` `1.0.0-debug`, SHA-256
  `30638e1050775e3248fb47c686ea9f278fbe93f1d0fde8240f17199d3fe8fd94`. APK tidak memuat
  sender ID/app ID/Firebase config; string `pam-recap` yang muncul di DEX hanya namespace
  package `com.pam.recap.*`. APK emulator `03f78328…ada` dipakai sebagai kontrol positif dan
  memang memuat sender ID/app ID.
- AC11 foreground/background/killed dan FR-106 untuk host **NOT RUN**. Synthetic direct dan
  emulator bukan bukti host. Status FCM host: **BLOCKED**.

### 14.10 Kontradiksi, batas, dan tindakan pemilik

1. **1.255 vs 1.248.** DB 1.255 / 52.244.871.000; API 1.248 / 52.191.921.000 karena clamp
   retensi. Selisih 7 baris legacy / 52.950.000 minor, bukan kehilangan data.
2. **1.997 vs 1.255.** Laporan Firebase memakai total global 1.997 (termasuk 742 milik owner
   lain); laporan Gmail memakai 1.255 milik tester. Dua scope berbeda, bukan kontradiksi data.
3. **“Tidak ada email bank baru”.** Benar untuk setelah baseline `06:35:28Z`; tidak benar untuk
   seluruh pagi. Tiga email bank masuk `06:16–06:28Z`, satu QRIS Mandiri debit tidak masuk
   ledger. Ini temuan QA yang tidak ada di laporan lane.
4. **“2 self-transfer”.** Heuristik audit, bukan reason parser; reason tersimpan adalah
   `outside_retention`/`unsafe_merchant`. Tidak ada bukti fee hilang atau pokok ganda.
5. **“GET /v1/me/devices kosong”.** Harfiah tidak benar: 1 item revoked. Yang benar: 0 aktif.
6. **`uptimeSeconds=0`.** Hardcoded di handler, bukan indikasi restart.
7. **APK “tanpa project pam-recap”.** String itu ada sebagai namespace package, bukan config
   Firebase; kesimpulan “tanpa config Firebase” tetap benar.
8. **Independensi.** Agregat, atribut, hash, schema, binary, Gmail search, tip, fee, dan reason
   skip diverifikasi ulang dengan query/script QA sendiri. Pencocokan 1:1 email↔baris tetap
   memakai audit lane (nominal+menit), bukan message-ID.
9. **Tindakan pemilik:** (a) DELTA — deploy binary fix dan pemulihan sempit sudah dijalankan
   atas otorisasi; hasilnya di §14.13; (b) FCM — tiga key sudah diterapkan, device aktif dan
   preferensi sudah benar, AC11/FR-106 diuji; hasilnya di §14.13; (c) koneksi `ya***` di luar
   uji, tidak perlu disentuh untuk gate tester; (d) putuskan cakupan 46 QRIS
   `event_time_missing` dan 3 transfer yang ditahan.
10. **Kesimpulan:** Jago QRIS/Transfer host, replay no-growth, Gmail tester, konsistensi baris
    lama Mandiri, DELTA email asli, dan FCM host + AC11/FR-106 memiliki bukti lead PASS.
    QA independen mengonfirmasi deploy, pemulihan, data, dan delivery; perilaku UI AC11/FR-106
    tetap bukti lead yang ditinjau karena QA bekerja read-only. Source fix ter-commit `1327d8c`
    dan status final dicatat di R-03.

### 14.11 Lokasi bukti

- Laporan lane: `~/.config/pam/uat-evidence-20261204/gmail_jago.md` dan
  `firebase_android.md`.
- Helper read-only: `hostdb.py` (SELECT/PRAGMA) dan `api.py` (auto-refresh, token tidak dicetak).
- Endpoint host: `/healthz`, `/readyz`, `/openapi.json`; build info binary via `grep -a`
  `vcs.revision`; DB via query agregat; Gmail via pencarian read-only; APK via `adb pull` ke
  direktori sementara di luar repo.
- Tidak ada email mentah, message ID, nominal individu, merchant, token, atau key yang disimpan
  di repo.

### 14.12 Tindak lanjut lead — akar masalah dan perbaikan DELTA

**Akar masalah.** `GoogleProvider.History` mendekode `messagesAdded` sebagai array
`{"id": ...}`, padahal Gmail mengirim `{"message": {"id": ...}}`. Akibatnya setiap halaman
history terlihat kosong: `messageIDs` selalu nol, `importHistoryMessages` tidak pernah dipanggil,
dan `CompleteGmailDelta` memajukan `history_cursor` ke `historyId` halaman tersebut. Semua email
bank yang tiba setelah backfill terakhir dilewati secara permanen, bukan hanya satu email.

**Bukti.** Probe `history.list` read-only dengan `startHistoryId` sebelum email `06:16Z`
mengembalikan pesan QRIS `06:26:15Z` di `messagesAdded`; probe dengan cursor setelah email tidak
mengembalikannya. Ini membuktikan Gmail menyediakan pesan tersebut dan adapter yang gagal
membacanya. Tes regresi `internal/gmail/google_history_test.go` gagal sebelum perbaikan
(`MessageIDs = []`) dan lulus setelah struct diperbaiki. Tes
`internal/gmail/delta_provider_regression_test.go` membuktikan alur end-to-end: kegagalan 503
sementara tidak menyimpan transaksi, percobaan berikutnya menyimpan tepat satu, kursor maju, dan
replay email yang sama menghasilkan duplicate tanpa baris kedua.

**Dampak yang terukur.** Empat notifikasi Mandiri setelah backfill terakhir tidak memiliki baris
yang cocok: `06:16:29Z` (payment, bukan QRIS/transfer), `06:26:15Z` (QRIS), `07:37:37Z` (QRIS),
dan `07:41:34Z` (QRIS). Pasangan `07:37/07:41` dapat merupakan notifikasi ganda untuk satu
transaksi; karena itu klaim yang aman adalah **empat notifikasi tertinggal, minimal satu QRIS
terkonfirmasi**, bukan “semua transaksi berbeda”. Temuan QA satu QRIS adalah subset dari dampak
ini.

**`EMPTY/configuration` dan template `v1`.** 23 `import_job` bertemplate `v1` dibuat sejak
25 November 2026 melalui `POST /v1/import-jobs` (jalur impor sisi klien/Android), bukan melalui
`EnsureGmailHistoryImportJob` yang memakai `gmail-multi-source-v1-incremental`. Job tersebut
berakhir `EMPTY`/`configuration` karena klien memfinalisasi demikian. Ini isu terpisah dari
akar masalah DELTA dan tidak menjelaskan miss `06:26:15Z`.

**Status perbaikan (historis).** Perbaikan ada di worktree backend (`internal/gmail/google.go`),
dengan dua tes regresi baru; `gofmt`, `build`, `vet`, dan `test ./... -count=1` PASS. Pada saat
§14.12 ditulis, host masih menjalankan binary lama `6e61da0`, sehingga gate DELTA tetap **FAIL**.
Deploy, pemulihan, koreksi waktu, dan bukti email baru sudah dijalankan kemudian; hasilnya ada di
§14.13.

### 14.13 Tindak lanjut lead — deploy, pemulihan, dan FCM/AC11 (11:32Z–11:57Z)

Bagian ini adalah bukti lead, bukan verdict QA independen. Tidak ada email penuh, message ID,
nominal individu, merchant, token, atau key yang dicetak.

**Deploy.** Binary parser fix SHA-256
`b8c4dd2012a46b9f7159d1a38fd4dcb13ebab5d54d60da8dcef3731741f67400` dipasang di
`/opt/pam-api/pam-api`; backup binary sebelumnya `pam-api.pre-parser-fix` SHA-256
`1b338d7b4cb6f066d60fa2219cfe9ebb78e1102a88b45d50ed29d03bcc19556c`. Service aktif
`2026-12-04T11:32:35Z`, `/healthz`/`/readyz` 200, OpenAPI tetap
`8c47632b837b7fc79fdff11b30ebf575e82385826e413762fd10f3e850001739`, schema 35. Env FCM
diterapkan dengan backup `/etc/pam/pam-api.env.bak-fcm-20261204T113215Z`; tiga key
(`FCM_ENABLED`, `FCM_PROJECT_ID=pam-recap`, `FCM_CREDENTIALS_JSON`) ada dengan mode file 600.

**Akar masalah kedua.** Template QRIS Livin produksi memakai label `Tanggal` / tanggal / `Jam` /
waktu pada baris terpisah. `dateLabelPattern` dan `isBridgeFieldLine` belum mengenali label `Jam`,
sehingga `event_at` jatuh ke `00:00 WIB` meskipun tanggal benar. Tes regresi
`TestParseLivinSeparateJamLabel` gagal sebelum fix (`2026-12-04 00:00 WIB`) dan lulus sesudahnya
(`2026-12-04 13:26:15 WIB`). `gofmt`, `build`, `vet`, dan `test ./... -count=1` PASS.

**Pemulihan DELTA.** Cursor tester dimundurkan ke `3627633` atas otorisasi pemilik, lalu
`POST /v1/gmail/sync` 202. Job `gsj_753daebd99dc51b303809c07c8721ea4` selesai `seen=15`,
`imported=3`, `duplicate=0`, `skipped=12`; total naik dari 1.255 / 52.244.871.000 menjadi
**1.258 / 52.278.171.000**. Tiga baris QRIS Mandiri yang dipulihkan kemudian dikoreksi
`event_at_ms`-nya dari `2026-12-03T17:00:00Z` (00:00 WIB) ke waktu body email:
`06:26:12Z`, `07:37:33Z`, dan `07:41:31Z`; jumlah/total tidak berubah. Koreksi memakai `UPDATE`
terikat pada `(id, owner_id, event_at_ms lama)` karena `source_ref_hash` unik tidak parsial membuat
soft-delete + re-import selalu duplicate. Email `06:16:29Z` adalah notifikasi payment, di luar
cakupan QRIS/transfer.

**Bukti email bank baru.** Email Mandiri QRIS diterima `11:56:10Z`, waktu body `11:56:07Z`, dan
menghasilkan tepat satu baris `tx_729f78565b12cccfeb3760edae3c37f4`: bank Mandiri, metode `QRIS`,
`DEBIT`, nominal 20.000.000 minor, `event_at=11:56:07Z`, parser `gmail-livin-v3`. Sebelumnya email
Jago QRIS `11:33:19Z` (body 18:33 WIB) juga menghasilkan tepat satu baris 1.500.000 minor, metode
`QRIS`, `event_at=11:33:00Z`. Replay berikutnya tidak menambah baris untuk kedua email.

**Replay deduplikasi.** Replay pertama dari `3627633` memproses 18 pesan, `imported=1` (email Jago
baru), `duplicate=3` (tiga QRIS yang dipulihkan), `skipped=14`. Replay kedua `imported=0`,
`duplicate=4`. Setelah email Mandiri baru, replay final `seen=21`, `imported=0`, `duplicate=5`,
`skipped=16`, total tetap **1.260 / 52.299.671.000** (snapshot `11:57Z`), cursor kembali `3629984`.
Ini membuktikan email yang sama tidak diimpor dua kali.

**Bukti pasca-jendela.** Verifikasi QA independen pada `12:05Z–12:20Z` menemukan satu email Mandiri
QRIS lagi: diterima `12:03:52Z`, waktu body `12:03:48Z`, dan menghasilkan tepat satu baris
`tx_8d8d99cb433c2713aac6c68e726da1e8` (Mandiri, `QRIS`, `DEBIT`, 100 minor, `event_at=12:03:48Z`,
parser `gmail-livin-v3`). Job DELTA `gsj_3283c1607030028f1b506b56e77d7648` `seen=3/imported=1/0/2`
dan event `ntf_4ac220b72426bd6ed611456b3f4b8d4e` terkirim `12:06:05Z`. Agregat per `12:20Z`
menjadi **1.261 / 52.299.671.100**, 4 event / 4 delivery `SENT`, cursor `3630182`. Ini bukti
tambahan bahwa setiap email bank baru menghasilkan tepat satu transaksi dengan waktu body yang
benar, bukan kegagalan deduplikasi.

**FCM host dan AC11/FR-106.** APK acceptance `com.pam.recap.debug` SHA-256
`9060da47f1590d33f68a817ee5e624c4eb6ea928cecf25f8de36324acc546396`, memuat sender ID
`449550218938`, project `pam-recap`, dan URL host. Xiaomi `21061119AG` terhubung wireless; tepat
1 registrasi aktif (`dev_a95ff138189514a3f38dd6c125199ef4`), preferensi `enabled=true`, izin
notifikasi granted. Tiga event / tiga delivery `SENT` pada snapshot `11:57Z`; setelah email baru
`12:03Z` menjadi empat event / empat delivery `SENT`:

| Uji | Bukti |
| --- | --- |
| Foreground | Reset event Jago; host `SENT` `11:45:35Z`; notifikasi `4201` diperbarui `11:45:36Z` saat `MainActivity` foreground. |
| Background | Reset event 3 transaksi; host `SENT` `11:46:05Z`; `FCM-Notification:482748923` tampil `11:46:06Z`; tap literal membuka layar **Transaksi / Desember 2026 / Semua** (FR-106 PASS). |
| Killed | Proses `pid=none`; host `SENT` `11:50:05Z`; `FCM-Notification:482991525` tampil `11:50:06Z`; proses dihidupkan FCM (`pid=17059`). Routing `OPEN_TRANSACTIONS` dari proses mati membuka layar Transaksi; tap literal killed tidak diulang karena shade MIUI tidak stabil. |
| Opt-out | Preferensi `enabled=false` `11:54:41Z`; delivery direset `PENDING`; setelah 40 detik tetap `PENDING`, tanpa `sent_at`, notifikasi tidak berubah. Opt-in `11:55:41Z`; host `SENT` `11:56:05Z`; `FCM-Notification:483348977` tampil `11:56:06Z`. |
| Replay | Setelah replay final, `notification_events=3`, `notification_deliveries=3`, seluruhnya `SENT`, dan `sent_at` tidak berubah. Tidak ada notifikasi kedua. |

Reset delivery di atas adalah tindakan harness uji yang diotorisasi pemilik; tidak ada perubahan
tabel transaksi dan tidak ada event baru. **Status akhir bukti:** DELTA email asli **PASS bukti
lead + QA**; delivery FCM host **PASS bukti lead + QA**; AC11/FR-106 **PASS bukti lead yang
ditinjau QA** (UI tidak dijalankan ulang karena batas read-only). Source fix ter-commit sebagai
`1327d8c` (parent `6a002b7`); binary host dibangun dari worktree yang sama sebelum commit sehingga
`vcs.revision=6a002b7` dan `vcs.modified=true`. Provenance-nya adalah parent tersebut ditambah
patch commit `1327d8c`, bukan build dari source lain. Commit source `1327d8c` sudah dipush ke
`feat/finance-mobile-live-closure`; tip branch memuat seluruh commit bukti. Verifikasi dengan
`git ls-remote origin refs/heads/feat/finance-mobile-live-closure`. Angka snapshot `11:57Z` dan
`12:20Z` dibedakan; lihat juga R-03.
