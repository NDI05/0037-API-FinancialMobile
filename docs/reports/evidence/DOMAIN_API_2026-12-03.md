# Domain API evidence — bank dimension, summaries, analysis, notifications

**Tanggal:** 3 Desember 2026
**Branch:** `feat/fm-domain` (basis integrasi `7fc37fb`)
**Lingkup:** transaksi ber-bank, ringkasan per bank, analisis per bank, reautentikasi Google
untuk penghapusan akun, preferensi notifikasi/perangkat, dan event notifikasi delta-only.
Tidak ada migrasi baru; kolom/tabel berasal dari migrasi Data `023`–`029`.

Tidak ada secret, token, alamat email nyata, atau nilai transaksi produksi di dokumen ini. Semua
pengenal di test bersifat sintetis (`@example.test`).

## Perubahan

| Area | Berkas |
| --- | --- |
| Transaksi | `internal/store/transactions.go`, `internal/store/idempotency.go`, `internal/httpapi/handlers_data.go` |
| Ringkasan | `internal/store/summary.go`, `internal/httpapi/handlers_data.go` |
| Analisis | `internal/store/analysis.go`, `internal/analysis/snapshot.go`, `internal/httpapi/handlers_analysis.go` |
| Notifikasi | `internal/store/notifications.go` (baru), `internal/httpapi/handlers_notifications.go` (baru), `internal/httpapi/server.go`, `cmd/api/main.go` |
| Test | `internal/httpapi/domain_contract_test.go` (baru); fixture lama disesuaikan agar memakai bank sintetis |
| Dokumen | `docs/specifications/contracts/FINANCE_MOBILE_V03_DOMAIN_CONTRACT.md` (baru), `WIDGET_CONTRACT.md` (baru), `contracts/README.md` |

## Perilaku yang diverifikasi

| Perilaku | Bukti test |
| --- | --- |
| `MANUAL` tanpa bank ditolak `400 bank_required` | `TestTransactionBankDimensionAndPerBankSummary` |
| Bank milik owner lain ditolak `400 invalid_bank_selection` (tulis dan baca ringkasan) | test yang sama |
| Bank yang diarsipkan tidak menerima baris baru, tetapi ringkasan historis tetap terbaca | test yang sama |
| Filter `?bankId=` pada daftar transaksi dan cursor terikat ke filter | test yang sama |
| Ringkasan per bank berbeda dari ringkasan semua bank; payload tersimpan tidak bocor antar bank | test yang sama |
| Perbandingan bulan sebelumnya memakai scope bank yang sama | test yang sama |
| Analisis per bank memakai payload kanonik bank tersebut dan cache terpisah | `TestAnalysisBankDimensionIsCachedSeparately` |
| Preferensi notifikasi default mati; mengaktifkan wajib `noticeVersion` | `TestNotificationPreferencesDevicesAndDeltaEvents` |
| Registrasi perangkat idempoten per `(owner, installId)`; token tidak dikembalikan | test yang sama |
| Event notifikasi hanya dibuat untuk batch delta yang dikomit, idempoten saat retry, dan berhenti saat opt-out | test yang sama |
| ID transaksi palsu/owner lain gagal membuat event | test yang sama |
| Akun dengan Google tertaut wajib reautentikasi Google; identitas berbeda ditolak; identitas cocok diterima | `TestDeletionReauthRequiresLinkedGoogleIdentity` |

## Verifikasi yang dijalankan

Semua perintah dijalankan dari worktree `fm-domain` pada tip kode sebelum commit dokumen ini.

| Perintah | Hasil |
| --- | --- |
| `./scripts/go.sh build ./...` | PASS |
| `./scripts/go.sh vet ./...` | PASS |
| `./scripts/go.sh test ./... -count=1` | PASS (semua paket) |

## Batas dan gap yang tidak diklaim

| Item | Status | Catatan |
| --- | --- | --- |
| Transport FCM / pengiriman push nyata | NOT RUN | Backend hanya menyimpan event dan delivery `PENDING`; tidak ada klaim provider FCM terverifikasi. |
| Google OAuth nyata untuk reautentikasi penghapusan | PARTIAL | Jalur verifier diuji dengan JWKS/test key lokal; konfigurasi client Google nyata tetap input pemilik. |
| Widget Android merender ringkasan per bank | NOT RUN | Kontrak data tersedia; perubahan/verifikasi perangkat Android berada di lane QA/UAT. |
| Migrasi baru | TIDAK ADA | Skema bank/notifikasi sudah disediakan migrasi `023`–`029`. |
| Perbandingan coverage per bank | PARTIAL | `coverage` masih berasal dari `import_jobs` level owner/bulan; tidak ada sumber coverage per bank. |

## Kompatibilitas

- Hash idempotensi transaksi dan analisis mempertahankan format lama saat `bankId` kosong, sehingga
  retry persis dari klien sebelum dimensi bank tidak berubah menjadi `409`.
- Cursor lama tanpa filter bank tetap valid karena segmen bank hanya ditambahkan saat filter dipakai.
- Baris lama dengan `bank_id NULL`, `method_code NULL`, dan ringkasan/analisis lama tetap terbaca;
  tidak ada backfill tebakan.
