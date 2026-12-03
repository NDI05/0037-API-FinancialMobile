# Bukti live Jago dan DELTA — Finance Mobile v0.3

**Tanggal:** 3 Desember 2026
**SHA baseline:** `24d22ec7d5447a522aa65a5caa0ce8e830cf0060`
**Branch:** `feat/fm-live-jago` (worktree terpisah)
**Lingkungan:** macOS, Go 1.27.4, SQLite 3.54.0, instance UAT `127.0.0.1:18090`
**Lingkup:** verifikasi Jago QRIS/TRANSFER, replay, private matching, OI-25, pengecualian,
status QRIS bertip, keputusan aktivasi, dan observasi DELTA.

Dokumen ini hanya memuat hitungan, status, dan nominal agregat. Tidak ada alamat email, isi email,
subjek, nama merchant, nomor rekening, message ID Gmail, ID transaksi, token, kredensial, atau
nominal individu yang dicetak atau disimpan di repo. Nilai rahasia tetap berada di file privat di
luar repo dan hanya dibaca ke environment proses sementara.

## 1. Ringkasan

| Gate | Hasil | Bukti ringkas |
| --- | --- | --- |
| Jago QRIS — impor live | **PASS teknis** | 8 baris Desember 2026; total agregat tetap setelah replay. |
| Jago QRIS — replay | **PASS** | Replay tercatat 18 diperiksa / 0 impor / 8 duplikat / 10 dilewati, `COMPLETE`; replay baru pada salinan terpisah menghasilkan angka yang sama. |
| Jago QRIS — tip | **BLOCKED** | 0 dari 148 baris tip pada 150 kandidat pembayaran terbaru menunjukkan tip > 0; QRIS tidak diaktifkan. |
| Jago TRANSFER — impor live | **PASS teknis** | 16 baris November 2026; total agregat tetap setelah replay. |
| Jago TRANSFER — replay | **PASS** | Replay tercatat 87 / 0 / 16 / 71, `COMPLETE`; replay baru pada salinan terpisah untuk QRIS juga tidak mengubah total Transfer. |
| Jago TRANSFER — OI-25 | **PASS** | 16/16 email live tanpa baris biaya; varian sintetis pokok+biaya diimpor sebagai total tepat sekali, varian tidak konsisten ditolak `fee_total_mismatch`. |
| Jago TRANSFER — pengecualian | **PASS** | Rekening sendiri, VA, top-up, refund, transaksi masuk, gagal, dan tertunda ditolak dengan alasan stabil. |
| Aktivasi QRIS | **TIDAK DIAKTIFKAN** | Bukti tip belum ada; tidak ada migrasi/seed yang diubah. |
| Aktivasi TRANSFER | **MENUNGGU PERSETUJUAN** | Parser, worker, storage, dan replay lulus; persetujuan pemilik belum diberikan. |
| DELTA live | **PASS siklus kosong / BLOCKED impor** | Tidak ada email baru yang memenuhi syarat sepanjang jendela observasi; job `COMPLETE` tanpa impor. |

## 2. Lingkungan dan baseline

- Instance UAT aktif: port `18090`, PID `28465`, database
  `/private/tmp/fm-safari-uat.bVXY7P/isolated.db`. Instance ini tidak dihentikan, tidak di-restart,
  dan cursor/database-nya tidak diubah. Semua query ke database ini memakai mode baca-saja.
- Baseline database UAT: schema 33, 971 transaksi email, `src_jago_qris.active=0`,
  `src_jago_transfer.active=0`, dan job DELTA terakhir `0/0/0/0` pada `2026-12-03T15:47:38Z`.
- Salinan bukti Jago: `/tmp/fm-jago-live-uat.XCPRg4/isolated.db`, schema 33, 995 transaksi.
  Kedua source Jago bernilai `active=1` hanya di salinan ini; database UAT tetap `active=0`.
- Salinan replay baru: `/private/tmp/fm-jago-replay-1796314253/isolated.db`, dibuat dengan
  `.backup` SQLite, permission `600`, di luar Git. Database aktif tidak disentuh.
- Koneksi Gmail yang sama dipakai untuk verifikasi dan replay; token hanya dibaca ke environment
  proses sementara dan tidak pernah dicetak.

## 3. Jago per metode

### 3.1 Verifikasi database

