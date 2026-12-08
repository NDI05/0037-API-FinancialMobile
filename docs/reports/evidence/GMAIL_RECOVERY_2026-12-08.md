# Pemulihan Kursor Gmail Kedaluwarsa — 2026-12-08

**Status:** PASS untuk perbaikan kode dan pengujian terisolasi. Bukti live **BLOCKED**.
**Lingkungan:** worktree `fm-sprint5-gmail`, branch `work/sprint5-gmail-recovery`, basis
`bafb011`, commit perbaikan `c0d0e21`. Database uji SQLite sementara dan fake provider; tidak ada
database UAT/produksi yang ditulis.
**Data:** tidak ada isi email, subjek ber-PII, nominal, ID pesan, token, atau kredensial yang
dicatat. Laporan hanya memuat angka agregat dan nama berkas.

## Masalah yang ditutup

Stempel sukses Gmail terakhir pada akun UAT adalah **2026-12-04 22:28 WIB**. DELTA berikutnya gagal
dengan `history_expired`, dan tidak ada transaksi baru yang masuk setelah 4 Desember. Pemulihan
kursor berjalan berulang tanpa satu pun baris impor, sehingga backlog notifikasi bank tetap tertinggal
meskipun status koneksi sempat terlihat normal.

## Akar masalah

Empat defect berikut bersama-sama menjelaskan loop tanpa impor dan status yang menyesatkan. Semuanya
direproduksi oleh tes baru sebelum perbaikan.

| # | Defect | Akibat sebelum perbaikan | Perbaikan |
| --- | --- | --- | --- |
| 1 | `providerError` memetakan **semua** HTTP 404 menjadi `APIError{Code:"not_found", Expired:true}`. | `messages.get` 404 untuk satu notifikasi yang sudah dihapus tidak dapat dibedakan dari `history.list` 404 yang berarti kursor kedaluwarsa. Pekerja masuk jalur recovery untuk kondisi satu pesan. | 404 diberi tipe oleh pemilik request: `history.list` menjadi `history_expired`, `messages.get` menjadi `message_gone`, `users.stop` menjadi "tidak ada watch". |
| 2 | Satu pesan yang gagal diambil mengembalikan error dari `buildCandidates`, sehingga halaman dibatalkan sebelum `ImportBatch`. | Checkpoint tetap di halaman yang sama; setiap tick mengulang halaman itu dan tidak pernah mengimpor baris apa pun. Gejala pra-perbaikan: `gmail provider error: not_found`. | Pesan hilang dicatat sebagai skip bertipe `UNRESOLVED` dengan alasan `message_missing`; halaman, job, dan tick berikutnya tetap bergerak. |
| 3 | `recoverHistory` menandai koneksi `idle` sebelum replay, dan `RunOnce` menstempel `last_success_at` untuk setiap run yang mengembalikan `nil`. | Recovery yang gagal tetap terlihat seperti sinkronisasi sukses; replay yang gagal meninggalkan `state="idle"`, `code=""`, dan stempel sukses yang salah. | `runDeltaUnit`/`runBackfillUnit` melaporkan apakah unit benar-benar selesai. Hanya penyelesaian yang menggerakkan kursor yang boleh menstempel sukses. Replay gagal meninggalkan `sync_state=delta` dan `last_error_code=history_expired`. |
| 4 | Awal jendela recovery memakai `last_success_at`, lalu `last_attempt_at` bila kosong. | Sebuah percobaan bukan bukti cakupan. Stempel yang terlanjur maju mempersempit pemindaian menjadi beberapa menit, sehingga backlog lama tetap terlewat walau recovery "sukses". | Anchor adalah titik cakupan tertua yang dapat dipercaya: `min(last_success_at, penyelesaian DELTA bersih terbaru − 1 detik)`, lalu `connected_at`, dijepit oleh retensi. `last_attempt_at` tidak pernah dipakai. |

## Perilaku setelah perbaikan

| Komponen | Perilaku |
| --- | --- |
| Klasifikasi 404 | Hanya `history.list` yang berarti kursor kedaluwarsa. `messages.get` 404 adalah kondisi per pesan dan tidak memicu pemindaian ulang history. |
| Pesan terhapus | Dicatat satu kali sebagai `message_missing` dengan `source_ref` yang dapat diaudit; tidak menggagalkan halaman, job, atau tick berikutnya. |
| Stempel sukses | Hanya delta yang menuntaskan kursor, atau backfill yang menuntaskan satu bulan, yang menulis `last_success_at`. Halaman terbatas, owner yang tidak eligible, dan replay yang belum terkonfirmasi bukan bukti sinkron. |
| Anchor pemindaian | Titik cakupan tertua yang benar-benar selesai, dijepit ke jendela retensi 12 bulan. Overlap satu detik membuat pesan yang berlomba dengan halaman terakhir dipindai ulang sebagai duplikat, bukan dilewati. |
| Replay | Dimulai dari baseline `historyId` yang diambil **sebelum** pemindaian, sehingga pesan yang tiba selama pemindaian tidak hilang. Kursor baru hanya disimpan setelah replay terkonfirmasi. |
| Recovery gagal | Job pemindaian tetap `COMPLETE` dengan `last_error_code=history_expired` sebagai audit mengapa ia berjalan; status koneksi yang otoritatif tetap `delta` + `history_expired`, bukan `idle`, dan `last_success_at` tidak maju. |
| Token lama | Token `recover:v1` tidak membawa batas query. Token halaman lamanya tidak dipakai ulang; pemindaian dimulai ulang dari baseline baru karena impor bersifat idempoten. |
| Notifikasi | Recovery dan replay tetap senyap (`notify=false`). DELTA membuat satu event per batch yang commit dan satu keanggotaan per transaksi baru. |

