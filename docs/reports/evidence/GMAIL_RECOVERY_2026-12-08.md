# Pemulihan Kursor Gmail Kedaluwarsa — 2026-12-08

**Status:** PASS untuk perbaikan kode dan pengujian terisolasi. Bukti live **BLOCKED**.
**Lingkungan:** worktree `fm-sprint5-gmail`, branch `work/sprint5-gmail-recovery`, basis
`bafb011`, commit perbaikan `c0d0e21`, `f4cdf60`, dan `7e87581`. Database uji SQLite sementara dan fake
provider; tidak ada database UAT/produksi yang ditulis.
**Data:** tidak ada isi email, subjek ber-PII, nominal, ID pesan, token, atau kredensial yang
dicatat. Laporan hanya memuat angka agregat dan nama berkas.

## Masalah yang ditutup

Stempel sukses Gmail terakhir pada akun UAT adalah **2026-12-04 22:28 WIB**. DELTA berikutnya gagal
dengan `history_expired`, dan tidak ada transaksi baru yang masuk setelah 4 Desember. Pemulihan
kursor berjalan berulang tanpa satu pun baris impor, sehingga backlog notifikasi bank tetap tertinggal
meskipun status koneksi sempat terlihat normal.

## Akar masalah

Lima defect berikut bersama-sama menjelaskan loop tanpa impor dan status yang menyesatkan. Defect 1–4
ditemukan pada audit pertama; defect 5 ditemukan saat audit lanjutan. Semuanya direproduksi oleh tes
baru sebelum perbaikan.

| # | Defect | Akibat sebelum perbaikan | Perbaikan |
| --- | --- | --- | --- |
| 1 | `providerError` memetakan **semua** HTTP 404 menjadi `APIError{Code:"not_found", Expired:true}`. | `messages.get` 404 untuk satu notifikasi yang sudah dihapus tidak dapat dibedakan dari `history.list` 404 yang berarti kursor kedaluwarsa. Pekerja masuk jalur recovery untuk kondisi satu pesan. | 404 diberi tipe oleh pemilik request: `history.list` menjadi `history_expired`, `messages.get` menjadi `message_gone`, `users.stop` menjadi "tidak ada watch". |
| 2 | Satu pesan yang gagal diambil mengembalikan error dari `buildCandidates`, sehingga halaman dibatalkan sebelum `ImportBatch`. | Checkpoint tetap di halaman yang sama; setiap tick mengulang halaman itu dan tidak pernah mengimpor baris apa pun. Gejala pra-perbaikan: `gmail provider error: not_found`. | Pesan hilang dicatat sebagai skip bertipe `UNRESOLVED` dengan alasan `message_missing`; halaman, job, dan tick berikutnya tetap bergerak. |
| 3 | `recoverHistory` menandai koneksi `idle` sebelum replay, dan `RunOnce` menstempel `last_success_at` untuk setiap run yang mengembalikan `nil`. | Recovery yang gagal tetap terlihat seperti sinkronisasi sukses; replay yang gagal meninggalkan `state="idle"`, `code=""`, dan stempel sukses yang salah. | `runDeltaUnit`/`runBackfillUnit` melaporkan apakah unit benar-benar selesai. Hanya penyelesaian yang menggerakkan kursor yang boleh menstempel sukses. Replay gagal meninggalkan `sync_state=delta` dan `last_error_code=history_expired`. |
| 4 | Awal jendela recovery memakai `last_success_at`, lalu `last_attempt_at` bila kosong. | Sebuah percobaan bukan bukti cakupan. Stempel yang terlanjur maju mempersempit pemindaian menjadi beberapa menit, sehingga backlog lama tetap terlewat walau recovery "sukses". | Anchor adalah titik cakupan tertua yang dapat dipercaya: penyelesaian DELTA bersih terbaru − 1 detik, lalu `connected_at`, dijepit oleh retensi. `last_attempt_at` tidak pernah dipakai. |
| 5 | Tanpa DELTA bersih di `gmail_sync_jobs` (misalnya belum pernah ada, atau job dihapus saat ganti mailbox), `recoveryWindowStart` masih memakai `last_success_at`, dan `connected_at` hanya dipakai bila stempel itu kosong. Padahal `last_success_at` juga ditulis oleh penutupan `no_eligible_source` dan oleh bulan backfill yang selesai. | Stempel sukses yang baru tetapi tidak memverifikasi kursor mempersempit pemindaian menjadi sekitar satu detik; recovery mengklaim sukses tanpa memindai backlog yang masih dalam retensi. Penutupan `no_eligible_source` juga menstempel `last_sync_at`/`last_success_at` untuk tick yang tidak memanggil provider sama sekali. | Bila tidak ada DELTA bersih, anchor adalah `connected_at` (mailbox saat ini), bukan stempel sukses mana pun. `last_success_at` hanya boleh mempersempit bila ada DELTA bersih, dan hanya sebagai batas yang lebih tua. Penutupan tanpa sumber tidak lagi menstempel `last_sync_at`/`last_success_at`. Anchor yang tidak lebih awal dari akhir jendela jatuh ke awal retensi, bukan menghasilkan kueri kosong. |

