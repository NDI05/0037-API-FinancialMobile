# Tindak lanjut data Finance Mobile v0.3 — coverage per bank, Jago TRANSFER, audit OI-25, dan kesiapan FCM

**Tanggal:** 3 Desember 2026 WIB
**Branch:** `feat/fm-data-followup`
**Commit kode diverifikasi:** `2ed4d36` (base `189940c`)
**Status:** build/vet/test lokal **PASS**; migrasi sintetis 022/029 ke 31 **PASS**; audit read-only **PASS** pada fixture. FCM live, Gmail/Google live, Turso staging, koreksi data nyata, merge, deploy, dan migrasi produksi **NOT RUN**.

Laporan ini menutup temuan data pada review PM 3 Desember 2026: coverage dua bank dengan sumber aktif, data lama OI-25, dan kesiapan lane FCM. Semua angka di bawah berasal dari SQLite sintetis dan fixture uji, bukan database produksi.

## 1. Perubahan yang dikirim

| Area | Perubahan | Path utama |
| --- | --- | --- |
| Coverage per bank | Job Gmail multi-source menyimpan snapshot bank yang dipilih dan counter per bank; ringkasan membaca state bank itu sendiri, bukan state agregat job. | `internal/store/imports.go`, `internal/store/summary.go`, `internal/store/migrations/030.sql` |
| Bank manual-only | Bank tanpa source aktif selalu `PARTIAL` bila punya baris dan `EMPTY` bila tidak; bank dengan source aktif memakai state job per bank. | `internal/store/summary.go` |
| Job legacy | Job lama tanpa baris per bank tidak boleh mengklaim completeness bank lain; coverage jatuh ke jawaban manual. | `internal/store/summary.go`, `internal/store/coverage_bank_test.go` |
| Jago TRANSFER | Hanya `src_jago_transfer` diaktifkan, dengan bukti audit dan domain `jago.com`; `src_jago_qris` dan varian Jago lain tetap nonaktif. | `internal/store/migrations/031.sql` |
| Audit OI-25 | Command read-only `pam-audit` menghasilkan JSON kandidat koreksi nominal dan inventaris transaksi tanpa bank. Tidak ada mode apply. | `cmd/pam-audit/` |
| FCM readiness | Delivery terminal tidak ditulis ulang, event tanpa device langsung `CANCELLED`, dan worker push ditunggu saat shutdown. | `internal/store/notifications.go`, `cmd/api/main.go`, `internal/push/worker_test.go` |
| Bukti migrasi | Test upgrade 022 dan 029 membuktikan migrasi aditif, nominal lama tidak berubah, dan tidak ada bank yang ditebak. | `internal/store/migration_followup_test.go` |

Tidak ada perubahan parser Gmail, kode Android, kontrak API, atau data produksi. Satu-satunya sentuhan lintas lane adalah penyesuaian test di `internal/gmail/source_gate_test.go`: setelah Jago TRANSFER aktif, test lama yang memakai Jago sebagai contoh source nonaktif diganti dengan source BCA sintetis yang nonaktif atau bank manual-only BCA. Parser dan fixture Gmail tidak diubah, sehingga perubahan ini dapat digabung dengan branch Gmail Engineer.

## 2. Desain coverage per bank

`import_jobs` tetap menyimpan satu state agregat untuk satu scan. State itu tidak cukup untuk menjawab “apakah Mandiri lengkap sementara BRI gagal atau kosong?”. Karena itu migration 030 menambahkan `import_job_banks`:

