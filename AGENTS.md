# PAM backend — instruksi kerja

## Batas repo

- Repo ini memiliki source runtime Go PAM (`cmd/`, `internal/`), SQL migrations, scripts, deploy artifacts, CI, dan docs.
- Perilaku backend ditentukan bersama oleh kode, test, migrasi, dan kontrak endpoint yang masih berlaku. Proposal SRS/Markdown bukan bukti implementasi.
- Keputusan produk disimpan di dokumen product/spec; jangan mencampur laporan ke source.
- SRS Android v0.7 adalah baseline yang sudah dikumpulkan. Register dan kandidat SRS v0.8 adalah scope revisi masuk sampai pemilik mengesahkan revisi formal. Jangan mengklaim fiturnya sudah tersedia hanya karena tercantum di dokumen.
- Sebelum mengubah runtime atau otomasi delivery, baca source/workflow yang terdampak. Perubahan dokumentasi saja tidak mengubah kode, cache, `.env*`, database, atau perilaku deploy.

## Git dan otorisasi pemilik

- Arahan pemilik (22 November 2026): setelah setiap commit yang diotorisasi pada branch kerja, segera push commit itu ke branch yang sama di `origin` dan verifikasi ref remote. Jangan force-push dan jangan stage WIP yang tidak terkait.
- Branch baru selain `main` dihapus lokal dan remote hanya setelah pekerjaannya masuk ke target yang diotorisasi dan hasil integrasi sudah diverifikasi. Lepaskan worktree bersih dahulu dan amankan semua WIP unik. `main` dikecualikan dari aturan cleanup.
- Otorisasi push tidak mengotorisasi merge atau deployment. Merge, deploy, perubahan data produksi, dan migrasi nyata memerlukan instruksi pemilik terpisah.
- Tinjau diff dokumentasi secara konkret sebelum commit/push.

## Peta dokumentasi

- Mulai dari [`README.md`](README.md) untuk setup, batas kode saat ini, dan tautan.
- Mandat role: [`docs/agents/`](docs/agents/README.md).
- Cakupan produk dan change request: [`docs/product/`](docs/product/README.md).
- Kontrak dan spesifikasi: [`docs/specifications/`](docs/specifications/README.md).
- Arsitektur dan panduan operasi: [`docs/architecture/`](docs/architecture/README.md), [`docs/operations/`](docs/operations/README.md).
- Progres, sprint, delivery, review, dan evidence: [`docs/reports/`](docs/reports/README.md). Catat tanggal, commit/profil bila tersedia, hasil, dan gate PASS/PARTIAL/FAIL/NOT RUN.
- Draft dan catatan historis: [`docs/archive/`](docs/archive/README.md).

## Peran dan laporan

- Pisahkan tanggung jawab PM, SE, QA, dan auditor. Gunakan panduan role yang sesuai; auditor tidak boleh menganggap hasil self-report sebagai bukti independen.
- Untuk implementasi, catat path yang berubah, perilaku, dan verifikasi yang benar-benar dilakukan. Jangan menjalankan tes kecuali diminta tes atau verifikasi.
- Di akhir pekerjaan, perbarui [`PROGRESS.md`](docs/reports/progress/PROGRESS.md) dan [`SPRINTS.md`](docs/reports/sprints/SPRINTS.md). Laporan hanya mencatat keadaan yang diamati; laporan tidak mengotorisasi merge/deploy.
- Pertahankan link yang stabil setelah dokumen dipindahkan. Tandai proposal historis sebagai historis, jangan menulis ulang klaim lamanya seolah-olah keadaan sekarang.
- Jangan menaruh kredensial, data transaksi mentah, Gmail message ID, atau pengenal pribadi dalam dokumen, screenshot, atau laporan.