## Perilaku setelah perbaikan

| Komponen | Perilaku |
| --- | --- |
| Klasifikasi 404 | Hanya `history.list` yang berarti kursor kedaluwarsa. `messages.get` 404 adalah kondisi per pesan dan tidak memicu pemindaian ulang history. |
| Pesan terhapus | Dicatat satu kali sebagai `message_missing` dengan `source_ref` yang dapat diaudit; tidak menggagalkan halaman, job, atau tick berikutnya. |
| Stempel sukses | Hanya delta yang menuntaskan kursor, atau backfill yang menuntaskan satu bulan, yang menulis `last_success_at`. Halaman terbatas, owner yang tidak eligible, penutupan `no_eligible_source`, dan replay yang belum terkonfirmasi bukan bukti sinkron dan tidak menulis `last_success_at`. Jalur gagal dapat menulis `last_sync_at` sebagai waktu percobaan terakhir; verifikasi 9 Desember 2026 mengoreksi klaim lama bahwa `last_sync_at` juga tidak ditulis. |
| Anchor pemindaian | Bila ada DELTA bersih: penyelesaiannya minus satu detik, dan `last_success_at` hanya boleh lebih tua. Bila tidak ada: `connected_at` mailbox saat ini. Dijepit ke retensi 12 bulan; anchor yang tidak lebih awal dari akhir jendela jatuh ke awal retensi. |
| Replay | Dimulai dari baseline `historyId` yang diambil **sebelum** pemindaian, sehingga pesan yang tiba selama pemindaian tidak hilang. Baseline tersimpan ke koneksi sebelum replay; hanya kursor **maju** yang menunggu replay terkonfirmasi. Replay gagal mempertahankan baseline dan status `delta` + `history_expired`. |
| Recovery gagal | Job pemindaian tetap `COMPLETE` dengan `last_error_code=history_expired` sebagai audit mengapa ia berjalan; status koneksi yang otoritatif tetap `delta` + `history_expired`, bukan `idle`, dan `last_success_at` tidak maju. |
| Token lama | Token `recover:v1` tidak membawa batas query. Token halaman lamanya tidak dipakai ulang; pemindaian dimulai ulang dari baseline baru karena impor bersifat idempoten. |
| Notifikasi | Recovery dan replay tetap senyap (`notify=false`). DELTA membuat satu event per batch yang commit, satu keanggotaan per transaksi baru, dan satu delivery per device aktif. |

Kontrak notifikasi menetapkan satu `notification_events` per batch DELTA yang commit, dengan tepat
satu keanggotaan per transaksi baru. Karena itu istilah "satu event per transaksi baru" diuji dengan
delta yang membawa satu transaksi per batch, dan secara terpisah dengan batch dua transaksi
(`TestRecoverySilentAndDeltaNotifiesEachNewTransactionOnce`): hasilnya satu event berisi tepat dua
keanggotaan, bukan dua event. Pengiriman FCM membuat satu delivery untuk setiap device aktif; tes
lane ini mendaftarkan satu device, sehingga klaim "satu delivery" berlaku per device, bukan global.

## Bukti pengujian

Perintah dan hasil pada commit `7e87581` (branch ini):

