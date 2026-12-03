# Pemulihan Event dan Antrean FCM — 2026-12-03

**Status:** PASS untuk pengujian server dan migrasi; pengiriman FCM live **NOT RUN**.
**Lingkungan:** worktree `fm-se-backend`, branch `se/fm-backend-fcm`, commit `94a078b` dan
`4e388cd`, digabung ke `feat/finance-mobile-v03`. Database uji SQLite sementara.
**Data:** tidak ada service account, token perangkat, token FCM, atau isi transaksi yang dicatat.

## Masalah yang ditutup

Impor Gmail delta sudah commit transaksi, lalu penulisan event/antrean notifikasi gagal. Replay
berikutnya melihat transaksi sebagai duplikat, sehingga event hilang permanen. Perbaikan tidak
memakai tabel sementara: penanda kelayakan ditulis di baris transaksi yang sama dengan insert.

## Desain

| Komponen | Perilaku |
| --- | --- |
| `transactions.notification_eligible` | 0/1, default 0. Hanya DEBIT yang baru diimpor batch DELTA yang diberi 1. Backfill, recovery, replay, manual, dan CREDIT tetap 0. |
| `ReconcileNotificationBacklog` | Membaca baris ber-penanda yang belum tertaut event, mengelompokkan per owner, dan memanggil `NotifyImported`. Dijalankan di awal `gmail.Service.RunOnce` dan `push.Worker.Drain`, sehingga pulih setelah restart. |
| Idempotensi event | `event_key` dari ID transaksi tersortir; `NotifyImported` melewati ID yang sudah tertaut event; PK delivery mencegah baris ganda. |
| Klaim pengiriman | `notification_deliveries.claimed_until` (lease 5 menit) membuat tepat satu worker mengirim. Lease kedaluwarsa kembali menjadi retry at-least-once. |
| Klasifikasi FCM | `UNREGISTERED`/`INVALID_ARGUMENT`/`SENDER_ID_MISMATCH` permanen; error sementara di-retry berbatas; pembatalan permanen dipertahankan dari `e483d1f`. |

## Bukti pengujian

| Skenario | Hasil |
| --- | --- |
| Injeksi kegagalan tulis event setelah `ImportBatch` commit (trigger `BEFORE INSERT`) | PASS — marker tetap 1; rekonsiliasi memulihkan tepat satu event |
| Replay batch duplikat | PASS — tidak ada event/baris baru |
| Restart service sebelum rekonsiliasi | PASS — backlog dipulihkan pada `RunOnce`/`Drain` berikutnya |
| Rekonsiliasi dua pass | PASS — pass kedua no-op |
| Backfill/recovery/manual/CREDIT | PASS — tidak pernah menghasilkan marker/event |
| Opt-out preferensi | PASS — marker dikonsumsi tanpa event retroaktif |
| 8 worker klaim paralel | PASS — tepat satu pemenang; lease aktif menolak klaim; lease kedaluwarsa dapat diklaim ulang |
| Batch notifikasi tumpang tindih | PASS — ID yang sudah ter-link dilewati; tidak ada event kedua |
| Migrasi fresh | PASS — 33 migrasi, `notification_eligible` NOT NULL DEFAULT 0, `claimed_until` nullable, dua indeks ada |
| Upgrade `032`→`033` | PASS — transaksi/event/delivery lama utuh, 0 event retroaktif, CHECK menolak nilai 2, FK bersih, boot kedua no-op |
| Klasifikasi FCM `httptest` | PASS — token tidak terdaftar vs error sementara |
| `gofmt`, `build`, `vet`, `test ./...` | PASS |
| `go test -race ./internal/store ./internal/push` | PASS |
| FCM live (Firebase + perangkat) | **NOT RUN** — service account dan token perangkat sah belum tersedia |

## Residual

- Pengiriman bersifat **at-least-once**: jika proses mati setelah FCM menerima pesan tetapi sebelum
  `MarkNotificationDeliverySent`, lease kedaluwarsa dan pesan dapat terkirim ulang. Ini bukan
  regresi dan tidak dapat diubah menjadi exactly-once tanpa idempotency di sisi perangkat.
- Counter `imported_count` job backfill dapat under-report setelah retry checkpoint (F3, LOW,
  telemetri saja; tidak ada baris ledger ganda). Tidak memblokir rilis.
- Migrasi `033` belum diterapkan ke database nyata; merge/deploy menunggu otorisasi.

## Yang dibutuhkan untuk FCM live

1. Service account Firebase dengan izin FCM dan `FCM_ENABLED=true`.
2. `FCM_PROJECT_ID` dan kredensial service account di lingkungan uji.
3. Token perangkat Android asli yang terdaftar dan masih aktif.
4. Bukti terpisah: penerimaan oleh Firebase (provider reference/response) dan penerimaan di
   perangkat (notifikasi tampil).
