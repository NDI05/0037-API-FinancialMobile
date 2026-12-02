# Data & identity evidence — bank onboarding

**Tanggal:** 2–3 Desember 2026
**Branch:** `feat/fm-data` (basis `main` `dda75ba`)
**Commit implementasi:** `68638aa` (`feat(onboarding): add bank identity, onboarding scope, and bank ledger link`)
**Commit test/verifikasi:** `a407839` (`test(onboarding): cover rollback, legacy scope, and manual update guard`)
**Commit perbaikan replay:** `1cd0601` (`fix(onboarding): allow empty replay after registration is complete`)
**Commit katalog:** `9bf14f3` (`chore(onboarding): pin active bank catalog count at 34`)
**Commit kompatibilitas akhir:** `03c2c1d` (`fix(onboarding): keep summary upsert and legacy HTTP suite compatible`)
**Commit test skema tambahan:** `a929185` (`test(onboarding): cover legacy session scope, XOR check, and inactive catalog`)
**Commit guard penghapusan bank:** `9b702e9` (`fix(onboarding): block bank writes during deletion and prove legacy session scope`)
**Commit test guard penghapusan:** `69b7bb1` (`test(onboarding): cover bank writes during pending deletion`)
**Lingkup:** migrasi `023`–`029`, store bank/onboarding, scope sesi, route gate, katalog bank, dan test.

Tidak ada secret, token, alamat email nyata, atau nilai transaksi produksi di dokumen ini. Semua
pengenal di fixture bersifat sintetis (`@example.test`).

## Perubahan

| Area | Berkas |
| --- | --- |
| Migrasi | `internal/store/migrations/023.sql`–`029.sql`, `024.triggers.sql` |
| Store | `internal/store/banks.go`, `onboarding.go` (baru), `accounts.go`, `auth_store.go`, `google_sso.go`, `admin.go` (penyesuaian signature) |
| Auth | `internal/auth/token.go` (claim `scope`) |
| HTTP | `internal/httpapi/handlers_banks.go`, `handlers_onboarding.go` (baru), `handlers_auth.go`, `handlers_google.go`, `server.go` (route/middleware) |
| Test | `internal/store/banks_test.go`, `migration_bank_onboarding_test.go`, `internal/httpapi/onboarding_test.go`; penyesuaian hitungan migrasi dan fixture retention |
| Dokumen | `docs/specifications/contracts/BANK_ONBOARDING_CONTRACT.md` |

## Verifikasi yang dijalankan

Semua perintah dijalankan dari worktree `fm-data` pada tip kode `69b7bb1` (sebelum commit dokumen
ini).

| Perintah | Hasil |
| --- | --- |
| `./scripts/go.sh build ./...` | PASS |
| `./scripts/go.sh vet ./...` | PASS |
| `./scripts/go.sh test ./internal/store -count=1` | PASS |
| `./scripts/go.sh test ./internal/auth -count=1` | PASS |
| `./scripts/go.sh test ./internal/httpapi -count=1` | PASS |
| `./scripts/go.sh test ./internal/store ./internal/httpapi ./internal/auth -count=1` | PASS ketiga paket |

Assertion katalog diperketat menjadi tepat **34** entri pada `9bf14f3`. Suite HTTP penuh kembali
hijau setelah `03c2c1d`; shim test-only di `internal/httpapi/server_test.go` hanya menghapus trigger
insert `manual_bank_required` pada database throwaway milik fixture HTTP lama yang belum mengirim
`bank_id`. Trigger produksi tidak dilonggarkan dan tetap diuji di paket `store`.

Test baru yang lulus:

- katalog: pencarian alias/stable code case-insensitive, pagination, flag impor, entri nonaktif
  tidak pernah tampil;
- `AddUserBank` idempoten, unarchive memakai `bankId` lama, isolasi pemilik, constraint XOR
  katalog/nama kustom di level skema, dan penolakan tulis bank saat penghapusan ruang kerja
  berstatus PENDING;
- rename bank kustom, guard bank aktif terakhir, 404 untuk bank pemilik lain;
- onboarding atomik: nol bank, pilihan kedua invalid tanpa partial write, replay tanpa duplikasi,
  dan rollback penuh saat sesi tidak ditemukan;