| Pemeriksaan | Hasil |
| --- | --- |
| `gofmt -l internal/gmail internal/store` | bersih, tanpa output |
| `go vet ./...` | PASS |
| `go test ./... -count=1` | PASS; `internal/gmail` 9,7 dtk, `internal/httpapi` 32,7 dtk, `internal/store` 7,4 dtk, seluruh paket `ok` |
| `go test ./internal/gmail ./internal/store ./internal/push -race -count=1` | PASS; 115,1 dtk / 120,3 dtk / 1,6 dtk |

Lima belas tes regresi di `internal/gmail/recovery_gap_test.go`:

| Tes | Yang dikunci |
| --- | --- |
| `TestRecoveryStartIgnoresNoopSuccessStamp` | Stempel sukses dari tick no-op tidak menggeser jendela; pemindaian mulai dari anchor DELTA bersih terbaru minus satu detik. |
| `TestRecoveryStartFallsBackToConnectedAtWhenSuccessStampIsPoisoned` | Tanpa DELTA bersih, stempel sukses baru (dari backfill atau penutupan tanpa sumber) tidak boleh dipakai; pemindaian mulai dari `connected_at`. |
| `TestNoEligibleSourceCloseDoesNotStampSyncSuccess` | Penutupan `no_eligible_source` tidak memajukan `last_success_at` maupun `last_sync_at` dan tidak meninggalkan job terbuka. |
| `TestLegacyRecoveryTokenRestartsInsteadOfReusingStalePageToken` | Token `recover:v1` memulai ulang pemindaian dengan token halaman kosong, bukan memakai token dari query lain. |
| `TestRecoverySkipsDeletedMessageInsteadOfLooping` | Satu pesan terhapus menjadi satu skip `message_missing`; dua pesan sehat tetap diimpor; tidak ada job terbuka; tick berikutnya tidak mengulang skip atau menggandakan baris. |
| `TestDeltaMissingMessageIsSkippedWithoutHistoryRecovery` | 404 `messages.get` pada DELTA biasa tidak memanggil `getProfile`, tidak masuk recovery, mengimpor pesan sehat, dan memajukan kursor. |
| `TestRecoveryRetriesProviderErrorWithoutLosingCheckpoint` | Error provider sementara mempertahankan halaman yang sudah diakui; retry memakai query yang sama dan tidak mengimpor ulang halaman pertama. |
| `TestRecoveryRestartMidScanResumesAndDoesNotDuplicate` | Restart di tengah pemindaian melanjutkan checkpoint, bukan mengulang dari halaman satu; tidak ada baris ganda. |
| `TestRecoveryReplayIsDuplicateOnly` | Overlap replay dihitung duplikat; hanya pesan yang tiba selama pemindaian yang diimpor; baseline disimpan sebelum replay dan hanya kursor maju yang menunggu replay. |
| `TestRecoveryWindowClampedToRetentionAndActiveBankFilter` | Anchor lebih tua dari retensi dijepit ke awal retensi; query hanya memuat sumber bank aktif dan tidak menyentuh sumber nonaktif. |
| `TestRecoveryStatusStaysFailedWhenReplayCursorExpires` | Replay yang tetap kedaluwarsa tidak menghasilkan `idle`, mempertahankan `history_expired`, tidak memajukan `last_success_at`, dan mempertahankan baris hasil pemindaian. |
| `TestRecoverySilentAndDeltaNotifiesEachNewTransactionOnce` | Recovery/replay tidak membuat event, delivery, atau marker; DELTA berikutnya menautkan tepat satu event per transaksi baru. |
| `TestSecondRecoveryScanImportsNothingAndDoesNotDuplicate` | Pemindaian recovery kedua atas backlog yang sama mengimpor 0 baris dan mencatat 2 duplikat; delta bersih berikutnya mencatat 0 impor dan 0 duplikat; kursor stabil. |
| `TestRecoveryReplayImportsArrivalWithZeroDuplicates` | Pesan yang tiba setelah batas akhir pemindaian diimpor oleh replay dari baseline tepat satu kali dengan 0 duplikat; tick berikutnya tidak menggandakan. |
| `TestRecoveryNotificationSilentAndDeltaEmitsOneEventPerTransaction` | Recovery/replay tanpa event/delivery/marker; setiap transaksi DELTA baru menghasilkan tepat satu event dan satu delivery per device aktif (tes: satu device); id yang diputar ulang provider tidak menambah event; delta kosong tidak mengubah apa pun. |

## Verifikasi ulang 9 Desember 2026

