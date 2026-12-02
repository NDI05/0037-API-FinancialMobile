# Sampel email untuk impor Finance Mobile

Enam lampiran asli berhasil dibaca sebagai email MIME dengan isi HTML. Berkas di folder ini merekonstruksi struktur inti templat menggunakan nilai sintetis. Gunakan untuk uji parser dan bentuk payload. Domain pengirim sintetis berakhiran `.example` dan seharusnya lolos hanya melalui konfigurasi uji. Bukti pengirim, autentikasi email, dan verifikasi Gmail perlu diuji terpisah pada lingkungan uji yang diotorisasi.

| Fixture | Bank sumber dan jenis | Penanda yang ditemukan pada email sumber |
|---|---|---|
| `mandiri-bi-fast.eml` | Mandiri/Livin, transfer keluar BI-FAST | Judul transfer dan status `Berhasil`. Tersedia tanggal, nominal pokok, biaya, total, serta referensi BI-FAST. |
| `bri-qris.eml` | BRI, pembayaran QRIS | Subjek `Pembelian QRIS Berhasil`; jenis `QRIS Bayar`. Tersedia referensi, tanggal, nominal, biaya dan total. |
| `bri-transfer-sesama.eml` | BRI, transfer sesama BRI | Isi `Transaksi Berhasil` dan `Transfer Bank BRI`. Tersedia referensi, tanggal, nominal, biaya dan total. |
| `bri-transfer-antarbank.eml` | BRI, transfer antarbank BI-FAST | Isi `Transaksi Berhasil` dan `Transfer BI-FAST`. Bank tujuan dapat berbeda dari BRI. |
| `jago-payment.eml` | Jago, pembayaran. Kandidat QRIS | Status `Successful` dan detail merchant. HTML tidak memuat kata QRIS. Uji pembeda dengan dokumentasi atau pembanding sebelum mengaktifkan parser QRIS. |
| `jago-transfer.eml` | Jago, kandidat transfer keluar | Subjek dan narasi telah melakukan transfer, dengan kolom `From`, `To`, `Amount`, `Transaction Date`. Tidak ditemukan kolom status sukses atau referensi berlabel. Validasi makna semantik templat, zona waktu dan kunci deduplikasi sebelum aktivasi. |

Mandiri QRIS menggunakan sampel penerimaan sebelumnya bila tersedia. Keenam lampiran ini hanya menambahkan contoh Mandiri BI-FAST. OI-25 tetap berlaku untuk perlakuan biaya terpisah. Parser perlu membedakan pokok, biaya, dan total tanpa menjumlahkan ulang biaya atau mencatat biaya sebagai transaksi tambahan tanpa keputusan produk.

Berkas asli, alamat pengirim dan penerima lengkap, pengenal rekening, referensi asli, jumlah asli, URL, dan header autentikasi tidak disalin ke repositori. Sampel ini merupakan data uji struktur. Penerimaan sumber dan pengujian integrasi menentukan status aktivasi.
