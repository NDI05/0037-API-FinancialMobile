# Gmail multi-source import — 3 Desember 2026

**Branch:** `feat/fm-gmail` (worktree `.worktrees/fm-gmail`)
**Commit fitur:** `5d63d08` (store), `43e6891` (parser), `8090699` (source gate)
**Basis:** `docs/specifications/contracts/BANK_ONBOARDING_CONTRACT.md`, migrasi `023.sql`
(`bank_catalog`, `user_banks`, `bank_import_sources`), dan fixture sintetis `41a4690`.

## Lingkup

Lane ini mengubah impor Gmail dari satu parser Livin menjadi impor multi-bank yang
membuktikan bank sumber dan metode transaksi sebelum menulis baris. Tidak ada merge,
deployment, pembacaan email asli, atau perubahan data produksi.

## Perubahan

| Area | Perubahan |
|---|---|
| `internal/gmail/sources.go` | Gate sumber per owner: `From` domain harus cocok dengan baris `bank_import_sources` aktif yang terhubung ke `user_banks` owner. Domain induk (`mail.bri.co.id`) diterima; sufiks palsu (`bankmandiri.co.id.evil.example`) ditolak. |
| `internal/gmail/parse.go` | Dispatch template `gmail-livin-v3`, `gmail-bri-v1`, `gmail-jago-v1`; reason code stabil; audit fee/total; deteksi VA, top-up, kredit masuk, refund, reversal, gagal, rekening sendiri. |
| `internal/gmail/livin.go` | Deteksi metode QRIS/TRANSFER/BI_FAST, label dua kolom, tanggal tambahan, referensi BI-FAST wajib, nominal ambigu ditolak. Perilaku QRIS Livin lama dipertahankan. |
| `internal/gmail/bri.go` | Parser tabel BRImo untuk QRIS, TRANSFER, dan BI_FAST. Bank penerima di body tidak pernah menjadi bank sumber. |
| `internal/gmail/jago.go` | Parser Jago yang menolak menebak: payment tanpa penanda QRIS → `qris_marker_missing`, transfer tanpa bukti sukses → `status_unproven`. |
| `internal/gmail/service.go`, `worker.go` | Query Gmail dibangun hanya dari domain sumber aktif milik bank yang dipilih. Backfill, recovery, dan delta memakai gate yang sama. Tanpa sumber eligible: tidak ada panggilan provider dan tidak ada job palsu. Seam notifier delta-only dipanggil setelah batch committed. |
| `internal/store/imports.go` | `ImportCandidate` membawa `BankID` dan `MethodCode` opsional. Batch memvalidasi metode, menolak metode tanpa bank, memeriksa kepemilikan bank, dan memetakan error trigger schema. Klien legacy tanpa keduanya tetap kompatibel (NULL). |
| `internal/store/import_sources.go` | `ListOwnerImportSources` mengembalikan seluruh baris sumber dengan `user_banks` owner, sehingga gate dapat membedakan `inactive_source`, `bank_not_selected`, dan `unverified_sender`. |
| `internal/gmail/mime.go` | HTML `h1/h2/h3/table` ikut menjadi batas baris agar tabel BRImo terbaca. |

## Aturan gate

- Bank sumber hanya ditentukan oleh `From` domain yang cocok dengan baris
  `bank_import_sources` aktif dan bank yang dipilih owner.
- Nama tampilan, isi body, bank tujuan, merchant, dan alias tidak pernah menentukan bank
  sumber.
- Metode hasil parser harus cocok dengan baris sumber aktif yang sama; metode yang tidak
  di-seed menjadi `unsupported_method`.
- `AmountMinor` selalu nominal pokok. Fee dan total hanya atribut audit
  (`feeMinor`, `totalMinor`); tidak ada transaksi fee terpisah (OI-25 tetap terbuka).
- `ImportJobTemplateVersion = gmail-multi-source-v1`; `parser_version` per baris tetap
  template sumber (`gmail-livin-v3`, `gmail-bri-v1`, `gmail-jago-v1`).

## Sumber bank

