# Tindak lanjut parser Jago — Finance Mobile v0.3

**Tanggal:** 3 Desember 2026
**Branch:** `feat/finance-mobile-v03` (audit remote `372a680`; perbaikan bentuk asli di atasnya)
**Lingkup:** klasifikasi varian templat Jago, gerbang pengirim/metode, nominal OI-25, arah debit, dan
deduplikasi tanpa referensi.

Tidak ada message ID Gmail, subjek, isi email, nama merchant, alamat email, nilai transaksi produksi,
atau header autentikasi di dokumen ini. Seluruh bukti berasal dari fixture sintetis berdomain
`.example` dan test yang memakai ID sintetis.

## Perubahan

| Area | Berkas |
| --- | --- |
| Parser Jago | `internal/gmail/jago.go` |
| Fixture | `fixtures/gmail/finance-mobile-v03/` (18 fixture sintetis; 12 di antaranya audit Jago lanjutan) |
| Test parser | `internal/gmail/fixture_parser_test.go`, `internal/gmail/jago_followup_test.go` |
| Test sampel asli (gated) | `internal/gmail/jago_real_sample_test.go` |
| Test gerbang sumber dan replay | `internal/gmail/source_gate_test.go` |

Tidak ada perubahan pada migrasi, seed aktivasi, store, atau aplikasi Android di branch ini.

## Klasifikasi varian

Parser Jago tidak lagi memilih metode dari kata kunci di seluruh isi. Setiap varian harus cocok
dengan konteks subjek dan penanda templat yang persis; kata `transfer`, `payment`, `qris`, atau
`successful` saja tidak cukup.

| Varian | Perilaku | Alasan stabil | Status aktivasi |
| --- | --- | --- | --- |
| QRIS eksplisit lama | Ditahan; penanda QRIS ada, tetapi templat tidak mencetak status sukses khusus QRIS yang tervalidasi | `status_unproven` | QRIS tetap nonaktif |
| QR gagal | Ditolak | `failed_status` | Tidak pernah diimpor |
| Pembayaran sukses dengan metode generik | Ditahan; status sukses terbukti, metode tidak. Detail merchant, lokasi, dan tip tidak dianggap QRIS | `unsupported_method` | Tetap ditahan |
| Pembayaran generik lama | Ditahan dengan alasan yang sama seperti varian pembayaran generik | `unsupported_method` | Tetap ditahan |
| Transfer keluar selesai | `PARSED`, `DEBIT`, metode `TRANSFER`; narasi penyelesaian yang persis adalah penanda sukses. Referensi tidak wajib | — | Kandidat aktivasi TRANSFER |
| Transfer generik lama | Ditahan; hanya ringkasan transaksi, tanpa narasi penyelesaian/status sukses | `status_unproven` | Tetap ditahan |
| Transfer gagal | Ditolak sebelum kata transfer positif di bagian lain diproses | `failed_status` | Tidak pernah diimpor |
| Top-up | Ditolak meskipun memakai tabel ringkasan transaksi | `top_up_not_eligible` | Tidak pernah diimpor |
| Frasa kredit/masuk (sintetis) | Ditolak sebagai kredit; tidak pernah menjadi debit | `incoming_credit_not_eligible` | Tidak pernah diimpor |

### QRIS ditahan

Audit hanya membuktikan penanda QRIS pada templat lama, bukan penanda status
sukses yang khusus QRIS. Templat pembayaran terbaru mencetak status sukses generik, tetapi tidak
membuktikan metode. Menaikkan salah satunya menjadi `PARSED` akan mengarang status atau metode.
Diperlukan sampel QRIS dengan penanda sukses khusus QRIS dan verifikasi independen sebelum aktivasi.

### Transfer keluar selesai

Varian transfer keluar dengan narasi penyelesaian yang persis adalah satu-satunya varian Jago yang
menghasilkan `PARSED` pada audit ini. Parser tetap mensyaratkan penerima, nominal, dan waktu WIB yang
lengkap; referensi tercetak tidak diperlukan. Varian transfer generik lama dan seluruh varian
pembayaran tetap ditahan, sehingga aktivasi baris TRANSFER tidak membuka templat lain.

## Nominal dan waktu

