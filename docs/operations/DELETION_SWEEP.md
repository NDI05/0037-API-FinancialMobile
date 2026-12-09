# Runbook sweep penghapusan workspace (R-08)

Dokumen ini menjelaskan cara menjalankan dan memantau penghapusan workspace Finance Mobile.
Matriks data dan bukti pengujian ada di
[laporan R-08](../reports/evidence/R08_DELETION_MATRIX_2026-12-06.md).

## 1. Model keamanan

- Satu request `PENDING` = satu pemilik. Sweep menghapus seluruh baris milik pemilik dalam satu
  transaksi, anak lebih dulu, lalu menandai akun `DELETED` dan request `COMPLETED`.
- Bila satu delete gagal, transaksi di-rollback. Tidak ada state setengah terhapus dan
  `COMPLETED` tidak ditulis.
- Sweep idempoten. Request yang sudah `COMPLETED` tidak diproses lagi; dua worker yang tumpang
  tindih tetap menghasilkan satu completion.
- `bank_catalog` dan `bank_import_sources` adalah konfigurasi bersama dan tidak pernah dihapus.
- Yang dipertahankan untuk audit: tombstone `users` (`status = 'DELETED'`, `display_name = NULL`),
  `deletion_requests` beserta receipt, baris `consents`, sesi `auth_sessions` yang sudah revoked,
  dan angka agregat `usage_counters`/`category_usage` dengan `scope = '*'`.
- Begitu request ditulis `202`, akses finansial langsung ditutup: bearer lama ditolak `401`,
  login kata sandi/Google dan link Google ditolak `403 deletion_pending`, refresh ditolak `401`,
  dan klaim job kategori/Gmail berhenti. Sweep tidak perlu berjalan lebih dulu untuk efek ini.
- Sweep **tidak** menghapus data dari backup, snapshot, replica, atau arsip penyedia database.
  Lihat bagian 8.

## 2. Konfigurasi

| Variabel | Default | Arti |
| --- | --- | --- |
| `DELETION_SWEEP_ENABLED` | `false` | Menyalakan worker in-process di `pam-api`. |
| `DELETION_SWEEP_INTERVAL_MINUTES` | `60` | Interval worker, 1..1440 menit. |
| `INTERNAL_SWEEP_TOKEN` | kosong | Bila diisi, mengaktifkan `POST /v1/internal/sweep` dengan header `x-internal-token`. Kosong berarti route tidak ada (`404`). |

Pilih **satu** jalur utama:

1. **In-process worker** — set `DELETION_SWEEP_ENABLED=true`. Saat start worker hanya menulis log
   agregat (`"mode":"preflight"`) dan **tidak menghapus apa pun**; sweep pertama baru berjalan
   setelah satu interval penuh, lalu setiap interval, dan berhenti sebelum HTTP server drain.
   Tidak perlu cron. Jendela satu interval ini adalah kesempatan memeriksa dampak aktivasi;
   hentikan API bila angka agregat tidak sesuai harapan.
2. **Cron/systemd eksternal** — biarkan `DELETION_SWEEP_ENABLED=false`, build binary `pam-sweep`, dan
   jadwalkan `pam-sweep --once`. Ini berguna bila proses API tidak boleh memegang pekerjaan hapus atau
   bila operator ingin jadwal di luar siklus deploy API.

Menjalankan keduanya tidak merusak data, tetapi tidak disarankan karena dua transaksi besar dapat
saling menunggu di SQLite/libSQL.

## 3. Perintah manual

Binary dibangun dari repo:

```bash
./scripts/go.sh build -o bin/pam-sweep ./cmd/sweep
sudo install -m 0755 bin/pam-sweep /opt/pam-api/pam-sweep
```

Di host UAT, `pam-sweep` **tidak dipasang terpisah**. Workflow deploy memasang
`pam-api` dan `pam-sweep` sebagai satu pasangan dari commit yang sama, dengan
checksum dan rollback bersama; lihat
[`FREE_HOST_DEPLOYMENT.md`](FREE_HOST_DEPLOYMENT.md) §4. Perintah `install`
di atas hanya untuk host lokal/uji yang tidak memakai workflow tersebut, dan
binary-nya harus berasal dari commit yang sama dengan API yang berjalan.