| Metode | Periode | Baris | Total minor (1/100 IDR) | Total agregat IDR | Source di salinan |
| --- | --- | --- | --- | --- | --- |
| QRIS | Desember 2026 | 8 | 129.550.000 | Rp1.295.500 | `src_jago_qris.active=1` |
| TRANSFER | November 2026 | 16 | 930.511.900 | Rp9.305.119 | `src_jago_transfer.active=1` |

- Schema salinan: 33 migrasi (versi 1–33 lengkap), 995 transaksi email.
- Tidak ada baris Jago lain di luar 8 QRIS Desember dan 16 TRANSFER November.
- Database UAT aktif tetap 971 transaksi dan 0 baris Jago; kedua source Jago tetap nonaktif.

### 3.2 Replay yang sudah tercatat

| Metode | Job | Diperiksa | Impor | Duplikat | Dilewati | State | Baris sebelum/sesudah | Total sebelum/sesudah (minor) |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| QRIS | BACKFILL 2026-12 | 18 | 0 | 8 | 10 | `COMPLETE` | 8 / 8 | 129.550.000 / 129.550.000 |
| TRANSFER | BACKFILL 2026-11 | 87 | 0 | 16 | 71 | `COMPLETE` | 16 / 16 | 930.511.900 / 930.511.900 |

- Job QRIS dibuat `15:48:44Z`, selesai `15:48:50Z`; job TRANSFER dibuat `15:50:44Z`, selesai
  `15:51:14Z`. Keduanya `COMPLETE`.
- Baris QRIS sudah dibuat `15:48:14Z`, sebelum job replay QRIS. Baris TRANSFER dibuat
  `15:48:50Z–15:49:36Z`, sebelum job replay TRANSFER. Jadi replay memang memproses baris yang sudah
  ada, bukan impor pertama.
- Total sebelum/sesudah diambil dari `baseline-both.json` dan query agregat pada salinan yang sama.
- Batas bukti: job impor pertama tidak lagi tersimpan di snapshot ini; yang tersimpan adalah job
  replay. Hitungan impor pertama (8 QRIS/10 dilewati dan 16 TRANSFER/71 dilewati) mengacu pada
  `output/se-backend-readiness/jago/README.md` dan dikuatkan oleh waktu pembuatan baris di atas,
  bukan oleh baris job impor pertama yang masih ada.

### 3.3 Replay baru pada salinan terpisah

- Salinan dibuat dari database bukti, lalu hanya job BACKFILL `2026-12` di salinan yang dihapus.
  Cursor, source, dan database aktif tidak diubah.
- Kandidat `24d22ec` dijalankan pada port `18093` dengan koneksi Gmail yang sama dan interval worker
  5 detik. Instance dihentikan dengan `SIGTERM` setelah job selesai (`shutdown_requested`).
- Hasil:

| Job | Diperiksa | Impor | Duplikat | Dilewati | State |
| --- | --- | --- | --- | --- | --- |
| DELTA (otomatis) | 0 | 0 | 0 | 0 | `COMPLETE` |
| BACKFILL 2026-12 (replay) | 18 | 0 | 8 | 10 | `COMPLETE` |

- Jumlah baris salinan tetap 995; total QRIS tetap 129.550.000 minor dan total TRANSFER tetap
  930.511.900 minor.
- Replay ini membuktikan deduplikasi berdasarkan identitas pesan Gmail yang sama. Replay ini tidak
  membuktikan bahwa salinan email yang diteruskan dengan message ID baru akan dikenali sebagai
  transaksi yang sama.

## 4. Private matching dengan email asli

Helper sementara dijalankan dari worktree (untracked, dihapus sebelum commit). Helper membuka
database baca-saja, mendekripsi referensi pesan dan payload sensitif di memori, mengambil pesan
Gmail asli, lalu membandingkan hasil parser dengan baris database. Tidak ada nilai individu yang
dicetak.

| Metode | Baris diperiksa | Cocok | Tidak cocok | Fetch error | Yang dibandingkan |
| --- | --- | --- | --- | --- | --- |
| QRIS | 8 | 8 | 0 | 0 | status `PARSED`, metode QRIS, nominal impor, waktu transaksi |
| TRANSFER | 16 | 16 | 0 | 0 | status `PARSED`, metode TRANSFER, nominal impor, waktu transaksi |

Semua 8 QRIS dan 16 TRANSFER cocok dengan email aslinya. Tidak ada perbedaan nominal, waktu, atau
metode pada sampel yang diperiksa.

