# Sampel email untuk impor Finance Mobile

Enam lampiran asli berhasil dibaca sebagai email MIME dengan isi HTML. Folder ini juga memuat sembilan fixture audit Jago lanjutan tertanggal 3 Desember 2026. Berkas di folder ini merekonstruksi struktur inti templat menggunakan nilai sintetis. Gunakan untuk uji parser dan bentuk payload. Domain pengirim sintetis berakhiran `.example` dan seharusnya lolos hanya melalui konfigurasi uji. Bukti pengirim, autentikasi email, dan verifikasi Gmail perlu diuji terpisah pada lingkungan uji yang diotorisasi.

| Fixture | Bank sumber dan jenis | Penanda yang ditemukan pada email sumber |
|---|---|---|
| `mandiri-bi-fast.eml` | Mandiri/Livin, transfer keluar BI-FAST | Judul transfer dan status `Berhasil`. Tersedia tanggal, nominal pokok, biaya, total, serta referensi BI-FAST. |
| `bri-qris.eml` | BRI, pembayaran QRIS | Subjek `Pembelian QRIS Berhasil`; jenis `QRIS Bayar`. Tersedia referensi, tanggal, nominal, biaya dan total. |
| `bri-transfer-sesama.eml` | BRI, transfer sesama BRI | Isi `Transaksi Berhasil` dan `Transfer Bank BRI`. Tersedia referensi, tanggal, nominal, biaya dan total. |
| `bri-transfer-antarbank.eml` | BRI, transfer antarbank BI-FAST | Isi `Transaksi Berhasil` dan `Transfer BI-FAST`. Bank tujuan dapat berbeda dari BRI. |
| `jago-payment.eml` | Jago, pembayaran generik lama | Status `Successful`, detail merchant, tanpa penanda QRIS. Tetap DITAHAN sebagai kontrol bahwa templat generik tidak boleh diaktifkan. |
| `jago-transfer.eml` | Jago, transfer generik lama | Hanya ringkasan transaksi tanpa narasi penyelesaian atau status sukses. Tetap DITAHAN sebagai kontrol bahwa kata transfer saja bukan bukti sukses. |
| `jago-qr-explicit-older.eml` | Jago, QRIS eksplisit lama | Penanda QRIS ada, tetapi templat tidak memuat status sukses khusus QRIS yang tervalidasi. Ditahan `status_unproven`; tidak pernah PARSED. |
| `jago-qr-failed.eml` | Jago, QR gagal | Kontrol negatif templat gagal QR. Ditolak `failed_status`. |
| `jago-payment-success-method-unknown.eml` | Jago, pembayaran terbaru | Status transaksi sukses, tetapi tidak ada penanda QRIS/metode. Ditahan `unsupported_method`; detail merchant dan tip tidak boleh dianggap QRIS. |
| `jago-transfer-outgoing-candidate.eml` | Jago, transfer keluar selesai | Narasi penyelesaian transfer keluar yang eksplisit, dengan From/To/Amount/Transaction Date WIB dan tanpa referensi tercetak. Kandidat `PARSED` metode TRANSFER. |
| `jago-transfer-failed.eml` | Jago, transfer gagal | Kontrol negatif templat transfer gagal. Ditolak `failed_status` meskipun memuat kata transfer. |
| `jago-top-up-excluded.eml` | Jago, top-up | Kontrol negatif top-up yang memakai ringkasan transaksi. Ditolak `top_up_not_eligible`. |
| `jago-transfer-opening-sentence.eml` | Jago, transfer keluar selesai dengan kalimat pembuka | Frasa penyelesaian berada dalam satu baris `<h1>` bersama sapaan dan lanjutan, diikuti tabel From/To/Amount/Transaction Date. `PARSED` metode `TRANSFER`, arah `DEBIT`, nominal `Rp75.000`. |
| `jago-transfer-own-account.eml` | Jago, transfer ke rekening sendiri | Bentuk yang sama dengan penerima `Rekening Sendiri`. Ditahan `own_account_transfer`; tidak pernah menjadi debit. |
| `jago-transfer-completion-footer.eml` | Jago, frasa penyelesaian hanya di footer | Ringkasan transaksi dengan frasa penyelesaian di dalam prosa footer, bukan baris pembuka. Ditahan `status_unproven`; membuktikan pencocokan tidak boleh berupa pencarian bebas di seluruh isi. |

Mandiri QRIS menggunakan sampel penerimaan sebelumnya bila tersedia. Keenam lampiran ini hanya menambahkan contoh Mandiri BI-FAST. OI-25 tetap berlaku untuk perlakuan biaya terpisah. Parser perlu membedakan pokok, biaya, dan total tanpa menjumlahkan ulang biaya atau mencatat biaya sebagai transaksi tambahan tanpa keputusan produk.

Berkas asli, alamat pengirim dan penerima lengkap, pengenal rekening, referensi asli, jumlah asli, URL, dan header autentikasi tidak disalin ke repositori. Sampel ini merupakan data uji struktur. Penerimaan sumber dan pengujian integrasi menentukan status aktivasi.
