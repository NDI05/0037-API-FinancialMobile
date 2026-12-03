# Penutupan uji live Finance Mobile v0.3 — 3 Desember 2026

**Tanggal:** 3 Desember 2026 WIB
**Branch:** `feat/finance-mobile-live-closure`
**Baseline:** `24d22ec7d5447a522aa65a5caa0ce8e830cf0060`
**SHA kode terverifikasi:** `4a2f8718cb13f27013699d6eb7bef33b17cb9aa3`
**Lingkungan:** macOS lokal, SQLite UAT terisolasi, emulator `emulator-5554`, Firebase `pam-recap`
**Status:** PASS untuk build, test, migrasi, OpenAPI, Jago teknis, DELTA siklus kosong, dan FCM
live dari pemicu sintetis. QRIS bertip dan impor DELTA dari email bank asli masih BLOCKED.
Aktivasi Jago dan merge/deploy belum dijalankan.

Dokumen ini hanya memuat agregat. Tidak ada email mentah, alamat, message ID, nominal individu,
nomor rekening, nama merchant, token, kredensial, atau PII. Salinan database dan kredensial tetap
di penyimpanan privat di luar Git.

## 1. Ringkasan gate

| Gate | Hasil | Bukti ringkas |
| --- | --- | --- |
| OAuth Gmail | **PASS** | Koneksi `18090` `ACTIVE`/`idle`, tanpa reauth; private matching Jago memakai mailbox live yang sama. |
| Jago QRIS | **PASS teknis / BLOCKED tip** | 8 baris Desember 2026, total 129.550.000 minor; replay 18/0/8/10; 0 tip > 0 pada 148 baris tip; source tetap `active=0`. |
| Jago TRANSFER | **PASS teknis / menunggu persetujuan** | 16 baris November 2026, total 930.511.900 minor; replay 87/0/16/71; private matching 16/16; OI-25 dan pengecualian PASS; source tetap `active=0`. |
| DELTA | **PASS siklus kosong / BLOCKED impor live** | 3 job DELTA baru `0/0/0/0`, `COMPLETE`; 971 transaksi tetap; tidak ada email bank baru yang memenuhi syarat. |
| FCM device/event/delivery | **PASS live (pemicu sintetis)** | 1 device aktif ber-token, preferensi enabled; 3 event DELTA, 3 delivery `SENT`, provider ref dan `sent_at` terisi; notifikasi generik tampil. |
| Database/migrasi | **PASS** | Fresh 33 migrasi, 34 katalog, 5 source aktif, 0 Jago aktif; upgrade `032`→`033` aditif dan 0 event retroaktif. |
| Build/vet/test | **PASS** | `gofmt` bersih, `build`, `vet`, dan `test ./... -count=1` PASS pada `4a2f871`. |
| OpenAPI/Swagger | **PASS** | 3 test OpenAPI PASS; 4 endpoint runtime 200; hash OpenAPI repo = served. |
| Deploy impact | **Dianalisis, belum dijalankan** | Push branch fitur hanya CI; merge `main` memicu `deploy-host` dengan rollback binary dan migrasi forward-only. |

## 2. Lingkungan dan integritas data

- Listener `18090` PID `28465` dipertahankan; DB aktif tidak diubah dan cursor tidak disentuh.
- DB baseline `18090`: 971 transaksi email; Jago QRIS/TRANSFER `active=0`; 0 device, 0 preferensi,
  0 event, 0 delivery.
- DB bukti Jago: `/tmp/fm-jago-live-uat.XCPRg4/isolated.db`, skema 33, 995 transaksi; kedua source
  Jago `active=1` hanya di salinan ini.
- DB bukti FCM: `/tmp/fm-fcm-live.JG4NWC/isolated.db`, skema 33, 975 transaksi; salinan dari
  `18090` dengan fixture Gmail sintetis.
- Salinan simulasi retry/paralel: direktori temp terpisah, permission `600`, di luar Git.
- Lane dan commit:

| Lane | Branch | Commit | Isi |
| --- | --- | --- | --- |
| Jago/DELTA | `feat/fm-live-jago` | `13f1776` | Dokumen bukti Jago dan DELTA |
| FCM/Android | `feat/fm-live-fcm` | `ad54630`, `2222aea` | Kode FCM/token UAT, channel Android, dokumen bukti |
| QA baseline + final | `feat/fm-live-qa` | `80efdd0`, `a76aca1` | Dokumen QA baseline dan verifikasi QA final independen |
| Integrasi | `feat/finance-mobile-live-closure` | `4a2f871` | Merge ketiga lane; SHA kode terverifikasi |

## 3. Jago per metode

### 3.1 QRIS Desember 2026

- Impor live: 8 baris, total 129.550.000 minor (Rp1.295.500).
- Replay tercatat: 18 diperiksa / 0 impor / 8 duplikat / 10 dilewati, `COMPLETE`; baris dan total
  tetap 8 / 129.550.000.
- Replay baru pada salinan terpisah: 18 / 0 / 8 / 10, `COMPLETE`; total QRIS dan TRANSFER tidak
  berubah.
- Private matching dengan email asli: 8/8 cocok (status, metode, nominal, waktu); 0 mismatch,
  0 fetch error.
- QRIS bertip: 150 kandidat, 150 body terbaca, 102 terparse QRIS, 148 baris tip terbaca,
  **0 tip > 0**, 2 body tanpa baris tip. Tidak ada bukti tip positif untuk rekonsiliasi total debit.
- Keputusan: **QRIS tidak diaktifkan**; source tetap `active=0`.

### 3.2 TRANSFER November 2026

- Impor live: 16 baris, total 930.511.900 minor (Rp9.305.119).
- Replay tercatat: 87 / 0 / 16 / 71, `COMPLETE`; baris dan total tetap 16 / 930.511.900.
- Private matching dengan email asli: 16/16 cocok (status, metode, nominal, waktu); 0 mismatch,
  0 fetch error.
- OI-25: 16/16 email live tidak mencetak baris biaya; varian sintetis pokok+biaya diimpor sebagai
  total tepat sekali; varian tidak konsisten ditolak `fee_total_mismatch`; tidak ada transaksi biaya
  kedua.
- Pengecualian: rekening sendiri, VA, top-up, refund, transaksi masuk, gagal, dan tertunda ditolak
  dengan alasan stabil; tidak ada baris.
- Keputusan: **lulus parser/worker/storage/replay/private matching**, tetapi aktivasi **menunggu
  persetujuan pemilik**; source tetap `active=0`.

### 3.3 Migrasi aktivasi

Tidak ada migrasi aktivasi baru. `031.sql` dan `032.sql` tidak diedit. Kandidat SQL forward-only
untuk `src_jago_transfer` ada di dokumen Jago dan ditandai **belum diterapkan, menunggu
persetujuan**. Fresh/upgrade activation test tidak dijalankan karena migrasi aktivasi memang belum
ditambahkan; fresh/upgrade schema 33 tetap PASS.

## 4. DELTA

- Baseline: 971 transaksi, job DELTA terakhir `0/0/0/0` pada `2026-12-03T15:47:38Z`.
- Observasi read-only: `2026-12-03T16:02:37Z`–`16:33:44Z` (31 menit 07 detik), polling 60 detik;
  tidak ada sync manual dan cursor tidak diubah.
- Tiga job DELTA baru: `16:02:37Z`, `16:17:37Z`, `16:32:37Z`; semuanya `COMPLETE` dengan
  `0/0/0/0`.
- Jumlah transaksi tetap 971; tidak ada transaksi baru; `last_sync_at` bergerak ke `16:32:38Z`.
- Hasil: **PASS siklus kosong** dan **BLOCKED impor DELTA live** — tidak ada email bank baru yang
  memenuhi syarat. Ini bukan kegagalan worker.
- Replay DELTA live tidak dapat dijalankan karena tidak ada kandidat baru. Replay pada salinan
  terpisah untuk Jago membuktikan deduplikasi pesan yang sama, bukan impor DELTA baru.

## 5. FCM dan Android UAT

- Identitas pengirim: token akses OAuth2 statis dari sesi Firebase CLI; tanpa service-account key,
  tanpa impersonation, tanpa perubahan IAM. Firebase menerima tiga pesan live dan mengembalikan
  provider ref, membuktikan izin `cloudmessaging.messages.create` pada `pam-recap`.
