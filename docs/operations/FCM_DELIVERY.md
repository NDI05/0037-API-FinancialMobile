# Pengiriman Delta FCM (HTTP v1)

Dokumen ini menjelaskan identitas pengirim yang diterima backend Go dan batas pemakaiannya.
Kontrak payload tidak berubah: notifikasi hanya memuat jumlah transaksi, tanpa nominal, merchant,
email, nomor rekening, atau deskripsi.

## Identitas pengirim

Saat `FCM_ENABLED=true`, isi **tepat satu** dari tiga variabel berikut. `config.Load` menolak
konfigurasi tanpa identitas atau dengan lebih dari satu identitas.

| Variabel | Pemakaian | Catatan |
| --- | --- | --- |
| `FCM_CREDENTIALS_JSON` | Produksi | JSON service account dengan `client_email` dan `private_key` PKCS#8. Hanya dari secret manager. |
| `FCM_ACCESS_TOKEN` | UAT / keyless | Token OAuth2 akses statis berumur pendek. Disimpan di memori proses; tidak dicetak atau dipersist. |
| `FCM_ACCESS_TOKEN_FILE` | UAT / keyless | File berisi token, permission `600`, di luar repo. Dibaca sekali saat startup. |

Identitas harus memiliki izin `cloudmessaging.messages.create` pada project `FCM_PROJECT_ID`.
Untuk UAT, token dapat diambil dari sesi Firebase CLI yang sudah terautentikasi. Token user
Firebase CLI **bukan** impersonation service account: tidak ada service account UAT yang
diaktifkan dan tidak ada perubahan IAM. Karena token berumur pendek, proses UAT harus dimulai
ulang dengan token baru setelah kedaluwarsa.

## Perilaku runtime

- Worker hanya mengirim event `DELTA` yang sudah tersimpan; replay, backfill, impor manual, dan
  transaksi kredit tidak membuat event baru.
- Klaim `notification_deliveries.claimed_until` membuat satu pengiriman hanya dimiliki satu worker.
- Kegagalan transien di-retry dengan backoff berbatas; token perangkat yang ditolak provider
  diklasifikasikan permanen.
- Pengiriman bersifat at-least-once: proses yang mati setelah provider menerima pesan tetapi
  sebelum status `SENT` tercatat dapat mengirim ulang setelah lease kedaluwarsa.

## Uji tanpa Firebase

`FCM_ENDPOINT` dapat diarahkan ke server lokal untuk mensimulasikan respons 500 lalu 200. Uji itu
membuktikan retry/claim backend, bukan penerimaan Firebase atau tampilan perangkat; pisahkan
labelnya dari bukti FCM live.