`pam-privacy` juga berasal dari commit yang sama, tetapi bukan service: workflow
men-staging-nya setelah pasangan committed ke
`/opt/pam-api/releases/<release-id>/operator/pam-privacy` (plus sidecar
`.sha256`) tanpa grant sudo baru. Jangan menyalinnya ke
`/opt/pam-api/pam-privacy` atau menambah unit systemd untuknya.

Perintah selalu memakai environment database yang sama dengan API (`DATABASE_URL`,
`DATABASE_AUTH_TOKEN`, `DATA_ENCRYPTION_KEY`, `DATA_KEY_VERSION`). Muat file environment yang
dipakai service, lalu:

```bash
# Hanya membaca antrean; tidak menghapus apa pun.
bin/pam-sweep --dry-run

# Menyelesaikan semua request PENDING.
bin/pam-sweep --once
```

Tepat satu dari `--once` atau `--dry-run` wajib. Tanpa flag, kedua flag sekaligus, atau argumen
tambahan akan ditolak dan proses keluar non-zero.

Contoh output (agregat, tanpa data pribadi):

```json
{"mode":"dry-run","pendingRequests":3,"pendingOwners":3,"oldestRequestedAt":"2026-12-05T02:11:00Z","remainingRequests":3,"remainingOwners":3}
{"mode":"once","pendingRequests":3,"pendingOwners":3,"oldestRequestedAt":"2026-12-05T02:11:00Z","completed":3,"remainingRequests":0,"remainingOwners":0}
```

`cmd/sweep` membuka database yang **sudah dimigrasikan** melalui `store.OpenExisting`; perintah ini
tidak menjalankan migrasi, sehingga cron tidak bisa berlomba dengan proses migrasi API atau
mengubah skema di luar deploy. Jalankan API/migrasi lebih dulu, lalu jalankan perintah ini hanya
dari host yang berwenang dan dengan kredensial produksi yang benar.

## 4. Jadwal systemd

Build dan pasang binary di samping `pam-api`, lalu buat unit berikut. Sesuaikan `User`,
`WorkingDirectory`, dan `EnvironmentFile` dengan host.

`/etc/systemd/system/pam-deletion-sweep.service`:

```ini
[Unit]
Description=Finance Mobile workspace deletion sweep
After=network-online.target

[Service]
Type=oneshot
User=pam
WorkingDirectory=/opt/pam-api
EnvironmentFile=/etc/pam/pam-api.env
ExecStart=/opt/pam-api/pam-sweep --once
TimeoutStartSec=15min
```

`/etc/systemd/system/pam-deletion-sweep.timer`:

```ini
[Unit]
Description=Run Finance Mobile workspace deletion sweep every hour

[Timer]
OnBootSec=5min
OnUnitActiveSec=60min
AccuracySec=1min
Persistent=true

[Install]
WantedBy=timers.target
```

Aktifkan:

```bash
sudo systemctl daemon-reload
sudo systemctl enable --now pam-deletion-sweep.timer
systemctl list-timers pam-deletion-sweep.timer
```

`Persistent=true` menjalankan jadwal yang terlewat setelah host mati. Cek hasil manual:

```bash
systemctl status pam-deletion-sweep.service
journalctl -u pam-deletion-sweep.service -n 50 --no-pager
```

## 5. Jadwal cron

Alternatif jika host memakai cron. Pastikan environment diekspor ke proses:

```cron
17 * * * * cd /opt/pam-api && set -a && . /etc/pam/pam-api.env && set +a && ./pam-sweep --once >> /var/log/pam-deletion-sweep.log 2>&1
```

Batasi permission log (`0600`, milik operator) karena isinya hanya agregat, tetapi tetap merupakan
data operasional. Rotasi log mengikuti kebijakan host.

## 6. Monitoring dan alert