- Device: 1 device aktif hasil registrasi aplikasi, `hasPushToken=true`; 1 registrasi manual
  sebelumnya dicabut. Preferensi server `enabled=true` (`push-notice-v1`); preferensi lokal app
  `enabled=true`; izin `POST_NOTIFICATIONS` diberikan.
- Event/delivery: 3 event `DELTA`, `tx_count=1`; 3 delivery `SENT`, `attempts=1`, provider ref dan
  `sent_at` terisi; 3 tautan event-transaksi.
- Penerimaan Firebase: tiga provider reference `projects/pam-recap/messages/...`.
- Notifikasi: channel `pam_transaction_new`, id 4201, importance `DEFAULT`; judul
  `Transaksi baru tercatat`, body `Buka Finance Mobile untuk melihat detail`; tanpa nominal,
  merchant, email, rekening, atau deskripsi.
- Replay/idempotensi: 103 job DELTA dalam jendela, 164 dilihat, 3 diimpor, 161 duplikat, 0 dilewati;
  transaksi/event/delivery tetap 975/3/3 setelah siklus berulang.
- Restart: impor dengan FCM nonaktif menghasilkan event/delivery `PENDING` (`attempts=0`, tanpa
  provider ref); setelah restart dengan FCM aktif, worker langsung mengirim menjadi `SENT`
  (`attempts=1`), notifikasi tampil, tanpa duplikat.
- Retry simulasi: endpoint lokal 500 lalu 200; request pertama `FAILED` `attempts=1` dengan
  `next_retry_at`, request kedua `SENT` `attempts=2`, total 2 request. Ini simulasi transport,
  bukan Firebase.
- Paralel simulasi: dua instance API berbagi satu DB dan fake endpoint selalu 200; hanya 1 request,
  delivery `SENT` `attempts=1`, tanpa duplikat.
- Backfill/manual/kredit/Bank Lain: seluruh 975 transaksi salinan adalah `EMAIL`/`DEBIT`; seluruh
  3 event berorigin `DELTA`; backfill 971 transaksi lama tidak membuat event. Gate event dan test
  paket menjaga manual, kredit, dan Bank Lain.
- Payload generik: `NotificationForCount` hanya memakai `tx_count`; data push hanya `type=DELTA` dan
  `eventId`; test privasi dan payload sender lulus.
- Catatan: pengiriman live pertama diterima Firebase tetapi tidak dirender karena izin Android baru
  diberikan setelah pesan tiba; pengiriman kedua dan ketiga tampil. Pengujian perangkat memakai
  emulator dan terverifikasi saat app foreground; background/closed belum diuji.

## 6. Verifikasi final pada SHA gabungan

Verifikasi dijalankan pada `4a2f8718cb13f27013699d6eb7bef33b17cb9aa3` di worktree integrasi.

| Pemeriksaan | Hasil |
| --- | --- |
| `gofmt -l cmd internal` | Kosong |
| `git diff --check` | PASS |
| `./scripts/go.sh build ./...` | PASS |
| `./scripts/go.sh vet ./...` | PASS |
| `./scripts/go.sh test ./... -count=1` | PASS — 13 paket tes + 3 paket tanpa tes |
| Migrasi fresh | PASS — schema 33, 34 katalog, 5 source aktif, 0 Jago aktif |
| Migrasi upgrade `032`→`033` | PASS — aditif, data lama utuh, 0 event retroaktif |
| OpenAPI well-formed/route coverage | PASS — 3 test |
| `/healthz`, `/readyz`, `/openapi.json`, `/docs` | 200, 200, 200, 200 |
| OpenAPI repo vs served SHA-256 | Identik — `8c47632b837b7fc79fdff11b30ebf575e82385826e413762fd10f3e850001739` |
| Schema database smoke | 33 migrasi, 34 katalog, 5 source aktif, 0 Jago aktif |

Verifikasi ulang pada tip `a21d63d` (commit dokumen di atas `4a2f871`) juga PASS dengan rangkaian
yang sama: `gofmt` bersih, `git diff --check`, `build`, `vet`, `test ./... -count=1`, tes migrasi
fresh/upgrade, 3 tes OpenAPI, smoke `18099` empat endpoint 200, schema 33, 34 katalog, 5 source
aktif, Jago `active=0`, dan hash OpenAPI identik. CI `backend` untuk push `a21d63d` juga PASS.

