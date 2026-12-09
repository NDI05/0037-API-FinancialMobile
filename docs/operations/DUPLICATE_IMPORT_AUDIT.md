# Audit duplikat impor 13 November 2026

Status: **diagnostik read-only**. Dokumen ini tidak mengubah data, tidak menjalankan migrasi, dan
tidak menetapkan akar masalah tanpa bukti. Gunakan salinan database atau transaksi read-only
(`PRAGMA query_only=ON`) saat menjalankan kueri.

## Pertanyaan

Satu pergerakan QRIS pada 13 November 2026 terlihat sebagai dua baris. Apakah backend membuat baris
kedua karena kegagalan dedupe, atau ada dua permintaan tulis yang memang berbeda identitasnya?

## Bukti yang terlihat

- Dua baris manual `UAT-nav-C` berada di sekitar 13 November 2026 pukul 10:03 WIB dengan nominal
  Rp3.333,33. Baris manual tidak memiliki identitas notifikasi Gmail.
- Kandidat impor Android yang diperiksa masih mengirim tanpa `sourceRef`. Artinya identitas
  notifikasi (`UIDVALIDITY:UID` atau `g:<mailbox>:<message id>`) tidak tersedia untuk baris impor
  dari perangkat.
- `POST /v1/transactions` idempoten hanya per `Idempotency-Key`. Mengulang uji dengan key baru
  memang boleh membuat baris kedua; itu perilaku kontrak, bukan dedupe yang gagal.

## Jaminan backend yang sudah diuji

Bukti sintetis ada di `internal/store/imports_dedupe_test.go`:

- `source_ref_hash` unik per owner menolak impor ulang notifikasi yang sama meskipun fingerprint
  berubah setelah perbaikan merchant.
- `fingerprint` unik per owner menolak replay yang membawa source reference berbeda tetapi
  fingerprint sama.
- Dua pesan Gmail berbeda dengan arah, nominal, dan waktu yang sama tetap menjadi dua baris;
  `crossSourceDuplicateTx` hanya menggabungkan baris legacy non-Gmail.
- Replay `ImportBatch` dengan `batch_key` dan `request_hash` yang sama mengembalikan hitungan
  tersimpan tanpa menulis baris baru.
- Kandidat tanpa `sourceRef` hanya mengandalkan fingerprint klien. Replay identik tertahan, tetapi
  reparse yang mengubah fingerprint dapat membuat baris kedua. Ini gap yang belum ditutup dan
  tidak boleh dianggap sebagai jaminan dedupe.

## Kueri diagnostik (redacted)

Ganti `:email`, `:amount_minor`, dan rentang tanggal. Jangan mengekspor ciphertext, isi pesan,
fingerprint mentah, atau Gmail message ID. Semua kueri hanya membaca.

### 1. Kelompok baris dengan identitas alami sama pada 13 November WIB

```sql
WITH target AS (
  SELECT owner_id FROM users WHERE lower(email) = lower(:email)
), day AS (
  SELECT strftime('%s', '2026-11-12 17:00:00') * 1000 AS start_ms,
         strftime('%s', '2026-11-13 17:00:00') * 1000 AS end_ms
)
SELECT t.direction,
       t.amount_minor,
       datetime(t.event_at_ms / 1000, 'unixepoch', '+7 hours') AS event_at_wib,
       t.source,
       CASE WHEN t.source_ref_hash IS NULL THEN 'missing' ELSE 'present' END AS source_ref,
       COUNT(*) AS row_count,
       GROUP_CONCAT(t.id) AS transaction_ids
FROM transactions t
JOIN target ON target.owner_id = t.owner_id
CROSS JOIN day
WHERE t.deleted_at IS NULL
  AND t.event_at_ms >= day.start_ms
  AND t.event_at_ms < day.end_ms
GROUP BY t.direction, t.amount_minor, event_at_wib, t.source
HAVING COUNT(*) > 1
ORDER BY event_at_wib;
```

Tafsir: dua baris `MANUAL` dengan nominal dan menit sama adalah dua permintaan manual, bukan bukti
dedupe impor gagal. Baris `EMAIL` dengan `source_ref = present` pada kelompok yang sama adalah
kandidat kuat untuk diselidiki lebih lanjut.

### 2. Metadata baris target tanpa membuka payload

```sql
WITH target AS (
  SELECT owner_id FROM users WHERE lower(email) = lower(:email)
)
SELECT t.id,
       t.source,
       t.bank_id,
       t.method_code,
       t.amount_minor,
       datetime(t.event_at_ms / 1000, 'unixepoch', '+7 hours') AS event_at_wib,
       t.month_id,
       substr(t.fingerprint, 1, 8) || '…' AS fingerprint_prefix,
       CASE WHEN t.source_ref_hash IS NULL
            THEN 'missing'
            ELSE substr(t.source_ref_hash, 1, 12) || '…'
       END AS source_ref_hash_prefix,
       t.parser_version,
       t.category_origin,
       t.revision,
       t.created_at,
       t.updated_at
FROM transactions t
JOIN target ON target.owner_id = t.owner_id
WHERE t.deleted_at IS NULL
  AND t.amount_minor = :amount_minor
  AND t.event_at_ms >= strftime('%s', '2026-11-12 17:00:00') * 1000
  AND t.event_at_ms <  strftime('%s', '2026-11-13 17:00:00') * 1000
ORDER BY t.event_at_ms, t.created_at;
```

