# Validasi langsung Finance Mobile v0.3 — Gmail, Azure, Turso, OI-25, Jago

**Tanggal:** 3 Desember 2026
**Baseline kode backend:** `f476e1f` (`feat/finance-mobile-v03`)
**Baseline kode Android:** `dc8be59` (`main`)
**Lingkungan:** salinan database UAT lokal yang terisolasi, backend uji pada `127.0.0.1:18090`, OAuth Google `gmail.readonly`, Turso `pam-real-uat` (ap-southeast-1), dan emulator Android.

Dokumen ini hanya memuat hasil agregat. Tidak ada token, kunci, alamat email, ID pesan Gmail, ID transaksi, atau isi email yang dicetak atau disimpan di repo. Semua nilai rahasia tetap berada di file privat di luar repo.

## 1. Ringkasan matriks

| Gate | Hasil | Bukti ringkas |
|---|---|---|
| OAuth Gmail live + refresh token | **PASS** | Refresh token lama ditolak Google (`needs_reauth`); consent ulang pemilik berhasil, callback `302`, koneksi aktif kembali. |
| Mandiri QRIS — backfill live | **PASS** | 11 kandidat, 6 tersimpan, 5 ditolak `status_unproven`, 0 duplikat pada run pertama. |
| Mandiri QRIS — delta live | **PASS** | Worker delta berjalan tiap 5 detik; tidak ada email baru, job `COMPLETE` tanpa error. |
| Deduplikasi replay bulan yang sama | **PASS** | Backfill ulang: 11 dilihat, **0 impor**, **6 duplikat**, 5 skip; total baris dan nominal tidak berubah. |
| Coverage per bank | **PASS** | Job yang sama mencatat Mandiri `COMPLETE` (6/0/6/0) dan BRI `EMPTY` (0/0/0/0). |
| Mandiri BI-FAST live | **NOT RUN** | Mailbox yang dapat diakses hanya berisi QRIS; tidak ada email BI-FAST live. Parser/unit test BI-FAST tetap PASS. |
| BRI QRIS / sesama BRI / antarbank live | **NOT RUN** | Tidak ada mailbox BRI yang terhubung; coverage BRI pada job Gmail terbukti 0. Parser/unit test BRI tetap PASS. |
| Jago TRANSFER live via OAuth | **BLOCKED** | Tidak ada koneksi/mailbox Jago. Hold migrasi `032` tetap aktif; fixture/parser test PASS. |
| Jago QRIS live | **BLOCKED** | Tetap ditahan; belum ada bukti metode + sukses pada templat QRIS yang sama. |
| Azure classifier live | **PASS** | Deployment `pam-category-gptoss120b`, model `gpt-oss-120b`, region `japanwest`, 3.241 dtk, 291 prompt/109 completion token, 2 kasus sintetis benar. |
| Turso `pam-real-uat` upgrade | **PASS** | Migrasi 16→32; 209 transaksi, 9 user, 1 summary, 3 analysis, 34 bank katalog, 7 source (5 aktif); Jago 0 aktif. |
| OI-25 audit read-only (snapshot lokal) | **PASS** | 1.661 baris EMAIL dipindai, 0 kandidat, 6 dikecualikan `missing_evidence`, 1.665 baris legacy tanpa bank, delta 0; dua run identik. |
| OI-25 audit read-only (snapshot Turso) | **PASS** | 55 baris EMAIL dipindai, 0 kandidat, 0 dikecualikan, 209 baris legacy tanpa bank, delta 0. |
| Android Daftar/Login/dua bank | **PASS** | Emulator Android 17 (SDK 37), Play Services tersedia; lihat evidence Android. |
| FCM foreground/background/tap | **NOT RUN** | Firebase project belum punya Android app, `google-services.json`/4 build property kosong, service account backend belum ada. |

## 2. Lingkungan uji terisolasi

- Database: salinan `pam-gmail-uat.db` di direktori temp privat; database asli tidak diubah.
- Migrasi salinan: 22→32, 1.665 transaksi legacy utuh; seluruh `bank_id`/`method_code` legacy tetap `NULL`; 5 source aktif; Jago TRANSFER/QRIS nonaktif.
- Backend: build `cmd/api` dari `f476e1f`, port `18090`, `GMAIL_PROVIDER=google`, `GMAIL_MODE=polling`, redirect `http://127.0.0.1:18090/v1/gmail/connect/callback`, scope `gmail.readonly`.
- OAuth: client dan callback lingkungan uji; pemilik memberi persetujuan langsung melalui halaman Google. Tidak ada client secret atau token yang masuk repo/chat.
- FCM dan LLM kategori dimatikan pada profil ini (`FCM_ENABLED=false`, `CATEGORY_LLM_ENABLED=false`, `LLM_PROVIDER=fake`) agar hasil Gmail tidak bercampur dengan layanan lain.
- Data yang dilaporkan: hanya hitungan, status, dan nominal agregat.