| Bank | Metode | Template | Status |
|---|---|---|---|
| Mandiri | QRIS, BI_FAST | `gmail-livin-v3` | **Aktif** (`bankmandiri.co.id`) |
| BRI | QRIS, TRANSFER, BI_FAST | `gmail-bri-v1` | **Aktif** (`bri.co.id`) |
| Jago | QRIS, TRANSFER | `gmail-jago-v1` | **Ditahan / inactive** (`jago.com`) |

Jago ditahan karena kedua fixture tidak membuktikan metode/sukses secara eksplisit.
Fixture Jago tetap diuji di level parser dan tidak menghasilkan transaksi.

## Verifikasi yang dijalankan (3 Desember 2026)

- `./scripts/go.sh build ./...` → exit 0.
- `./scripts/go.sh vet ./internal/gmail ./internal/store` → exit 0.
- `./scripts/go.sh test ./... -count=1` → **PASS 11 paket** (analysis, auth, categoryllm,
  config, crypto, finance, gmail, httpapi, llm, retention, store).
- Acceptance lane:
  `./scripts/go.sh test ./internal/gmail ./internal/store ./internal/httpapi -count=1`
  → PASS (`gmail` 3.8s, `store` 3.6s, `httpapi` 24.6s).
- Tes fokus gate/parser → PASS:
  - `TestV03FixtureParsers` (6 fixture: Mandiri BI-FAST, BRI QRIS, BRI transfer sesama,
    BRI transfer antarbank, Jago payment, Jago transfer).
  - `TestSourceGateImportsMandiriBIFastAsMandiri` — body menyebut Bank Jago, baris tetap
    Mandiri; amount 10.000.000 minor, fee 250.000, total 10.250.000.
  - `TestSourceGateImportsBRIInterbankAsBRI` — body menyebut BANK JAGO, baris tetap BRI.
  - `TestSourceGateRejectsSpoofedSenderWithCorrectBody`,
    `TestSourceGateRejectsInactiveSourceAndUnselectedBank`.
  - `TestSourceGateRejectCases` — VA, top-up, kredit masuk, refund, gagal, rekening
    sendiri, template tidak didukung, nominal hilang/ambigu, waktu hilang, fee/total
    mismatch, referensi hilang.
  - `TestGmailQueryUsesOnlyVerifiedActiveDomainsForSelectedBanks` — query hanya berisi
    `from:` domain aktif; BRI/Jago tidak masuk sebelum dipilih.
  - `TestNoEligibleSourceDoesNotScan` — tanpa bank atau hanya Jago inactive: nol
    `ListMessages`/`HistoryList`, status `idle`.
  - `TestBackfillAndDeltaShareTheSourceGate` — Jago inactive ditolak di backfill dan delta
    dengan `inactive_source`.
  - `TestGmailImportDedupeWritesBankAndMethod` — replay delta tidak menggandakan baris,
    tidak membuat baris fee.
  - `TestDeltaNotifierOnlyAfterCommittedDeltaImport` — backfill/recovery tidak memanggil
    notifier; delta memanggil dengan ID transaksi yang tersimpan.
  - `TestImportBatchWritesOwnerBankAndMethod`,
    `TestImportBatchRejectsCrossOwnerBankAndUnsourcedMethod`,
    `TestImportBatchKeepsLegacyCandidateWithoutBank`.

## Batas bukti dan gap tersisa

- Verifikasi memakai fixture sintetis dan fake Gmail provider; **belum ada scan Gmail
  live/UAT** pada lane ini. Domain produksi berasal dari seed migrasi, bukan observasi
  email asli.
- Notifier adalah seam interface tanpa transport: tidak ada FCM, push event, atau
  persistensi notifikasi.
- Jago tetap inactive; aktivasi menunggu bukti template yang tidak ambigu.
- Fee tetap tidak diimpor sebagai transaksi; OI-25 belum ditutup.
- Baris impor legacy tanpa `bank_id`/`method_code` masih diizinkan demi kompatibilitas
  klien lama.
- Tidak ada merge ke `main`, deployment, perubahan data produksi, atau perubahan Android.
- `PROGRESS.md` dan `SPRINTS.md` tidak diubah di lane ini agar tidak bentrok dengan lane
  integrasi; rollup status dilakukan saat integrasi.