- dua goroutine `CompleteOnboarding` menghasilkan satu baris bank dan satu timestamp;
- trigger transaksi: bank pemilik lain, manual tanpa bank, update lintas pemilik, perubahan menjadi
  `MANUAL` tanpa bank, method invalid;
- Google baru memperoleh scope `onboarding`, route finance `403 onboarding_required`, completion
  menerbitkan token `full`, token onboarding lama menjadi `session_stale`, login Google berikutnya
  `full`;
- akun Google lama yang tertaut tetapi `registration_completed_at` masih `NULL` masuk onboarding;
- sesi onboarding dapat logout melalui `DELETE /v1/sessions`;
- login password tetap `full` dan `registrationRequired=false`;
- migrasi fresh dan upgrade dari `022` (detail di bawah);
- `UpsertSummary` lama tetap berjalan di atas unique expression index baru
  (`TestSummaryUpsertSurvivesBankDimensionMigration`);
- `CountLegacyAccountsWithoutBanks`.

## Bukti replay migrasi

### Database kosong

`TestFreshDatabaseReachesOnboardingSchema`:

- `schema_migrations` = **29**; versi `023`–`029` semuanya tercatat.
- `bank_catalog` aktif = **34** entri.
- `bank_import_sources` aktif = **5** (Mandiri QRIS + BI_FAST; BRI QRIS + TRANSFER + BI_FAST).
- Tabel baru ada: `bank_catalog`, `user_banks`, `bank_import_sources`,
  `notification_preferences`, `device_registrations`, `notification_events`,
  `notification_event_transactions`, `notification_deliveries`.
- Kolom baru ada: `users.registration_completed_at`, `auth_sessions.scope`,
  `transactions.bank_id`, `transactions.method_code`, `summaries.bank_id`, `analyses.bank_id`.
- `PRAGMA foreign_key_check` bersih.

### Upgrade dari snapshot `022`

`TestUpgradeFrom022PreservesLegacyDataAndLeavesBanksNull` membuat DB dengan migrasi `001`–`022`,
mengisi data legacy, lalu membuka DB melalui `store.Open` (menjalankan `023`–`029`):

| Ukuran | Sebelum | Sesudah |
| --- | --- | --- |
| Migrasi tercatat | 22 | **29** |
| User | 2 | 2 |
| Transaksi | 2 | 2 |
| Total `amount_minor` | 6.912 | **6.912** |
| Transaksi dengan `bank_id` | kolom belum ada | **0** |
| Transaksi dengan `method_code` | kolom belum ada | **0** |
| Ringkasan | 1 | 1 |
| Ringkasan dengan `bank_id` | kolom belum ada | **0** (payload ciphertext identik) |
| `user_banks` | tabel belum ada | **0** (tidak ada bank tebakan) |
| `PRAGMA foreign_key_check` | – | bersih |
| Buka ulang kedua | – | no-op, tetap 29 migrasi |

Status legacy pada fixture:

- 1 akun password tanpa identitas Google → `registration_completed_at` terisi (kompatibilitas login
  lama).
- 1 akun dengan identitas Google → tetap `NULL` (wajib onboarding pada login Google berikutnya).
- 1 sesi legacy → `auth_sessions.scope = 'full'` dari default kolom.
- `CountLegacyAccountsWithoutBanks` = **2** sebelum ada pemilihan bank.

## Handling akun/transaksi legacy

Angka yang diukur di test DB (bukan produksi): **2 akun tanpa bank**, **2 transaksi legacy**, **1
ringkasan legacy**. Proposed handling:

1. Akun password lama tanpa Google dianggap selesai (migrasi `028`) agar login lama tidak berubah.
   Tidak ada bank yang dibuat otomatis.
2. Akun yang memiliki identitas Google tetap `NULL`; login Google berikutnya masuk scope
   `onboarding` dan harus menyimpan minimal satu bank. Riwayat transaksi tidak dipakai untuk
   menebak bank.
3. Transaksi/ringkasan/analisis legacy tetap `bank_id NULL`; tidak ada penulisan ulang. UI dapat
   menampilkannya sebagai data tanpa dimensi bank.