Log worker in-process memakai event `deletion_sweep`; kegagalan memakai
`deletion_sweep_failed` dengan `stage`, `completed`, dan `error`. Field yang aman dipakai:

- `pendingRequests`, `pendingOwners`
- `oldestRequestedAt`
- `completed`
- `ms`

Alarm yang disarankan:

1. **SLA** — `oldestRequestedAt` lebih tua dari 7 hari saat masih ada `PENDING`.
2. **Gagal berulang** — `deletion_sweep_failed` muncul dua tick berturut-turut.
3. **Antrean tidak turun** — `pendingRequests` tidak berubah setelah minimal dua interval.
4. **Sweep mati** — tidak ada log `deletion_sweep` sama sekali selama lebih dari dua interval
   (worker in-process) atau timer `inactive`/`failed` (cron/systemd).

Query pemeriksaan manual (agregat, aman dari isi finansial):

```sql
SELECT COUNT(*) AS pending_requests,
       COUNT(DISTINCT owner_id) AS pending_owners,
       MIN(requested_at) AS oldest_request
FROM deletion_requests
WHERE state = 'PENDING';

SELECT state, COUNT(*) FROM deletion_requests GROUP BY state;
```

Jangan menyalin owner id, email, receipt token, atau isi transaksi ke tiket/chat. Bila perlu
investigasi, gunakan akses database terbatas dan catat hanya aggregate.

## 7. Retry, kegagalan, dan pemulihan

- Sweep berikutnya otomatis mencoba lagi request yang masih `PENDING`. Tidak perlu reset manual.
- Bila satu owner gagal, owner itu di-rollback dan tetap `PENDING`; owner lain tetap diproses pada
  putaran yang sama. Error agregat muncul di log/exit code, dan request yang gagal dicoba lagi
  pada sweep berikutnya.
- Bila error berulang pada owner yang sama, hentikan worker/timer, periksa constraint atau
  trigger yang gagal, lalu jalankan `sweep --dry-run`. Jangan menghapus baris manual satu per satu
  tanpa persetujuan; itu memutus jaminan atomik dan audit.
- Setelah masalah diperbaiki, jalankan `pam-sweep --once` dan pastikan `remainingRequests = 0`.
- Bila proses mati di tengah sweep, transaksi database akan rollback. Tidak ada state setengah
  selesai; request tetap `PENDING`.
- Untuk menonaktifkan sementara: set `DELETION_SWEEP_ENABLED=false` dan restart API, atau
  `systemctl disable --now pam-deletion-sweep.timer`. Ini tidak mengembalikan data yang sudah
  dihapus.

## 8. Backup, snapshot, dan restore

Sweep hanya mengubah database utama. Backup, snapshot penyedia, replica, dan arsip log tidak
ditulis ulang oleh sweep. **Durasi retensi backup belum ditetapkan pemilik**, jadi jangan
menyatakan bahwa data sudah hilang dari backup sampai kebijakan resmi disetujui dan diverifikasi.

Pernyataan yang benar untuk saat ini:

> Data dihapus dari database utama. Salinan di backup/snapshot/replica mengikuti kebijakan retensi
> infrastruktur yang berlaku dan dapat bertahan sampai jendela retensi tersebut berakhir.

Bila snapshot dipulihkan, data lama dapat muncul kembali. Sebelum melayani trafik:

1. Identifikasi request `COMPLETED` yang datanya ada di snapshot.
2. Kembalikan request tersebut ke `PENDING` (contoh di bawah), lalu jalankan `pam-sweep --once`.
3. Verifikasi `remainingRequests = 0` dan jalankan smoke test login/receipt.

Contoh hanya untuk operator yang sudah memverifikasi snapshot:

```sql
UPDATE deletion_requests
SET state = 'PENDING', completed_at = NULL, aggregates_deleted = 0
WHERE state = 'COMPLETED'
  AND requested_at <= '2026-12-06T00:00:00Z';
```

Jangan menjalankan contoh ini tanpa memastikan timestamp snapshot. Sweep tetap idempoten, tetapi
request yang salah direset hanya menghasilkan pekerjaan no-op atau penghapusan ulang yang sah.

