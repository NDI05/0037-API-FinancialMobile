# Aktivasi Jago dan rescan bank-scoped — 4 Desember 2026

**Tanggal:** 4 Desember 2026 WIB
**Branch:** `feat/finance-mobile-live-closure`
**Baseline:** `b203ced2be4a096e827399dd9f5799326049d9b2`
**Kode lane:** `0f59a33` (`feat(gmail): rescan late-activated bank sources`)
**SHA integrasi yang diuji:** `73fcea3a7f886f8d1c487a411e57ba4a8b3f3b14`
**Lingkungan:** macOS lokal, salinan SQLite konsisten dari listener UAT `18090`, worker kandidat pada port `18104`
**Status:** PASS untuk migrasi `034`/`035`, rescan Jago bank-scoped termasuk bulan retensi tertua
(Agustus), impor live 8 QRIS + 16 TRANSFER, private matching, replay, dan restart. DELTA email
bank asli tetap **BLOCKED** karena belum ada email baru; QRIS bertip positif **PASS penolakan**
(parser menahan, nominal 0, tidak ada baris dibuat), sedangkan bukti total debit live tetap tidak
tersedia.

Dokumen ini hanya memuat agregat. Tidak ada email mentah, alamat email, message ID, nominal
individu, nama merchant, nomor rekening, token, kredensial, atau PII. Salinan database dan
kredensial tetap di penyimpanan privat di luar Git.

## 1. Ringkasan gate

| Gate | Hasil | Bukti ringkas |
| --- | --- | --- |
| Migrasi `034` aktivasi Jago | **PASS** | Pada salinan schema 33, kedua source Jago menjadi `active=1`; source lain tidak berubah. |
| Migrasi `035` bank scope | **PASS** | Schema akhir 35; indeks unik `(owner, month, COALESCE(bank_id,''))`; upgrade `034`→`035` mempertahankan job lama dan menolak duplikat. |
| Penjadwalan rescan akun lama | **PASS** | Setelah seluruh bulan legacy selesai, scheduler membuat job BACKFILL per bank untuk bulan yang belum punya coverage terminal bank tersebut. |
| Rescan bulan retensi tertua | **PASS** | Tes bank-scoped mencapai `2026-08`; simulasi salinan UAT mengembalikan 13 bulan termasuk Agustus. |
| Impor live QRIS Desember | **PASS teknis** | 8 baris, total 129.550.000 minor; job bank `COMPLETE` 18/8/0/10. |
| Impor live TRANSFER November | **PASS teknis** | 16 baris, total 930.511.900 minor; job bank `COMPLETE` 87/16/0/71. |
| Private matching email asli | **PASS** | 8/8 QRIS dan 16/16 TRANSFER cocok; 0 unmatched, 0 extra, 0 amount/meta error. |
| Replay/restart | **PASS** | Target Des/Nov tidak berubah setelah restart; tidak ada baris atau job kedua. |
| Cursor DELTA dan bank lain | **PASS** | Hash cursor identik dengan sumber; agregat Mandiri/BRI tidak berubah. |
| Pengecualian Jago | **PASS** | 34 tes top-level, 93 PASS, 0 FAIL, 1 SKIP (sampel privat tidak diset). |
| DELTA email bank asli | **BLOCKED** | Siklus kosong `0/0/0/0` `COMPLETE`; belum ada email bank baru yang memenuhi syarat. |
| QRIS bertip positif | **PASS penolakan** | Parser menahan tip nonnol sebagai `UNRESOLVED`/`FeeTotalMismatch`, nominal 0, tidak ada baris; bukti total debit live tetap tidak tersedia. |

## 2. Lingkungan dan integritas data

- Listener asli `18090` PID `28465` tidak dihentikan dan tidak diubah. Database aktif
  `/private/tmp/fm-safari-uat.bVXY7P/isolated.db` tidak ditulis oleh pengujian ini.
- Baseline database aktif: schema 33, 971 transaksi, kedua source Jago `active=0`, coverage
  Mandiri/BRI lengkap 13 bulan.
- Salinan bukti: `/tmp/fm-jago-rescan.iiyGWa/isolated.db`, permission `600`, di luar Git.
- Salinan dibuat dengan `.backup` SQLite, bukan copy file, sehingga konsisten saat listener aktif.
- Worker kandidat dijalankan pada port `18104` dengan `FCM_ENABLED=false`; port `18100` dipakai
  sesi pengujian paralel dan tidak dihentikan.
- Setelah boot kandidat, schema salinan menjadi 35, katalog 34, seluruh 7 source aktif, dan kedua
  source Jago `active=1` hanya di salinan ini.

## 3. Gap yang diperbaiki

Backfill awal berjalan satu job per owner/bulan dan memindai seluruh bank yang aktif saat itu.
Akun lama yang sudah menyelesaikan seluruh bulan sebelum Jago diaktifkan tidak akan pernah
memindai Jago: bulan-bulan tersebut sudah `COMPLETE`, sehingga scheduler tidak membukanya lagi.

