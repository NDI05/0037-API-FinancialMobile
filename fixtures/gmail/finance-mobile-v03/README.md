# Sampel email untuk impor Finance Mobile

Enam lampiran asli berhasil dibaca sebagai email MIME dengan isi HTML. Folder ini juga memuat fixture audit Jago lanjutan dan fixture QRIS Jago tertanggal 3 Desember 2026, serta fixture QRIS Mandiri sintetis. Berkas di folder ini merekonstruksi struktur inti templat menggunakan nilai sintetis. Gunakan untuk uji parser dan bentuk payload. Domain pengirim sintetis berakhiran `.example` dan seharusnya lolos hanya melalui konfigurasi uji. Bukti pengirim, autentikasi email, dan verifikasi Gmail perlu diuji terpisah pada lingkungan uji yang diotorisasi.

| Fixture | Bank sumber dan jenis | Penanda yang ditemukan pada email sumber |
|---|---|---|
| `mandiri-bi-fast.eml` | Mandiri/Livin, transfer keluar BI-FAST | Judul transfer dan status `Berhasil`. Tersedia tanggal, nominal pokok, biaya, total, serta referensi BI-FAST. |
| `mandiri-qris.eml` | Mandiri/Livin, pembayaran QRIS | Status `Berhasil`, merchant, tanggal, nominal, biaya admin nol, total, dan referensi. Nilai sintetis. |
| `mandiri-bi-fast-inline.eml` | Mandiri/Livin, BI-FAST bentuk inline | Label dan nilai berada pada baris yang sama untuk tanggal/nominal/biaya/total, sedangkan nilai `Penerima` memuat bank dan nomor rekening. Menguji pemisahan nama aman dan timestamp berdetik. Nilai sintetis. |
| `bri-qris.eml` | BRI, pembayaran QRIS | Subjek `Pembelian QRIS Berhasil`; jenis `QRIS Bayar`. Tersedia referensi, tanggal, nominal, biaya dan total. |
| `bri-qris-inline.eml` | BRI, pembayaran QRIS bentuk inline | Tanggal dan nilai lain berada pada baris label yang sama, dengan timestamp berdetik setelah koma. Nilai sintetis. |
| `bri-transfer-sesama.eml` | BRI, transfer sesama BRI | Isi `Transaksi Berhasil` dan `Transfer Bank BRI`. Tersedia referensi, tanggal, nominal, biaya dan total. |
| `bri-transfer-sesama-inline.eml` | BRI, transfer sesama BRI bentuk inline | Memakai label `Nama Tujuan` dan timestamp `... , HH:MM:SS WIB`. Nilai sintetis. |
| `bri-transfer-antarbank.eml` | BRI, transfer antarbank BI-FAST | Isi `Transaksi Berhasil` dan `Transfer BI-FAST`. Bank tujuan dapat berbeda dari BRI. |
| `bri-qris-failed.eml` | BRI, QRIS gagal | Kontrol negatif: tabel QRIS lengkap dengan `Status Gagal`. Ditolak `failed_status` sebelum nominal dibaca. |
| `bri-transfer-own-account.eml` | BRI, transfer ke rekening sendiri | Kontrol negatif: `Nama Tujuan Rekening Sendiri`. Ditolak `own_account_transfer`; tidak pernah menjadi debit. |
| `bri-transfer-va.eml` | BRI, transfer ke virtual account | Kontrol negatif: `Nama Tujuan Virtual Account ...`. Ditolak `va_not_eligible`. |
| `bri-transfer-pending.eml` | BRI, transfer tertunda | Kontrol negatif: `Status Tertunda`. Ditolak `status_unproven` meskipun tabel dan kata `Transaksi Berhasil` ada. |
| `mandiri-qris-failed.eml` | Mandiri/Livin, QRIS gagal | Kontrol negatif: status `Gagal`. Ditolak `failed_status` sebelum nominal dibaca. |
| `jago-payment.eml` | Jago, pembayaran generik lama | Status `Successful`, detail merchant, tanpa penanda QRIS. Tetap DITAHAN sebagai kontrol bahwa templat generik tidak boleh diaktifkan. |
| `jago-transfer.eml` | Jago, transfer generik lama | Hanya ringkasan transaksi tanpa narasi penyelesaian atau status sukses. Tetap DITAHAN sebagai kontrol bahwa kata transfer saja bukan bukti sukses. |
| `jago-qr-explicit-older.eml` | Jago, QRIS eksplisit lama | Penanda QRIS ada, tetapi templat tidak memuat status sukses khusus QRIS yang tervalidasi. Ditahan `status_unproven`; tidak pernah PARSED. |
| `jago-qr-failed.eml` | Jago, QR gagal | Kontrol negatif templat gagal QR. Ditolak `failed_status`. |
| `jago-payment-success-method-unknown.eml` | Jago, pembayaran terbaru | Status transaksi sukses, tetapi tidak ada penanda QRIS/metode. Ditahan `unsupported_method`; detail merchant dan tip tidak boleh dianggap QRIS. |
| `jago-qris-success.eml` | Jago, QRIS sukses | Tabel issuer dengan urutan label audit, Customer PAN berawalan NSS Bank Jago `93600542`, status `Successful`, dan tip nol. `PARSED` metode `QRIS`. Nilai PAN sintetis. |
| `jago-qris-failed-status.eml` | Jago, QRIS gagal di status tabel | Tabel issuer lengkap dengan status `Failed`. Ditolak `failed_status`; status gagal menang atas bentuk tabel yang valid. |
| `jago-qris-tip-nonzero.eml` | Jago, QRIS tip nonnol | Tabel issuer valid dengan tip `Rp5.000`, tetapi tidak ada total yang bisa direkonsiliasi. Ditahan `fee_total_mismatch`; tip tidak boleh ditebak sudah termasuk atau ditambahkan. |
| `jago-qris-foreign-pan.eml` | Jago, tabel mirip QRIS dengan NSS asing | Label issuer lengkap, tetapi Customer PAN bukan NSS Bank Jago. Ditahan `unsupported_method`; bentuk tabel saja bukan penanda QRIS. |
| `jago-transfer-outgoing-candidate.eml` | Jago, transfer keluar selesai | Narasi penyelesaian transfer keluar yang eksplisit, dengan From/To/Amount/Transaction Date WIB dan tanpa referensi tercetak. Kandidat `PARSED` metode TRANSFER. |
| `jago-transfer-failed.eml` | Jago, transfer gagal | Kontrol negatif templat transfer gagal. Ditolak `failed_status` meskipun memuat kata transfer. |
| `jago-top-up-excluded.eml` | Jago, top-up | Kontrol negatif top-up yang memakai ringkasan transaksi. Ditolak `top_up_not_eligible`. |
| `jago-transfer-opening-sentence.eml` | Jago, transfer keluar selesai dengan kalimat pembuka | Frasa penyelesaian berada dalam satu baris `<h1>` bersama sapaan dan lanjutan, diikuti tabel From/To/Amount/Transaction Date. `PARSED` metode `TRANSFER`, arah `DEBIT`, nominal `Rp75.000`. |
| `jago-transfer-own-account.eml` | Jago, transfer ke rekening sendiri | Bentuk yang sama dengan penerima `Rekening Sendiri`. Ditahan `own_account_transfer`; tidak pernah menjadi debit. |
| `jago-transfer-completion-footer.eml` | Jago, frasa penyelesaian hanya di footer | Ringkasan transaksi dengan frasa penyelesaian di dalam prosa footer, bukan baris pembuka. Ditahan `status_unproven`; membuktikan pencocokan tidak boleh berupa pencarian bebas di seluruh isi. |
| `jago-transfer-thank-you-opening.eml` | Jago, transfer keluar selesai bentuk 3 Desember 2026 | Pembuka persis `Thank you for trusting Jago! You have transferred some money and here are the details:` dalam satu `<h1>`, lalu tabel bertumpuk (label satu baris, nilai baris berikutnya) untuk Transaction ID/From/To/Amount/Transaction Date. `PARSED` metode `TRANSFER`, arah `DEBIT`, nominal sintetis `Rp75.000`. |
| `jago-transfer-thank-you-own-account.eml` | Jago, bentuk 3 Desember 2026 ke rekening sendiri | Bentuk pembuka dan tabel yang sama dengan penerima `Rekening Sendiri`. Ditahan `own_account_transfer`; tidak pernah menjadi debit. |
| `jago-transfer-thank-you-footer.eml` | Jago, frasa sukses bentuk 3 Desember 2026 hanya di footer | Tabel bertumpuk lengkap, lalu frasa berdiri sendiri dan kalimat pembuka lengkap di footer. Ditahan `status_unproven`; membuktikan frasa di luar blok pembuka tidak boleh membuktikan sukses meskipun tabelnya valid. |

