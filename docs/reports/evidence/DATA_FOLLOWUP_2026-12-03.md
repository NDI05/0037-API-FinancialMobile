# Tindak lanjut data Finance Mobile v0.3 — coverage per bank, OI-25, dan migrasi

**Tanggal:** 3 Desember 2026 WIB
**Branch:** `feat/finance-mobile-v03` (worktree `fm-integration`)
**Basis:** `189940c` + integrasi `feat/fm-gmail-followup` (`7c26da0`)
**Status:** bukti lokal/synthetic **PASS**; produksi/Turso, koreksi data nyata, merge, dan deploy **NOT RUN**.

Dokumen ini menutup temuan PM tentang coverage yang tidak terpisah per bank, dampak OI-25 pada baris lama, dan bukti migrasi. Bukti parser Jago ada di [`GMAIL_JAGO_FOLLOWUP_2026-12-03.md`](GMAIL_JAGO_FOLLOWUP_2026-12-03.md).

## 1. Coverage per pemilik, bank, dan bulan

Sebelum perubahan, `summary.coverage` untuk bank dengan source aktif membaca `import_jobs` terbaru milik pemilik+bulan tanpa dimensi bank. Satu scan multi-source karena itu bisa membuat BRI mewarisi status COMPLETE milik Mandiri.

Perubahan:

- Migrasi `030.sql` menambah `import_job_banks` (PK `owner_id, job_id, bank_id`, FK ke `import_jobs` dan `user_banks`). Satu baris mencatat bank yang benar-benar dipindai job beserta counter per bank.
- `TrackImportJobBanks` membuat baris `RUNNING` saat job dimulai atau saat job bulan tambahan dibuat untuk transaksi lintas bulan.
- `ImportBatch` menaikkan `matched/imported/duplicate/skipped/unresolved` per bank di transaksi database yang sama dengan penulisan transaksi.
- `FinalizeImportJob` memberi status terminal per bank. Job `COMPLETE` menjadi `COMPLETE` untuk bank yang punya kandidat dan `EMPTY` untuk bank yang tidak punya kandidat.
- `bankImportCoverage` hanya membaca baris bank tersebut pada bulan tersebut. Job lama tanpa baris `import_job_banks` jatuh ke coverage manual (`PARTIAL` bila ada transaksi, `EMPTY` bila tidak), bukan mewarisi status bank lain.
- Bank manual-only tetap `PARTIAL`/`EMPTY` dan tidak pernah diklaim tersinkron email.

Bukti test:

| Test | Hasil |
| --- | --- |
| `TestPerBankCoverageUsesJobBankOutcome` — Mandiri `COMPLETE`, BRI `EMPTY`, Bank Lain `PARTIAL`, owner lain `EMPTY` | PASS |
| `TestUpgradeFrom029KeepsLegacyCoverageSafeAndActivatesJagoTransfer` — job legacy tanpa baris bank → manual, bukan COMPLETE | PASS |

## 2. Aktivasi Jago

Migrasi `031.sql` hanya mengaktifkan `src_jago_transfer` dengan `evidence_ref` ke bukti parser. `src_jago_qris` tetap nonaktif karena penanda status positif templat QRIS lama belum tervalidasi. Tidak ada source Jago lain yang diaktifkan.

Test `TestJagoActivationIsTransferOnly` memeriksa tepat satu source Jago aktif dan referensi buktinya. `TestUpgradeFrom029...` memeriksa hasil yang sama setelah upgrade.

## 3. Audit OI-25 read-only

Perintah baru:

```bash
DATA_ENCRYPTION_KEY=<base64-32-byte> \
  go run ./cmd/pam-audit -db /path/ke/snapshot-terisolasi.db -report oi25
```

Perintah membuka SQLite dengan `mode=ro&_pragma=query_only(1)`, tidak menjalankan migrasi, dan tidak menulis apa pun. Untuk snapshot lokal yang memakai development key publik, tambahkan `-dev-key`; jangan pakai flag itu untuk data nyata.

Klasifikasi:

- **Kandidat:** transaksi `EMAIL` dengan `amount_minor == principalMinor`, atribut `principalMinor`/`feeMinor`/`totalMinor` lengkap, `total == principal + fee`, dan `amountBasis` kosong atau `PRINCIPAL`. Usulan nominal = `totalMinor`.
- **Dikecualikan:** atribut tidak lengkap, nilai negatif/nol tidak valid, total tidak konsisten, `amountBasis` tidak dikenal, `amountBasis=TOTAL` tetapi nominal tersimpan masih principal, atau nominal tersimpan bukan principal/total.
- **Baris tanpa bank:** dihitung per `source`, `parser_version`, dan arah. Tidak ada pemetaan bank yang ditebak.
- **Dampak cache:** jumlah `summaries` dan `analyses` pada owner+bulan yang terdampak dihitung, bukan diubah. Koreksi nominal harus menaikkan revisi bulan; Ringkasan dan Analisis akan diregenerasi dari revisi baru.

Bukti pada database sintetis terisolasi (bukan data pengguna):

| Metrik | Nilai |
| --- | --- |
| Baris `EMAIL` dipindai | 8 |
| Kandidat koreksi | 2 |
| Delta nominal kandidat | 16.500 minor |
| Baris dikecualikan | 3 (total tidak konsisten, bukti kurang, basis bertentangan) |
| Baris `bank_id NULL` | 2 grup |
| Cache Ringkasan terdampak | 1 |
| Cache Analisis terdampak | 1 |
| Perubahan baris setelah dua kali audit | 0 |

Test `TestRunOI25IsReadOnlyAndIdempotent` menjalankan audit dua kali dan membandingkan output JSON; nominal serta jumlah baris tidak berubah.

### Rencana koreksi idempoten (belum diterapkan)

Koreksi produksi memerlukan otorisasi pemilik terpisah dan tidak boleh berupa SQL buta karena atribut tersegel dan AAD mengikat pemilik:

1. Jalankan audit pada snapshot terisolasi; simpan daftar `transactionId` kandidat dan hash laporan.
2. Untuk setiap kandidat, buka payload tersegel, validasi ulang `principal + fee == total`, lalu tulis `amount_minor = totalMinor` dan `amountBasis = "TOTAL"` dalam satu transaksi database.
3. Gunakan syarat idempoten `WHERE id = ? AND owner_id = ? AND amount_minor = ?` (nominal principal lama); baris yang sudah terkoreksi tidak cocok dan dilewati.
4. Naikkan `month_revisions` owner+bulan sekali per batch, lalu biarkan Ringkasan/Analisis diregenerasi. Jangan menulis ulang ciphertext analisis lama.
5. Jalankan audit lagi; kandidat harus menjadi 0 dan jumlah baris tidak berubah.

Tidak ada mode apply pada `pam-audit`, dan tidak ada perubahan database produksi/Turso pada pekerjaan ini.

## 4. Migrasi dan integritas

| Bukti | Hasil |
| --- | --- |
| Fresh install | 31 migrasi, 34 katalog aktif, 6 source impor aktif, FK bersih |
| Upgrade 022 → 31 | 31 migrasi, 2 transaksi lama utuh (total 6.912 minor), `bank_id`/`method_code` tetap NULL, 0 bank ditebak, 1 summary legacy utuh, FK bersih |
| Upgrade 029 → 31 | 31 migrasi, job legacy tanpa baris per bank, Jago transfer aktif/QRIS nonaktif, transaksi lama tetap NULL, FK bersih |
| Buka ulang database | Tidak ada migrasi tambahan; jumlah tetap 31 |

Perintah verifikasi:

```bash
./scripts/go.sh build ./...
./scripts/go.sh vet ./...
./scripts/go.sh test ./... -count=1
```

Seluruh paket lulus pada worktree integrasi, termasuk `internal/store`, `internal/gmail`, `internal/audit`, dan `internal/httpapi`.

## 5. FCM/backend

Lane FCM durable (`PENDING`/`FAILED`/`SENT`/`CANCELLED`, retry berbatas, pembatalan token permanen, nonaktif default) sudah ada dari `5c15b3f` dan tetap lulus `internal/push` serta `internal/httpapi`. Tidak ada kredensial live yang ditambahkan. Pengiriman FCM nyata, Azure AI, dan Turso staging **NOT RUN** karena memerlukan akun/kredensial/otorisasi.

## 6. Batas dan otorisasi

- Semua bukti di atas berasal dari SQLite sintetis/terisolasi dan test lokal; bukan data pengguna, bukan produksi.
- Koreksi OI-25 pada data nyata, migrasi produksi, merge ke `main`, dan deploy **belum dijalankan** dan memerlukan instruksi pemilik terpisah.
- Pemetaan transaksi lama tanpa bank sengaja tidak ditebak; keputusan pemetaan memerlukan bukti tambahan atau keputusan pemilik.