## Bukti pengujian

Perintah dan hasil pada commit `c0d0e21`:

| Pemeriksaan | Hasil |
| --- | --- |
| `gofmt -l internal/gmail internal/store` | bersih, tanpa output |
| `go vet ./...` | PASS |
| `go test ./... -count=1` | PASS; `internal/gmail` 8,7 dtk, `internal/httpapi` 30,9 dtk, `internal/store` 7,0 dtk, seluruh paket `ok` |
| `go test ./internal/gmail ./internal/store ./internal/push -race -count=1` | PASS |

Tes regresi baru di `internal/gmail/recovery_gap_test.go`:

| Tes | Yang dikunci |
| --- | --- |
| `TestRecoveryStartIgnoresNoopSuccessStamp` | Stempel sukses dari tick no-op tidak menggeser jendela; pemindaian mulai dari anchor DELTA bersih terbaru minus satu detik. |
| `TestLegacyRecoveryTokenRestartsInsteadOfReusingStalePageToken` | Token `recover:v1` memulai ulang pemindaian dengan token halaman kosong, bukan memakai token dari query lain. |
| `TestRecoverySkipsDeletedMessageInsteadOfLooping` | Satu pesan terhapus menjadi satu skip `message_missing`; dua pesan sehat tetap diimpor; tidak ada job terbuka; tick berikutnya tidak mengulang skip atau menggandakan baris. |
| `TestDeltaMissingMessageIsSkippedWithoutHistoryRecovery` | 404 `messages.get` pada DELTA biasa tidak memanggil `getProfile`, tidak masuk recovery, mengimpor pesan sehat, dan memajukan kursor. |
| `TestRecoveryRetriesProviderErrorWithoutLosingCheckpoint` | Error provider sementara mempertahankan halaman yang sudah diakui; retry memakai query yang sama dan tidak mengimpor ulang halaman pertama. |
| `TestRecoveryRestartMidScanResumesAndDoesNotDuplicate` | Restart di tengah pemindaian melanjutkan checkpoint, bukan mengulang dari halaman satu; tidak ada baris ganda. |
| `TestRecoveryReplayIsDuplicateOnly` | Overlap replay dihitung duplikat; hanya pesan yang tiba selama pemindaian yang diimpor; kursor baru tersimpan setelah replay. |
| `TestRecoveryWindowClampedToRetentionAndActiveBankFilter` | Anchor lebih tua dari retensi dijepit ke awal retensi; query hanya memuat sumber bank aktif dan tidak menyentuh sumber nonaktif. |
| `TestRecoveryStatusStaysFailedWhenReplayCursorExpires` | Replay yang tetap kedaluwarsa tidak menghasilkan `idle`, mempertahankan `history_expired`, tidak memajukan `last_success_at`, dan mempertahankan baris hasil pemindaian. |
| `TestRecoverySilentAndDeltaNotifiesEachNewTransactionOnce` | Recovery/replay tidak membuat event, delivery, atau marker; DELTA berikutnya menautkan tepat satu event per transaksi baru. |

## Kompatibilitas dengan integrasi 036

`origin/work/sprint5-integration` kini berada di `10fca93` dan memuat migrasi `036` (pembatalan
request hapus). Lane ini tidak menambah migrasi, sehingga tidak memakai `037` dan tidak menyentuh
`036` atau berkas privacy.

Pemeriksaan merge sementara di worktree terpisah (tidak di-push dan tidak mengubah branch lane)
menghasilkan konflik hanya pada dua dokumen additive, `PROGRESS.md` dan `SPRINTS.md`; keduanya
diselesaikan dengan mempertahankan kedua sisi. Pada pohon hasil merge:

| Pemeriksaan | Hasil |
| --- | --- |
| `gofmt -l internal/gmail internal/store` | bersih, tanpa output |
| `go vet ./...` | PASS |
| `go test ./... -count=1` | PASS, termasuk `cmd/pam-privacy` dan suite migrasi yang mengharapkan 36 migrasi |
| `go test ./internal/gmail ./internal/store ./internal/push -race -count=1` | PASS |