4. `CountLegacyAccountsWithoutBanks` hanya untuk audit; bukan input migrasi.
5. Setelah workstream transaksi masuk, penulisan `MANUAL` baru wajib membawa bank; data lama tidak
   terpengaruh.

## Risiko dan blocker

1. **Follow-up integrasi — manual transaction write path.** Trigger `manual_bank_required` sudah
   benar, tetapi `internal/store/transactions.go`, `idempotency.go`, dan `handlers_data.go` di luar
   kepemilikan branch ini belum mengirim `bank_id`. Shim test-only membuat fixture HTTP lama tetap
   hijau; produksi tetap menolak `MANUAL` tanpa bank. Workstream transaksi wajib menambahkan
   `bank_id` ke `TransactionInput`, INSERT, handler, dan payload test sebelum fitur manual dipakai.
2. **`UpsertSummary` memakai target ekspresi.** `03c2c1d` mengubah target menjadi
   `ON CONFLICT(owner_id, COALESCE(bank_id,''), month_id)` agar cocok dengan unique index migrasi
   `025`; ini satu-satunya perubahan di file summary dan diperlukan agar endpoint ringkasan lama
   tidak regresi. Penulisan ringkasan per bank dan pembacaan `GetStoredSummary` yang bank-aware masih
   pekerjaan workstream ringkasan.
3. **OI-33 belum final.** Default konservatif: akun selesai tidak boleh mengarsipkan bank aktif
   terakhir (`409 last_active_bank`); sesi onboarding tidak boleh mengarsipkan bank. Keputusan
   produk dapat mengubah guard tanpa migrasi baru.
4. **Jago belum aktif.** Seed hanya mengiklankan Mandiri (QRIS/BI_FAST) dan BRI
   (QRIS/TRANSFER/BI_FAST). Jago QRIS/TRANSFER `active=0` karena fixture ambigu (tidak ada penanda
   QRIS; transfer tidak punya penanda sukses/referensi eksplisit). Jangan aktifkan sebelum parser
   gate punya bukti.
5. **Dimensi bank ringkasan/analisis belum diisi kode lama.** Skema menyediakan `bank_id`, tetapi
   penulis ringkasan/analisis lama masih menulis `NULL`. Ini pekerjaan workstream ringkasan, bukan
   regression data.
6. **Akun password+Google legacy** dipaksa onboarding saat login Google karena timestamp sengaja
   `NULL`. Login password untuk akun yang sama menyelesaikannya sebagai `full` (jalur kompatibilitas
   eksplisit). Tidak ada penggabungan akun atau bank tebakan.
7. **Shim suite HTTP.** `internal/httpapi/server_test.go` menghapus satu trigger pada database
   throwaway agar 62 test finance lama (yang belum mengirim `bank_id`) tetap dapat menguji kontrak
   non-bank. Trigger dan isolasi pemilik tetap diuji di `internal/store`; shim harus dihapus setelah
   write path transaksi membawa `bank_id`.

## Deviasi/penjelasan kontrak

- Tidak ada sentinel `bank_other`; opsi “Bank Lain” memakai `customName` tanpa `catalogId`.
- `028` melakukan backfill `registration_completed_at` untuk akun password legacy; `029` menambah
  trigger update `MANUAL` tanpa bank. Tidak ada tabel audit tambahan di luar model data SRS.
- `internal/store/summary.go` diubah satu baris (target `ON CONFLICT`) meskipun berada di luar
  daftar kepemilikan awal; tanpa itu migrasi `025` membuat endpoint ringkasan lama gagal. Tidak ada
  logika bank baru yang ditambahkan ke summary.
- Trigger `method_code` ditambahkan di DB selain guard Go `ValidateTransactionMethodCode`.
- `CompleteOnboarding` mengembalikan sukses saat replay (termasuk body bank kosong) bila akun sudah
  selesai; validasi minimal satu bank hanya berlaku saat pendaftaran belum selesai.
- `POST /v1/me/banks` tetap boleh dipakai setelah pendaftaran selesai (sesuai kontrak), bukan hanya
  saat onboarding.
- Login password menandai akun password+Google legacy sebagai selesai agar perilaku login lama
  terjaga; login Google tetap memakai aturan onboarding `NULL`.
