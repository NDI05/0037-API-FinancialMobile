# Gmail import evidence — Finance Mobile v0.3

**Tanggal:** 3 Desember 2026
**Branch:** `feat/fm-gmail` (basis integrasi `18a23f7`)
**Lingkup:** parser Mandiri/BRI/Jago, gerbang pengirim/metode/templat, tautan bank pemilik,
kueri pengirim terverifikasi, paritas backfill/delta, dan seam notifikasi delta.

Tidak ada secret, token, alamat email nyata, atau nilai transaksi produksi di dokumen ini. Seluruh
fixture bersifat sintetis dan memakai domain `.example`.

## Perubahan

| Area | Berkas |
| --- | --- |
| Parser | `internal/gmail/parse.go`, `bri.go`, `jago.go`, `livin.go`, `mime.go` |
| Gerbang sumber | `internal/gmail/sources.go` |
| Worker/query | `internal/gmail/worker.go`, `service.go` |
| Store | `internal/store/import_sources.go` (baru), `imports.go` |
| Fixture/test | `fixtures/gmail/finance-mobile-v03/`, `fixture_parser_test.go`, `source_gate_test.go`, `imports_bank_test.go` |

## Sumber yang diaktifkan dan ditahan

| Bank | Metode | Templat | Status | Bukti |
| --- | --- | --- | --- | --- |
| Mandiri | QRIS | `gmail-livin-v3` | AKTIF (seed data lane; regresi parser dijaga) | test parser Livin yang sudah ada |
| Mandiri | BI-FAST | `gmail-livin-v3` | AKTIF | `mandiri-bi-fast.eml`, nominal pokok Rp100.000, biaya Rp2.500, total Rp102.500 |
| BRI | QRIS | `gmail-bri-v1` | AKTIF | `bri-qris.eml`, Rp55.000 |
| BRI | TRANSFER sesama BRI | `gmail-bri-v1` | AKTIF | `bri-transfer-sesama.eml`, Rp90.000 |
| BRI | BI-FAST antarbank | `gmail-bri-v1` | AKTIF | `bri-transfer-antarbank.eml`, Rp60.000 + biaya Rp2.500 |
| Jago | QRIS | `gmail-jago-v1` | **DITAHAN** | `jago-payment.eml` tidak memuat penanda QRIS |
| Jago | TRANSFER | `gmail-jago-v1` | **DITAHAN** | `jago-transfer.eml` tidak memuat status sukses/referensi eksplisit |

Aktivasi Jago tetap menunggu bukti tambahan/OI terkait. Parser Jago hanya menghasilkan alasan
`qris_marker_missing` atau `status_unproven`; seed `bank_import_sources` Jago tetap `active = 0`.

## Perilaku yang diverifikasi

- Bank sumber ditentukan oleh domain pengirim yang cocok dengan baris `bank_import_sources` aktif
  dan bank pilihan pemilik. Bank tujuan, merchant, alias, dan teks isi tidak pernah menentukan bank
  sumber.
- Mandiri BI-FAST ke Bank Jago diimpor sebagai Mandiri. BRI BI-FAST ke BANK JAGO diimpor sebagai BRI.
- Domain pengirim palsu, sumber nonaktif, bank yang belum dipilih, templat lintas bank, VA, top-up,
  kredit/masuk, refund, reversal, gagal, transfer rekening sendiri, nominal ambigu, waktu hilang,
  QRIS tanpa penanda, status sukses tidak terbukti, referensi hilang, dan total/biaya tidak cocok
  menjadi `UNRESOLVED` dengan kode alasan stabil; tidak ada baris transaksi.
- Nominal impor adalah pokok. Biaya dan total hanya disimpan sebagai atribut audit terenkripsi; tidak
  ada transaksi biaya terpisah (OI-25 tetap terbuka).
- Kueri backfill/delta hanya memuat `from:<domain>` untuk sumber aktif milik bank yang dipilih.
  Tanpa sumber aktif, worker tidak memanggil Gmail dan tidak membuat job kosong.
- Backfill, recovery, dan delta memakai gerbang sumber yang sama. Replay/re-import menghasilkan
  duplikat, bukan baris kedua.
- Seam `ImportNotifier` hanya dipanggil setelah batch delta baru ter-commit; backfill/recovery tidak
  memanggilnya. Transport FCM dan persistensi event belum diimplementasikan di lane ini.

## Verifikasi yang dijalankan

| Perintah | Hasil |
| --- | --- |
| `./scripts/go.sh build ./...` | PASS |
| `./scripts/go.sh test ./internal/gmail ./internal/store ./internal/httpapi -count=1` | PASS |
| `./scripts/go.sh test ./... -count=1` | PASS seluruh paket |

## Batas yang belum terbukti

- Pengujian dengan akun Gmail nyata, OAuth callback produksi, dan sampel email asli belum dijalankan;
  memerlukan konfigurasi/akun uji dari pemilik.
- Pengiriman notifikasi FCM, event persisten, dan UAT perangkat berada di lane domain/QA dan belum
  dibuktikan di sini.
- Tiga fixture BRI dan satu fixture Mandiri BI-FAST adalah rekonstruksi sintetis, bukan sampel asli.
  Aktivasi produksi tetap memerlukan validasi sumber independen.