- Parser memakai semantik OI-25 yang sama: pokok, biaya, dan total dicetak divalidasi dengan
  `auditAmounts`; impor memakai `ImportAmountMinor()` (total) tepat sekali. Biaya tidak pernah
  menjadi transaksi kedua.
- Test sintetis mencakup total pokok+biaya, biaya nol eksplisit, tanpa biaya/total, total tidak
  konsisten, dan total di bawah pokok. Ketidakcocokan menghasilkan `fee_total_mismatch` dan tidak
  ada baris transaksi.
- Kedua bentuk tanggal WIB yang diaudit diparse sebagai `Asia/Jakarta` dengan offset +07:00, baik
  bentuk tanpa koma maupun bentuk dengan koma sebelum jam.

## Arah dan sumber bank

- Hanya `DEBIT` yang dapat diimpor. Gerbang sumber menolak hasil `PARSED` berarah `CREDIT`; frasa
  kredit sintetis juga ditolak di parser sebagai `incoming_credit_not_eligible`.
- Bank sumber hanya berasal dari domain pengirim yang cocok dengan baris `bank_import_sources` aktif
  dan bank yang dipilih pemilik. Tujuan transfer dan nama penerima tidak pernah menentukan bank
  sumber. Test gerbang membuktikan transfer Jago menjadi `bank_jago` hanya saat baris sumber aktif
  dan pengirim cocok; sumber nonaktif, bank belum dipilih, dan pengirim palsu ditolak.
- Domain produksi pada baris seed tetap `jago.com`. Domain fixture `jago.com.example` hanya
  disuntikkan oleh test ke database sementara.

## Deduplikasi tanpa referensi

Templat transfer yang diaudit tidak mencetak referensi. Karena itu fingerprint dan `sourceRef`
memakai identitas pesan Gmail yang opak (hash mailbox + message ID), bukan teks merchant.

- Replay message ID yang sama dengan fixture transfer tanpa referensi menghasilkan satu baris.
- Dua message ID berbeda dengan nominal dan waktu identik menghasilkan dua baris.
- Batasan: salinan yang dikirim ulang dengan message ID baru akan tampak sebagai transaksi baru.
  Tidak ada kunci stabil lain pada templat ini. Batasan ini diterima untuk aktivasi TRANSFER dan
  harus dicatat sebagai risiko operasional; jangan mengarang referensi dari teks isi.

## Rekomendasi aktivasi

Branch ini tidak mengubah database. Baris berikut adalah rekomendasi untuk Data engineer; aktivasi
dan migrasi tetap menjadi kepemilikan mereka. Nilai `sender_domains` produksi tidak diubah.

| id | catalog_id | method_code | template_version | sender_domains | active | evidence_ref |
| --- | --- | --- | --- | --- | --- | --- |
| `src_jago_transfer` | `bank_jago` | `TRANSFER` | `gmail-jago-v1` | `["jago.com"]` | `1` | `docs/reports/evidence/GMAIL_JAGO_FOLLOWUP_2026-12-03.md#transfer-keluar-selesai` |
| `src_jago_qris` | `bank_jago` | `QRIS` | `gmail-jago-v1` | `["jago.com"]` | `0` | `docs/reports/evidence/GMAIL_JAGO_FOLLOWUP_2026-12-03.md#qris-ditahan` |

```sql
-- Kandidat aktivasi TRANSFER. Jalankan hanya setelah persetujuan pemilik/Data engineer.
UPDATE bank_import_sources
SET active = 1,
    evidence_ref = 'docs/reports/evidence/GMAIL_JAGO_FOLLOWUP_2026-12-03.md#transfer-keluar-selesai',
    activated_at = '<ISO-8601 activation timestamp>',
    updated_at = '<ISO-8601 update timestamp>'
WHERE id = 'src_jago_transfer'
  AND catalog_id = 'bank_jago'
  AND method_code = 'TRANSFER'
  AND template_version = 'gmail-jago-v1';

-- QRIS tetap nonaktif sampai ada bukti penanda sukses khusus QRIS.
UPDATE bank_import_sources
SET active = 0,
    evidence_ref = 'docs/reports/evidence/GMAIL_JAGO_FOLLOWUP_2026-12-03.md#qris-ditahan',
    activated_at = NULL,
    updated_at = '<ISO-8601 update timestamp>'
WHERE id = 'src_jago_qris'
  AND catalog_id = 'bank_jago'
  AND method_code = 'QRIS'
  AND template_version = 'gmail-jago-v1';
```

