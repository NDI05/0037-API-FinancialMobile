# R-08 — Matriks sweep penghapusan workspace

Tanggal: 6 Desember 2026
Branch: `work/sprint5-r08`
Basis: `origin/main` `4d025dc` (`fix(openapi): document Gmail disconnect JSON success`)
Lingkup: backend Go Finance Mobile, worktree terisolasi

## Tujuan dan batas

R-08 memastikan permintaan hapus workspace menghapus seluruh data milik pemilik dari database
utama, bukan hanya transaksi dan kategori. Sweep berjalan satu transaksi per pemilik: setiap baris
anak dihapus lebih dulu, lalu akun ditandai `DELETED`. Bila satu penghapusan gagal, seluruh
perubahan pemilik itu di-rollback dan request tetap `PENDING`; `COMPLETED` hanya ditulis setelah
semua delete berhasil.

Sweep ini **tidak** menghapus data dari backup, snapshot, replica, atau arsip penyedia database.
Batas tersebut dijelaskan di [runbook operasi](../../operations/DELETION_SWEEP.md).

## Matriks tabel

Legenda: **DELETE** = seluruh baris milik owner dihapus; **RETAIN** = baris dipertahankan dengan
alasan audit/konfigurasi bersama; **REVOKE** = baris dipertahankan tetapi kredensialnya dicabut.

| Tabel | Aksi | Alasan / isi yang tersisa |
| --- | --- | --- |
| `transactions` | DELETE | Data finansial utama. |
| `attachments` | DELETE | Metadata lampiran dan ciphertext sensitif. |
| `categories` | DELETE | Termasuk 11 kategori bawaan dan label terenkripsi. |
| `budget_plans` | DELETE | Rencana dan ciphertext anggaran. |
| `budget_limits` | DELETE | Batas per kategori. |
| `summaries` | DELETE | Agregat bulanan tersimpan. |
| `analyses` | DELETE | Hasil AI tersimpan dan ciphertext-nya. |
| `month_revisions` | DELETE | Revisi input bulanan. |
| `category_jobs` | DELETE | Antrean klasifikasi dan hasil sementara. |
| `category_cache` | DELETE | Cache klasifikasi milik owner. |
| `category_reservations` | DELETE | Reservasi biaya AI milik owner. |
| `category_queue_state` | DELETE | Jadwal drain milik owner. |
| `import_jobs` | DELETE | Riwayat job impor. |
| `import_job_banks` | DELETE | Cakupan bank per job impor. |
| `import_batches` | DELETE | Idempotensi batch impor. |
| `import_skipped` | DELETE | Alasan baris impor yang dilewati. |
| `gmail_connections` | DELETE | Alamat email terenkripsi, refresh/access token, cursor, watch. |
| `gmail_oauth_states` | DELETE | State OAuth dan PKCE verifier. |
| `gmail_push_events` | DELETE | Payload Pub/Sub terenkripsi dan status proses. |
| `gmail_sync_jobs` | DELETE | Checkpoint dan riwayat sinkronisasi Gmail. |
| `google_identities` | DELETE | Pemetaan issuer/subject Google ke owner. |
| `device_registrations` | DELETE | Install id dan token push terenkripsi. |
| `notification_preferences` | DELETE | Preferensi notifikasi. |
| `notification_events` | DELETE | Event delta yang belum/sudah dikirim. |
| `notification_event_transactions` | DELETE | Tautan event ke transaksi. |
| `notification_deliveries` | DELETE | Status pengiriman per perangkat. |
| `user_banks` | DELETE | Pilihan bank dan label kustom. |
| `account_keys` | DELETE | Kunci fingerprint per owner. |
| `http_idempotency` | DELETE | Kunci idempotensi dan hash request. |
| `sessions` | DELETE | Tabel sesi opaque legacy (tidak dipakai runtime Go). |
| `refresh_tokens` | DELETE | Hanya hash token; bearer material tidak boleh tersisa. |
| `usage_counters` (`scope = ownerID`) | DELETE | Kuota pemakaian milik owner. |
| `category_usage` (`scope = ownerID`) | DELETE | Pemakaian biaya AI milik owner. |
| `auth_sessions` | REVOKE | Baris sesi dipertahankan tanpa token, `revoked_at` diisi dan alasan `workspace_deletion`/`workspace_deleted`; dipakai untuk determinisme sesi stale dan audit. |
| `users` | RETAIN | Tombstone `status = 'DELETED'`, `display_name = NULL`, `revision + 1`. `email`, `salt`, `password_hash`, dan `kdf` tetap agar login dapat menolak akun dengan `403` sebelum status diperiksa; verifier kata sandi tidak dapat dibalik menjadi kata sandi. |
| `deletion_requests` | RETAIN | Siklus `PENDING → COMPLETED`, `completed_at`, `aggregates_deleted`, dan hash receipt untuk bukti. |
| `consents` | RETAIN | Ledger persetujuan (`purpose`, `decision`, `notice_version`, waktu) tanpa isi finansial; diperlukan sebagai bukti kepatuhan. |
| `usage_counters` (`scope = '*'`) | RETAIN | Angka agregat bersama, bukan data owner. |
| `category_usage` (`scope = '*'`) | RETAIN | Angka agregat bersama, bukan data owner. |
| `bank_catalog` | RETAIN | Katalog bank bersama dan bukan data owner. |
| `bank_import_sources` | RETAIN | Konfigurasi sumber impor bersama dan bukan data owner. |