Tidak ada konflik pada kode Gmail/store. Branch lane tetap berbasis `bafb011`; saat Lead
menggabungkan, konflik dokumen di atas diselesaikan dengan menggabungkan baris/segmen, bukan memilih
salah satu sisi.

## Kandidat pada jendela pemulihan

Penghitungan read-only `check_bank_mail` untuk jendela `[2026-12-05, 2026-12-09)`:

| Bank | `matched_on_page` | `has_more` | Catatan |
| --- | --- | --- | --- |
| Mandiri | 10 | `true` | Batas halaman, **bukan total**. Jumlah sebenarnya belum diketahui tanpa melanjutkan halaman. |
| Jago | 4 | `false` | Seluruh hasil pada jendela ini. |

Audit pengirim/subjek terpisah mencatat 13 kandidat Mandiri dan 1 Jago. Angka itu juga bukan total dan
bukan bukti kelayakan. Kandidat hanya berarti pengirim/subjek cocok; kelayakan impor tetap bergantung
pada parser, sumber bank aktif, bank yang dipilih owner, retensi, identitas rekening, dan dedupe.
Isi pesan dan database nyata tidak dibaca pada lane ini, sehingga jumlah yang benar-benar layak
belum dapat dibuktikan.

## Batas dan gate live

**LIVE: BLOCKED.** Perbaikan ini belum menghasilkan satu pun baris baru pada database nyata, dan
lane ini tidak menyinkronkan akun Gmail asli dari backend.

Gate yang harus dipenuhi lebih dulu:

1. Pemilik menyelesaikan permintaan penghapusan workspace yang masih `PENDING` sejak 2026-12-06
   17:41 WIB, sehingga guard backend mengizinkan pekerjaan Gmail.
2. Pemilik menyetujui tindakan data pada lingkungan UAT.
3. Akses host tersedia untuk memasang binary yang memuat `c0d0e21`.

Rencana uji live setelah gate terpenuhi:

1. Pasang binary dari commit `c0d0e21` (atau hasil merge yang setara), lalu mulai satu pemulihan
   dari stempel sukses terakhir 2026-12-04 22:28 WIB, dijepit retensi.
2. Catat jumlah kandidat, baris diimpor, duplikat, dan skip per alasan; pastikan pesan terhapus
   muncul sebagai `message_missing`, bukan kegagalan job.
3. Jalankan pemindaian kedua dan buktikan tidak ada pertumbuhan baris baru serta kursor stabil.
4. Bila replay gagal, pastikan koneksi tidak berstatus `idle`, `last_error_code=history_expired`
   terlihat, dan `last_success_at` tidak maju.
5. Laporkan angka agregat saja; tanpa isi pesan, ID, nominal, atau identitas.

Kriteria lulus: seluruh kandidat yang layak masuk paling banyak satu kali; tidak ada duplikat; tidak
ada loop; alasan skip terlihat; pemindaian kedua tidak menambah baris; recovery tidak mengirim
notifikasi.

## Residual

- Backlog yang lebih tua dari jendela retensi 12 bulan tidak dapat dipulihkan dan tetap di luar
  cakupan.
- Recovery bersifat senyap. Notifikasi hanya dibuat untuk DELTA baru setelah kursor pulih; kebutuhan
  notifikasi catch-up untuk backlog adalah keputusan produk terpisah.
- Job pemindaian recovery tetap `COMPLETE` dengan `last_error_code=history_expired` sebagai jejak
  audit. Status koneksi, bukan status job itu, yang menjadi sumber kebenaran.
- Baris skip `message_missing` memakai fingerprint sintetis dengan waktu event nol. Baris itu adalah
  catatan audit, bukan transaksi.
- Tidak ada perubahan skema, migrasi, kontrak HTTP, atau konfigurasi. Perubahan hanya pada perilaku
  worker Gmail, tipifikasi error provider, dan satu query baca di store.

## Berkas yang berubah

| Berkas | Perubahan |
| --- | --- |
| `internal/gmail/google.go` | Tipifikasi 404 per pemilik request; `IsMessageGone`; `users.stop` memakai 404 generik. |
| `internal/gmail/fake.go` | `GetMessage` yang hilang menghasilkan `message_gone`, bukan `not_found` yang kedaluwarsa. |
| `internal/gmail/parse.go` | Alasan skip `message_missing`. |
| `internal/gmail/worker.go` | Skip per pesan, sinyal penyelesaian unit, anchor recovery, replay yang tidak menyamar sebagai sukses, restart token lama. |
| `internal/gmail/service.go` | `last_success_at` hanya dari unit yang selesai; klasifikasi `message_missing`. |
| `internal/store/gmail.go` | `LastCompletedGmailDeltaAt` sebagai anchor cakupan yang durable. |
| `internal/gmail/recovery_gap_test.go` | Sepuluh tes regresi untuk seluruh skenario di atas. |