## 3. Gmail live

### 3.1 OAuth dan pemulihan koneksi

- Koneksi UAT lama menyimpan refresh token yang sudah tidak dapat dipakai. Percobaan refresh live pada salinan menghasilkan `needs_reauth` dan worker berhenti memanggil Gmail.
- Pemilik membuka alur consent Google untuk akun mailbox Mandiri dan menyetujui `gmail.readonly`.
- Callback diterima backend (`302`), state OAuth dikonsumsi, koneksi baru tercatat `ACTIVE`, dan `needs_reauth` hilang.
- Deep link `pam://gmail/connected` memunculkan pesan browser “address invalid” setelah callback; ini tidak memengaruhi penyimpanan koneksi karena callback sudah selesai sebelum redirect.

### 3.2 Backfill dan delta

Job backfill Desember 2026:

| Metrik | Nilai |
|---|---|
| Kandidat cocok | 11 |
| Tersimpan | 6 |
| Duplikat | 0 |
| Skip | 5 |
| Alasan skip | `status_unproven` |
| Unresolved | 0 |
| Error | — |

Delta berjalan berkala setelah backfill. Tidak ada email baru pada jendela uji, sehingga delta selesai `COMPLETE` dengan 0 impor dan 0 error. Ini membuktikan jalur delta tidak gagal, tetapi bukan bukti impor delta baru.

### 3.3 Deduplikasi dan coverage per bank

Backfill bulan yang sama diputar ulang pada salinan:

| Metrik | Run pertama | Run ulang |
|---|---|---|
| Dilihat | 11 | 11 |
| Tersimpan | 6 | **0** |
| Duplikat | 0 | **6** |
| Skip | 5 | 5 |
| Total transaksi | 1.671 | **1.671** |
| Nominal baru (minor) | 123.900.100 | **123.900.100** |

Coverage per bank pada job run ulang:

| Bank | State | Matched | Imported | Duplicate | Skipped |
|---|---|---|---|---|---|
| Mandiri | `COMPLETE` | 6 | 0 | 6 | 0 |
| BRI | `EMPTY` | 0 | 0 | 0 | 0 |

Semua 6 baris baru adalah QRIS Mandiri; tidak ada baris BI-FAST atau BRI pada mailbox ini. Nominal agregat yang tampil di Android adalah **Rp1.239.001** (6 transaksi).

### 3.4 Batasan

- Mailbox yang dapat diakses hanya berisi notifikasi Mandiri QRIS. Mandiri BI-FAST, BRI QRIS, BRI sesama BRI, dan BRI antarbank **belum terbukti secara live**.
- Parser dan gerbang sumber untuk BI-FAST/BRI tetap lulus test sintetis; lihat suite `internal/gmail` dan evidence sebelumnya.
- Tidak ada email Jago pada mailbox ini.

## 4. Jago

- Hold migrasi `032` tetap berlaku: `bank_jago` TRANSFER dan QRIS `active=0` pada database UAT dan pada salinan.
- Suite Jago dijalankan ulang pada `f476e1f`: test template context, own-account, VA, gagal, top-up, nominal ambigu, replay message ID, dua message ID berbeda, fee sekali, dan gerbang sumber **PASS**.
- `TestJagoRealSampleParses` **SKIP** pada sesi ini karena `PAM_JAGO_SAMPLE` tidak di-set; bukti P0 terhadap MIME asli tetap mengacu pada baseline `f476e1f`.
- **Live Jago OAuth dan storage belum dijalankan**: tidak ada koneksi/mailbox Jago yang diotorisasi. Aktivasi TRANSFER/QRIS di lingkungan nyata tetap memerlukan keputusan pemilik dan bukti jalur live.
- Risiko replay yang tetap terbuka: deduplikasi memakai identitas pesan Gmail. Kiriman ulang dengan **message ID baru** dan nominal/waktu identik akan tampak sebagai transaksi baru. Tidak ada kunci stabil lain pada templat TRANSFER; batasan ini diterima untuk kandidat aktivasi TRANSFER dan harus dicatat untuk QRIS.

## 5. Azure classifier live