Worktree `fm-sprint5-gmail` pada `75204de` (merge `33962f9`, integrasi `821cb3d`), read-only, tanpa
perubahan file repo.

| Pemeriksaan | Hasil |
| --- | --- |
| 15 tes `recovery_gap_test.go` | **PASS** 15/15 (2,5 dtk) |
| Paket `internal/gmail` | **PASS** 133 lulus, 0 gagal, 1 skip (134 tes); skip `TestJagoRealSampleParses` karena sampel nyata tidak diset |
| `-race` paket `internal/gmail` | **PASS** (116,8 dtk) |
| `gofmt` / `go vet` paket terkait | **PASS** |
| `go test ./...` dan `-race` store/push | **NOT RE-RUN**; hasil 8 Desember tetap klaim historis |

Enam perilaku inti (tipifikasi 404, skip `message_gone`/`message_missing`, anchor DELTA bersih −1
detik atau `connected_at`, stempel sukses hanya untuk unit selesai, replay tanpa duplikat, event FCM
per delta baru) **PASS** dari kode dan tes. Koreksi yang diterapkan pada dokumen ini:

- Jalur gagal menulis `last_sync_at` sebagai waktu percobaan; yang dijamin tidak maju adalah
  `last_success_at`. Tes mengunci `last_success_at`, bukan `last_sync_at`.
- Baseline `historyId` disimpan sebelum replay; hanya kursor maju yang menunggu replay.
- "Satu delivery" berarti satu per device aktif; tes FCM hanya mendaftarkan satu device.

Temuan/gap yang belum ditutup:

- **Risiko live:** `recoveryQuery` memakai `after:<unix> before:<unix>`. Fake provider menerima
  query apa pun dan tidak ada tes Gmail nyata. Bila Gmail mengembalikan nol untuk format epoch,
  scan `seen=0` dapat berakhir `idle` seolah sukses. Karena itu gate live wajib menghentikan run
  bila `seen=0` padahal kandidat ada; `idle` saja bukan bukti.
- **Residual kode:** jalur replay/history dapat membuat job untuk bulan di luar retensi dan
  mengulanginya, berbeda dari `importMonthPages` yang menulis skip `outside_retention`. Belum
  direproduksi.
- **Gap bukti:** belum ada tes adapter HTTP yang mengirim 404 mentah ke `/history` dan
  `/messages/{id}`; tipifikasi diuji lewat `APIError` bertipe.

## Kompatibilitas dengan integrasi 036

`origin/work/sprint5-integration` kini berada di `821cb3d` (merge lane `33962f9`) dan memuat migrasi `036` (pembatalan
request hapus). Lane ini tidak menambah migrasi, sehingga tidak memakai `037` dan tidak menyentuh
`036`, `.github/**`, atau berkas privacy.

Pemeriksaan merge sementara di worktree terpisah (tidak di-push dan tidak mengubah branch lane)
menghasilkan konflik hanya pada dua dokumen additive, `PROGRESS.md` dan `SPRINTS.md`; keduanya
diselesaikan dengan mempertahankan kedua sisi. Pada pohon hasil merge:

| Pemeriksaan | Hasil |
| --- | --- |
| `gofmt -l internal/gmail internal/store` | bersih, tanpa output |
| `go vet ./...` | PASS |
| `go test ./... -count=1` | PASS, termasuk `cmd/pam-privacy` dan suite migrasi yang mengharapkan 36 migrasi |
| `go test ./internal/gmail ./internal/store ./internal/push -race -count=1` | PASS (123,7 dtk / 134,9 dtk / 1,6 dtk) |

Tidak ada konflik pada kode Gmail/store. Branch lane tetap berbasis `bafb011`; saat Lead
menggabungkan, konflik dokumen di atas diselesaikan dengan menggabungkan baris/segmen, bukan memilih
salah satu sisi.

## Jendela pemulihan yang diminta