Tabel yang tidak memiliki `owner_id` (misalnya `login_attempts`, `google_sso_nonces`,
`admin_invitations`, `admin_audit`) tidak termasuk sweep workspace. Tabel tersebut tidak menyimpan
transaksi, token Gmail, atau isi keuangan pemilik.

## Guard yang ditambahkan

- `store.OwnerWritable` dan `ensureNoDeletion`/`ensureNoDeletionTx` menolak akun `DELETED` atau
  non-`ACTIVE` serta owner dengan request `PENDING` (`ErrAccountInactive` /
  `ErrDeletionInProgress`). Guard commit-time ini dipakai jalur tulis finansial, bank, Gmail, dan
  notifikasi.
- Query Gmail yang menghadap worker (`GetGmailConnection`, `GmailConnectionByEmailHash`,
  `ListActiveGmailConnections`) hanya melihat koneksi `ACTIVE` milik owner `ACTIVE` tanpa request
  `PENDING`.
- Write Gmail (`CreateGmailOAuthState`, `SaveGmailConnection`, `RecordGmailPushEvent`,
  `EnsureGmailBackfillJob`, `EnsureGmailDeltaJob`) memakai guard yang sama.
- Worker Gmail memeriksa owner sebelum memakai token, sebelum setiap halaman, dan sebelum setiap
  pesan. Deletion yang masuk di tengah scan menghentikan pekerjaan sebelum unduhan atau tulis
  berikutnya.
- Notifikasi menolak event baru, transaksi backlog, delivery due, dan claim untuk owner yang
  sedang ditutup.
- Antrean kategori (`DueQueueOwners`, `ClaimCategoryJobsForRecovery`) tidak mengambil job milik
  owner non-aktif atau yang sedang menghapus.
- **Batas `202` menutup sesi.** `SessionState` menolak sesi owner yang punya request `PENDING`,
  sehingga bearer lama langsung `401` meski baris sesi belum dihapus. Login kata sandi, token
  exchange Google, dan link Google menjawab `403 deletion_pending`; refresh menjawab `401`.
  `issueSession` mengulang pemeriksaan sebagai lapisan kedua.
- **Klaim job berhenti di `202`.** `ClaimCategoryJob` dan `StartGmailSyncJob` mensyaratkan owner
  `ACTIVE` dan tidak punya request `PENDING` di dalam statement `UPDATE`, jadi job yang sudah
  terlanjur antre tidak bisa diambil worker setelah permintaan hapus masuk.

## Penjadwalan

Ada dua jalur yang memakai fungsi store yang sama:

1. **In-process worker** — aktif hanya bila `DELETION_SWEEP_ENABLED=true`. Interval
   `DELETION_SWEEP_INTERVAL_MINUTES` dibatasi 1..1440 menit (default 60). Worker berjalan sekali
   saat start, lalu periodik, dan berhenti sebelum HTTP server drain.
2. **Perintah eksternal** — `sweep --once` atau `sweep --dry-run`; tepat satu flag wajib. Output
   hanya JSON agregat (jumlah request/owner, timestamp tertua, jumlah selesai) tanpa owner id,
   email, atau receipt. Detail cron/systemd ada di runbook.