- Resource: `pam-ai-student-74eab38`, deployment `pam-category-gptoss120b`, model `gpt-oss-120b`, region `japanwest`, SKU GlobalStandard.
- Request sintetis: 2 kandidat (QRIS debit dan transfer kredit), kategori bawaan.
- Hasil: HTTP 2xx, 3.241 dtk, 291 prompt token, 109 completion token, 0 reasoning token; kedua kandidat mendapat kategori yang benar (`food`, `income`), `needs_review=false`.
- Tidak ada nominal, tanggal, isi email, atau data pribadi yang dikirim pada smoke ini.

## 6. Turso `pam-real-uat`

- Sebelum upgrade: skema migrasi **16**, 209 transaksi, 9 user, 83 import job.
- Backup logis pra-upgrade dibuat di direktori privat; 29 tabel, seluruh count cocok.
- Upgrade 16→32 dijalankan dengan runner migrasi backend pada database UAT.
- Sesudah upgrade: 32 migrasi, 209 transaksi, 9 user, 1 summary, 3 analysis, 34 bank katalog, 7 bank import source (5 aktif, 2 nonaktif), 0 source Jago aktif.
- Backup logis pasca-upgrade juga dibuat; 45 tabel, seluruh count cocok.
- Tidak ada tabel atau baris yang hilang. Jago tetap ditahan oleh `032`.

## 7. Audit OI-25 read-only

### 7.1 Snapshot UAT lokal (migrasi 32, 1.671 transaksi)

| Metrik | Nilai |
|---|---|
| Baris EMAIL dipindai | 1.661 |
| Kandidat koreksi | 0 |
| Dikecualikan | 6 (`missing_evidence`) |
| Baris legacy tanpa bank | 1.665 |
| Grup tanpa bank | 6 |
| Delta nominal | 0 |
| Perubahan baris | 0 |

Audit dijalankan dua kali pada snapshot read-only; output identik (SHA-256 output yang sama). Tidak ada baris yang diubah.

### 7.2 Snapshot Turso pasca-upgrade

| Metrik | Nilai |
|---|---|
| Baris EMAIL dipindai | 55 |
| Kandidat koreksi | 0 |
| Dikecualikan | 0 |
| Baris legacy tanpa bank | 209 |
| Grup tanpa bank | 4 |
| Delta nominal | 0 |

Tidak ada kandidat koreksi pada kedua snapshot. Koreksi OI-25 pada data nyata, bila nanti diperlukan, harus berupa migrasi idempoten terpisah dengan otorisasi pemilik.

## 8. Gate yang belum dijalankan dan kebutuhan minimum

| Gate | Status | Kebutuhan minimum |
|---|---|---|
| Mandiri BI-FAST live | NOT RUN | Mailbox dengan notifikasi BI-FAST Mandiri dan consent pemilik; re-run backfill pada profil terisolasi. |
| BRI QRIS/sesama/antarbank live | NOT RUN | Mailbox BRI dengan ketiga varian dan consent pemilik; source BRI sudah aktif di katalog. |
| Jago TRANSFER live | BLOCKED | Koneksi OAuth Jago + mailbox dengan templat asli; aktivasi source hanya di DB uji terisolasi; hold `032` tetap di DB utama. |
| Jago QRIS live | BLOCKED | Bukti metode QRIS + status sukses pada templat yang sama; keputusan pemilik. |
| FCM foreground/background/tap | NOT RUN | Android app di Firebase project, `google-services.json` atau 4 build property, service account backend + `FCM_ENABLED=true`, device Play Services dengan izin notifikasi. |
| Merge/deploy/production | NOT RUN | Otorisasi pemilik terpisah. |

## 9. Batas otorisasi

- Tidak ada merge ke `main`, deploy, aktivasi Jago, atau koreksi data produksi pada sesi ini.
- Database asli `pam-gmail-uat.db` tidak diubah; seluruh uji Gmail memakai salinan.
- Turso `pam-real-uat` adalah database UAT dan di-upgrade sesuai instruksi; backup pra/pasca-upgrade disimpan privat.
- Rahasia (client secret, refresh/access token, database token, API key, kredensial login) tidak masuk repo, chat, atau dokumen ini.

## 10. Referensi

- Baseline backend: `f476e1f` (`feat/finance-mobile-v03`).
- Baseline Android: `dc8be59` (`main`).
- Evidence terkait: `GMAIL_JAGO_FOLLOWUP_2026-12-03.md`, `DATA_FOLLOWUP_2026-12-03.md`, `FOLLOWUP_V03_2026-12-03.md`.
- Evidence Android live UAT: `pam-app/docs/reports/evidence/ANDROID_LIVE_UAT_2026-12-03.md`.