| Parameter | Nilai |
| --- | --- |
| Sinkronisasi sukses terakhir (verifikasi) | **2026-12-04 22:28 WIB** |
| Awal pemindaian | Penyelesaian DELTA bersih terakhir − 1 detik, dan tidak lebih baru dari `last_success_at`. Dengan stempel di atas, awal pemindaian **tidak lebih baru dari 2026-12-04 22:27:59 WIB**. |
| Batas retensi | 2025-12-08 00:00 WIB (satu tahun sebelum tanggal jalan; retensi bergulir). Pemindaian tidak pernah lebih awal dari ini. |
| Akhir pemindaian | Waktu mulai run live (WIB), dibekukan di token recovery sehingga tick berikutnya memakai batas yang sama. |
| Cakupan bank | Hanya sumber bank yang aktif **dan** dipilih owner. Bank nonaktif tidak masuk query. |

Waktu selesai job DELTA yang menjadi anchor hanya ada di database UAT dan tidak dibaca oleh lane ini.
Operator harus mencatatnya saat run live; angka 2026-12-04 22:28 WIB adalah stempel sukses, bukan
bukti waktu selesai job. Bila anchor lebih tua dari stempel itu, jendela menjadi lebih lebar, bukan
lebih sempit.

## Kandidat pada jendela pemulihan

Penghitungan read-only `check_bank_mail` untuk jendela `[2026-12-05, 2026-12-09)` pada 2026-12-08:

| Bank | `matched_on_page` | `has_more` | Batas angka |
| --- | --- | --- | --- |
| Mandiri | 10 | `true` | **Batas bawah**, bukan total. Total sebenarnya tidak dapat dibuktikan dengan alat ini karena halaman berikutnya tidak diminta. |
| Jago | 4 | `false` | Seluruh hasil pada jendela ini. |

Audit pengirim/subjek terpisah mencatat 13 kandidat Mandiri dan 1 Jago. Angka itu juga bukan total
dan bukan bukti kelayakan: kandidat hanya berarti pengirim/subjek cocok. Kelayakan impor tetap
bergantung pada parser, sumber bank aktif, bank yang dipilih owner, retensi, identitas rekening, dan
dedupe. Karena isi pesan dan database nyata tidak dibaca pada lane ini, jumlah yang benar-benar layak
belum dapat dibuktikan dan **tidak boleh dilaporkan sebagai 13/1**.

## Batas dan gate live

**LIVE: BLOCKED.** Perbaikan ini belum menghasilkan satu pun baris baru pada database nyata, dan
lane ini tidak menyinkronkan akun Gmail asli dari backend.

Gate yang harus dipenuhi lebih dulu:

1. **Pemilik menyelesaikan permintaan penghapusan workspace yang masih `PENDING` sejak 2026-12-06
   17:41 WIB.** Selama status itu `PENDING`, `OwnerWritable` false, `ListActiveGmailConnections`
   tidak mengembalikan koneksi, dan setiap jalur provider ditolak sebelum token dipakai. Lane ini
   tidak membatalkan permintaan tersebut; pembatalan adalah jalur privacy terpisah yang belum
   disetujui/dijalankan.
2. **Pemilik menyetujui tindakan data pada lingkungan UAT** (menjalankan recovery dan menulis hasil
   impor ke database UAT).
3. **Akses host tersedia** untuk memasang binary kandidat Sprint 5 yang memuat lane ini
   (`7a574f6`, merge `33962f9`).

Rencana uji live setelah gate terpenuhi:

1. Pasang binary kandidat `7a574f6` (memuat merge lane `33962f9`), lalu mulai satu pemulihan dari
   jendela di atas. Bila `seen=0` padahal kandidat ada, hentikan dan laporkan BLOCKED, bukan PASS.
2. Isi tabel angka berikut hanya dari agregat; tanpa isi pesan, ID, nominal, atau identitas.

| Angka live | Nilai |
| --- | --- |
| Kandidat (Mandiri / Jago, batas bawah) | 10 / 4 — **belum dijalankan** |
| Baris diimpor | **belum dijalankan** |
| Duplikat | **belum dijalankan** |
| Skip `message_missing` | **belum dijalankan** |
| Skip `outside_retention` | **belum dijalankan** |
| Skip `template_unknown` / alasan parser lain | **belum dijalankan** |

3. Jalankan pemindaian kedua dan buktikan tidak ada pertumbuhan baris baru serta kursor stabil.
   Ekuivalen terisolasi: `TestSecondRecoveryScanImportsNothingAndDoesNotDuplicate` (impor kedua 0,
   duplikat 2, delta bersih berikutnya 0/0). Angka live-nya **belum dijalankan**.
