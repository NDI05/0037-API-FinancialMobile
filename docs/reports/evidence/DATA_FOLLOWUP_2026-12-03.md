# Tindak lanjut data Finance Mobile v0.3 — coverage per bank, OI-25, dan migrasi

**Tanggal:** 3 Desember 2026 WIB
**Branch:** `feat/finance-mobile-v03` (worktree `fm-integration`)
**Basis:** `372a680` pada `feat/finance-mobile-v03`; perbaikan parser bentuk asli di atasnya
**Status:** bukti lokal/synthetic **PASS**; OI-25 live, Turso staging, Azure live, koreksi data nyata, merge, dan deploy **NOT RUN**. Jago TRANSFER dan QRIS **ditahan**.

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
| `TestUpgradeFrom029KeepsLegacyCoverageSafeAndHoldsJagoSources` — job legacy tanpa baris bank → manual, bukan COMPLETE | PASS |

## 2. Aktivasi Jago: TRANSFER dan QRIS ditahan

<a id="jago-transfer-hold"></a>
### 2.1 Hold TRANSFER melalui migrasi 032

Migrasi `031.sql` sempat mengaktifkan `src_jago_transfer` untuk varian templat yang diaudit. PM kemudian menemukan dua regresi P0 pada parser Jago: frasa penyelesaian pada sampel MIME asli tidak cocok dengan pencocokan baris penuh, dan transfer ke `Rekening Sendiri` masih diklasifikasikan sebagai debit. Perbaikan parser final ada pada branch ini: sampel asli yang dibaca lokal menghasilkan `PARSED`/`TRANSFER`/`DEBIT`, fixture sintetis membuktikan jalur parser sampai database, replay message ID yang sama tetap satu baris, dan rekening sendiri/footer/VA/gagal/top-up/ambigu menghasilkan nol transaksi. Bukti OAuth Finance Mobile dan mailbox live yang diotorisasi belum ada, sehingga hold tetap berlaku.

Migrasi forward-only `032.sql` karena itu menahan source tersebut tanpa mengubah `031.sql`:

- `src_jago_transfer` → `active = 0`, `activated_at = NULL`, `evidence_ref = 'docs/reports/evidence/DATA_FOLLOWUP_2026-12-03.md#jago-transfer-hold'`, `updated_at = '2026-12-03T00:00:00Z'`, dijaga oleh `id`, `catalog_id = 'bank_jago'`, `method_code = 'TRANSFER'`, dan `template_version = 'gmail-jago-v1'`.
- `src_jago_qris` → tetap `active = 0`, `activated_at = NULL`, dengan `evidence_ref` ke `#jago-qris-hold`, dijaga oleh guard yang sama untuk `QRIS`.
- Tidak ada source Jago lain yang diaktifkan.

<a id="jago-qris-hold"></a>
### 2.2 Hold QRIS

QRIS Jago tidak pernah diaktifkan: templat QRIS lama belum punya penanda status positif yang tervalidasi, dan formulir pembayaran generik membuktikan sukses tetapi tidak membuktikan metode. Hold ini independen dari perbaikan parser TRANSFER dan tetap berlaku.

### 2.3 Status akhir dan gate reaktivasi

| Jalur | Migrasi | `src_jago_transfer` | `src_jago_qris` |
| --- | --- | --- | --- |
| Fresh install | 32 | inactive, `activated_at` NULL | inactive, `activated_at` NULL |
| Upgrade 022 → 32 | 32 | inactive, `activated_at` NULL | inactive, `activated_at` NULL |
| Upgrade 029 → 32 | 32 | inactive, `activated_at` NULL | inactive, `activated_at` NULL |
| Buka ulang database | tetap 32 | tidak berubah | tidak berubah |

Test `TestJagoSourcesAreHeldAfterMigration032` memeriksa identitas source, status inactive, `activated_at` NULL, dan `evidence_ref` hold pada instalasi baru. `TestUpgradeFrom029KeepsLegacyCoverageSafeAndHoldsJagoSources` memeriksa hasil yang sama setelah upgrade, termasuk boot kedua.

Reaktivasi hanya boleh melalui migrasi forward baru setelah **(1)** kedua regresi P0 Jago lulus pada bukti mailbox live yang diotorisasi (gate lokal sudah lulus untuk sampel asli dan fixture sintetis), **(2)** perilaku storage dan replay/duplikat terverifikasi pada lingkungan uji, dan **(3)** pemilik mengotorisasi penggunaan live. Fresh install dan setiap jalur upgrade harus tetap berakhir dengan Jago TRANSFER dan QRIS nonaktif sampai gate itu terpenuhi.