Aktivasi TRANSFER hanya membuka varian transfer keluar selesai. Varian transfer generik lama tetap
ditahan oleh parser (`status_unproven`), dan varian QRIS/pembayaran generik tetap ditahan. Varian
gagal dan top-up tidak pernah diimpor.

## Verifikasi yang dijalankan

| Perintah | Hasil |
| --- | --- |
| `PAM_JAGO_SAMPLE=... ./scripts/go.sh test ./internal/gmail -run TestJagoRealSampleParses -v` | PASS — `PARSED` / `TRANSFER` / `DEBIT`, alasan kosong |
| `./scripts/go.sh test ./internal/gmail -count=1` | PASS |
| `./scripts/go.sh test ./... -count=1` | PASS — seluruh paket |
| `./scripts/go.sh build ./...` | PASS |
| `./scripts/go.sh vet ./...` | PASS |
| `gofmt -l internal/gmail internal/store` | kosong |
| `git diff --check` | PASS |

Test baru mencakup seluruh varian fixture, konteks templat yang tidak cocok, varian generik yang
tetap ditahan saat sumber TRANSFER aktif, arah kredit, audit nominal OI-25, kedua layout WIB, gerbang
sumber aktif/nonaktif/pengirim palsu, replay message ID, dua message ID berbeda, dan bukti biaya tidak
menjadi transaksi kedua.

## Penutupan P0 review PM 3 Desember 2026

PM menemukan dua regresi pada parser `fb511cd`: sampel MIME transfer asli menghasilkan
`UNRESOLVED / status_unproven` karena frasa penyelesaian berada di kalimat pembuka, dan transfer
dengan penerima `Rekening Sendiri` masih menjadi `PARSED / TRANSFER / DEBIT`. Reproduksi pada
`372a680` mengonfirmasi temuan pertama masih terjadi: status `UNRESOLVED`, metode `TRANSFER`, arah
`DEBIT`, alasan `status_unproven`.

Perbaikan final pada branch ini:

- **Pembuka tervalidasi, bukan pencarian bebas.** `jagoCompletionLinePattern` mencocokkan satu baris
  hasil normalisasi yang diawali sapaan pendek opsional (misalnya `Hi Contoh,`) **atau** pembuka
  persis `Thank you for trusting Jago!`, lalu frasa penyelesaian persis, klausa penerima opsional,
  dan salah satu dari: akhir kalimat dengan satu lanjutan terbatas, atau lanjutan persis
  `and here are the details:`. Pembuka terima kasih lain, prosa sebelum frasa, lanjutan yang
  berbeda, dan frasa di dalam token lain tidak cocok.
- **Blok pembuka harus diikuti tabel.** `jagoCompletionLine` tidak lagi menerima baris yang cocok
  begitu saja. Baris pertama setelahnya harus berupa label tabel, atau `Transaction Summary` diikuti
  label tabel, dan `Amount` serta `Transaction Date` harus muncul dalam 16 baris. Frasa yang berdiri
  sendiri di footer, atau di awal tetapi dipisahkan prosa dari tabel, tetap `status_unproven`.
- **Tabel bertumpuk dibaca dengan benar.** Layout asli menaruh label di satu baris dan nilai di baris
  berikutnya (`From`, nilai; `To`, nilai; `Amount`, nilai; `Transaction Date`, nilai). Reader
  mengutamakan label yang berdiri sendiri lalu mengambil baris nilai berikutnya, dan hanya jatuh ke
  layout lama `Label value` bila tidak ada label bertumpuk. Nilai penerima yang kebetulan diawali
  kata label (misalnya `Penerima Contoh`) tidak lagi salah dibaca sebagai label kedua.
- **Rekening sendiri dan VA ditolak dari konteks tervalidasi.** Penolakan memakai
  `ownAccountPattern` / `virtualAccountPattern` bersama pada subjek, label penerima, dan baris
  penyelesaian yang benar-benar cocok; footer yang menyebut istilah itu tidak mengubah hasil.
- **Nominal ambigu ditahan.** Dua nilai `Amount` berbeda menghasilkan `amount_ambiguous`, bukan
  pemilihan diam-diam.