Verifikasi independen QA final pada `4a2f871` juga PASS untuk seluruh gate teknis; dokumennya ada
di [`LIVE_QA_FINAL_4a2f871.md`](LIVE_QA_FINAL_4a2f871.md). Tidak ada gate FAIL. Temuan yang tersisa
adalah blocker keputusan/aktivasi, host yang belum dideploy ke SHA closure, dan inkonsistensi
dokumentasi kecil pada hitungan kandidat tip (0/100 vs 150/148; keduanya menyimpulkan 0 tip positif).

## 7. Dampak deploy otomatis

- Push branch fitur tidak memicu `deploy-host`; workflow `backend` berjalan pada `feat/**` dan
  `pull_request`.
- Merge ke `main` memicu `deploy-host` bila ada perubahan kode non-dokumen. Workflow menjalankan
  `go vet`, `go test ./...`, build Linux, upload binary, restart `pam-api`, cek `/readyz`, dan
  rollback binary bila gagal.
- Migrasi DB berjalan saat startup dan bersifat forward-only. Lane ini **tidak menambah migrasi
  aktivasi**; migrasi yang ada tetap 33. Aktivasi Jago tetap memerlukan migrasi baru yang disetujui.
- Host UAT saat ini masih pada `24d22ec`; `/healthz`, `/readyz`, `/openapi.json`, dan `/docs` 200,
  OpenAPI identik dengan repo. Host belum menjalankan kode lane ini.
- Merge ke `main` dan deploy belum dijalankan; menunggu otorisasi.

## 8. Batas dan blocker

1. **QRIS bertip**: belum ada bukti tip > 0; QRIS tetap `active=0` dan rekonsiliasi total debit
   belum dapat dilakukan.
2. **Aktivasi TRANSFER**: parser/worker/storage/replay/private matching lulus, tetapi persetujuan
   pemilik belum diberikan; source tetap `active=0`.
3. **DELTA live**: tidak ada email bank baru yang memenuhi syarat; status `PASS siklus kosong` dan
   `BLOCKED impor DELTA live`.
4. **FCM live**: pengiriman nyata, tetapi pemicu event adalah fixture Gmail sintetis, bukan email
   bank asli. Identitas pengirim UAT adalah token Firebase CLI berumur pendek; produksi tetap
   service account.
5. **Perangkat**: emulator, foreground; background/closed dan ponsel fisik belum diuji.
6. **Jago**: job impor pertama tidak tersimpan di snapshot; bukti impor dikuatkan oleh waktu
   pembuatan baris dan README lane. Salinan transfer dengan message ID baru berisiko menjadi
   transaksi berbeda. Audit tip dibatasi 150 kandidat terbaru.
7. **Deploy**: merge/deploy belum dijalankan; host UAT masih kode baseline.

## 9. Serah terima ke PM untuk penguncian SRS

Endpoint yang perlu dikunci mengikuti `internal/httpapi/openapi.json` dan
`docs/specifications/contracts/FINANCE_MOBILE_V03_OPENAPI.md`:

- Gmail: `POST /v1/gmail/connect/start`, `GET /v1/gmail/connect/callback`,
  `GET /v1/gmail/status`, `POST /v1/gmail/sync`, `POST /v1/gmail/disconnect`.
- Notifikasi: `GET/PUT /v1/me/notification-preferences`, `GET/POST /v1/me/devices`,
  `DELETE /v1/me/devices/{deviceId}`.
- Worker Jago/DELTA dan FCM tidak menambah endpoint publik; kontraknya internal.

Status bukti live: Jago QRIS/TRANSFER teknis PASS dengan aktivasi tertahan; DELTA siklus kosong;
FCM live PASS dari pemicu sintetis. PM dapat mengunci dokumentasi endpoint dan perilaku kontrak
yang sudah terverifikasi, tetapi belum dapat menyatakan aktivasi Jago, impor DELTA bank asli, atau
deploy produksi sebagai selesai. Merge/deploy menunggu otorisasi pemilik.
