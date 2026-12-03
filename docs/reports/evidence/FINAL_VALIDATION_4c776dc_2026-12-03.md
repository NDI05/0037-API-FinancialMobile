# Validasi final Finance Mobile v0.3 — kandidat `4c776dc`

**Tanggal:** 3 Desember 2026 WIB
**Branch:** `feat/finance-mobile-v03`
**SHA kandidat fungsional:** `4c776dcf9438451ca85c9c0843bf32d58a324ec8`
**Server kandidat:** `http://127.0.0.1:18097` (salinan SQLite konsisten; bukan database aktif)
**Server sumber:** `http://127.0.0.1:18090` (tetap berjalan; tidak dihentikan)
**Status:** PASS untuk gate lokal, Gmail real, replay, migrasi, OpenAPI, dan build. FCM live,
Jago live, dan DELTA email baru belum tersedia. Merge/deploy **belum dijalankan**.

Dokumen ini hanya memuat agregat. Tidak ada token, alamat email, ID pesan Gmail, nomor rekening,
nama merchant, isi email, atau data pribadi yang dicetak. Rahasia tetap berada di profil privat
`~/.config/pam/gmail-uat.env`; salinan database uji berada di direktori temp privat.

## 1. Ringkasan hasil

| Gate | Hasil | Bukti ringkas |
| --- | --- | --- |
| OAuth Gmail | **PASS** | `GET /v1/gmail/status` pada kandidat: `connected=true`, `needs_reauth=false`, tanpa error. Backfill/replay memakai refresh token yang sama; tidak perlu consent ulang. |
| Backfill Mandiri | **PASS** | 824 QRIS + 104 BI-FAST pada 13 bulan (Des 2025–Des 2026). |
| Backfill BRI | **PASS** | 30 QRIS + 5 TRANSFER + 8 BI-FAST pada Mar/Agu/Sep 2026. |
| Replay Desember | **PASS** | 11 dilihat → 0 impor, 6 duplikat, 5 skip; baris dan total tidak berubah. |
| Replay Maret (BRI + BI-FAST) | **PASS** | 132 dilihat → 0 impor, 113 duplikat, 19 skip; baris dan total tidak berubah. |
| BI-FAST sekali bayar | **PASS** | 112 baris, 112 fingerprint unik, 112 `source_ref_hash` unik; tidak ada email yang menghasilkan baris pokok dan biaya terpisah. |
| Jago live | **BLOCKED** | 0 baris live; kedua sumber tetap `active=0`. Parser/import/replay sintetis PASS. |
| DELTA | **PASS (siklus kosong)** | `POST /v1/gmail/sync` → `202`; job `COMPLETE` 0 dilihat / 0 impor / 0 duplikat / 0 skip. |
| FCM server | **PASS** | Rekonsiliasi, idempotensi, klaim paralel, lease, klasifikasi token, migrasi `032`→`033` PASS. |
| FCM live | **NOT RUN** | Service account Firebase dan token perangkat sah belum tersedia. |
| Build/verifikasi | **PASS** | `gofmt` bersih, `build`, `vet`, `test ./... -count=1`, migrasi, OpenAPI, Swagger PASS pada `4c776dc`. |
| Merge/deploy | **BELUM** | `main` masih `dda75ba`; host UAT masih kode lama. Menunggu otorisasi. |

## 2. Lingkungan dan integritas data

- Listener `18090` diidentifikasi sebagai `go run ./cmd/api` PID `28465` (induk `28409`), DB
  `isolated.db` skema 33, dan tetap dibiarkan berjalan selama pengujian.
- Setelah seluruh backfill selesai (job terakhir `2025-12` selesai, koneksi `idle`), dibuat salinan
  konsisten dengan `sqlite3 ... ".backup"`. Salinan memiliki skema 33, 971 transaksi, 0 pelanggaran
  foreign key, 34 katalog bank, 5 sumber aktif, dan Jago 0 aktif.
- Kandidat `4c776dc` dijalankan dari salinan pada port `18097`; port diperiksa kosong, DB dan skema
  diperiksa sebelum start. Migrasi tidak mengubah skema karena salinan sudah 33.
- Callback Google yang terdaftar tetap `http://127.0.0.1:18090/v1/gmail/connect/callback` dan
  `https://pam-70-153-86-163.sslip.io/v1/gmail/connect/callback`. Tidak ada callback baru.

## 3. OAuth dan panggilan Gmail asli

Status pada kandidat setelah replay:

```json
{"connected": true, "needs_reauth": false, "last_error_code": null, "phase": "idle", "months_done": 13, "months_total": 13}
```