Keduanya idempoten. Sweep kedua untuk owner yang sudah `COMPLETED` tidak menghapus apa pun dan
mengembalikan `completed = 0`. Dua worker yang berjalan bersamaan tetap menghasilkan satu
`COMPLETED` karena pengecekan `PENDING` dilakukan di dalam transaksi. Bila satu owner gagal
(misalnya trigger/constraint rusak), owner itu di-rollback dan tetap `PENDING`, tetapi owner lain
dalam antrean tetap diproses; error agregat dikembalikan setelah antrean selesai dicoba.

`cmd/sweep` memakai `store.OpenExisting` dan tidak menjalankan migrasi; database harus sudah
dimigrasikan oleh API/deploy sebelum perintah dijadwalkan.

## Bukti pengujian

Perintah dan hasil pada 6 Desember 2026 (dijalankan ulang di tip integrasi `7b9a336` setelah guard
sesi/klaim dan paket deploy sweep):

```text
$ ./scripts/go.sh vet ./...
(no output; exit 0)

$ ./scripts/go.sh test ./... -count=1
?   github.com/pam/recap/backend-go/cmd/api	[no test files]
?   github.com/pam/recap/backend-go/cmd/pam-admin	[no test files]
?   github.com/pam/recap/backend-go/cmd/pam-audit	[no test files]
ok  github.com/pam/recap/backend-go/cmd/sweep
ok  github.com/pam/recap/backend-go/internal/analysis
ok  github.com/pam/recap/backend-go/internal/audit
ok  github.com/pam/recap/backend-go/internal/auth
ok  github.com/pam/recap/backend-go/internal/categoryllm
ok  github.com/pam/recap/backend-go/internal/config
ok  github.com/pam/recap/backend-go/internal/crypto
ok  github.com/pam/recap/backend-go/internal/finance
ok  github.com/pam/recap/backend-go/internal/gmail
ok  github.com/pam/recap/backend-go/internal/httpapi
ok  github.com/pam/recap/backend-go/internal/llm
ok  github.com/pam/recap/backend-go/internal/push
ok  github.com/pam/recap/backend-go/internal/retention
ok  github.com/pam/recap/backend-go/internal/store
```

Tes regresi utama:

- `internal/store/deletion_sweep_test.go`
  - `TestDeletionTableInventoryCoversEveryOwnerTable`: setiap tabel dengan kolom `owner_id` harus
    masuk daftar hapus atau allowlist retain; tabel baru yang lupa didaftarkan menggagalkan tes.
  - `TestSweepDeletionsClearsEveryOwnerTableAndKeepsMinimumAudit`: dua owner, satu baris di setiap
    tabel owner, verifikasi semua tabel bersih, audit minimum tetap, konfigurasi bank bersama
    tetap, replay mengembalikan 0.
  - `TestSweepDeletionsRollsBackTheWholeOwnerOnFailure`: trigger gagal pada delete transaksi;
    seluruh delete anak di-rollback, akun tetap `ACTIVE`, request tetap `PENDING`, lalu retry
    berhasil.
  - `TestSweepDeletionsConcurrentWorkersCompleteOnce`: dua sweep paralel menghasilkan total
    `completed = 1`.
  - `TestSweepDeletionsContinuesAfterOneOwnerFails`: satu owner yang gagal tidak memblokir owner
    lain; request yang gagal tetap `PENDING` dan berhasil pada retry.
  - `TestSweepDeletionRefusesLastActiveAdmin`: admin aktif terakhir tidak dapat dihapus.
- `internal/store/deletion_guard_test.go`: guard Gmail, notifikasi, kategori, dan `OwnerWritable`;
  `TestClaimsStopForClosingOwner` membuktikan job kategori/Gmail yang antre tidak bisa diklaim
  sebelum maupun sesudah sweep.
- `internal/gmail/deletion_test.go`: deletion di tengah scan halaman menghentikan unduhan/pesan
  berikutnya dan tidak mengimpor transaksi.
- `internal/httpapi/deletion_guard_test.go`: endpoint sweep manual `404` tanpa token, `401` untuk
  token salah, `200` untuk token benar; worker in-process menulis log agregat pada tick pertama
  `Start` tanpa menghapus, lalu sweep pertama berjalan setelah interval dan berhenti bersih pada
  `Stop`; `TestDeletionPendingBlocksNewSessionsAndRefresh` membuktikan bearer lama, login baru, dan
  refresh ditolak setelah `202` sementara receipt tetap dapat dibaca tanpa sesi.
