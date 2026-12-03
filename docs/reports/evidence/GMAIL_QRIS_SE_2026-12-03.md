# Gmail QRIS dan transfer — bukti lane SE

**Tanggal:** 3 Desember 2026 WIB
**Branch:** `se/fm-gmail-qris`
**Basis:** `a3c9d2c` (`fix(gmail): accept inline Mandiri and BRI layouts`) di atas `80d007b`
**Lingkup:** Jago QRIS, Jago TRANSFER, Mandiri QRIS/BI-FAST, BRI QRIS/transfer sesama/antarbank,
gerbang sumber, replay, counter DELTA, dan coverage per bank.

Tidak ada message ID Gmail, alamat email, subjek asli, isi email asli, nama merchant asli, referensi
asli, nominal produksi, atau header autentikasi di dokumen ini. Semua nilai berasal dari fixture
sintetis berdomain `.example` dan database uji sementara.

## 1. Perubahan

| Area | Berkas |
| --- | --- |
| Parser Jago | `internal/gmail/jago.go` |
| Parser BRI | `internal/gmail/bri.go` |
| Parser Livin dan dispatch metode | `internal/gmail/livin.go`, `internal/gmail/parse.go` |
| Fixture sintetis | `fixtures/gmail/finance-mobile-v03/` (5 kontrol negatif baru) |
| Test parser/import | `internal/gmail/fixture_parser_test.go`, `internal/gmail/jago_followup_test.go`, `internal/gmail/method_scope_test.go`, `internal/gmail/source_gate_test.go` |

Tidak ada perubahan migrasi, seed aktivasi, store, endpoint, atau aplikasi Android. Jago tetap
nonaktif pada database bersama.

## 2. Penanda yang benar-benar didukung

### 2.1 Jago QRIS

`PARSED` hanya jika seluruh penanda berikut ada:

1. Subjek berawalan persis `you have made a payment to`.
2. Blok `Transaction Summary` dengan urutan label issuer yang diaudit: `From`, `To`, `Amount`,
   `Transaction Date`, `Transaction Status`, `Acquirer Name`, `Merchant Location`, `Terminal ID`,
   `Customer PAN`, `Tip Amount`.
3. `Customer PAN` 19 digit dengan prefiks NSS Bank Jago `93600542` (register issuer QRIS Bank
   Indonesia). PAN tidak pernah dikembalikan parser.
4. `Transaction Status` tercetak `Successful` tepat satu kali.
5. `Tip Amount` nol eksplisit (`Rp 0` atau bentuk nol lain yang setara).
6. Penerima, nominal, dan waktu transaksi lengkap.

Penanda yang **tidak** dipakai sebagai bukti: kata `QRIS`, nama merchant, `Merchant Location`,
`Acquirer Name`, `Terminal ID`, tip, atau status generik pada templat pembayaran tanpa tabel issuer.
Karena itu templat QRIS lama dan pembayaran generik tetap ditahan.

| Skenario | Fixture/test | Hasil |
| --- | --- | --- |
| Sukses | `jago-qris-success.eml`, `TestSourceGateImportsJagoQRISWhenActiveSourceAndSenderMatch` | PASS — `PARSED`/`QRIS`/`DEBIT`, satu baris, replay tetap satu baris |
| Gagal di status tabel | `jago-qris-failed-status.eml` | PASS — `failed_status`, nol baris |
| Gagal templat QR | `jago-qr-failed.eml` | PASS — `failed_status`, nol baris |
| Metode ambigu / tanpa tabel issuer | `jago-payment.eml`, `jago-payment-success-method-unknown.eml`, `jago-qris-foreign-pan.eml` | PASS — `unsupported_method` atau `status_unproven`, nol baris |
| Format lama | `jago-qr-explicit-older.eml` | PASS — `status_unproven`, nol baris |
| Tip nonnol | `jago-qris-tip-nonzero.eml`, `TestJagoQRISNonZeroTipIsHeldNotGuessed` | PASS (ditahan) — `fee_total_mismatch`, nol baris |
| Replay | `TestSourceGateImportsJagoQRISWhenActiveSourceAndSenderMatch` | PASS — dua import pesan yang sama = satu baris |