- Koneksi memakai refresh token yang sudah tersimpan terenkripsi; tidak ada consent ulang.
- Replay Desember dan Maret masing-masing melakukan panggilan Gmail asli dan berhasil `COMPLETE`.
- Siklus DELTA manual juga melakukan panggilan Gmail asli dan berhasil `COMPLETE`.
- `needs_reauth` tetap `false` setelah seluruh panggilan.

## 4. Backfill final per bank, bulan, dan metode

Angka adalah jumlah baris transaksi `EMAIL` yang tidak dihapus. Tidak ada nominal per transaksi
yang dicetak.

| Bulan | Mandiri QRIS | Mandiri BI-FAST | BRI QRIS | BRI TRANSFER | BRI BI-FAST |
| --- | ---: | ---: | ---: | ---: | ---: |
| 2025-12 | 129 | 1 | 0 | 0 | 0 |
| 2026-01 | 79 | 5 | 0 | 0 | 0 |
| 2026-02 | 43 | 11 | 0 | 0 | 0 |
| 2026-03 | 68 | 20 | 19 | 1 | 5 |
| 2026-04 | 92 | 14 | 0 | 0 | 0 |
| 2026-05 | 49 | 9 | 0 | 0 | 0 |
| 2026-06 | 70 | 13 | 0 | 0 | 0 |
| 2026-07 | 50 | 7 | 0 | 0 | 0 |
| 2026-08 | 13 | 4 | 7 | 3 | 2 |
| 2026-09 | 71 | 9 | 4 | 1 | 1 |
| 2026-10 | 72 | 5 | 0 | 0 | 0 |
| 2026-11 | 82 | 6 | 0 | 0 | 0 |
| 2026-12 | 6 | 0 | 0 | 0 | 0 |
| **Total** | **824** | **104** | **30** | **5** | **8** |

Total agregat: **971 baris**, `total_minor` **36.046.305.000**. Jumlah ini adalah agregat, bukan
nominal transaksi individual.

## 5. Replay dan deduplikasi

### 5.1 Desember 2026 — target PM

Job backfill Desember dihapus dari salinan uji agar scheduler memindai ulang bulan yang sama.
Hasil job baru:

| Metrik | Nilai |
| --- | ---: |
| Dilihat | 11 |
| Diimpor | 0 |
| Duplikat | 6 |
| Skip | 5 |
| Alasan skip | `status_unproven` (5) |
| Error | — |

Jumlah baris dan total tidak berubah: 971 baris / 36.046.305.000 minor; Desember tetap 6 QRIS /
123.900.100 minor. Ini memenuhi target **0 impor baru, 6 duplikat, 5 skip**.

### 5.2 Maret 2026 — BRI dan BI-FAST

Job backfill Maret dihapus dari salinan yang sama, lalu dipindai ulang. Job baru:

| Metrik | Nilai |
| --- | ---: |
| Dilihat | 132 |
| Diimpor | 0 |
| Duplikat | 113 |
| Skip | 19 |
| Percobaan | 4 (retry `rate_limited` Gmail, akhirnya `COMPLETE`) |
| Error akhir | — |

Baris Maret tidak berubah: Mandiri QRIS 68, Mandiri BI-FAST 20, BRI QRIS 19, BRI TRANSFER 1,
BRI BI-FAST 5. Total keseluruhan tetap 971 baris / 36.046.305.000 minor.

### 5.3 Bukti BI-FAST pokok + biaya sekali

- 112 baris BI-FAST, 112 fingerprint unik, 112 `source_ref_hash` unik, 0 referensi duplikat.
- Karena satu email menghasilkan satu `source_ref_hash`, tidak ada email BI-FAST yang menghasilkan
  baris pokok dan baris biaya terpisah.
- Parser OI-25 diuji ulang pada SHA final:
  `TestGmailImportCountsTransferFeeOnceAtTotal`,
  `TestJagoTransferFeeCountedOnceAtTotal`, dan
  `TestJagoThankYouOpeningCountsStackedFeeOnceAtTotal` PASS.

## 6. BRI dan Jago

### 6.1 BRI

Data live tersedia dan masuk DB: 30 QRIS, 5 TRANSFER sesama BRI, 8 BI-FAST antarbank. Replay Maret
membuktikan ketiganya tidak bertambah saat dipindai ulang. Tidak ada email BRI pada Desember 2026;
karena itu replay Desember hanya menguji Mandiri.

### 6.2 Jago

- 0 baris Jago pada database live; `bank_import_sources` Jago tetap `active=0` untuk QRIS dan
  TRANSFER.
