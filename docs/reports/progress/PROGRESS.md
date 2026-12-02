# Progres backend — log harian

Tanggal laporan: **30 November 2026 WIB**. Sumber status runtime: source tree pada `main` commit `54618f9`.

| Tanggal WIB | Pekerjaan | Hasil | Status / batas |
|---|---|---|---|
| 2026-11-30 | Menata dokumentasi repo backend Go dan memisahkan aturan peran dari laporan serta source. | README dan `AGENTS.md` menjadi pintu masuk; dokumen dipindahkan ke kategori; indeks peran PM/SE/QA/auditor dibuat; log progres dan sprint diperbarui; runbook host dipindahkan ke `docs/operations/`; setup Azure berstatus historis dipindahkan ke `docs/archive/operations/`; tautan lokal terdampak diperbaiki. | Verifikasi dokumen PASS. Tidak ada source, database, konfigurasi deployment, atau file workflow yang diubah pada lane ini. Belum commit/push. |
| 2026-12-03 | Implementasi data/identitas Finance Mobile v0.3: migrasi `023`–`029`, katalog bank terkurasi, `user_banks`, onboarding atomik, scope sesi, gate route, dan tabel notifikasi. | `build`, `vet`, serta `test ./internal/store ./internal/httpapi ./internal/auth` PASS pada branch `feat/fm-data` (`9b702e9`). Migrasi fresh dan upgrade `022` diuji; transaksi/ringkasan legacy tetap `bank_id NULL`; suite HTTP lama memakai shim test-only sampai write path transaksi membawa `bank_id`. | Kode dan test selesai di worktree; belum merge/push/deploy. Bukti di [`DATA_IDENTITY_2026-12-02.md`](../evidence/DATA_IDENTITY_2026-12-02.md). |

## Keadaan requirement dan runtime yang diverifikasi

- SRS v0.7 adalah baseline yang sudah dikumpulkan menurut register revisi proyek Android. Register Android bertanggal 30 November dan kandidat SRS v0.8 ([DOCX](https://github.com/NDI05/0037_FinancialMobile/blob/main/docs/specifications/PAM_SRS_v0.8_Personal_Finance.docx), [PDF](https://github.com/NDI05/0037_FinancialMobile/blob/main/docs/specifications/PAM_SRS_v0.8_Personal_Finance.pdf)) menyimpan pekerjaan revisi masuk. Keduanya bukan bukti kode, acceptance, atau persetujuan final.
- Backend Go pada `54618f9` masih menyediakan akun/password di `POST /v1/accounts`, sesi email/password di `POST /v1/sessions`, dan penghapusan yang meminta password reauthentication. Google SSO bersifat tambahan. Karena itu, Google-only dan verifikasi ulang penghapusan via Google **belum diterapkan** di backend ini.
- Source saat ini belum memodelkan bank pilihan pada transaksi (`bank_id`/`bankId` tidak ditemukan pada kode store/HTTP yang ditinjau); belum ada API widget atau notifikasi transaksi yang menerapkan rancangan v0.8. Jangan menyebut kebutuhan tersebut selesai.
- Gmail polling 15 menit adalah jalur default yang didokumentasikan untuk proses backend aktif; Pub/Sub hanya mode rollback opt-in. Gmail live/UAT dan keadaan provider di host harus diverifikasi ulang sebelum klaim saat ini.
- File API v0.4 yang lama adalah draf review, bukan kontrak terkini yang lengkap. Perilaku aktual harus dibandingkan dengan handler, test, migrasi, dan kontrak endpoint yang berlaku.

## Pemeriksaan dokumentasi

Pemeriksaan yang dilakukan berupa inspeksi `git ls-files`, source Go, kontrak, dan link Markdown lokal setelah relokasi. Tes kode, build, UAT, serta deployment **tidak dijalankan** karena perubahan hanya berupa dokumentasi. Pemeriksaan YAML dan filter jalur deploy lulus. Push dokumentasi melewati workflow deploy otomatis; manual dispatch tetap tersedia.