Tafsir: `source = MANUAL` menutup kemungkinan duplikat impor. `source = EMAIL` dengan
`source_ref_hash_prefix = missing` menunjukkan baris yang hanya dilindungi fingerprint klien.

### 3. Jejak batch impor bulan tersebut

```sql
WITH target AS (
  SELECT owner_id FROM users WHERE lower(email) = lower(:email)
)
SELECT b.job_id,
       b.batch_key,
       substr(b.request_hash, 1, 12) || '…' AS request_hash_prefix,
       b.counts_json,
       b.created_at
FROM import_batches b
JOIN target ON target.owner_id = b.owner_id
JOIN import_jobs j ON j.owner_id = b.owner_id AND j.id = b.job_id
WHERE j.month_id = '2026-11'
ORDER BY b.created_at DESC
LIMIT 50;
```

Tafsir: `counts_json` menunjukkan apakah batch melaporkan `imported=1` atau `duplicates=1`. Replay
dengan `batch_key` sama harus mengembalikan hitungan yang sama dan tidak menambah baris.

### 4. Status job impor dan hitungannya

```sql
WITH target AS (
  SELECT owner_id FROM users WHERE lower(email) = lower(:email)
)
SELECT j.id,
       j.state,
       j.template_version,
       j.pages_processed,
       j.matched_count,
       j.imported_count,
       j.duplicate_count,
       j.skipped_count,
       j.unresolved_count,
       j.started_at,
       j.finished_at,
       COALESCE(j.error_code, '') AS error_code
FROM import_jobs j
JOIN target ON target.owner_id = j.owner_id
WHERE j.month_id = '2026-11'
ORDER BY j.started_at DESC;
```

### 5. Cakupan identitas tanpa menampilkan message ID

```sql
WITH target AS (
  SELECT owner_id FROM users WHERE lower(email) = lower(:email)
)
SELECT COUNT(*) AS total_email_rows,
       SUM(CASE WHEN source_ref_hash IS NULL THEN 1 ELSE 0 END) AS missing_source_ref,
       COUNT(DISTINCT source_ref_hash) AS distinct_source_refs
FROM transactions t
JOIN target ON target.owner_id = t.owner_id
WHERE t.deleted_at IS NULL
  AND t.source = 'EMAIL'
  AND t.event_at_ms >= strftime('%s', '2026-11-12 17:00:00') * 1000
  AND t.event_at_ms <  strftime('%s', '2026-11-13 17:00:00') * 1000;
```

Tafsir: `missing_source_ref > 0` berarti baris tersebut tidak dapat dibuktikan identitas
notifikasinya dari server. Itu kondisi yang harus ditutup oleh klien, bukan diakali dengan
menghapus baris.

## Kesimpulan

- Akar masalah **belum terbukti** dari bukti yang terlihat. Tidak ada perubahan perilaku backend
  untuk kasus ini.
- Bukti yang ada konsisten dengan dua permintaan manual atau impor perangkat tanpa `sourceRef`,
  bukan dengan kegagalan unique index.
- Diagnostik di atas harus dijalankan pada salinan database sebelum menyatakan salah satu baris
  sebagai duplikat yang boleh dihapus.

## Keputusan yang menunggu Lead

1. Wajibkan Android mengirim `sourceRef` untuk setiap kandidat impor, atau pertahankan fingerprint
   yang stabil lintas reparse.
2. Putuskan apakah `EMAIL` tanpa `sourceRef` harus ditolak (breaking untuk klien lama) atau tetap
   diterima dengan peringatan. Perubahan ini menyentuh kontrak impor, jadi jangan diterapkan tanpa
   keputusan Lead.

## Hasil audit live 9 Desember 2026

Audit read-only pada database host UAT (schema 36) untuk 13 November 2026 WIB:

| Pemeriksaan | Hasil |
| --- | --- |
| Baris `MANUAL` pada 13 Nov | 0 baris; pasangan manual yang disebut di atas tidak lagi ada di database host |
| Baris `EMAIL` pada 13 Nov | 8 baris |
| Kelompok duplikat (owner, arah, nominal, menit) | 1 kelompok `EMAIL`, 2 baris |
| Fingerprint dalam kelompok | 2 fingerprint berbeda |
| `source_ref_hash` dalam kelompok | 2 nilai berbeda, tidak ada yang `NULL` |
| Waktu impor | Kedua baris dibuat pada batch yang sama; bukan replay dua waktu berbeda |
| `bank_id` | Kosong untuk kedua baris; tidak terikat bank tertentu |

Kesimpulan: pada database host saat ini tidak ada bukti duplikasi impor 13 November. Kelompok
`EMAIL` yang tersisa memiliki dua identitas sumber berbeda dan dua fingerprint berbeda, sehingga
sesuai kontrak merupakan dua pesan/transaksi terpisah. Tidak ada baris yang dikoreksi atau dihapus.
Pasangan manual historis tidak dapat diaudit karena tidak ada di database ini; jika muncul di
salinan lain, jalankan kueri diagnostik di atas pada salinan tersebut.