Mandiri QRIS menggunakan sampel penerimaan sebelumnya bila tersedia. Keenam lampiran ini hanya menambahkan contoh Mandiri BI-FAST. OI-25 tetap berlaku untuk perlakuan biaya terpisah. Parser perlu membedakan pokok, biaya, dan total tanpa menjumlahkan ulang biaya atau mencatat biaya sebagai transaksi tambahan tanpa keputusan produk.

Templat QRIS Jago yang diaudit hanya mencetak `Amount` dan `Tip Amount`, tanpa baris total terpisah. Tip nol berarti nominal impor sama dengan total debit yang tercetak; tip nonnol ditahan `fee_total_mismatch` karena parser tidak boleh menebak apakah tip sudah termasuk `Amount` atau harus ditambahkan. Metode BRI/Livin dibaca dari baris `Jenis Transaksi` atau subjek lebih dulu, lalu dari isi; sebutan BI-FAST di footer tidak boleh mengubah QRIS menjadi BI-FAST. Dua penanda metode spesifik dalam lingkup yang sama ditahan `unsupported_method`.

Berkas asli, alamat pengirim dan penerima lengkap, pengenal rekening, referensi asli, jumlah asli, URL, dan header autentikasi tidak disalin ke repositori. Sampel ini merupakan data uji struktur. Penerimaan sumber dan pengujian integrasi menentukan status aktivasi.