4. Bila replay gagal, pastikan koneksi tidak berstatus `idle`, `last_error_code=history_expired`
   terlihat, dan `last_success_at` tidak maju.
5. Laporkan angka agregat saja.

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
- Bila mailbox diganti, `last_success_at` lama tetap tersimpan di baris koneksi. Karena job DELTA
  lama dihapus saat ganti mailbox, anchor recovery kini memakai `connected_at` mailbox baru; stempel
  lama tidak dapat lagi mempersempit pemindaian. Membersihkan kolom itu saat ganti mailbox adalah
  perbaikan store terpisah, bukan bagian lane ini.
- Tidak ada perubahan skema, migrasi, kontrak HTTP, atau konfigurasi. `036` dan berkas privacy tidak
  disentuh; lane ini tidak memakai `037`.
- Format query `after:<epoch>` belum divalidasi ke Gmail nyata. Verifikasi live harus membandingkan
  `seen` dengan jumlah kandidat dan berhenti bila nol tanpa penjelasan.
- Jalur replay untuk transaksi di luar retensi berpotensi membuat job berulang dan menahan kursor;
  perbaikan skip `outside_retention` di jalur itu adalah pekerjaan lanjutan, bukan klaim lane ini.

## Berkas yang berubah

| Berkas | Perubahan |
| --- | --- |
| `internal/gmail/google.go` | Tipifikasi 404 per pemilik request; `IsMessageGone`; `users.stop` memakai 404 generik. |
| `internal/gmail/fake.go` | `GetMessage` yang hilang menghasilkan `message_gone`, bukan `not_found` yang kedaluwarsa. |
| `internal/gmail/parse.go` | Alasan skip `message_missing`. |
| `internal/gmail/worker.go` | Skip per pesan, sinyal penyelesaian unit, anchor recovery berbasis DELTA bersih/`connected_at`, replay yang tidak menyamar sebagai sukses, restart token lama, fallback retensi untuk anchor kosong. |
| `internal/gmail/service.go` | `last_success_at` hanya dari unit yang selesai; penutupan `no_eligible_source` tidak menstempel `last_sync_at`/`last_success_at`; klasifikasi `message_missing`. |
| `internal/store/gmail.go` | `LastCompletedGmailDeltaAt` sebagai anchor cakupan yang durable. |
| `internal/gmail/sync_test.go` | Fixture resume dibuat konsisten (`connected_at` = `last_success_at` = 72 jam lalu) sesuai anchor baru. |
| `internal/gmail/recovery_gap_test.go` | Lima belas tes regresi untuk seluruh skenario di atas. |

## Verifikasi live 9 Desember 2026

Akses: SSH `pam@<host>` dengan kunci deploy, `sudo` read-only untuk membaca environment service.
Tidak ada tulisan ke database. `pam-privacy schema --require 36` mengembalikan `schemaVersion=36`
dan `migration036Applied=true`.

| Item | Hasil terukur |
| --- | --- |
| Koneksi primer | `state=ACTIVE`, `sync_state=idle`, cursor dan refresh token ada, `last_success_at=2026-12-09T13:43:55Z` (20.43.55 WIB), tanpa `last_error_code` |
| Koneksi kedua | `state=ACTIVE`, `sync_state=error` (`needs_reauth`), `last_success_at=2026-12-03T12:47:53Z`; sisa akun uji, bukan kegagalan akun utama |
| Job recovery panjang | `DELTA`, periode 2–4 Des, `attempts=2579`, `pages_done=6`, `seen=261`, `imported=17`, `duplicate=0`, `skipped=244`, selesai `08:49:33Z` (15.49.33 WIB) |
| Backfill 13 bulan | 13 job `COMPLETE` (Des 2025–Des 2026), `seen=69`, `imported=43`, `duplicate=0`, `skipped=26`, `08:50:53Z–09:02:55Z` (15.50–16.02 WIB) |
| Transaksi 4 Des | 7 baris: Jago 2, Mandiri 5 |
| Transaksi 5–9 Des | 19 baris: 5 Des 3, 6 Des 3, 7 Des 2, 8 Des 6, 9 Des 5 — 16 adalah snapshot 15.57 WIB; tiga email bank alami berikutnya menambah 3 baris |
| Total setelah 4 Des | 26 baris (7 + 19), seluruhnya `EMAIL`; tidak ada baris `MANUAL` baru |
| Duplikat fingerprint | 0 grup; empat kelompok arah+nominal sama (lima pasangan berurutan, termasuk pasangan 6–7 Des berjarak 17,3 jam) seluruhnya memiliki fingerprint dan `source_ref_hash` berbeda, sehingga bukan replay |
| Job terbuka | 0 |
| Cursor | `history_cursor` ada; tick DELTA tiap ~15 menit `COMPLETE` dengan `seen=0/1`, tanpa error |
| Skip | Snapshot 9 Des 19.00 WIB: `unverified_sender=188`, `message_missing=42`, `unsupported_method=22`, `unsupported_template=13`, `status_unproven=8`, `bank_not_selected=1`; angka `unverified_sender` bergerak karena email baru masuk ke jendela audit |