## 3. Audit OI-25 read-only

Perintah baru:

```bash
DATA_ENCRYPTION_KEY=<base64-32-byte> \
  go run ./cmd/pam-audit -db /path/ke/snapshot-terisolasi.db -report oi25
```

Perintah membuka SQLite dengan `mode=ro&_pragma=query_only(1)`, tidak menjalankan migrasi, dan tidak menulis apa pun. Untuk snapshot lokal yang memakai development key publik, tambahkan `-dev-key`; jangan pakai flag itu untuk data nyata.

**Status snapshot live: NOT RUN.** Tidak ada snapshot OI-25 live yang diotorisasi pada sesi ini, jadi audit tidak dijalankan pada data nyata dan tidak ada baris yang diubah. Bukti yang dijalankan ulang adalah fixture sintetis terisolasi melalui `TestRunOI25IsReadOnlyAndIdempotent`; laporan hanya memuat hitungan, bukan ID transaksi, message ID, atau nominal mentah.

Klasifikasi:

- **Kandidat:** transaksi `EMAIL` dengan `amount_minor == principalMinor`, atribut `principalMinor`/`feeMinor`/`totalMinor` lengkap, `total == principal + fee`, dan `amountBasis` kosong atau `PRINCIPAL`. Usulan nominal = `totalMinor`.
- **Dikecualikan:** atribut tidak lengkap, nilai negatif/nol tidak valid, total tidak konsisten, `amountBasis` tidak dikenal, `amountBasis=TOTAL` tetapi nominal tersimpan masih principal, atau nominal tersimpan bukan principal/total.
- **Baris tanpa bank:** dihitung per `source`, `parser_version`, dan arah. Tidak ada pemetaan bank yang ditebak.
- **Dampak cache:** jumlah `summaries` dan `analyses` pada owner+bulan yang terdampak dihitung, bukan diubah. Koreksi nominal harus menaikkan revisi bulan; Ringkasan dan Analisis akan diregenerasi dari revisi baru.

Bukti re-run pada database sintetis terisolasi (bukan data pengguna):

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
| Fresh install | 32 migrasi, 34 katalog aktif, 5 source impor aktif (Jago TRANSFER/QRIS nonaktif), FK bersih |
| Upgrade 022 → 32 | 32 migrasi, 2 transaksi lama utuh (total 6.912 minor), `bank_id`/`method_code` tetap NULL, 0 bank ditebak, 1 summary legacy utuh, FK bersih |
| Upgrade 029 → 32 | 32 migrasi, job legacy tanpa baris per bank, Jago TRANSFER/QRIS nonaktif dengan `activated_at` NULL, transaksi lama tetap NULL, coverage manual, FK bersih |
| Buka ulang database 029 → 32 | Tidak ada migrasi tambahan; jumlah tetap 32, hold Jago dan baris legacy tidak berubah, FK bersih |

Perintah verifikasi pada worktree integrasi:

```bash
./scripts/go.sh test ./internal/store/... -count=1
./scripts/go.sh build ./...
./scripts/go.sh vet ./...
gofmt -l internal/store
git diff --check
```

`internal/store` lulus; build dan vet seluruh paket lulus. Suite penuh tidak dijalankan ulang di sesi ini karena lane Gmail sedang diedit paralel; QA menjalankannya setelah integrasi.

## 5. FCM/backend: konfigurasi minimum

Lane FCM durable (`PENDING`/`FAILED`/`SENT`/`CANCELLED`, retry berbatas, pembatalan token permanen, nonaktif default) sudah ada dari `5c15b3f`. Validasi `internal/config` dan sender `internal/push` diperiksa ulang; tidak ada perubahan kontrak API/OpenAPI.

Perilaku yang diverifikasi dari source:

- `FCM_ENABLED` default `false`. Saat `true`, `FCM_PROJECT_ID` dan `FCM_CREDENTIALS_JSON` wajib tidak kosong.
- `FCM_CREDENTIALS_JSON` harus JSON service account dengan `client_email` dan `private_key` PEM PKCS8 RSA. Nilai yang tidak valid menggagalkan boot saat sender dibuat, bukan diam-diam menonaktifkan pengiriman.
- `FCM_WORKER_INTERVAL_SECONDS` default 30 dan harus 5..3600. `FCM_MAX_ATTEMPTS` default 5 dan harus 1..20.
- `FCM_ENDPOINT` opsional; default `https://fcm.googleapis.com/v1/projects/<project>/messages:send`.
- Isi push hanya jumlah transaksi; nominal, merchant, email, nomor rekening, dan deskripsi tidak dikirim.

Konfigurasi minimum untuk pengiriman live (nilai rahasia tidak dicatat):

```bash
FCM_ENABLED=true
FCM_PROJECT_ID=<firebase-project-id>
FCM_CREDENTIALS_JSON=<service-account-json-satu-baris>
# Opsional:
FCM_ENDPOINT=https://fcm.googleapis.com/v1/projects/<firebase-project-id>/messages:send
FCM_WORKER_INTERVAL_SECONDS=30
FCM_MAX_ATTEMPTS=5
```

Status: jalur backend dan validasi **PASS** di test; pengiriman/penerimaan FCM nyata **NOT RUN** karena kredensial Firebase dan perangkat uji tidak tersedia. Wiring Android (`FirebaseMessagingService`, sumber token runtime, rotasi token, dan handler DELTA) dibuktikan terpisah di repo Android; penerimaan FCM pada perangkat Play Services tetap **NOT RUN**.

## 6. Gmail OAuth `gmail.readonly`: gate live

Alur callback, backfill, delta, parsing, penyimpanan, dan deduplikasi untuk Mandiri/BRI dibuktikan dengan provider Gmail fake dan SQLite terisolasi di suite `internal/httpapi` dan `internal/gmail`. Suite penuh **PASS**. Itu bukan uji live.

Konfigurasi minimum untuk uji live pada lingkungan yang diotorisasi:

```bash
GMAIL_ENABLED=true
GMAIL_PROVIDER=google
GMAIL_MODE=polling            # atau push dengan GMAIL_PUBSUB_TOPIC/GMAIL_PUSH_*
GMAIL_CLIENT_ID=<web-client-id>
GMAIL_CLIENT_SECRET=<secret>
GMAIL_REDIRECT_URI=https://<backend-uji>/v1/gmail/connect/callback
GMAIL_SCOPE=https://www.googleapis.com/auth/gmail.readonly
GMAIL_APP_DEEP_LINK=pam://gmail/connected
```

Untuk `GMAIL_MODE=push` tambahkan `GMAIL_PUBSUB_TOPIC`, `GMAIL_PUSH_AUDIENCE`, dan `GMAIL_PUSH_SERVICE_ACCOUNT`. Redirect loopback HTTP hanya diizinkan pada `APP_ENV=development`/`uat-local` dengan `GMAIL_ALLOW_LOOPBACK_REDIRECT=true`, host `127.0.0.1`, dan path callback yang sama. Database uji harus terisolasi dan memakai kunci enkripsi uji, bukan database pengguna.

Status live: **NOT RUN**. Tidak ada OAuth client, mailbox uji berotorisasi, atau kredensial Google pada sesi ini. Karena itu Mandiri/BRI live dan Jago live belum diklaim; Jago tetap ditahan oleh migrasi 032. MCP OpenCode tidak dipakai untuk membaca isi email; hanya kelayakan kandidat yang boleh dihitung pada lingkungan yang diotorisasi.

Penghitung kandidat read-only MCP pada 3 Desember 2026 (jendela 1 November–4 Desember 2026, bukan OAuth Finance Mobile) melaporkan: Mandiri 10 pada halaman pertama dengan `has_more=true`, BRI 5 dengan `has_more=false`, dan Jago 10 dengan `has_more=true`. Isi, ID pesan, pengirim, dan nominal tidak dibaca atau dicatat. Angka ini hanya menunjukkan kandidat tersedia; bukan bukti callback, backfill, delta, parsing, penyimpanan, atau deduplikasi live.

## 7. Kesiapan Turso dan Azure

Tidak ada deploy, migrasi staging, atau panggilan live pada sesi ini.

**Turso/libSQL.** Konfigurasi minimum yang diterima runtime:

```bash
DATABASE_URL=libsql://<database>-<org>.turso.io
DATABASE_AUTH_TOKEN=<token-database>
```