## 5. OI-25 pada TRANSFER

- 16/16 email TRANSFER live tidak mencetak baris biaya/total; `amountBasis=PRINCIPAL` dan nominal
  impor sama dengan pokok. Tidak ada transaksi biaya kedua.
- Varian sintetis dengan pokok + biaya + total yang konsisten menghasilkan satu nominal impor
  sebesar total (biaya sudah termasuk), bukan dua transaksi. Varian dengan total tidak konsisten
  ditolak `fee_total_mismatch`.
- Test worker/storage yang lulus: `TestGmailImportCountsTransferFeeOnceAtTotal`,
  `TestJagoTransferFeeCountedOnceAtTotal`, dan
  `TestJagoThankYouOpeningCountsStackedFeeOnceAtTotal`.
- Batas: jalur biaya tidak terpicu oleh email live Jago pada periode ini; bukti jalur biaya berasal
  dari varian sintetis dan test, bukan dari email live.

## 6. Pengecualian transfer dan QRIS

| Kasus | Bukti | Alasan stabil | Hasil |
| --- | --- | --- | --- |
| Transfer rekening sendiri | 2 fixture + 3 subtest | `own_account_transfer` | Ditolak, tidak ada baris |
| Transfer ke virtual account | 1 varian sintetis + test | `va_not_eligible` | Ditolak, tidak ada baris |
| Top-up | 2 fixture/varian + test | `top_up_not_eligible` | Ditolak, tidak ada baris |
| Refund | 1 varian sintetis + 3 subtest | `refund_not_eligible` | Ditolak, tidak ada baris |
| Transaksi masuk | 1 varian sintetis + test | `incoming_credit_not_eligible` | Ditolak sebagai kredit, tidak ada debit |
| Gagal | 2 fixture + 6 subtest status | `failed_status` | Ditolak, tidak ada baris |
| Tertunda | 1 varian sintetis + 2 subtest status | `status_unproven` | Ditolak, tidak ada baris |
| QRIS bertip > 0 | 1 fixture + 2 subtest | `fee_total_mismatch` | Ditahan, tidak ada baris |
| Metode tidak terbukti | 3 fixture | `unsupported_method` | Ditahan |
| Transfer generik tanpa narasi selesai | 4 fixture | `status_unproven` | Ditahan |

Test gerbang sumber juga membuktikan bahwa source nonaktif, bank belum dipilih, dan pengirim palsu
tidak dapat mengimpor. Semua test yang dijalankan lulus.

## 7. Status QRIS bertip

- Pencarian Gmail untuk subjek pembayaran Jago menghasilkan 150 kandidat terbaru.
- Seluruh 150 body berhasil diambil dan didekode pada audit final; percobaan pertama sempat
  mengalami fetch error sementara, lalu diulang dengan retry sampai 0 fetch error.
- Dari 150 body: 102 terparse sebagai QRIS, 48 ditahan karena varian/metode belum terbukti.
- Hasil tip: **0 positif**, 148 nol, 2 body tanpa baris tip, 0 nilai tip tidak terbaca.
- Delapan QRIS yang sudah diimpor juga menunjukkan tip nol pada private matching.
- Karena tidak ada bukti tip > 0, rekonsiliasi total debit (amount + tip) dengan bukti bank tidak
  dapat dilakukan. Status: **BLOCKED bukti QRIS bertip**. QRIS tetap tidak diaktifkan.

## 8. Keputusan aktivasi

- **QRIS: TIDAK DIAKTIFKAN.** Tidak ada bukti transaksi bertip; parser juga sengaja menahan tip
  positif sampai ada rekonsiliasi total. Tidak ada migrasi atau seed yang diubah.
- **TRANSFER: lulus parser, worker, storage, replay, private matching, dan pengecualian.** Namun
  persetujuan aktivasi belum diberikan, sehingga source tetap nonaktif. Tidak ada migrasi atau seed
  yang diubah.
- Tidak ada migrasi aktivasi baru. Karena itu fresh/upgrade activation test tidak dijalankan;
  menjalankannya tanpa migrasi aktivasi hanya akan menguji keadaan nonaktif yang sudah diketahui.
- Kandidat SQL berikut adalah usulan forward-only, **belum diterapkan, menunggu persetujuan**.
  Jangan edit `031.sql` atau `032.sql`.