Perbaikan pada `0f59a33`:

- `gmail_sync_jobs.bank_id` (migrasi `035`) memberi scope bank pada job BACKFILL.
- `MissingBankBackfillMonths` menghitung bulan yang belum punya coverage terminal untuk bank
  tertentu, memakai `import_job_banks` non-incremental dan state `COMPLETE`/`EMPTY`.
- `nextBankBackfill` hanya memilih bulan yang job all-bank-nya sudah selesai, sehingga tidak
  menduplikasi scan yang sedang berjalan.
- `EnsureGmailBankBackfillJob` membuat satu job per owner/bank/bulan dan memakai ulang job terminal
  hanya bila coverage bank untuk bulan itu memang masih hilang; restart tidak membuat job kedua.
- `sourceGate.onlyBank` membatasi query Gmail ke domain bank yang dipilih; transaksi, cursor DELTA,
  dan coverage bank lain tidak disentuh.

Migrasi `034` tidak diedit. Migrasi `035` bersifat forward-only dan aditif.

## 4. Hasil rescan live

Salinan schema 33 menjalankan kandidat dan menerapkan `034` + `035`. Worker memindai Jago per bulan
retensi. Target utama:

| Bulan | Metode | Baris | Total minor | Job bank (seen/imported/duplicate/skipped) |
| --- | --- | ---: | ---: | --- |
| 2026-12 | QRIS | 8 | 129.550.000 | 18 / 8 / 0 / 10 `COMPLETE` |
| 2026-11 | TRANSFER | 16 | 930.511.900 | 87 / 16 / 0 / 71 `COMPLETE` |

Riwayat retensi lain yang ikut ditemukan (di luar target utama, tetap dalam cakupan satu tahun):

| Bulan | Metode | Baris | Total minor | Job bank (seen/imported/duplicate/skipped) |
| --- | --- | ---: | ---: | --- |
| 2026-10 | QRIS | 27 | 281.378.300 | 69 / 36 / 0 / 33 `COMPLETE` |
| 2026-10 | TRANSFER | 9 | 770.616.700 | 69 / 36 / 0 / 33 `COMPLETE` |
| 2026-09 | TRANSFER | 17 | 1.587.084.200 | 79 / 17 / 0 / 62 `COMPLETE` |

Total salinan setelah rescan: 1.048 transaksi (971 baseline + 77 baris Jago). Bulan retensi
2026-08 masih `RUNNING` saat worker dihentikan untuk pengujian restart; job tersebut akan
dilanjutkan oleh proses berikutnya dan tidak memengaruhi target Desember/November.

## 5. Replay, restart, dan idempotensi

- Replay halaman yang sama tidak menambah baris: job bank memakai identitas pesan Gmail dan
  `duplicate_count`; target Des/Nov tetap 8/16.
- Restart kandidat pada salinan yang sama tidak membuat job bank kedua untuk bulan yang sudah
  `COMPLETE`; target tetap 8/16 dan total tidak berubah.
- Job `2026-12` dan `2026-11` berakhir `COMPLETE` dengan coverage Jago `8/8` dan `16/16`.
- Cursor DELTA sebelum dan sesudah rescan memiliki hash SHA-256 yang sama; nilai cursor tidak
  dicetak.
- Agregat Mandiri/BRI sebelum dan sesudah rescan identik:

| Bank | Metode | Baris | Total minor |
| --- | --- | ---: | ---: |
| BRI | BI_FAST | 8 | 821.321.600 |
| BRI | QRIS | 30 | 285.199.500 |
| BRI | TRANSFER | 5 | 140.000.000 |
| Mandiri | BI_FAST | 104 | 28.034.502.500 |
| Mandiri | QRIS | 824 | 6.765.281.400 |

## 6. Private matching

Matcher privat membaca email asli dari mailbox UAT dan mencocokkan setiap baris database pada
bulan/metode target. Hanya agregat yang dicatat:

| Bulan | Metode | Baris DB | Email terparse | Cocok | Unmatched | Extra | Amount error | Meta error | Total DB = cocok |
| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | --- |
| 2026-12 | QRIS | 8 | 8 | 8 | 0 | 0 | 0 | 0 | 129.550.000 |
| 2026-11 | TRANSFER | 16 | 16 | 16 | 0 | 0 | 0 | 0 | 930.511.900 |

Matcher dijalankan pada salinan terpisah agar tidak menambah beban worker. Percobaan pertama
terkena rate limit Gmail saat worker sedang memindai; setelah worker dihentikan sementara,
matcher selesai tanpa error. Tidak ada isi email atau ID pesan yang disimpan dalam laporan.

## 7. Pengecualian dan keputusan parser

Tes terarah `TestJago*`, `TestSourceGate*Jago*`, `TestActiveJago*`, dan rescan bank-scoped:

- 34 tes top-level, 93 PASS, 0 FAIL, 1 SKIP.
- SKIP: `TestJagoRealSampleParses` karena `PAM_JAGO_SAMPLE` tidak diset; sampel asli sudah
  dicakup private matching live di atas.
- Cakupan PASS: varian templat ketat, transfer masuk/kredit, nominal ambigu, penerima wajib,
  rekening sendiri, virtual account, top-up, refund, status gagal/tertunda, kontradiksi status,
  biaya bertumpuk dihitung sekali pada total, replay identitas pesan, dan QRIS tip nonnol ditahan.

Keputusan:

- **TRANSFER** lulus parser/worker/storage/replay/private matching. Aktivasi sudah disetujui
  pemilik dan migrasi `034` mengaktifkannya pada kandidat.
- **QRIS tip nol** lulus untuk 8 baris Desember. QRIS bertip positif tetap ditahan; belum ada
  bukti total debit yang bisa direkonsiliasi, sehingga statusnya **BLOCKED**.

## 8. DELTA

- Baseline DELTA pada salinan: job/transaksi/total dicatat sebelum menunggu email baru.
- Selama jendela uji tidak ada email bank asli baru yang memenuhi syarat.
- Siklus DELTA berakhir `0/0/0/0` `COMPLETE`; jumlah transaksi dan total tidak berubah.
- Status: **PASS siklus kosong**, **BLOCKED impor DELTA live**. Tidak ada permintaan kepada
  pemilik untuk membuat transaksi buatan.

## 9. Batas dan status rilis

- Pengujian memakai salinan database dan mailbox UAT, bukan database produksi.
- Bulan retensi 2026-08 belum selesai saat worker dihentikan; ini di luar target dan akan
  dilanjutkan scheduler.
- Merge, deploy, dan migrasi pada host belum dijalankan; keduanya menunggu otorisasi pemilik.
- Laporan ini tidak mengotorisasi merge/deploy dan bukan pengganti QA independen. Hasil QA
  kandidat ada di [`QA_RELEASE_READINESS_2026-12-04.md`](QA_RELEASE_READINESS_2026-12-04.md).

## 10. Perintah reproduksi ringkas

```bash
# Salinan konsisten dari listener aktif (listener tidak dihentikan)
sqlite3 /private/tmp/fm-safari-uat.bVXY7P/isolated.db ".backup '/tmp/fm-jago-rescan/isolated.db'"

# Kandidat pada port kosong dengan salinan DB
APP_ENV=development DATABASE_URL="file:/tmp/fm-jago-rescan/isolated.db" PORT=18104 \
FCM_ENABLED=false GMAIL_WORKER_INTERVAL_SECONDS=5 ./pam-api

# Verifikasi agregat target (tanpa PII)
sqlite3 -readonly /tmp/fm-jago-rescan/isolated.db \
  "SELECT method_code, month_id, COUNT(*), SUM(amount_minor) FROM transactions
   WHERE bank_id = (SELECT bank_id FROM user_banks WHERE catalog_id='bank_jago')
     AND deleted_at IS NULL AND month_id IN ('2026-12','2026-11')
   GROUP BY method_code, month_id;"
```

## 11. Pembaruan penutupan — 4 Desember 2026

Kandidat final `9ee246a` menambahkan `TestBankRescanReachesOldestRetainedMonth`; commit ini hanya
menambah tes, sehingga runtime tetap `003b924`.

- Salinan UAT schema 33 → 35 mempertahankan 2 job BACKFILL Agustus `COMPLETE`, 827 job DELTA,
  `history_cursor`/`sync_state` kedua koneksi Gmail, jumlah transaksi, dan total nominal.
- Simulasi `MissingBankBackfillMonths` pada salinan dengan satu bank Jago aktif mengembalikan 13
  bulan, termasuk `2026-08`, dalam urutan terbaru lebih dulu.
- Tes `TestBankRescanReachesOldestRetainedMonth` PASS: scan Agustus hanya memakai domain Jago,
  mencatat satu job bank-scoped `COMPLETE`, mempertahankan state Mandiri, dan replay tidak
  memindai ulang.
- `TestJagoQRISNonZeroTipIsHeldNotGuessed` PASS: tip positif tetap `UNRESOLVED`, nominal 0, dan
  tidak ada baris dibuat. Status perilaku menjadi **PASS penolakan**; bukti total debit live
  tetap tidak tersedia.
- CI run `47193966397` pada `9ee246a` PASS (`go vet`, `go test`, `go build`).
- Merge/deploy/migrasi host PASS pada 4 Desember 2026: `main` `6e61da0`, deploy run
  `47260611852`, host schema 35, Jago 2/2 aktif, data host tidak berubah. Rescan live host masih
  menunggu Gmail host dihubungkan ulang (`needs_reauth`).