`DATABASE_AUTH_TOKEN` wajib untuk URL `libsql://`; `turso://` dinormalisasi menjadi `libsql://`. Profil `APP_ENV=production` juga menolak `JWT_SECRET`/`REFRESH_PEPPER` lemah, `DATA_ENCRYPTION_KEY` yang bukan base64 32 byte atau yang sama dengan development key, dan token database kosong. Artefak kredensial UAT lama ada di mesin lokal (URL berskema `libsql://` region `aws-ap-southeast-1.turso.io` dan file token), tetapi tidak ada bukti bahwa database itu masih aktif, merupakan staging yang diotorisasi, atau aman dipakai untuk closure. Akses staging **tidak tersedia** untuk pekerjaan ini dan statusnya **NOT RUN**.

**Azure classifier.** Konfigurasi minimum saat `CATEGORY_LLM_ENABLED=true`:

```bash
CATEGORY_LLM_ENABLED=true
CATEGORY_LLM_PROVIDER=azure
AZURE_CLASSIFIER_BASE_URL=<https-endpoint>
AZURE_CLASSIFIER_API_KEY=<secret>
AZURE_CLASSIFIER_DEPLOYMENT=<deployment>
CATEGORY_LLM_PRICE_PROMPT_PER_1K_USD=<positif>
CATEGORY_LLM_PRICE_COMPLETION_PER_1K_USD=<positif>
CATEGORY_LLM_DRAIN_INTERVAL_SECONDS=<positif>
```

Metadata model/region/version tetap disarankan untuk operasi tetapi tidak diperiksa sebagai syarat minimum oleh validator. File `~/.config/pam/azure-classifier.env` (permission 0600) ada di mesin lokal, tetapi panggilan Azure live **NOT RUN** dan tidak ada biaya atau consent test yang dijalankan.

## 8. Penutupan Finance Mobile v0.3

- **Migrasi:** nomor terakhir adalah `032.sql`; `031.sql` tidak diubah. Fresh install dan semua jalur upgrade berakhir pada 32 migrasi.
- **Jago:** `src_jago_transfer` dan `src_jago_qris` sama-sama inactive dengan `activated_at` NULL. Hold TRANSFER merujuk `#jago-transfer-hold`; hold QRIS merujuk `#jago-qris-hold`.
- **Gate reaktivasi:** hanya migrasi forward baru setelah kedua regresi P0 lulus pada bukti mailbox live/sintetis yang diotorisasi, storage dan replay/duplikat terverifikasi, serta pemilik mengotorisasi live use.
- **Test migrasi:** `internal/store` lulus; fresh, upgrade 022 → 32, upgrade 029 → 32, boot kedua, FK bersih, baris legacy tidak berubah, dan coverage legacy tetap manual.
- **OI-25:** audit live **NOT RUN** karena snapshot berotorisasi tidak tersedia. Re-run sintetis: 8 baris dipindai, 2 kandidat, 3 dikecualikan, 2 grup `bank_id` NULL, delta sintetis 16.500 minor, 1 summary dan 1 analisis terdampak, 0 perubahan setelah dua kali audit.
- **Turso/Azure:** konfigurasi minimum terdokumentasi; akses staging/live **tidak tersedia**, deploy dan migrasi **NOT RUN**.
- **FCM:** validasi backend lengkap; pengiriman live **NOT RUN** tanpa kredensial Firebase dan perangkat.
- **Gmail OAuth:** callback/backfill/delta/parse/store/dedupe **PASS** dengan provider fake dan database terisolasi; live `gmail.readonly` untuk Mandiri/BRI/Jago **NOT RUN** karena OAuth client dan mailbox uji tidak tersedia.
- **Otorisasi pemilik masih diperlukan** untuk reaktivasi Jago, koreksi OI-25 pada data nyata, migrasi/deploy staging atau produksi, merge, dan deploy.

## 9. Batas dan otorisasi

- Semua bukti di atas berasal dari SQLite sintetis/terisolasi dan test lokal; bukan data pengguna, bukan produksi.
- Koreksi OI-25 pada data nyata, migrasi produksi, merge ke `main`, dan deploy **belum dijalankan** dan memerlukan instruksi pemilik terpisah.
- Pemetaan transaksi lama tanpa bank sengaja tidak ditebak; keputusan pemetaan memerlukan bukti tambahan atau keputusan pemilik.
- Dokumen ini tidak mengotorisasi merge, deploy, atau perubahan data nyata.