**Nominal QRIS.** Templat yang diaudit mencetak `Amount` dan `Tip Amount`, tanpa baris total
terpisah. Pada sampel yang diaudit tip bernilai nol, sehingga `Amount` adalah total debit dan
`ImportAmountMinor()` memakai nilai itu. Tip nonnol **tidak** ditebak: parser tidak dapat
membuktikan apakah tip sudah termasuk `Amount` atau harus ditambahkan. Menambahkan tip secara
spekulatif akan menggelembungkan nominal; memakai `Amount` saja berisiko mengurangi nominal. Karena
itu pesan ditahan `fee_total_mismatch` dan tidak ada baris yang dicatat. Ini adalah gap sampel, bukan
penanda baru.

### 2.2 Jago TRANSFER

`PARSED` hanya jika:

1. Subjek berawalan persis `you have made a transfer`.
2. Satu baris pembuka yang cocok dengan pola penyelesaian yang diaudit (`you have transferred some
   money`, dengan sapaan/`Thank you for trusting Jago!` opsional dan lanjutan `and here are the
   details:`).
3. Baris pembuka diikuti tabel `From`/`To`/`Amount`/`Transaction Date` dalam jendela 16 baris.
4. Penerima, nominal, dan waktu WIB lengkap.
5. Tidak ada status tertulis yang gagal/tertunda, rekening sendiri, atau virtual account pada
   konteks tervalidasi.

| Skenario | Fixture/test | Hasil |
| --- | --- | --- |
| Sukses | `jago-transfer-outgoing-candidate.eml`, `jago-transfer-opening-sentence.eml`, `jago-transfer-thank-you-opening.eml`, `TestSourceGateImportsJagoTransferWhenActiveSourceAndSenderMatch` | PASS — `PARSED`/`TRANSFER`/`DEBIT`, satu baris |
| Rekening sendiri | `jago-transfer-own-account.eml`, `jago-transfer-thank-you-own-account.eml`, `TestSourceGateJagoOwnAccountImportsNothing` | PASS — `own_account_transfer`, nol baris |
| Gagal | `jago-transfer-failed.eml`, `TestJagoTransferStatusContradictionWins` | PASS — `failed_status`, nol baris |
| Tertunda | `TestJagoTransferStatusContradictionWins` | PASS — `status_unproven`, nol baris |
| VA | `TestJagoVirtualAccountTransferRejected` | PASS — `va_not_eligible`, nol baris |
| Top-up | `jago-top-up-excluded.eml` | PASS — `top_up_not_eligible`, nol baris |
| Transaksi masuk | `TestJagoIncomingCreditNeverImports`, `TestJagoIncomingAndRefundSubjectsRejected` | PASS — `incoming_credit_not_eligible`, arah `CREDIT`, nol baris |
| Refund | `TestJagoIncomingAndRefundSubjectsRejected` | PASS — `refund_not_eligible`, arah `CREDIT`, nol baris |
| Replay | `TestJagoTransferReplayUsesGmailMessageIdentity` | PASS — message ID sama = satu baris; ID baru = dua baris (batasan templat tanpa referensi) |

**Nominal transfer (OI-25).** Pokok, biaya, dan total dibaca dari baris bertumpuk maupun inline.
`auditAmounts` menolak total yang tidak sama dengan pokok+biaya. Impor memakai total tepat sekali;
biaya tidak pernah menjadi transaksi kedua. Fingerprint tetap memakai pokok agar replay setelah
peningkatan parser tidak membuat baris baru. Test: `TestJagoAmountAudit`,
`TestJagoThankYouOpeningCountsStackedFeeOnceAtTotal`, `TestJagoTransferFeeCountedOnceAtTotal`.

### 2.3 Mandiri QRIS/BI-FAST dan BRI