## 9. Endpoint manual

Bila `INTERNAL_SWEEP_TOKEN` diisi, endpoint berikut tersedia:

```bash
curl -sS -X POST https://api.example/v1/internal/sweep \
  -H "x-internal-token: $INTERNAL_SWEEP_TOKEN"
```

Respons `{"completed":N}`. Tanpa token terkonfigurasi endpoint menjawab `404`; token salah
menjawab `401`. Endpoint ini memakai fungsi store yang sama dengan worker dan `cmd/sweep`. Jangan
membagikan token di dokumen, tiket, atau log; simpan di secret manager dan rotasi bila bocor.

## 10. Checklist setelah deploy

- [ ] `DELETION_SWEEP_ENABLED=false` kecuali memang ingin worker in-process.
- [ ] Sebelum deploy, `systemctl is-active pam-deletion-sweep.timer` dan
      `systemctl is-active pam-deletion-sweep.service` menjawab `inactive` (bukan
      `active`/`activating`). `release-pair.sh` menolak deploy bila salah satunya aktif.
- [ ] Sebelum menyalakan sweep, jalankan `sweep --dry-run` dan catat `pendingRequests`,
      `pendingOwners`, serta `oldestRequestedAt`. Bila `pendingRequests > 0`, laporkan dampaknya
      kepada pemilik dan tunggu otorisasi tertulis sebelum mengaktifkan worker/timer.
- [ ] Setelah deploy yang membawa migrasi `036`, jalankan
      `pam-privacy schema --require 36` dan pastikan `migration036Applied` serta
      `readyForCancel` bernilai `true`. Perintah ini read-only dan hanya mencetak agregat.
- [ ] Setelah aktivasi, log `deletion_sweep` dengan `"mode":"preflight"` muncul pada tick pertama
      dan belum ada data yang terhapus; verifikasi angka agregat sebelum interval berikutnya.
- [ ] Bila memakai cron/systemd, binary `pam-sweep` ikut ter-deploy (`/opt/pam-api/pam-sweep`) dan dapat dieksekusi.
- [ ] `sweep --dry-run` berhasil membaca database dan menampilkan JSON agregat.
- [ ] Log `deletion_sweep` muncul setelah tick pertama (worker) atau setelah timer berjalan.
- [ ] Alarm SLA dan kegagalan berulang aktif di monitoring.
- [ ] Tim operasi mengetahui bahwa backup belum tentu ikut terhapus dan durasinya masih pending.

### 10.1 Deploy yang menerapkan migrasi 036

Migrasi `036` dijalankan oleh `store.Open` saat `pam-api` start, sebelum HTTP server
mendengarkan. Deploy pasangan karena itu harus mematuhi urutan berikut:

1. Sweep OFF: timer/service `inactive` dan `DELETION_SWEEP_ENABLED=false`. Jangan menjalankan
   `pam-sweep --once`, endpoint sweep, atau mengaktifkan timer selama deploy.
2. Deploy pasangan `pam-api` + `pam-sweep` dari commit yang sama. `036` membangun ulang
   `deletion_requests` secara atomik di dalam satu transaksi; bila migrasi gagal, API tidak siap
   dan proses startup gagal, bukan melanjutkan dengan schema setengah jadi.
3. Verifikasi `readyz`, checksum pasangan, dan `pam-privacy schema --require 36` (otomatis oleh
   workflow bila env host terbaca, atau manual oleh operator).
4. `pam-privacy` dari direktori rilis committed boleh dipakai untuk `audit`/`cancel` setelah
   schema 36 terverifikasi. Binary ini memakai `store.OpenExisting`; ia tidak pernah memigrasikan
   database dan tidak menyalakan sweep.

**Rollback pasca-`036` tidak mengembalikan schema 35.** Migrasi bersifat forward-only dan tidak
ada migrasi down. Rollback binary API hanya aman bila API lama kompatibel dengan tabel yang lebih
lebar; API lama tidak mengenal state `CANCELLED`. Rollback penuh memerlukan restore backup
database pra-deploy (dengan kehilangan tulisan setelah snapshot) atau forward-fix. Persetujuan
deploy harus menyebut backup pra-deploy yang terverifikasi atau waiver tertulis untuk rollback
forward-fix saja.