- Parser/import/replay sintetis PASS pada SHA final:
  - QRIS sukses masuk DB, replay tidak menggandakan.
  - TRANSFER sukses masuk DB, replay tidak menggandakan.
  - Rekening sendiri, VA, top-up, transaksi masuk, refund, gagal, tertunda, dan template generik
    ditolak tanpa baris.
  - QRIS dengan tip nonnol ditahan (`fee_total_mismatch`) karena total debit belum terbukti.
- `TestJagoRealSampleParses` SKIP karena `PAM_JAGO_SAMPLE` tidak tersedia. Sampel Jago asli masih
  dibutuhkan sebelum aktivasi.

## 7. DELTA

`POST /v1/gmail/sync` pada kandidat menjawab **HTTP 202** (`queued=true`, `coalesced=false`).
Job DELTA berikutnya `COMPLETE` dengan 0 dilihat, 0 impor, 0 duplikat, 0 skip, 1 halaman.
Tidak ada email baru yang memenuhi syarat pada jendela uji, sehingga siklus kosong dicatat.
Baris dan total tidak berubah. Uji live “satu email baru masuk tepat sekali” tetap terbuka sampai
ada notifikasi bank baru yang masuk.

## 8. FCM

Pengujian server dan migrasi pada SHA final PASS:

- Rekonsiliasi event delta yang hilang setelah kegagalan tulis/restart.
- Idempotensi batch tumpang tindih; tidak ada event kedua.
- Klaim delivery eksklusif dengan lease; 8 worker paralel menghasilkan satu pemenang.
- Lease kedaluwarsa dapat diklaim ulang.
- Klasifikasi token FCM permanen vs sementara.
- Migrasi fresh 33 dan upgrade `032`→`033`; data lama tidak menghasilkan event retroaktif, FK bersih,
  boot kedua no-op.

FCM live **NOT RUN**: service account Firebase, `FCM_ENABLED=true`, dan token perangkat Android yang
sah belum tersedia. Dua bukti yang diminta terpisah: respons penerimaan Firebase dan notifikasi yang
tampil di perangkat.

## 9. Verifikasi build dan kontrak

| Perintah/pemeriksaan | Hasil |
| --- | --- |
| `gofmt -l .` | bersih |
| `go build ./...` | PASS |
| `go vet ./...` | PASS |
| `go test ./... -count=1` | PASS — 13 paket tes + 3 paket tanpa tes |
| Migrasi fresh | PASS — 33 migrasi, katalog 34, 5 sumber aktif, Jago 0 aktif |
| Upgrade `032`→`033` | PASS — data lama utuh, 0 event retroaktif, FK bersih |
| `TestOpenAPISpecIsWellFormed` | PASS |
| `TestOpenAPICoversActualRoutes` | PASS |
| `TestOpenAPIDocumentAndSwaggerUIAreServed` | PASS |
| Smoke `APP_ENV=production` pada port `18098` | `/healthz`, `/readyz`, `/openapi.json`, `/docs`, Google nonce = 200; rute password = 404; 33 migrasi; FK bersih |
| OpenAPI yang disajikan vs repo | SHA-256 identik (`8c47632b…`) |

## 10. Status merge dan deploy

- `main` masih `dda75ba`; branch fitur `feat/finance-mobile-v03` berada pada `4c776dc` sebelum
  commit bukti ini.
- Host UAT `https://pam-70-153-86-163.sslip.io` masih menjalankan kode lama: `/healthz` dan
  `/readyz` 200, tetapi `/openapi.json` dan `/docs` 404, serta `POST /v1/sessions` 400.
- `.github/workflows/deploy-host.yml` berjalan otomatis pada push `main` yang mengubah kode:
  `go vet`, `go test ./...`, build Linux, upload binary, restart `pam-api`, cek `/readyz`, dan
  rollback ke binary sebelumnya bila gagal. Merge akan menjalankan migrasi `033` pada DB host.
- Merge dan deploy **belum dijalankan**; menunggu otorisasi pemilik setelah dampak di atas
  diperiksa.

## 11. Batas yang masih terbuka

1. Jago QRIS/TRANSFER live: tidak ada sampel asli; kedua sumber tetap ditahan.
2. Jago QRIS tip nonnol: total debit belum dapat direkonsiliasi; tetap ditahan.
3. DELTA email baru: belum ada email baru yang memenuhi syarat; siklus kosong sudah dicatat.
4. FCM live: service account Firebase dan token perangkat belum tersedia.
5. Merge/deploy: menunggu otorisasi; host UAT belum diperbarui.