- `TestSweepDeletionLeavesOtherOwnerIntact`: hanya owner A yang meminta penghapusan; seluruh baris
  owner A hilang, statusnya `DELETED`, sedangkan owner B tetap `ACTIVE` dan mempertahankan seluruh
  baris owner-bound serta koneksi Gmail `ACTIVE`.
- `cmd/sweep/main_test.go`: dry-run tidak mengubah state, `--once` menyelesaikan satu owner,
  replay `0`, dan kombinasi flag yang tidak valid ditolak.
- Tes HTTP lama diperluas: setelah sweep, `refresh_tokens` dan `account_keys` kosong, sesi
  dipertahankan tetapi revoked, dan `bank_catalog` tetap ada.

## Bukti perintah pada database terisolasi

Database SQLite sementara di luar workspace, diisi satu owner sintetis, satu transaksi, dan satu
request `PENDING`. Tidak ada data nyata.

```text
$ DATABASE_URL=file:$TMP/sweep.db APP_ENV=development ./scripts/go.sh run ./cmd/sweep --dry-run
{"mode":"dry-run","pendingRequests":1,"pendingOwners":1,"oldestRequestedAt":"2026-12-06T00:00:00Z","remainingRequests":1,"remainingOwners":1}

$ DATABASE_URL=file:$TMP/sweep.db APP_ENV=development ./scripts/go.sh run ./cmd/sweep --once
{"mode":"once","pendingRequests":1,"pendingOwners":1,"oldestRequestedAt":"2026-12-06T00:00:00Z","completed":1,"remainingRequests":0,"remainingOwners":0}

$ sqlite3 $TMP/sweep.db "SELECT status, display_name IS NULL FROM users ...; SELECT COUNT(*) FROM transactions ...; SELECT state, aggregates_deleted FROM deletion_requests ...;"
DELETED|1
0
COMPLETED|1

$ ... ./cmd/sweep --once
{"mode":"once","pendingRequests":0,"pendingOwners":0,"completed":0,"remainingRequests":0,"remainingOwners":0}
```

## Risiko dan hal yang belum diputuskan

- **Retensi backup belum ditetapkan pemilik.** Sweep hanya menghapus database utama. Backup,
  snapshot, dan replica mengikuti kebijakan penyedia dan dapat memuat data yang sudah dihapus.
  Jangan mengklaim data hilang dari backup sampai durasi resmi disetujui dan diverifikasi.
- **Restore dapat menghidupkan kembali data.** Setelah restore snapshot, operator harus
  memperlakukan request `COMPLETED` yang relevan sebagai perlu dijalankan ulang (kembalikan ke
  `PENDING` sebelum sweep) atau menghapus baris secara terkontrol sebelum melayani trafik.
- **Worker ganda.** In-process worker dan cron eksternal aman secara data, tetapi sebaiknya hanya
  satu diaktifkan agar tidak ada dua transaksi besar yang bersaing di SQLite/libSQL.
- **Email dan verifier kata sandi tetap ada.** Ini keputusan tombstone audit yang sudah ada;
  `display_name` dihapus dan login ditolak. Bila pemilik meminta penghapusan email juga, itu
  perubahan kebijakan baru di luar R-08.
- **Owner id masih muncul di audit.** `deletion_requests`, `auth_sessions`, `consents`, dan
  `admin_audit` dapat memuat owner id opaque. Tidak ada isi finansial, email Gmail, atau token di
  baris tersebut.
- **Email di luar cakupan sweep.** `admin_invitations.email` tidak memiliki `owner_id`, sehingga
  undangan yang dibuat atau menyebut pemilik tetap ada sampai dihapus manual. `login_attempts`
  menyimpan SHA-256(email + kelas alamat) sebagai pseudonim, bukan email mentah, dan dibersihkan
  jendela throttle. `admin_audit.metadata_json` belum diaudit menyeluruh untuk PII.
- **Grant OAuth dan watch Google tidak dicabut oleh sweep.** Baris `gmail_connections` dihapus,
  tetapi grant dan watch di sisi Google tetap aktif sampai kedaluwarsa atau dicabut job terpisah.
  Sweep tidak memanggil provider karena token sudah dihapus lebih dulu.
- **Concurrency libSQL remote belum teruji.** Tes dua worker memakai SQLite lokal; perilaku
  tumpang tindih di host UAT belum dibuktikan.
- **Satu eksekusi menyelesaikan semua request `PENDING`.** Tidak ada filter per owner, sehingga
  aktivasi pertama di host wajib didahului preflight agregat dan otorisasi pemilik.