Kandidat per bank per hari (audit pengirim/subjek, bukan angka impor): Mandiri 6/3/3/4/10+`has_more`/2
dan Jago 3/0/1/0/3/1 untuk 4–9 Des. Angka baseline 13 Mandiri + 1 Jago tidak tereproduksi karena
filter subjek dan batas halaman berbeda; angka itu tidak boleh dipakai sebagai jumlah impor.
Delapan kandidat Jago menghasilkan tiga transaksi, dan kandidat Mandiri yang lebih banyak
menghasilkan 20 transaksi karena satu email dapat memuat lebih dari satu pergerakan.

Kesimpulan recovery: jendela 13 bulan selesai, kursor maju setelah pemrosesan, tidak ada job
terbuka, tidak ada duplikat, dan alasan skip tercatat. Format `after:<epoch>` terbukti bekerja pada
mailbox ini (`seen=261`, `imported>0`), sehingga risiko “nol karena format query” tidak lagi terbuka
untuk mailbox ini.

### DELTA dan FCM live

| Item | Hasil |
| --- | --- |
| Event notifikasi | 26 transaksi pasca-4 Des memiliki tepat satu keanggotaan event; total 13 event `origin=DELTA`, `state=SENT` (4 pada 4 Des, 6 pada 9 Des `08:46:15Z–08:49:33Z` dari backlog recovery, 3 event alami `12:25:57Z`/`12:40:59Z`/`13:43:55Z`), `tx_count` 1–4 |
| Delivery | 13 delivery `SENT` (masing-masing event tepat satu `SENT`) dan 9 delivery `CANCELLED` untuk device yang sudah dicabut; seluruh `SENT` `attempts=1` |
| Preferensi/device | preferensi owner `enabled=1`; 2 device aktif, 1 device revoked |
| Perangkat Xiaomi | watermark **perencana notifikasi lokal** memuat 37 entri union pada snapshot 19.01 WIB; izin dan channel aktif |

Batas yang harus dibaca hati-hati: enam event `08:46:15Z–08:49:33Z` berasal dari backlog yang
diproses job DELTA panjang saat recovery, bukan dari email bank baru setelah recovery. Job itu
berjenis `DELTA`, bukan replay recovery `notify=false`, sehingga kontrak “recovery senyap” tidak
berubah. Setelah recovery, tiga email bank asli masuk secara alami dan diimpor 19.25/19.40/20.43
WIB; masing-masing menghasilkan satu transaksi, satu event `SENT`, dan satu delivery `SENT`
(`12:25:57Z`/`12:40:59Z`/`13:43:55Z`). Log perangkat menunjukkan `PamFirebaseMessagingService`
berjalan 20.44.23 WIB dan `NotificationProvider` memperbarui usage notifikasi 20.44.26. Namun APK
final dipasang 20.46.56 sehingga notifikasi terhapus sebelum dapat di-screenshot atau di-tap.
Watermark perangkat adalah perencana notifikasi lokal yang juga maju saat sinkronisasi biasa, jadi
angka itu membuktikan transaksi sampai ke aplikasi, **bukan** bahwa push FCM ditampilkan. Karena
itu gate “satu email bank asli baru → satu transaksi → satu `SENT` → satu notifikasi tampil → tap
membuka Transaksi” adalah **PASS sampai service perangkat** dan **BLOCKED pada tampilan visual/tap**
sampai ada email baru setelah instalasi APK final yang tampilannya dapat ditangkap.