| Skenario | Fixture/test | Hasil |
| --- | --- | --- |
| Mandiri QRIS | `mandiri-qris.eml`, `TestSourceGateImportsMandiriQRISAsMandiri` | PASS — `QRIS`, total debit, replay satu baris |
| Mandiri QRIS gagal | `mandiri-qris-failed.eml` | PASS — `failed_status`, nol baris |
| Mandiri BI-FAST stacked | `mandiri-bi-fast.eml`, `TestSourceGateImportsMandiriBIFastAsMandiri`, `TestGmailImportCountsTransferFeeOnceAtTotal` | PASS — `BI_FAST`, pokok+biaya sekali, replay satu baris |
| Mandiri BI-FAST inline | `mandiri-bi-fast-inline.eml`, `TestSourceGateImportsInlineVariantsOnce` | PASS — nama penerima dipisah dari akun, timestamp berdetik |
| BRI QRIS | `bri-qris.eml`, `bri-qris-inline.eml`, `TestSourceGateImportsBRIQRISAndSameBankOnce` | PASS — `QRIS`, replay satu baris |
| BRI QRIS gagal | `bri-qris-failed.eml` | PASS — `failed_status`, nol baris |
| BRI transfer sesama | `bri-transfer-sesama.eml`, `bri-transfer-sesama-inline.eml`, `TestSourceGateImportsBRIQRISAndSameBankOnce` | PASS — `TRANSFER`, replay satu baris |
| BRI transfer antarbank | `bri-transfer-antarbank.eml`, `TestSourceGateImportsBRIInterbankAsBRI` | PASS — `BI_FAST`, pokok+biaya sekali, replay satu baris |
| BRI rekening sendiri | `bri-transfer-own-account.eml` | PASS — `own_account_transfer`, nol baris |
| BRI VA | `bri-transfer-va.eml` | PASS — `va_not_eligible`, nol baris |
| BRI tertunda | `bri-transfer-pending.eml` | PASS — `status_unproven`, nol baris |
| BRI refund/top-up/gagal | `TestBRIRejectsIneligibleVariants` | PASS — alasan masing-masing, nol baris |
| BRI transaksi masuk | `TestSourceGateRejectsBRIIncomingCredit` | PASS — `incoming_credit_not_eligible`, nol baris |

**Metode tidak boleh ditimpa footer.** Metode BRI/Livin dibaca dari baris `Jenis Transaksi` atau
subjek lebih dulu, lalu dari isi. Sebutan `BI-FAST` di footer tidak lagi mengubah QRIS menjadi
BI-FAST. Dua penanda metode spesifik dalam lingkup yang sama ditahan `unsupported_method`
(`TestBRIMethodUsesTransactionRowNotFooter`, `TestLivinMethodUsesSubjectNotFooter`,
`TestSpecificMethodMarkersStayHeldWhenAmbiguous`).

## 3. Replay, counter DELTA, dan coverage per bank

| Pemeriksaan | Bukti | Hasil |
| --- | --- | --- |
| Replay pesan yang sama | `TestDeltaReplayKeepsCountersAndTotal` | PASS — `seen=1`, `imported=0`, `duplicate=1`; baris dan total tidak berubah |
| Replay Mandiri/BRI | `TestSourceGateImportsMandiriQRISAsMandiri`, `TestSourceGateImportsBRIQRISAndSameBankOnce`, `TestSourceGateImportsInlineVariantsOnce` | PASS — dua import = satu baris |
| Biaya tidak menjadi baris kedua | `TestGmailImportCountsTransferFeeOnceAtTotal`, `TestJagoTransferFeeCountedOnceAtTotal` | PASS — hanya satu baris total |
| Coverage per bank | `TestPerBankCoverageUsesJobBankOutcome` (store), `TestBackfillTracksCoverageForEachSelectedBank` (gmail) | PASS — Mandiri dan BRI masing-masing `COMPLETE` dengan hitungan sendiri; delta tidak mengubah coverage bulan |
| Bank Lain manual | `TestPerBankCoverageUsesJobBankOutcome` | PASS — `EMPTY`/`PARTIAL`, bukan email-complete |

## 4. Rekomendasi aktivasi (tidak diterapkan)

Tidak ada migrasi aktivasi pada putaran ini. Rekomendasi berikut terpisah dan memerlukan otorisasi
pemilik/Data engineer.