## 11. Sisa risiko yang diketahui

Hal-hal berikut **tidak** ditutup oleh sweep dan harus disebut apa adanya bila pemilik bertanya:

- **`admin_invitations.email`.** Tabel ini tidak memiliki `owner_id`; undangan yang dibuat pemilik
  atau yang menyebut email pemilik tetap tersimpan sampai dihapus manual. Belum ada kebijakan
  pembersihan untuk tabel ini.
- **`admin_audit`.** `actor_owner_id`/`target_owner_id` dipertahankan sebagai audit dan
  `metadata_json` tidak boleh memuat PII; isi metadata belum diaudit menyeluruh.
- **`login_attempts.attempt_key`.** Nilainya SHA-256 dari email ternormalisasi + kelas alamat, jadi
  pseudonim deterministik, bukan email mentah. Baris ini dibersihkan oleh jendela throttle normal,
  bukan oleh sweep.
- **Grant OAuth dan watch Gmail di sisi Google.** `gmail_connections` dihapus, tetapi grant dan watch
  yang sudah terdaftar di Google tetap aktif sampai kedaluwarsa atau dicabut. Sweep tidak memanggil
  Google karena token sudah dihapus lebih dulu; pencabutan watch perlu job terpisah bila pemilik
  mensyaratkannya.
- **Concurrency libSQL remote belum diuji.** Tes dua worker memakai SQLite lokal. Sebelum
  mengaktifkan lebih dari satu worker di host, uji tumpang tindih di UAT.
- **`--once` memproses semua request `PENDING` sekaligus.** Tidak ada filter per owner, sehingga satu
  eksekusi dapat menghapus beberapa akun lama. Karena itu preflight agregat dan otorisasi tertulis
  wajib sebelum aktivasi pertama.

## 12. Pembatalan request (owner berubah pikiran)

Sejak migrasi `036`, request dapat berakhir `CANCELLED` bila pemilik memutuskan mempertahankan
akun. Ini **bukan** sweep: tidak ada baris finansial, kategori, koneksi/token Gmail, atau owner
lain yang disentuh. Hanya satu baris `deletion_requests` (`PENDING → CANCELLED`) dan satu baris
`admin_audit` yang berubah, dalam satu transaksi.

Operasi memakai command terpisah, bukan `pam-sweep`, dan default-nya dry-run. Di UAT, gunakan
binary dari rilis committed (`/opt/pam-api/releases/<release-id>/operator/pam-privacy`), bukan
salinan di `/opt/pam-api/pam-privacy`:

```bash
PRIVACY=/opt/pam-api/releases/<release-id>/operator/pam-privacy
"$PRIVACY" schema --require 36
"$PRIVACY" audit --owner "$OWNER_ID" --request "$REQUEST_ID"
"$PRIVACY" cancel --owner "$OWNER_ID" --request "$REQUEST_ID" \
  --actor "$ACTOR_OWNER_ID" --reason owner-requested --dry-run
# --apply hanya setelah otorisasi pemilik
```

`pam-privacy schema` hanya membaca `schema_migrations`, keberadaan tabel/kolom cancellation, dan
mencetak JSON agregat tanpa owner id/PII. Ia tidak menulis dan tidak memigrasikan database.
Command memakai `store.OpenExisting` (tidak memigrasikan database). Request `CANCELLED` terminal:
bila pemilik ingin menghapus lagi, ajukan request baru dari aplikasi; jangan mengubah state lewat
SQL. Sesi lama tetap revoked, jadi pemilik perlu login ulang. Guard Gmail kembali terbuka karena
tidak ada `PENDING`, tetapi riwayat Gmail yang `history_expired` tetap perlu pemulihan terpisah.
Prosedur, dampak, dan bukti ada di
[`PRIVACY_CANCEL_2026-12-08.md`](../reports/evidence/PRIVACY_CANCEL_2026-12-08.md).