- `CreateImportJob` melakukan snapshot bank yang dipilih, tidak diarsipkan, punya `catalog_id`, dan punya minimal satu source aktif. Snapshot hanya dibuat untuk lane `gmail-multi-source-v1`; job device/legacy tidak mendapat snapshot, sehingga bank yang tidak pernah teramati tidak punya klaim.
- `ImportBatch` mencatat counter `matched`, `imported`, `duplicate`, `skipped`, dan `unresolved` untuk bank yang benar-benar terbukti oleh source gate. Kandidat tanpa bank tetap masuk counter agregat dan tidak membuat klaim bank; kandidat yang membawa bank hanya mencatat bank itu, bukan bank lain yang dipilih.
- `FinalizeImportJob` menurunkan state tiap bank dari counter bank itu: `COMPLETE` bila ada kandidat, `EMPTY` bila tidak ada, dan `PARTIAL`/`FAILED` bila scan gagal.
- `import_skipped.bank_id` diisi hanya bila kandidat sudah punya bank yang terbukti. Skip lama tetap `NULL`; tidak ada penebakan bank.
- `summary.coverage` untuk scope owner + bank + bulan membaca baris `import_job_banks` terbaru untuk bank itu. Bila tidak ada baris (job legacy), hasilnya manual: `PARTIAL` bila ada transaksi, `EMPTY` bila tidak.
- Bank manual-only, termasuk “Bank Lain” dengan nama kustom, tidak pernah memakai state job email. Bank yang diarsipkan tetap memakai coverage miliknya sendiri.

Dengan aturan ini dua bank aktif dapat memiliki hasil berbeda pada owner/bulan yang sama, dan job lama tidak bisa “meminjamkan” `COMPLETE` ke bank lain.

## 3. Migrasi

| Versi | Isi | Sifat |
| --- | --- | --- |
| `030.sql` | Tabel `import_job_banks` dengan primary key `(owner_id, job_id, bank_id)`, FK ke `import_jobs` dan `user_banks`, check state, serta indeks owner/bank dan owner/job. Menambah kolom nullable `import_skipped.bank_id` dan indeksnya. | Aditif; tidak ada backfill dan tidak ada penebakan bank. |
| `031.sql` | Mengaktifkan `src_jago_transfer` (`TRANSFER`, `gmail-jago-v1`, `["jago.com"]`) dengan `evidence_ref = fixture:gmail-jago-transfer-v1:audit-2026-12-03`. Menonaktifkan seluruh varian Jago lain yang aktif, termasuk `src_jago_qris`. | Capability-level; parser belum diklaim menghasilkan transaksi Jago. |

Aktivasi Jago mengikuti audit `fixtures/gmail/finance-mobile-v03/jago-mailbox-review/README.md`: delapan notifikasi transfer keluar punya From/To/Amount/Transaction Date, tetapi tidak punya kolom sukses eksplisit. Karena itu hanya source transfer yang diaktifkan; `src_jago_qris` tetap nonaktif karena status QRIS positif belum terbukti dan kontrol gagal QR harus tetap menang. Di branch ini parser masih melaporkan bukti yang belum lengkap sebagai unresolved; hasil end-to-end Jago TRANSFER belum diklaim.

## 4. Bukti migrasi

Dijalankan dari worktree ini:

| Perintah | Hasil |
| --- | --- |
| `./scripts/go.sh test ./internal/store -run 'TestFreshDatabaseReachesOnboardingSchema' -count=1 -v` | PASS — `fresh: migrations=31 catalogActive=34 importSourcesActive=6 foreignKeys=clean` |
| `./scripts/go.sh test ./internal/store -run 'TestUpgradeFrom029AddsFollowupSchemaWithoutGuessingBanks|TestUpgradeFrom022KeepsLegacyTransactionsBankless' -count=1 -v` | PASS — dua log di bawah |

Log upgrade:

- `upgrade029: migrations=31 transactions=2 amountMinor=6912 banked=1 methoded=0 userBanks=2 legacyJobPerBankRows=0 jagoActive=1 foreignKeys=clean`
- `upgrade022: migrations=31 transactions=2 amountMinor=10000 banked=0 jagoActive=1 foreignKeys=clean`

Arti angka tersebut:

- Snapshot 029 berisi job `COMPLETE` legacy, satu baris EMAIL tanpa bank, dan satu baris MANUAL dengan bank. Setelah migrasi, `legacyJobPerBankRows=0`, baris EMAIL tetap tanpa bank, total nominal tidak berubah, dan hanya Jago TRANSFER yang aktif.
- Snapshot 022 berisi dua transaksi lama. Setelah migrasi, total nominal tetap `10000`, `banked=0`, dan tidak ada bank yang ditebak.
- Kedua test membuka ulang database setelah upgrade dan memastikan migrasi tidak dijalankan dua kali.
- `foreignKeys=clean` berarti tidak ada pelanggaran FK setelah migrasi.

## 5. Audit read-only OI-25 dan transaksi tanpa bank

`pam-audit` membuka database yang sudah ada dengan DSN `mode=ro` dan `_pragma=query_only(1)`, tidak menjalankan migrasi, dan tidak punya mode apply. Semua query adalah `SELECT`. Owner ID diganti hash pendek; deskripsi, merchant, email, dan payload sensitif tidak pernah dicetak.

Aturan kandidat:

- Hanya transaksi `source = 'EMAIL'` yang belum dihapus.
- Kandidat bila `amount_minor` sama dengan `principalMinor`, `totalMinor = principalMinor + feeMinor`, `totalMinor > principalMinor`, dan `amountBasis` kosong atau `PRINCIPAL`.
- Baris yang sudah sama dengan total dihitung `alreadyAtTotal`.
- Bukti hilang/tidak konsisten, basis tidak dikenal, nominal tidak cocok, atau payload tidak terbaca dikecualikan; tidak ada penebakan.

Hasil pada fixture uji sintetis:

- `scanned=7`
- `candidates=2`, `monthDeltaMinor=3500`
- `excluded=4` — `missing_evidence=2`, `inconsistent_evidence=1`, `amount_mismatch=1`
- `alreadyTotal=1`
- `legacyNullBank=6`
- `analysesAffected=1` pada satu owner/bulan

Test juga membuktikan dua pemanggilan audit menghasilkan JSON identik, hash file database tidak berubah, jumlah baris/nominal/revisi/analisis tidak berubah, dan tidak ada owner ID, nama merchant, atau email yang bocor. **Angka di atas hanya berasal dari fixture uji, bukan produksi.** Menjalankan audit pada salinan database produksi memerlukan otorisasi pemilik dan belum dilakukan.

Contoh pemanggilan pada salinan terisolasi (kunci data disuntikkan lewat environment yang sama seperti API dan tidak dicetak):

```bash
DATA_ENCRYPTION_KEY="$DATA_ENCRYPTION_KEY" \
  ./scripts/go.sh run ./cmd/pam-audit -db /path/ke/salinan-terisolasi.sqlite > audit.json
```

## 6. Rencana koreksi data (belum dijalankan, butuh otorisasi pemilik)

Tidak ada koreksi yang dijalankan oleh branch ini. Urutan yang diusulkan:

1. Pemilik menyetujui ruang lingkup dan jadwal. Ambil backup/snapshot database, hentikan penulis, dan jalankan audit pada salinan terisolasi.
2. Review `audit.json`: setiap proposal memuat `transactionId`, `ownerRef`, `monthId`, nominal sekarang, nominal usulan, dan basis. Jangan memakai deskripsi/merchant sebagai dasar koreksi.
3. Terapkan hanya daftar yang disetujui, satu transaksi database per owner/bulan. Template idempoten berikut menggunakan tabel sementara berisi daftar yang disetujui; nilai contoh harus diganti dari audit:

```sql
-- Jalankan hanya setelah otorisasi, backup, dan review audit.
BEGIN IMMEDIATE;

CREATE TEMP TABLE approved_correction (
  transaction_id TEXT PRIMARY KEY,
  owner_id       TEXT NOT NULL,
  current_minor  INTEGER NOT NULL,
  proposed_minor INTEGER NOT NULL
);
INSERT INTO approved_correction (transaction_id, owner_id, current_minor, proposed_minor)
VALUES ('tx_contoh', 'owner_contoh', 100000, 102500);

-- Bulan yang benar-benar akan berubah; dipakai agar revisi hanya naik bila ada perubahan.
CREATE TEMP TABLE changed_months AS
SELECT DISTINCT t.owner_id, t.month_id
FROM approved_correction ac
JOIN transactions t
  ON t.id = ac.transaction_id AND t.owner_id = ac.owner_id
WHERE t.source = 'EMAIL' AND t.deleted_at IS NULL AND t.amount_minor = ac.current_minor;

UPDATE transactions
SET amount_minor = (
      SELECT ac.proposed_minor FROM approved_correction ac
      WHERE ac.transaction_id = transactions.id AND ac.owner_id = transactions.owner_id
    ),
    updated_at = :now
WHERE EXISTS (
  SELECT 1 FROM approved_correction ac
  WHERE ac.transaction_id = transactions.id
    AND ac.owner_id = transactions.owner_id
    AND transactions.source = 'EMAIL'
    AND transactions.deleted_at IS NULL
    AND transactions.amount_minor = ac.current_minor
);

INSERT INTO month_revisions (owner_id, month_id, revision, updated_at)
SELECT owner_id, month_id, 1, :now FROM changed_months
ON CONFLICT(owner_id, month_id) DO UPDATE SET
  revision = month_revisions.revision + 1,
  updated_at = excluded.updated_at;

DROP TABLE changed_months;
DROP TABLE approved_correction;
COMMIT;
```

Sifat idempoten: setiap update dijaga oleh nominal lama. Setelah koreksi berhasil, menjalankan skrip lagi tidak menemukan baris dengan nominal lama, `changed_months` kosong, update tidak mengubah baris, dan revisi tidak naik lagi. Bila satu baris tidak lagi berada di nominal lama maupun nominal usulan, hentikan dan audit ulang; jangan menimpa.

Dampak: perubahan `amount_minor` menaikkan revisi owner/bulan sehingga dependency hash analisis berubah dan cache lama tidak dapat dipakai untuk revisi baru. Baris analisis lama tidak dihapus oleh rencana ini; baris tersebut tetap historis dan harus diregenerasi bila diperlukan. Kebijakan retensi/penghapusan analisis lama adalah keputusan pemilik terpisah.

## 7. Kesiapan FCM

Perbaikan yang diuji secara lokal:

- `MarkNotificationDeliverySent` dan `MarkNotificationDeliveryFailed` hanya mengubah delivery berstatus `PENDING`/`FAILED`; respons terlambat tidak bisa mengubah `SENT` menjadi `CANCELLED` atau sebaliknya.
- Event delta tanpa device aktif langsung diselesaikan sebagai `CANCELLED`; tidak ada event `PENDING` yang tidak akan pernah diproses.
- `cmd/api/main.go` membatalkan worker push saat shutdown dan menunggu maksimal 5 detik; delivery yang belum selesai tetap `PENDING`/`FAILED` untuk proses berikutnya, dan timeout dicatat sebagai warning.
- Test `TestRunStopsWhenContextIsCancelled` membuktikan worker berhenti setelah context dibatalkan.

**FCM live NOT RUN.** Tidak ada kredensial baru, pengiriman provider nyata, registrasi Android, atau penerimaan notifikasi di perangkat yang diuji. Semua bukti FCM memakai fake/`httptest`.

## 8. Verifikasi

Dijalankan dari worktree `fm-data-followup` pada commit kode `2ed4d36`:

| Perintah | Hasil |
| --- | --- |
| `./scripts/go.sh build ./... && ./scripts/go.sh vet ./... && ./scripts/go.sh test ./... -count=1` | **PASS** — seluruh paket, termasuk `cmd/pam-audit`, `internal/gmail`, `internal/httpapi`, `internal/push`, dan `internal/store` |
| `./scripts/go.sh test ./internal/gmail ./internal/store ./internal/push ./cmd/pam-audit -count=1` | **PASS** — empat paket fokus |
| `gofmt -l cmd internal` | tidak ada output (format bersih) |
| `git diff --check` | bersih |

Test baru/terkait yang lulus:

- `TestPerBankCoverageSeparatesTwoActiveSourceBanks` — dua bank aktif dapat berbeda state pada owner/bulan yang sama.
- `TestPerBankCoverageFailedJobIsPerBank` — kegagalan satu bank tidak menular ke bank lain.
- `TestLegacyImportJobDoesNotClaimPerBankCompleteness` — job tanpa baris per bank jatuh ke manual, bukan `COMPLETE`.
- `TestArchivedBankKeepsItsOwnCoverage` dan `TestPerBankCoverageIsOwnerScoped` — batas arsip dan owner.
- `TestUpgradeFrom029AddsFollowupSchemaWithoutGuessingBanks` dan `TestUpgradeFrom022KeepsLegacyTransactionsBankless`.
- `TestAuditIsReadOnlyAndIdempotent` dan `TestClassifyAmountCases`.
- `TestNotificationEventWithoutDeviceIsCancelled`, `TestTerminalDeliveryStateIsNotRewritten`, dan `TestRunStopsWhenContextIsCancelled`.

## 9. Gate

| Gate | Status | Bukti / batas |
| --- | --- | --- |
| Coverage dua bank aktif | **PASS lokal** | Test store pada SQLite sintetis. |
| Job legacy tidak mengklaim bank lain | **PASS lokal** | Test upgrade 029 dan coverage legacy. |
| Jago TRANSFER aktif, QRIS nonaktif | **PASS lokal** | Migration 031 dan test fresh/upgrade; parser end-to-end **NOT RUN**. |
| Audit read-only dan idempoten | **PASS fixture** | Hash DB tidak berubah; audit produksi **NOT RUN**. |
| Koreksi data lama | **NOT RUN** | Hanya rencana SQL; butuh otorisasi pemilik, backup, dan review. |
| FCM durable/retry/shutdown | **PASS lokal** | Fake/`httptest`; FCM live **NOT RUN**. |
| Build/vet/test backend | **PASS** | `2ed4d36`. |
| Migrasi 030/031 fresh/upgrade | **PASS lokal** | SQLite sintetis; Turso/produksi **NOT RUN**. |
| Merge, deploy, migrasi produksi | **NOT RUN** | Butuh instruksi pemilik terpisah. |

## 10. Otorisasi pemilik yang masih diperlukan

- Menjalankan `pam-audit` pada salinan database produksi dan menyetujui daftar transaksi yang akan dikoreksi.
- Menjalankan koreksi nominal (SQL di atas) setelah backup, di jendela pemeliharaan, dengan verifikasi jumlah baris, nominal, dan revisi.
- Menerapkan migration 030/031 ke staging/produksi, termasuk keputusan waktu dan rollback.
- Merge `feat/fm-data-followup`, deployment, serta pengujian FCM/Gmail/Google/Azure/Turso dan UAT Android dengan profil nyata.
- Merge branch Gmail Engineer untuk parser Jago; sampai itu terjadi, aktivasi TRANSFER hanya di level source dan belum menghasilkan transaksi Jago yang diklaim.

## 11. Batas laporan

Laporan ini tidak menyatakan merge, deploy, penerimaan sprint, atau keberhasilan provider/device. Tidak ada database produksi atau Turso yang disentuh. Semua angka audit dan migrasi berasal dari fixture/SQLite sintetis. Remote yang memuat commit kode adalah `origin/feat/fm-data-followup` pada `2ed4d36`; commit dokumentasi ini menyusul pada branch yang sama.