### 4.1 Jago QRIS

**Rekomendasi: tetap `active = 0`.** Parser sudah membuktikan satu bentuk QRIS (tabel issuer + NSS
`93600542` + `Successful` + tip nol), tetapi belum ada bukti live/otorisasi dan tip nonnol belum
dapat direkonsiliasi. Jangan aktifkan sebelum ada sampel QRIS dengan tip tertagih dan keputusan
apakah `Amount` sudah termasuk tip.

```sql
-- Rekomendasi saja; jangan dijalankan tanpa otorisasi.
-- UPDATE bank_import_sources SET active = 1, ... WHERE id = 'src_jago_qris';
```

### 4.2 Jago TRANSFER

**Rekomendasi: tetap `active = 0` sampai gate live.** Parser dan replay sintetis PASS, tetapi
templat tidak mencetak referensi sehingga salinan dengan message ID baru akan tampak sebagai
transaksi baru. Aktivasi memerlukan bukti mailbox live yang diotorisasi, verifikasi storage/replay,
dan keputusan pemilik. Migrasi forward baru (bukan mengedit `031`/`032`) diperlukan bila gate itu
terpenuhi.

```sql
-- Rekomendasi saja; jangan dijalankan tanpa otorisasi.
-- UPDATE bank_import_sources SET active = 1, ... WHERE id = 'src_jago_transfer';
```

## 5. Verifikasi yang dijalankan

| Perintah | Hasil |
| --- | --- |
| `gofmt -l internal/gmail` | kosong |
| `go vet ./...` | PASS |
| `go build ./...` | PASS |
| `go test ./internal/gmail -count=1` | PASS |
| `go test ./... -count=1` | PASS — seluruh paket |
| `git diff --check` | PASS |

Test terfokus: `TestV03FixtureParsers`, `TestSourceGateImportsMandiriBIFastAsMandiri`,
`TestSourceGateImportsMandiriQRISAsMandiri`, `TestSourceGateImportsBRIQRISAndSameBankOnce`,
`TestSourceGateImportsBRIInterbankAsBRI`, `TestSourceGateImportsInlineVariantsOnce`,
`TestSourceGateImportsJagoQRISWhenActiveSourceAndSenderMatch`,
`TestSourceGateActiveJagoQRISSourceStillHoldsUnprovenVariants`,
`TestSourceGateImportsJagoTransferWhenActiveSourceAndSenderMatch`,
`TestDeltaReplayKeepsCountersAndTotal`, `TestBackfillTracksCoverageForEachSelectedBank`.

## 6. Gap sampel dan batas

| Area | Status | Penanda/sampel yang masih dibutuhkan |
| --- | --- | --- |
| Jago QRIS tip nonnol | BLOCKED untuk impor | Sampel dengan tip tertagih dan bukti apakah `Amount` sudah termasuk tip, atau baris total yang dapat direkonsiliasi |
| Jago QRIS status selain `Successful` | Belum didukung | Sampel status positif lain (mis. `Berhasil`) sebelum memperluas penanda |
| Jago QRIS replay tanpa referensi | PASS sintetis, batasan | Message ID baru untuk salinan yang sama tetap dianggap transaksi baru |
| Jago TRANSFER status row | PASS sintetis | Sampel varian yang mencetak status `Successful` untuk memastikan guard tidak menolak varian sah |
| Jago TRANSFER biaya/total | PASS sintetis | Sampel asli dengan biaya/total bertumpuk untuk konfirmasi struktur |
| Mandiri QRIS | PASS sintetis | Sampel MIME asli tersensor untuk konfirmasi label dan biaya/total |
| BRI QRIS/sesama/antarbank | PASS sintetis + inline | Sampel asli tersensor untuk antarbank dan konfirmasi label `Nama Tujuan` |
| Gmail live/OAuth | BLOCKED | Kredensial dan mailbox uji berotorisasi; tidak dijalankan di lane ini |

Tidak ada data nyata yang disentuh. Tidak ada push, merge, deploy, atau migrasi produksi.