- **Biaya dan total bertumpuk tetap OI-25.** Baris `Biaya`/`Total` yang berdiri sendiri digabung
  untuk audit yang sama, sehingga impor memakai total pokok+biaya tepat sekali dan biaya tidak
  menjadi transaksi kedua.

### Bukti sampel asli secara lokal

Sampel pemilik dibaca hanya oleh proses test melalui `PAM_JAGO_SAMPLE`; isi, identitas, alamat,
nominal, dan message ID tidak dicetak, tidak disalin ke repo, dan tidak masuk fixture. Perintah:

```bash
PAM_JAGO_SAMPLE='/path/to/You have made a transfer.eml' \
  ./scripts/go.sh test ./internal/gmail -run TestJagoRealSampleParses -v -count=1
```

Hasil yang dicatat hanya status, metode, arah, alasan, dan keberadaan field:

```text
status=PARSED method=TRANSFER direction=DEBIT reason= amount_present=true event_present=true merchant_present=true
```

Test yang sama menjadi gate regresi: tanpa `PAM_JAGO_SAMPLE` ia di-skip, sehingga CI tidak
memerlukan lampiran asli.

### Fixture sintetis dan bukti parser sampai database

| Fixture | Bentuk | Hasil |
| --- | --- | --- |
| `jago-transfer-thank-you-opening.eml` | Pembuka persis + `Transaction Summary` + tabel bertumpuk Transaction ID/From/To/Amount/Transaction Date + footer | `PARSED` / `TRANSFER` / `DEBIT`; satu baris database; replay message ID yang sama tetap satu baris |
| `jago-transfer-thank-you-own-account.eml` | Bentuk yang sama dengan penerima `Rekening Sendiri` | Nol transaksi; `import_skipped.reason_code = own_account_transfer` |
| `jago-transfer-thank-you-footer.eml` | Tabel bertumpuk valid, lalu frasa berdiri sendiri dan pembuka lengkap di footer | Nol transaksi; `status_unproven` |
| Fixture varian held + pesan sintetis VA/gagal/top-up/ambigu | Konteks pembuka asli atau subjek templat | Nol transaksi; alasan `van_not_eligible`, `failed_status`, `top_up_not_eligible`, `amount_ambiguous` |

Test gerbang sumber juga membuktikan rekening sendiri, VA, gagal, top-up, nominal ambigu, dan frasa
di luar blok pembuka tidak pernah menghasilkan baris transaksi. Replay message ID yang sama tetap
satu baris; salinan dengan message ID baru tetap menjadi dua baris dan tercatat sebagai batasan
templat tanpa referensi.

Verifikasi ulang: `PAM_JAGO_SAMPLE=... ./scripts/go.sh test ./internal/gmail -count=1` PASS,
`./scripts/go.sh test ./... -count=1` PASS, `./scripts/go.sh build ./...` PASS,
`./scripts/go.sh vet ./...` PASS, `gofmt -l internal/gmail internal/store` kosong, dan
`git diff --check` PASS. Migrasi fresh/upgrade dan OpenAPI diuji terpisah dan tetap PASS.

Source Jago TRANSFER tetap **ditahan** untuk live oleh migrasi forward `032.sql`; QRIS juga tetap
nonaktif. Reaktivasi memerlukan bukti mailbox live yang diotorisasi, verifikasi storage/replay, dan
otorisasi pemilik. Lihat [`DATA_FOLLOWUP_2026-12-03.md`](DATA_FOLLOWUP_2026-12-03.md#jago-transfer-hold).

## Batas yang belum terbukti

- Pembacaan Gmail nyata melalui OAuth Finance Mobile, callback, backfill, delta, dan mailbox uji
  berotorisasi belum dijalankan di branch ini. Yang sudah dijalankan adalah pembacaan lokal lampiran
  asli pemilik oleh test gated; hasilnya hanya status/metode/arah/alasan.
- Fixture adalah rekonstruksi sintetis dari penanda audit, bukan salinan email asli.
- Aktivasi TRANSFER tanpa referensi tercetak mewarisi batasan deduplikasi berbasis message ID di
  atas. Pemantauan duplikat operasional tetap diperlukan.
- QRIS memerlukan sampel baru dengan penanda sukses khusus QRIS dan verifikasi independen sebelum
  baris `src_jago_qris` boleh diaktifkan.