```sql
-- BELUM DITERAPKAN — menunggu persetujuan pemilik/Data engineer.
-- Hanya TRANSFER yang diusulkan aktif; QRIS tetap 0.
UPDATE bank_import_sources
   SET active = 1,
       evidence_ref = 'docs/reports/evidence/LIVE_JAGO_DELTA_2026-12-03.md#8-keputusan-aktivasi',
       activated_at = '2026-12-03T00:00:00Z',
       updated_at = '2026-12-03T00:00:00Z'
 WHERE id = 'src_jago_transfer'
   AND catalog_id = 'bank_jago'
   AND method_code = 'TRANSFER'
   AND template_version = 'gmail-jago-v1';
```

## 9. DELTA

- Baseline: 971 transaksi, job DELTA terakhir `0/0/0/0` pada `2026-12-03T15:47:38Z`.
- Observasi baca-saja: `2026-12-03T16:02:37Z` sampai `2026-12-03T16:33:44Z` (31 menit 07 detik).
  Database dipantau setiap 60 detik; tidak ada sync manual dan tidak ada perubahan cursor. Worker
  UAT yang sudah berjalan tetap menjadi satu-satunya pemroses.
- Job DELTA yang tercatat pada jendela ini:

| Job | Dibuat | Selesai | Diperiksa | Impor | Duplikat | Dilewati | State |
| --- | --- | --- | --- | --- | --- | --- | --- |
| DELTA 1 | `16:02:37Z` | `16:02:38Z` | 0 | 0 | 0 | 0 | `COMPLETE` |
| DELTA 2 | `16:17:37Z` | `16:17:39Z` | 0 | 0 | 0 | 0 | `COMPLETE` |
| DELTA 3 | `16:32:37Z` | `16:32:38Z` | 0 | 0 | 0 | 0 | `COMPLETE` |

- Jumlah job naik dari 16 sebelum jendela menjadi 19; jumlah transaksi tetap 971 dan tidak ada
  transaksi baru setelah baseline. `gmail_connections.last_sync_at` bergerak ke `16:32:38Z`.
- Tidak ada email baru yang memenuhi syarat sepanjang jendela. Karena itu tidak ada kandidat debit
  baru untuk diverifikasi dan replay DELTA live tidak dapat dijalankan.
- Status: **PASS siklus kosong** dan **BLOCKED impor DELTA live**. Ini bukan kegagalan worker:
  ketiga job selesai `COMPLETE` tanpa error, tetapi belum ada notifikasi baru untuk dibuktikan.

## 10. Verifikasi build dan test

| Perintah | Hasil |
| --- | --- |
| `gofmt -l internal/gmail internal/store` | kosong |
| `./scripts/go.sh test ./internal/gmail ./internal/store -count=1` | `ok` (gmail 5,994 dtk; store 5,256 dtk) |
| `./scripts/go.sh build ./...` | exit 0 |
| `./scripts/go.sh vet ./...` | exit 0 |
| Test Jago terarah (OI-25, replay, pengecualian, tip) | `PASS` |

Tidak ada perubahan kode pada branch ini; commit hanya berisi dokumen bukti ini.

## 11. Batas risiko dan blocker

- **Salinan transfer dengan message ID baru** dapat tampak sebagai transaksi baru karena templat
  Jago tidak mencetak referensi stabil. Replay message ID yang sama aman; forwarding/salinan dengan
  ID baru tidak dapat digabungkan hanya dari nominal dan waktu.
- **Job impor pertama tidak tersimpan** di snapshot; yang tersedia adalah job replay dan waktu
  pembuatan baris. Ini dibatasi dan dicatat di §3.2.
- **Audit tip dibatasi 150 kandidat terbaru**; tidak ada tip > 0 pada 148 baris tip yang terbaca,
  tetapi ini bukan bukti bahwa tip tidak pernah terjadi di seluruh riwayat.
- **Jalur biaya TRANSFER live tidak terpicu**; bukti OI-25 jalur biaya berasal dari varian sintetis
  dan test.
- **DELTA live belum membuktikan impor**: tidak ada email baru yang memenuhi syarat sepanjang
  jendela observasi. Ini bukan kegagalan worker; statusnya `PASS siklus kosong` dan
  `BLOCKED impor DELTA live`.
- **Aktivasi TRANSFER belum disetujui**; source tetap nonaktif sampai ada persetujuan eksplisit.
