## Progres mingguan (Weekly Progress)

> Detail sprint adalah snapshot pada masa commit terkait; untuk status terkini gunakan README dan log harian.
> **Direkonstruksi dari riwayat Git** — minggu dihitung Senin–Minggu, tanggal **WIB**. Riwayat
> repo ini dimulai 21 November 2026 dan berdiri sendiri sejak 24 November 2026. Status tiap poin
> dibedakan: *diimplementasikan*, *lulus uji*, *parsial*, atau *direncanakan*. Commit klien Android
> ditautkan ke [repo Android](https://github.com/NDI05/0037_FinancialMobile) dan disebut asalnya;
> detail per tanggal ada di [log harian Android](https://github.com/NDI05/0037_FinancialMobile/blob/main/docs/reports/progress/PROGRESS_DAILY.md).

### 🗓️ Minggu 1 (16–22 November 2026)

Backend Go lahir sebagai irisan di repo Android (`backend-go/`) pada 21 November; commit 21–22
November di bawah adalah riwayat awal yang kemudian diekstrak ke repo ini.

- **Irisan backend Go: JWT, CRUD keuangan, dan bukti interop** ([d26923e](https://github.com/NDI05/0037-Backend-Financial/commit/d26923e), [0ea143e](https://github.com/NDI05/0037-Backend-Financial/commit/0ea143e)). Struktur Gin/config/logging, auth JWT + refresh, transaksi/kategori/ringkasan, impor, dan penghapusan data; temuan review C1 ditutup dan bukti interop dengan klien disiapkan. *Status: lulus uji Go saat itu.*
- **Guard impor per bulan job dan penutupan temuan checkpoint C1** ([e70c481](https://github.com/NDI05/0037-Backend-Financial/commit/e70c481), [4c5b0e5](https://github.com/NDI05/0037-Backend-Financial/commit/4c5b0e5)). Kandidat impor di luar bulan job ditolak; temuan R2–R5 ditutup. *Status: lulus uji.*
- **Kegagalan akuntansi tidak boleh terbit, dan log bebas token/path mentah** ([ada5355](https://github.com/NDI05/0037-Backend-Financial/commit/ada5355), [6726835](https://github.com/NDI05/0037-Backend-Financial/commit/6726835)). Job gagal ditampilkan apa adanya (bukan sukses palsu); receipt token dan raw request path tidak pernah dicatat. *Status: lulus uji.*
- **Batas klasifikasi Azure bertipe + consent AI_CATEGORIZATION** ([6d9be5a](https://github.com/NDI05/0037-Backend-Financial/commit/6d9be5a)). Payload dibatasi allowlist, prompt/output divalidasi, dan consent terpisah dari consent AI processing. *Status: lulus uji kontrak.*
- **Job kategori durable, cache owner-scoped, dan apply hasil** ([0eeba4f](https://github.com/NDI05/0037-Backend-Financial/commit/0eeba4f)). Antrean job, cache per owner, dan penerapan kategori dengan provenance tanpa menimpa koreksi pengguna. *Status: diimplementasikan; recovery disempurnakan hari berikutnya.*
- **Anggaran bulanan global, ledger reservasi, provenance LLM, dan klaim job** ([5d23847](https://github.com/NDI05/0037-Backend-Financial/commit/5d23847), [6281b34](https://github.com/NDI05/0037-Backend-Financial/commit/6281b34)). Settlement idempoten, binding provenance benar, dan lease job durable. *Status: lulus uji.*
- **Pre-flight input, retry terbatas, recovery worker, dan coalescing** ([1388170](https://github.com/NDI05/0037-Backend-Financial/commit/1388170)). Job tidak memanggil provider untuk input tak layak; job macet dipulihkan; permintaan ganda digabung. *Status: lulus uji.*

### 🗓️ Minggu 2 (23–29 November 2026)

Minggu berjalan dengan perubahan hingga **Rabu 25 November 2026**. Pada 24 November backend
dipisahkan menjadi repository ini (lihat [catatan migrasi](../../archive/migrations/GO_BACKEND_MIGRATION.md)).

- **Kategorisasi setelah backfill dan batas tanggal manual** ([77d3ef3](https://github.com/NDI05/0037-API-FinancialMobile/commit/77d3ef3)). Antrean kategorisasi awal menunggu backfill lengkap. API menolak penambahan transaksi bertanggal masa depan dan mempertahankan hasil untuk retry identik yang sebelumnya sudah tersimpan. Tes Go lulus di 11 paket, beserta vet dan build.

- **Koreksi kategori pengguna mengalahkan classifier, antrean otomatis target 2 jam** ([66c0f8a](https://github.com/NDI05/0037-Backend-Financial/commit/66c0f8a), [3b1cc99](https://github.com/NDI05/0037-Backend-Financial/commit/3b1cc99), [96de52f](https://github.com/NDI05/0037-Backend-Financial/commit/96de52f), [c6fde5d](https://github.com/NDI05/0037-Backend-Financial/commit/c6fde5d)). Hasil dipetakan lewat `caseId`, orphan disapu atomik, lease di-fence, dan antrean kategori berjalan otomatis dengan indikator pembaruan. *Status: lulus uji + bukti runtime saat itu.*
- **Kontrak server S2.4: paging, revisi, dan coverage ringkasan** ([edab1c6](https://github.com/NDI05/0037-Backend-Financial/commit/edab1c6)). Halaman/revisi transaksi dan `coverage` ringkasan (COMPLETE/PARTIAL/EMPTY/FAILED) menjadi kontrak resmi klien. *Status: lulus uji kontrak.*
- **API lampiran dan administrasi (S4) — riwayat, kini pensiun** ([266ee7f](https://github.com/NDI05/0037-Backend-Financial/commit/266ee7f), [1087d82](https://github.com/NDI05/0037-Backend-Financial/commit/1087d82), [5e4fc19](https://github.com/NDI05/0037-Backend-Financial/commit/5e4fc19)). Metadata lampiran, akun admin/undangan/audit, dan CLI provisioning sempat dibangun untuk S4; **CR-008 (SRS v0.7) mengeluarkan ketiganya dari jalur aktif** dan rutenya dihapus kemudian ([1d020bc](https://github.com/NDI05/0037-Backend-Financial/commit/1d020bc)) dengan tabel/data tetap dipertahankan. *Status: historis; pensiun.*
- **Repo Go berdiri sendiri** ([327d876](https://github.com/NDI05/0037-Backend-Financial/commit/327d876)). Source diekstrak dari `0037_FinancialMobile` path `backend-go/` pada commit sumber [cd0f91a](https://github.com/NDI05/0037_FinancialMobile/commit/cd0f91a) (Android; commit [70d1535](https://github.com/NDI05/0037_FinancialMobile/commit/70d1535) adalah langkah pemindahan yang menghapus path itu), 32 commit riwayat dipertahankan; sejak commit ini repo Go berdiri sendiri. *Status: selesai; parity P1–P7 PASS.*
- **Gmail API: store, klien MIME/parser Livin, OAuth PKCE, dan rute** ([249dcb9](https://github.com/NDI05/0037-Backend-Financial/commit/249dcb9), [273fd88](https://github.com/NDI05/0037-Backend-Financial/commit/273fd88), [0d124d4](https://github.com/NDI05/0037-Backend-Financial/commit/0d124d4), [eae4903](https://github.com/NDI05/0037-Backend-Financial/commit/eae4903)). Koneksi Gmail, state OAuth, push event, job sync, worker backfill/delta bergulir, serta rute connect/status/disconnect; push Pub/Sub hanya opt-in rollback. *Status: lulus uji + UAT fixture.*
- **Retensi setahun WIB dan pembersihan CR-005** ([a05994c](https://github.com/NDI05/0037-Backend-Financial/commit/a05994c), [f1625b5](https://github.com/NDI05/0037-Backend-Financial/commit/f1625b5), [aa24518](https://github.com/NDI05/0037-Backend-Financial/commit/aa24518)). Jendela finansial bergulir 12 bulan + bulan tertua parsial, clamp 29 Feb, sweep REPORT_ONLY/DELETE dengan audit, dan guard lampiran/import-job. *Status: lulus uji; `RETENTION_DELETE_ENABLED` tetap OFF sampai keputusan pemilik.*
- **Routing bulan transaksi, reset ganti mailbox, dan merge lintas sumber** ([85f8c28](https://github.com/NDI05/0037-Backend-Financial/commit/85f8c28)). Transaksi ditempatkan di bulan event, koneksi Gmail baru me-reset cursor dengan benar, dan duplikat lintas sumber dicegah. *Status: lulus uji.*
- **Polling 15 menit sebagai default + sync manual durable** ([79d045d](https://github.com/NDI05/0037-Backend-Financial/commit/79d045d), [00d23b8](https://github.com/NDI05/0037-Backend-Financial/commit/00d23b8), [7a83267](https://github.com/NDI05/0037-Backend-Financial/commit/7a83267), [c0041a3](https://github.com/NDI05/0037-Backend-Financial/commit/c0041a3)). Kontrak v2 (202/429/409/503), fake-provider untuk dev, recovery `history.list` 404, dan target 2 jam untuk antrean kategori; Pub/Sub + `users.watch` menjadi rollback opt-in. *Status: lulus uji + QA E2E 82/82.*
- **Google SSO backend** ([0a89611](https://github.com/NDI05/0037-Backend-Financial/commit/0a89611), [e51173f](https://github.com/NDI05/0037-Backend-Financial/commit/e51173f), [2500ddd](https://github.com/NDI05/0037-Backend-Financial/commit/2500ddd), [71013f5](https://github.com/NDI05/0037-Backend-Financial/commit/71013f5)). Identitas Google + nonce sekali pakai (migrasi 021), verifier RS256/JWKS dengan cache dan throttle refetch, endpoint nonce/login/link, tanpa pembuatan akun otomatis. *Status: lulus uji + login Google nyata di HP (24 Nov).*
- **Parser Livin produksi diperbaiki dari data live** ([5df6be6](https://github.com/NDI05/0037-Backend-Financial/commit/5df6be6), [c98527b](https://github.com/NDI05/0037-Backend-Financial/commit/c98527b), [e19477b](https://github.com/NDI05/0037-Backend-Financial/commit/e19477b), [c69cf57](https://github.com/NDI05/0037-Backend-Financial/commit/c69cf57)). Label stacked dan bulan Indonesia dikenali, nama usaha diambil dari `Penerima` (bukan PAN/baris field), dan baris referensi tanpa titik dua tidak lagi dijembatani prosa. *Status: lulus uji + Gmail live **914 transaksi unik / 12 dari 12 bulan**, 0 duplikat.*
- **SRS v0.7/CR-008: pensiun anggaran, lampiran, administrasi** ([1d020bc](https://github.com/NDI05/0037-Backend-Financial/commit/1d020bc), [76b2664](https://github.com/NDI05/0037-Backend-Financial/commit/76b2664)). Rute `/v1/admin/*`, `/v1/attachments*`, `/v1/budget-plans*`, dan `/v1/budgets` dihapus dari mux sehingga **404 untuk semua method** dengan token valid; tabel, baris, dan 21 migrasi tetap utuh. Tes FR-67 (late-result discard) dan FR-69 (provenance/invalidation) ditambahkan. *Status: lulus uji; kompatibilitas data dipertahankan.*
- **Batas provider nyata, kontrak undangan, dan coverage analisis** ([1d41f72](https://github.com/NDI05/0037-Backend-Financial/commit/1d41f72), [2e6fdea](https://github.com/NDI05/0037-Backend-Financial/commit/2e6fdea), [dd5bc88](https://github.com/NDI05/0037-Backend-Financial/commit/dd5bc88)). Panggilan provider dibatasi 4 per jendela 2 jam, kontrak undangan disamakan dengan perilaku aktual, dan payload analisis menerima `coverage` EMPTY/FAILED. *Status: lulus uji; gate final `go vet/build/test` bersih (11 paket).*
- **Dokumen kontrak pasca-audit** ([1da82ec](https://github.com/NDI05/0037-Backend-Financial/commit/1da82ec)). Batas lampiran ditandai historis karena modulnya pensiun; kontrak API tetap menjadi acuan klien. *Status: selesai.*
- **Satuan nominal impor Gmail diperbaiki dari laporan pemilik** ([d42d7c4](https://github.com/NDI05/0037-Backend-Financial/commit/d42d7c4)). Parser Livin mengembalikan rupiah utuh padahal kontrak API dan klien memakai minor IDR (1/100 rupiah), sehingga transaksi hasil impor email tampil 100x lebih kecil; fixture fake ikut menutupi bug karena mencetak nilai minor seolah rupiah. Parser `gmail-livin-v3` kini mengembalikan minor eksak (sen dipertahankan), fixture mencetak rupiah+sen, dan migrasi **022** memperbaiki sekali jalan 915 baris `EMAIL` pada DB UAT lokal (baris `MANUAL` tidak disentuh) sambil menaikkan revisi bulan agar cache ringkasan tidak basi. *Status: lulus vet + 11 paket tes + E2E fake-provider; audit independen PASS 0 P0/P1 (tindak lanjut: tes migrasi mencakup `ON CONFLICT` + idempotensi buka-ulang, [68f1ba4](https://github.com/NDI05/0037-Backend-Financial/commit/68f1ba4), CI success); diterapkan ke UAT lokal, deployment produksi belum.*
- **Azure penuh untuk Analisis + Kategorisasi di UAT lokal** (tanpa perubahan kode; profil env). Pagar biaya/token diverifikasi: cache idempotensi tidak memanggil provider kedua kali, cap token+timeout, plafon harian analisis/klasifikasi, gate consent. Bukti di repo Android: [bukti Azure di repo Android](https://github.com/NDI05/0037_FinancialMobile/blob/main/docs/evidence/AZURE_FULL_OPTIMIZATION_2026-11-25.md). *Status: lulus smoke Azure nyata (565 token ≈ USD 0,000155/analisis); provider fake tetap untuk harness/CI.*
- **Artefak deploy host gratis (Docker/Render/VM)** ([0b09664](https://github.com/NDI05/0037-API-FinancialMobile/commit/0b09664)). `Dockerfile` multi-stage statis non-root, `.dockerignore`, Blueprint Render free (Turso eksternal; Gmail/Azure mati default), plus `deploy/free-host/` (systemd + Caddy TLS + firewall) untuk VM Ubuntu OCI/GCP Always Free. *Status: image dibangun dan smoke `/healthz`/`/readyz` 200; CI success (run `45574878205`); deploy nyata NOT RUN sampai akun/VM pemilik.*


## Sprint dokumentasi aktif — 30 November 2026 WIB

| Area | Hasil | Status |
|---|---|---|
| Dokumentasi backend | Memindahkan panduan, kontrak, perubahan produk, catatan arsitektur, arsip, evidence, dan runbook host ke `docs/` berdasarkan jenisnya. | PASS dokumentasi. |
| Routing peran | Menambahkan mandat PM, SE, QA, dan auditor yang terpisah di `docs/agents/`. | PASS dokumentasi. |
| Laporan | Membuat log progres harian, ringkasan sprint, serta route delivery/review/evidence terpisah dari README dan source. | PASS dokumentasi. |
| Batas requirement | Menjelaskan bahwa SRS v0.7 adalah baseline yang dikumpulkan, sedangkan revisi v0.8 dari register Android masih masuk sebagai kebutuhan; fitur yang belum didukung Go tetap berstatus belum diimplementasikan. | Kandidat tersedia untuk review; implementasi dan acceptance v0.8 masih terbuka. |
| Verifikasi perubahan | Pemeriksaan tautan dan YAML lulus. Filter deploy otomatis melewati perubahan dokumen; source runtime, skema, dan data tetap di baseline. | Selesai. |

Gate runtime, UAT Google/Gmail/Azure, migrasi/deletion data, penerimaan fitur v0.8, dan deployment **tidak dijalankan** dalam pekerjaan dokumentasi ini.

## Sprint bank onboarding data — 3 Desember 2026 WIB

| Area | Hasil | Status |
|---|---|---|
| Skema dan katalog | Migrasi `023`–`029` menambah `registration_completed_at`, scope sesi, katalog 34 bank, `user_banks`, sumber impor, dimensi bank transaksi/ringkasan/analisis, dan tabel notifikasi. | PASS test fresh dan upgrade `022`. |
| Onboarding | `CompleteOnboarding` atomik dengan replay idempoten, guard bank aktif terakhir, dan isolasi pemilik. | PASS test store dan HTTP. |
| Scope sesi | JWT membawa `scope`; route onboarding-safe dipisahkan dari route finance/Gmail/AI/penghapusan. | PASS test onboarding, Google, dan password. |
| Bukti | `build`, `vet`, dan test tiga paket PASS pada `69b7bb1`; detail di `docs/reports/evidence/DATA_IDENTITY_2026-12-02.md`. | Selesai di worktree; belum merge/push/deploy. |

## Sprint Domain API — 3 Desember 2026 WIB

| Area | Hasil | Status |
|---|---|---|
| Transaksi | `bankId`/`methodCode` pada create/get/list/patch; `MANUAL` wajib bank aktif milik owner; filter dan cursor bank-aware; trigger error dipetakan ke 400. | PASS test store/HTTP. |
| Ringkasan | `ComputeSummaryForBank`, `PUT/GET ?bankId=`, payload tersimpan per bank, dan `previousMonth` dengan scope bank yang sama. | PASS test HTTP. |
| Analisis | Snapshot, cache, idempotensi, record, dan `GET ?bankId=` memakai dimensi bank; request tanpa bank tetap all-bank legacy. | PASS test HTTP. |
| Penghapusan | Akun dengan identitas Google tertaut wajib `googleIdToken` + nonce yang cocok; password fallback hanya untuk akun legacy/SSO nonaktif. | PASS test HTTP dengan JWKS lokal. |
| Notifikasi | Preferensi opt-in default mati, registrasi perangkat idempoten, token tersegel, event/delivery hanya untuk batch delta yang dikomit, retry idempoten. | PASS test store/HTTP; transport FCM NOT RUN. |
| Widget | Kontrak data per bank dan aturan penyimpanan privat didokumentasikan; tidak ada entity backend baru. | Dokumen PASS; render Android NOT RUN. |
| Bukti | `build`, `vet`, `test ./...` PASS pada `feat/fm-domain`; detail di `docs/reports/evidence/DOMAIN_API_2026-12-03.md`. | Selesai di worktree; belum merge/push/deploy. |

## Sprint QA integrasi dan OpenAPI — 3 Desember 2026 WIB

| Area | Hasil | Status |
|---|---|---|
| Acceptance | Daftar tanpa bank diblokir, completion idempoten, login langsung Beranda, isolasi bank, deletion + receipt, dan FR-53 throttle login Google lulus test HTTP. | PASS lokal. |
| Migrasi | Fresh 29 migrasi/34 katalog/5 source; upgrade `022` mempertahankan 2 transaksi/6.912 minor, 0 bank tebakan, ciphertext ringkasan identik, FK bersih. | PASS. |
| Kontrak | OpenAPI 3.0.3 di-embed, `/openapi.json` + `/docs`, 48 path cocok dengan `server.go`, Redocly 0 error, Swagger UI 61 operasi. | PASS. |
| Traceability | Matrix T01–T13 dan gate acceptance ditulis dengan status PASS/PARTIAL/NOT RUN; ERD/data dictionary dibuat dari skema termigrasi. | Selesai. |
| Bukti | `build`, `vet`, `test ./...` PASS pada worktree `fm-qa`; detail di `docs/reports/evidence/QA_ACCEPTANCE_2026-12-03.md`. | Backend lokal PASS; provider/device/produksi NOT RUN. |

## Sprint integrasi akhir — 3 Desember 2026 WIB

| Area | Hasil | Status |
|---|---|---|
| Merge | Data `18a23f7` + tindak lanjut `0a90719`, Gmail `7fc37fb`, Domain `2042ca2`, QA `25537bc` masuk berurutan. | Selesai di branch integrasi. |
| Verifikasi ulang | `build`, `vet`, `test ./...` PASS pada `0a90719`; migrasi fresh/upgrade `022` dan OpenAPI/Swagger PASS. | PASS lokal. |
| Handoff | Traceability, ERD/data dictionary, OpenAPI, dan laporan integrasi tersedia; gate eksternal dinyatakan NOT RUN. | Selesai. |
| Identitas | Inventaris label `PAM`, `com.pam.recap`, `pam://gmail`, modul/binary/JWT/deploy, dan dampak rename; tidak ada perubahan identitas. | Selesai; rename menunggu keputusan pemilik. |
| Batas | Tidak ada merge ke `main`, deploy, atau perubahan database produksi. | Menunggu otorisasi pemilik. |

## Sprint tindak lanjut v0.3 — 3 Desember 2026 WIB

| Area | Hasil | Status |
| --- | --- | --- |
| OI-25 | Impor memakai total terdebit tervalidasi; fingerprint tetap pokok; audit principal/fee/total/`amountBasis`; fee tidak menjadi transaksi kedua. | PASS test fixture dan store/import. |
| OI-33 | Bank terreferensi dapat diarsipkan dengan riwayat utuh; nama `Bank Lain` tetap dapat diubah; bank aktif terakhir diblokir. | PASS test store eksplisit. |
| Cache dan coverage | Dependency hash menerima scope bank dan tidak lagi memuat budget; coverage bank manual-only `PARTIAL`/`EMPTY`; bank dengan source aktif memakai import-job bersama. | PASS test store. |
| FCM dan issuer | Delivery durable, FCM HTTP v1, retry berbatas, pembatalan token permanen, teks hanya jumlah transaksi; `.env.example` `JWT_ISSUER=pam-api`. | PASS fake/`httptest`; live provider NOT RUN. |
| Android | Daftar onboarding, gate `needsOnboarding`, token swap pada refresh family, `bankId`/`methodCode`, ringkasan/analisis per bank, entry manual wajib bank untuk sesi server. | PASS compile + 650/650 debug unit; device UAT NOT RUN. |
| Penutupan data | Migrasi forward `032` menahan Jago TRANSFER dan QRIS; fresh/upgrade berakhir 32 migrasi, 5 source aktif, FK bersih, boot kedua no-op; audit OI-25 live NOT RUN dengan re-run sintetis 2 kandidat/3 dikecualikan; konfigurasi minimum FCM/Turso/Azure terdokumentasi. | PASS lokal; data nyata, staging, dan deploy NOT RUN. |
| Batas | Backend `fb511cd` plus lane penutupan data di `feat/finance-mobile-v03`; Android `3a02e61` di `main`; remote ref diverifikasi. | Merge/deploy/migrasi produksi NOT RUN. |

Bukti: [`FOLLOWUP_V03_2026-12-03.md`](../evidence/FOLLOWUP_V03_2026-12-03.md).

## Sprint penutupan P0 bentuk asli Jago — 3 Desember 2026 WIB

| Area | Hasil | Status |
| --- | --- | --- |
| Pembuka asli | `jagoCompletionLinePattern` menerima pembuka persis `Thank you for trusting Jago!` dan lanjutan persis `and here are the details:`; sampel asli lokal menjadi `PARSED`/`TRANSFER`/`DEBIT`. | PASS lokal. |
| Blok pembuka | Baris penyelesaian harus diikuti label tabel (atau `Transaction Summary` lalu label) dan `Amount` + `Transaction Date` dalam 16 baris; frasa berdiri sendiri di footer atau sebelum prosa tetap `status_unproven`. | PASS parser dan gerbang sumber. |
| Tabel bertumpuk | Label dan nilai pada baris terpisah dibaca untuk From/To/Amount/Transaction Date; layout lama `Label value` tetap didukung; nilai penerima yang diawali kata label tidak salah dibaca. | PASS fixture dan unit. |
| Biaya/total | Baris `Biaya`/`Total` bertumpuk diaudit sebagai pokok+biaya; impor memakai total sekali dan tidak membuat baris biaya. | PASS unit. |
| Penolakan | Rekening sendiri, VA, gagal, top-up, nominal ambigu, dan frasa di luar blok pembuka menghasilkan nol transaksi dengan alasan stabil masing-masing. | PASS parser→database. |
| Replay | Message ID Gmail yang sama tetap satu baris; salinan dengan ID baru tetap dua baris dan tercatat sebagai batasan templat tanpa referensi. | PASS; batasan terdokumentasi. |
| Verifikasi | `build`, `vet`, `test ./... -count=1`, fresh/upgrade 32 migrasi, dan OpenAPI PASS; Android `bca25ba` compile + 694 debug/703 assessment PASS. | PASS lokal. |
| Hold | `032` tetap menahan Jago TRANSFER dan QRIS; tidak ada aktivasi baru. | PASS; live NOT RUN. |
| Batas | OAuth Gmail live, FCM/device, Azure, Turso, UAT perangkat, merge/deploy, dan data produksi belum dijalankan. | Menunggu akses/otorisasi. |

Bukti: [`GMAIL_JAGO_FOLLOWUP_2026-12-03.md`](../evidence/GMAIL_JAGO_FOLLOWUP_2026-12-03.md), [`DATA_FOLLOWUP_2026-12-03.md`](../evidence/DATA_FOLLOWUP_2026-12-03.md), dan [Android closure](https://github.com/NDI05/0037_FinancialMobile/blob/main/docs/reports/evidence/ANDROID_CLOSURE_2026-12-03.md).

## Sprint kesiapan backend Android — 3 Desember 2026 WIB

| Area | Hasil | Status |
| --- | --- | --- |
| Profil rilis | `APP_ENV=production` wajib Google SSO, menolak password, dan rute password menjawab `404`; runtime produksi diuji. | PASS |
| Counter DELTA | Impor delta mengisi `seen/imported/duplicate/skipped` pada `gmail_sync_jobs`; replay tetap satu baris. | PASS + tes regresi |
| Gmail delta | Fake provider: baseline Rp102.500, satu email baru menjadi Rp230.000, replay duplikat tanpa baris baru. | PASS; live BLOCKED `needs_reauth` |
| Coverage bank | Fixture BRI QRIS/sesama/antarbank + Mandiri BI-FAST: 4 email → Rp310.000; replay 4 duplikat. | PASS fixture; live NOT RUN |
| Jago TRANSFER | DB uji terisolasi: 1 impor Rp75.000 + 1 skip own-account; QRIS inactive; `032` tetap hold. | PASS uji; live NOT RUN |
| FCM server | Event setelah commit, durable queue, retry transien, pembatalan permanen, provider ref, payload count-only. | PASS fake/`httptest`; live NOT RUN |
| OI-25 | Snapshot schema 32 read-only: 1.655 baris, 0 kandidat, 0 perubahan, dua run identik. | PASS |
| Runtime API | `/openapi.json` 48 path/61 operasi, Swagger UI, auth/onboarding/bank lokal. | PASS lokal |
| Build | `build`, `vet`, `test ./... -count=1` PASS; tidak ada migrasi baru. | PASS |
| Batas | URL publik, deploy, Android device UAT, aktivasi Jago, dan data produksi belum dijalankan. | Menunggu otorisasi |

Bukti: [`BACKEND_ANDROID_READINESS_2026-12-03.md`](../evidence/BACKEND_ANDROID_READINESS_2026-12-03.md).

Panduan [uji API dan Swagger](../../specifications/contracts/FINANCE_MOBILE_V03_OPENAPI.md) mencatat profil rilis Google-only, contoh onboarding dan selisih base URL port 18094. Verifikasi dokumentasi tidak memperluas hasil uji provider.

## Sprint pemulihan notifikasi delta — 3 Desember 2026 WIB

| Area | Hasil | Status |
| --- | --- | --- |
| Penanda delta | `transactions.notification_eligible` diisi di transaksi insert yang sama oleh batch delta; backfill/recovery/manual/kredit tetap `0`. | PASS unit + migrasi fresh/upgrade `033` |
| Rekonsiliasi | Baris delta tanpa event dipulihkan setelah kegagalan tulis atau restart; event key, skip transaksi yang sudah ter-link, dan PK delivery membuat pass kedua no-op. | PASS unit + fake-provider + injeksi trigger |
| Klaim pengiriman | Lease `claimed_until` membuat satu worker menang saat drain paralel; lease kedaluwarsa dipulihkan sebagai retry. | PASS unit + 8 worker paralel |
| FCM | Klasifikasi token tidak terdaftar vs kegagalan sementara, retry berbatas, dan pembatalan permanen dipertahankan dari `e483d1f`. | PASS `httptest`; live NOT RUN |
| Migrasi | Fresh 33 migrasi; upgrade `032`→`033` aditif, data lama tidak eligible, 0 event retroaktif, FK bersih, boot kedua no-op. | PASS |
| Build | `gofmt` bersih, `build`, `vet`, dan `test ./... -count=1` PASS pada worktree `fm-se-backend`. | PASS |
| Batas | Migrasi `033` belum diterapkan ke database nyata; service account/token perangkat FCM, merge, push, dan deploy NOT RUN. | Menunggu akses/otorisasi |

## Sprint QRIS Gmail dan gerbang transfer — 3 Desember 2026 WIB

| Area | Hasil | Status |
| --- | --- | --- |
| Jago QRIS | Tabel issuer dengan urutan label audit, NSS `93600542`, dan status `Successful` adalah satu-satunya bentuk `PARSED`; QRIS lama, pembayaran generik, PAN asing, status gagal, dan tip nonnol ditahan dengan alasan stabil. | PASS sintetis; tip nonnol BLOCKED |
| Jago TRANSFER | Pembuka penyelesaian tervalidasi, tabel From/To/Amount/Date, status gagal/tertunda menang, rekening sendiri/VA/top-up/masuk/refund ditolak, nominal pokok+biaya sekali. | PASS sintetis |
| Mandiri/BRI | Mandiri QRIS/BI-FAST dan BRI QRIS/sesama/antarbank, termasuk bentuk inline, PASS parser→database; kontrol gagal/VA/pending/own-account menolak tanpa baris. | PASS sintetis |
| Metode | Metode BRI/Livin dibaca dari `Jenis Transaksi`/subjek lebih dulu; footer BI-FAST tidak menimpa QRIS; dua penanda spesifik ditahan `unsupported_method`. | PASS unit |
| Replay dan coverage | Replay delta `seen=1`/`imported=0`/`duplicate=1` tanpa perubahan baris/total; coverage Mandiri dan BRI masing-masing `COMPLETE` dengan hitungan sendiri. | PASS |
| Verifikasi | `gofmt`, `build`, `vet`, `test ./... -count=1`, dan `git diff --check` PASS. | PASS lokal |
| Hold | Jago QRIS dan TRANSFER tetap nonaktif; tidak ada migrasi aktivasi pada putaran ini. | Menunggu sampel/otorisasi |

Bukti: [`GMAIL_QRIS_SE_2026-12-03.md`](../evidence/GMAIL_QRIS_SE_2026-12-03.md).

## Callback Gmail di browser — 3 Desember 2026 WIB

- Mode browser menyelesaikan callback OAuth pada halaman HTTP dengan hasil yang dapat dibaca Safari. Android tetap memakai deep link.
- Build, vet, dan seluruh tes Go lulus. Smoke backend lokal mengembalikan OpenAPI dengan server relatif dan halaman HTML untuk state browser yang tidak valid.
- Pengujian berikutnya memerlukan persetujuan Google dari akun tester. Verifikasi status koneksi dan panggilan Gmail live pada sesi uji sebelum menghitung impor per bank.

## Validasi final dan serah terima — 3 Desember 2026 WIB

| Area | Hasil | Status |
| --- | --- | --- |
| Kandidat | `4c776dc` diuji dari salinan SQLite konsisten pada `127.0.0.1:18097`; listener `18090` tetap berjalan. | PASS |
| OAuth Gmail | `connected=true`, `needs_reauth=false`; replay dan DELTA memakai refresh token yang sama. | PASS |
| Backfill | 971 baris: Mandiri 824 QRIS + 104 BI-FAST; BRI 30 QRIS + 5 TRANSFER + 8 BI-FAST. | PASS |
| Replay Desember | 11 dilihat → 0 impor, 6 duplikat, 5 skip; baris/total tetap. | PASS |
| Replay Maret | 132 dilihat → 0 impor, 113 duplikat, 19 skip; BRI dan BI-FAST tidak bertambah. | PASS |
| BI-FAST | 112 baris, 112 fingerprint unik, 112 `source_ref_hash` unik; pokok+biaya sekali. | PASS |
| DELTA | `POST /v1/gmail/sync` → `202`; job `COMPLETE` 0/0/0/0 (siklus kosong). | PASS |
| FCM server | Rekonsiliasi, idempotensi, klaim lease, klasifikasi token, migrasi `032`→`033` PASS. | PASS |
| FCM live | Service account Firebase dan token perangkat belum tersedia. | NOT RUN |
| Jago live | 0 baris; QRIS/TRANSFER tetap `active=0`; parser/replay sintetis PASS. | BLOCKED |
| Build/kontrak | `gofmt`, `build`, `vet`, `test ./...`, migrasi, OpenAPI/Swagger, smoke produksi PASS. | PASS |
| Merge/deploy | `main` masih `dda75ba`; host UAT masih kode lama. | Menunggu otorisasi |

Bukti: [`FINAL_VALIDATION_4c776dc_2026-12-03.md`](../evidence/FINAL_VALIDATION_4c776dc_2026-12-03.md).

## Penutupan uji live tiga lane — 3 Desember 2026 WIB

| Area | Hasil | Status |
| --- | --- | --- |
| Kode terverifikasi | `4a2f871` (`feat/finance-mobile-live-closure`) menggabungkan lane Jago `13f1776`, FCM `ad54630`/`2222aea`, dan QA `80efdd0`. | PASS |
| QA final independen | `a76aca1` pada `feat/fm-live-qa`; seluruh gate build/vet/test/migrasi/OpenAPI/smoke dan verifikasi bukti Jago/FCM PASS; tanpa gate FAIL. | PASS |
| Jago QRIS | 8 baris Desember 2026, total 129.550.000 minor; replay 18/0/8/10; private matching 8/8; 148 baris tip tanpa tip > 0. | PASS teknis / BLOCKED tip |
| Jago TRANSFER | 16 baris November 2026, total 930.511.900 minor; replay 87/0/16/71; private matching 16/16; OI-25 dan pengecualian PASS. | PASS teknis / menunggu persetujuan |
| DELTA | 3 job baru `0/0/0/0` `COMPLETE` dalam 31 menit; 971 transaksi tetap; tidak ada email bank baru. | PASS siklus kosong / BLOCKED live |
| FCM/Android | 1 device aktif ber-token, preferensi enabled; 3 event `DELTA`, 3 delivery `SENT`; notifikasi generik channel `pam_transaction_new` tampil; restart, retry, dan klaim paralel PASS. | PASS live (pemicu sintetis) |
| Build/test/migrasi | `gofmt`, `build`, `vet`, `test ./... -count=1`, fresh/upgrade 33, 3 test OpenAPI, dan smoke 4 endpoint 200 PASS pada `4a2f871`. | PASS |
| Host UAT | `pam-70-153-86-163.sslip.io` masih `24d22ec`; health/readiness/OpenAPI/docs 200 dan OpenAPI identik. | PASS baseline |
| Merge/deploy | Push branch fitur hanya CI; merge `main` memicu `deploy-host`. | Menunggu otorisasi |

Bukti: [`LIVE_CLOSURE_2026-12-03.md`](../evidence/LIVE_CLOSURE_2026-12-03.md),
[`LIVE_JAGO_DELTA_2026-12-03.md`](../evidence/LIVE_JAGO_DELTA_2026-12-03.md),
[`LIVE_FCM_2026-12-03.md`](../evidence/LIVE_FCM_2026-12-03.md), dan
[`LIVE_QA_BASELINE_2026-12-03.md`](../evidence/LIVE_QA_BASELINE_2026-12-03.md).

## Aktivasi Jago dan FCM AC11 — 4 Desember 2026 WIB

| Area | Hasil | Status |
| --- | --- | --- |
| Migrasi | `034` mengaktifkan Jago QRIS/TRANSFER; `035` memberi scope bank pada job BACKFILL. Fresh 35 migrasi; upgrade `034`→`035` mempertahankan job legacy dan menolak duplikat. | PASS |
| Rescan akun lama | Salinan schema 33→35 memindai Jago per bank/bulan tanpa menyentuh cursor DELTA atau coverage Mandiri/BRI; restart tidak membuat job kedua. | PASS |
| Jago QRIS | 8 baris Desember 2026 = 129.550.000 minor; job bank 18/8/0/10 `COMPLETE`; private matching 8/8. | PASS teknis / BLOCKED tip |
| Jago TRANSFER | 16 baris November 2026 = 930.511.900 minor; job bank 87/16/0/71 `COMPLETE`; private matching 16/16. | PASS |
| Pengecualian Jago | 34 tes top-level, 93 PASS, 0 FAIL, 1 SKIP (sampel privat tidak diset). | PASS |
| DELTA | Siklus kosong `0/0/0/0` `COMPLETE`; tidak ada email bank asli baru. | PASS siklus kosong / BLOCKED live |
| FCM AC11 | Foreground/background/closed menampilkan teks generik; force-stop tidak tampil (delivery `SENT`); multi = satu notifikasi jumlah; opt-out dan izin ditolak tidak menampilkan; replay/restart/klaim paralel PASS. | PASS |
| Tap FR-106 | SystemUI meluncurkan `com.pam.recap.action.OPEN_TRANSACTIONS`; action yang sama membuka layar Transaksi setelah sesi valid. | PASS dengan catatan |
| Build/QA | `gofmt`, `build`, `vet`, `test ./... -count=1`, migrasi, OpenAPI, dan smoke 4 endpoint 200 PASS pada `73fcea3`. | PASS |
| Push/CI | Branch `02ef1ba` di-push; CI run `47173045060` PASS (`go vet`, `go test`, `go build`). | PASS |
| Merge/deploy | Status akhir ada di bagian **Penutupan kandidat rilis** di bawah: `main` `6e61da0`, deploy run `47260611852`, migrasi host PASS. | PASS |

Bukti: [`LIVE_JAGO_ACTIVATION_2026-12-04.md`](../evidence/LIVE_JAGO_ACTIVATION_2026-12-04.md),
[`LIVE_FCM_AC11_2026-12-04.md`](../evidence/LIVE_FCM_AC11_2026-12-04.md), dan
[`QA_RELEASE_READINESS_2026-12-04.md`](../evidence/QA_RELEASE_READINESS_2026-12-04.md).

## Penutupan kandidat rilis — 4 Desember 2026 WIB

| Area | Hasil | Status |
| --- | --- | --- |
| Kandidat dan CI | Runtime `003b924` + tes rescan Agustus `9ee246a`; Android `1154741`; CI run `47193966397` PASS (`go vet`, `go test`, `go build`). | PASS |
| HP fisik Xiaomi | `21061119AG` Android 13: daftar/login/consent/bank, dua transaksi manual, edit/hapus, cari/filter, pergantian akun, sesi berakhir kembali ke SignIn. | PASS |
| FR-106 | Action `OPEN_TRANSACTIONS` membuka layar Transaksi saat background dan cold start. | PASS |
| Defect | Edit transaksi manual `500` diperbaiki (merchant manual = metadata); sesi backend berakhir kini mengakhiri sesi lokal; copy empty-state diperbaiki. | PASS setelah fix |
| Migrasi dan retensi | Fresh 35; upgrade `033`→`035` dan `034`→`035`; boot kedua no-op; data UAT, cursor DELTA, dan 827 job DELTA tetap; 2 job Agustus `COMPLETE`; tes rescan Agustus PASS. | PASS |
| QRIS bertip | Parser menahan tip positif (`UNRESOLVED`/`FeeTotalMismatch`, nominal 0, tanpa baris). | PASS penolakan |
| DELTA | Siklus kosong `0/0/0/0` `COMPLETE`; tidak ada email bank baru. | PASS siklus kosong / BLOCKED live |
| FCM host | `FCM_ENABLED` tidak diset, kredensial pengirim dan registrasi perangkat tidak ada; `GMAIL_ENABLED=true` dengan 2 koneksi `needs_reauth`. | BLOCKED |
| Merge `main` | Fast-forward `24d22ec..6e61da0`; `main` sekarang `6e61da0`. | PASS |
| Deploy host | Run `47260611852` (`workflow_dispatch`) pada `6e61da0`; `deployed_ok`; endpoint publik 200. | PASS |
| Migrasi host | Schema 35; `bank_id` dan indeks scope ada; Jago 2/2 aktif; source 7/7 aktif. | PASS |
| Verifikasi host | 1.619 transaksi/4 user/79 import job/0 bank; 827 DELTA; 2 job Agustus; `integrity=ok`; binary host sama dengan build bersih `6e61da0`. | PASS |
| Backup pra-migrasi | `pre-035-20261203T190142Z.db` ada; SHA-256 `6749315e…1db8`. | PASS |

Bukti: [`QA_RELEASE_READINESS_2026-12-04.md`](../evidence/QA_RELEASE_READINESS_2026-12-04.md),
[`LIVE_JAGO_ACTIVATION_2026-12-04.md`](../evidence/LIVE_JAGO_ACTIVATION_2026-12-04.md), dan
[`LIVE_FCM_AC11_2026-12-04.md`](../evidence/LIVE_FCM_AC11_2026-12-04.md).

Sisa gate rilis: satu email bank asli untuk membuktikan DELTA live, konfigurasi FCM host, dan
reautentikasi Gmail host. Merge/deploy/migrasi host sudah PASS; tidak ada rollback.

### Verifikasi QA independen — 4 Desember 2026 WIB

Verifikasi ulang host pada 07:23Z–07:45Z mengubah status gate pagi:

| Gate | Status terbaru | Bukti ringkas |
| --- | --- | --- |
| Gmail tester | **PASS** | `connected=true`, `needs_reauth=false`, 39 BACKFILL `COMPLETE`, 13/13 bulan. |
| Jago QRIS host | **PASS** (46 email ditahan) | 102 / 1.778.565.900; 102/102 cocok; 102/102 tip nol. |
| Jago Transfer host | **PASS** (3 email ditahan) | 160 / 14.880.421.400; 160/160 cocok; tanpa baris biaya/ganda. |
| Replay no-growth | **PASS**; duplikat Jago **NOT RUN** | 202; job `0/0/0/0`; total tetap 1.255 / 52.244.871.000. |
| Konsistensi Mandiri | **PASS** (baris lama) | BI_FAST 104 / 28.034.502.500; QRIS 12 / 161.063.200 tidak berubah. |
| DELTA email asli | **FAIL** (fix siap, host belum deploy) | 5 siklus kosong PASS; 4 notifikasi Mandiri `06:16–07:41Z` tidak masuk ledger. Akar masalah adapter history Gmail ditemukan dan diperbaiki di kode dengan tes regresi. |
| FCM host | **BLOCKED**; AC11/FR-106 **NOT RUN** | 0 key `FCM_*`; 0 device aktif; 0 event/delivery/preferensi. |

Bukti: [`QA_RELEASE_READINESS_2026-12-04.md`](../evidence/QA_RELEASE_READINESS_2026-12-04.md) §14.
Tindakan pemilik: setujui deploy/restart dan pemulihan sempit empat email DELTA, sediakan
kredensial FCM dan device aktif, serta build/install APK Xiaomi dengan `PAM_FIREBASE_*` dan URL
host. Akar masalah DELTA: `GoogleProvider.History` membaca `messagesAdded[].id`, padahal Gmail
mengirim `messagesAdded[].message.id`; perbaikan dan dua tes regresi ada di worktree, host masih
binary lama `6e61da0`.

### Penutupan DELTA dan FCM host — 4 Desember 2026 WIB (11:32Z–11:57Z)

| Gate | Status | Bukti ringkas |
| --- | --- | --- |
| Deploy parser fix | **PASS** | Binary `b8c4dd20…67400`; backup `pam-api.pre-parser-fix`; service `11:32:35Z`; health/ready 200; OpenAPI `8c47632b…1739`; schema 35. |
| Akar masalah kedua DELTA | **PASS** | Label `Jam` tidak dikenali; tes regresi gagal `00:00 WIB`, lulus `13:26:15 WIB`; suite penuh PASS. |
| Pemulihan DELTA | **PASS** | `gsj_753daebd…1ea4` `seen=15/imported=3/duplicate=0/skipped=12`; total 1.258 / 52.278.171.000; tiga QRIS dikoreksi ke `06:26:12Z`, `07:37:33Z`, `07:41:31Z`. |
| Email bank baru | **PASS** | Mandiri QRIS `11:56:07Z` tepat satu baris, 20.000.000 minor, metode QRIS; Jago QRIS `11:33:00Z` tepat satu baris, 1.500.000 minor. |
| Replay dedupe | **PASS** | Final `seen=21/imported=0/duplicate=5/skipped=16`; total tetap **1.260 / 52.299.671.000** (snapshot 11:57Z); cursor `3629984`. |
| FCM host | **PASS bukti lead + QA** | 3 key, project `pam-recap`; APK `9060da47…6396`; 1 device aktif; preferensi `enabled=true`; 3 event/3 delivery `SENT` (snapshot 11:57Z; 4/4 setelah email 12:03Z). |
| AC11 foreground | **PASS** | Host `11:45:35Z`; notifikasi `4201` diperbarui `11:45:36Z` saat app foreground. |
| AC11 background | **PASS** | Host `11:46:05Z`; `FCM-Notification:482748923` `11:46:06Z`; tap membuka layar Transaksi. |
| AC11 killed | **PASS** | Proses mati; host `11:50:05Z`; notifikasi `FCM-Notification:482991525` `11:50:06Z`; routing `OPEN_TRANSACTIONS` membuka Transaksi. |
| FR-106 | **PASS** | Tap notifikasi background membuka **Transaksi / Desember 2026 / Semua**; routing dari proses mati juga PASS. |
| Opt-out / opt-in | **PASS** | Opt-out `11:54:41Z`: delivery tetap `PENDING`, tanpa `sent_at`; opt-in `11:55:41Z`: host `SENT` `11:56:05Z`, notifikasi baru `11:56:06Z`. |
| Replay notifikasi | **PASS** | Setelah replay, event/delivery tetap 3/3 `SENT`, `sent_at` tidak berubah; tidak ada notifikasi kedua. |
| Email pasca-jendela | **PASS** | Mandiri QRIS diterima `12:03:52Z`, body `12:03:48Z`, tepat satu baris 100 minor; event `SENT` `12:06:05Z`; total **1.261 / 52.299.671.100**; cursor `3630182`. |
| QA independen (read-only) | **PASS data/delivery; AC11/FR-106 lead-only** | QA mengonfirmasi binary, OpenAPI, skema, env FCM, empat baris target, replay, job, agregat, APK, izin, dan 4/4 delivery `SENT`; UI AC11/FR-106 tidak dijalankan ulang karena batas read-only. |

Status: **PASS bukti lead + QA** untuk DELTA email asli dan delivery FCM host; **PASS bukti lead
yang ditinjau QA** untuk AC11/FR-106 (UI tidak diuji ulang independen). Source fix commit `1327d8c`
(parent `6a002b7`); binary host dibangun dari worktree sebelum commit (`vcs.modified=true`). Bukti:
[`QA_RELEASE_READINESS_2026-12-04.md`](../evidence/QA_RELEASE_READINESS_2026-12-04.md) §14.13.

## Draf README API — 4 Desember 2026 WIB

[README API](../../../README.md) menampilkan dua gambar Swagger lokal, progres mingguan, dan ringkasan sprint. Siap ditinjau pada tahap R-04 sebelum SRS Lock. Hasil uji lokal tercatat pada [progres backend](../progress/PROGRESS.md#progres-backend--log-harian).

## Sprint 5 — Backend API & Impor — 6 Desember 2026 WIB

Branch `work/sprint5-api`, commit `174f92e`; remote ref terverifikasi. Merge/deploy NOT RUN.

| Gate | Status | Bukti ringkas |
| --- | --- | --- |
| Filter `day` FR-27 | **PASS** | `day=YYYY-MM-DD` WIB `[00:00,24:00)`, validasi bulan/retensi `400 invalid_request`, filter sebelum paginasi, `day` masuk cursor scope; `search.scanned/truncated` tetap. |
| OpenAPI | **PASS** | `201 /v1/accounts` → `AccountCreated`; `aggregatesDeleted` integer; schema job/enqueue/drain nyata; `drain` tanpa 429; rute password tetap dev-only. |
| Kontrak respons | **PASS** | Tes membandingkan schema dengan respons handler aktual untuk transaksi, akun, receipt, dan kategori. |
| Dedupe 13 November | **BELUM TERBUKTI** | Tidak ada kegagalan unique index yang terbukti; bukti terlihat konsisten dengan baris manual atau impor tanpa `sourceRef`. |
| Retry kategori | **PASS (dokumentasi + tes)** | `enqueue`+`drain` tidak menghidupkan `FAILED`; retry manual mereset ke `PENDING` dan menghabiskan satu attempt. |
| Verifikasi | **PASS** | `go vet ./...` dan `go test ./... -count=1` PASS. |

Keputusan Lead yang menunggu: kewajiban `sourceRef` pada kandidat impor Android atau penolakan
`EMAIL` tanpa `sourceRef`. Bukti audit read-only ada di
[`DUPLICATE_IMPORT_AUDIT.md`](../../operations/DUPLICATE_IMPORT_AUDIT.md).

## Sprint 5 — Backend R-08 — 6 Desember 2026 WIB

Branch `work/sprint5-r08`, commit `6df8929`; lane API digabung ke `work/sprint5-integration`
merge `fe079f1`. Remote ref terverifikasi. Merge/deploy/sweep host NOT RUN.

| Gate | Status | Bukti ringkas |
| --- | --- | --- |
| Sweep seluruh data owner | **PASS** | Satu transaksi per owner; seluruh tabel owner-bound dihapus; `bank_catalog`/`bank_import_sources` tetap; `users` `DELETED` tanpa `display_name`, `deletion_requests` + receipt, consent, dan agregat `scope='*'` dipertahankan. |
| Siklus dan receipt | **PASS** | `202` → `PENDING` → `COMPLETED`; sesi/refresh token dicabut; `COMPLETED` hanya setelah delete sukses; replay idempoten; receipt tetap terbaca. |
| Guard worker | **PASS** | Cek owner `ACTIVE` pada klaim/listing Gmail, sebelum provider, saat simpan, due notification, dan `NotifyImported`; job queued/claimed tidak menulis setelah deletion. |
| Jadwal sweep | **PASS (kode/tes)** | `cmd/sweep --dry-run|--once`; worker in-process default off, tick pertama report-only, sweep destruktif setelah interval. |
| Isolasi dua pemilik | **PASS** | `TestSweepDeletionLeavesOtherOwnerIntact`: hanya owner A dihapus; owner B tetap `ACTIVE` dan mempertahankan seluruh baris owner-bound serta koneksi Gmail. |
| Katalog bersama | **PASS** | Inventaris tes memastikan `bank_catalog` dan `bank_import_sources` tidak ikut terhapus. |
| Verifikasi | **PASS** | `go vet ./...` dan `go test ./... -count=1` PASS pada `5c7bbb9` dan integrasi `34a569b`. |
| Live `COMPLETED` | **BLOCKED** | Belum ada akun Google uji kosong; host belum memakai branch integrasi. |
| Sweep host / data nyata | **NOT AUTHORIZED** | Wajib preflight agregat `PENDING`, laporan dampak, dan otorisasi pemilik. |

Runbook: [`DELETION_SWEEP.md`](../../operations/DELETION_SWEEP.md). Matriks data:
[`R08_DELETION_MATRIX_2026-12-06.md`](../evidence/R08_DELETION_MATRIX_2026-12-06.md).

### Pembaruan deploy UAT Sprint 5 — 6 Desember 2026 WIB

- [deploy UAT 47632192275](https://github.com/NDI05/0037-API-FinancialMobile/actions/runs/47632192275) lulus pada `273344b`. Checksum binary build dan host cocok. `/healthz`, `/readyz`, `/docs`, dan `/openapi.json` terjangkau. OpenAPI yang disajikan cocok dengan commit dan memuat parameter `day`.
- **FR-27 smoke live lulus.** Xiaomi fisik memakai APK `336a931a…11a2`. Memilih 4 lalu 3 Desember mengubah kelompok transaksi sesuai tanggal. Menghapus chip memulihkan daftar bulanan. QA penerimaan independen masih terbuka.
- Sweep in-process terverifikasi mati sebelum dan sesudah deploy. Pemeriksaan timer systemd dan cron root/pam tidak menemukan jadwal sweep eksternal. Preflight jumlah `PENDING` dan uji R-08 live belum dijalankan. FCM live dan merge `main` juga belum dijalankan.

### Remediasi lanjutan R-08 dan OpenAPI — 6 Desember 2026 WIB

Branch `work/sprint5-integration`, commit `2222abd`, `e484bd1`, `7b9a336`; remote ref terverifikasi.
Merge/deploy/sweep host NOT RUN.

| Gate | Status | Bukti ringkas |
| --- | --- | --- |
| Batas `202` menutup sesi | **PASS** | `SessionState` menolak owner `PENDING`; login kata sandi/Google/link `403 deletion_pending`; refresh `401`; `issueSession` memeriksa ulang. Tes `TestDeletionPendingBlocksNewSessionsAndRefresh`. |
| Klaim job berhenti | **PASS** | `ClaimCategoryJob` dan `StartGmailSyncJob` mensyaratkan owner `ACTIVE` tanpa request `PENDING` di statement `UPDATE`. Tes `TestClaimsStopForClosingOwner`. |
| Schema OpenAPI | **PASS** | `Transaction`/`Category` memuat field parser, provenance, `deletedAt`, `additionalProperties`; tes `TestOpenAPIResourcesCoverEveryHandlerField` membandingkan serializer handler dengan schema. |
| Paket deploy sweep | **PASS** | `Dockerfile` dan `deploy-host.yml` membangun, mengunggah, memasang checksum, dan rollback `pam-sweep` bersama `pam-api`. Runbook memakai `/opt/pam-api/pam-sweep`. |
| Verifikasi penuh | **PASS** | `gofmt` bersih, `go vet ./...`, `go build ./...`, dan `go test ./... -count=1` PASS di `7b9a336`. |
| Live `COMPLETED` / sweep host | **BLOCKED / NOT AUTHORIZED** | Butuh akun Google uji kosong, preflight agregat `PENDING`, dan otorisasi tertulis. |

Residual yang dicatat: email di `admin_invitations`, pseudonim di `login_attempts`, metadata
`admin_audit`, grant OAuth/watch Google di sisi provider, dan concurrency libSQL remote. Rincian di
[`DELETION_SWEEP.md`](../../operations/DELETION_SWEEP.md) §11 dan
[`R08_DELETION_MATRIX_2026-12-06.md`](../evidence/R08_DELETION_MATRIX_2026-12-06.md).

### Pasangan rilis API + sweep — 8 Desember 2026 WIB

Branch `work/sprint5-integration`, kandidat awal `84f0b3f`, kandidat final terintegrasi `33962f9`
(setelah merge privacy dan Gmail); remote ref diverifikasi setelah push.
Merge/deploy/manual dispatch NOT RUN.

| Gate | Status | Bukti ringkas |
| --- | --- | --- |
| Build satu SHA | **PASS lokal** | Kedua binary `vcs.revision=84f0b3f…f894`, `vcs.modified=false`; SHA-256 dicatat di laporan bukti |
| Artifact upload | **PASS (kode)** | `upload-artifact` → `download-artifact` → `sha256sum -c` + `cmp` manifest build lokal sebelum host disentuh |
| Staging + swap | **PASS (kode + harness)** | Release dir per-run, backup di run yang sama, `mv -f` atomik-ish, checksum pasca-instal |
| Rollback kedua binary | **PASS (harness)** | 10 kasus, 57 assertion: sukses, first install, gagal api/sweep/restart/readiness/checksum, preflight mismatch, first-install rollback, rollback gagal |
| `.prev` lama | **PASS (harness)** | Hanya dilaporkan `legacy_prev_present`; backup selalu dibuat di run tersebut dan dihapus setelah sukses |
| Grant sudo host | **BLOCKED** | Template `deploy/free-host/pam-deploy.sudoers` ada; isi sudoers host dan akun `DEPLOY_USER` belum terverifikasi |
| Persetujuan deploy | **BELUM ADA** | Persetujuan `273344b`/run `47632192275` tidak mencakup `84f0b3f` atau SHA merge `main` |

Bukti lengkap: [`RELEASE_ROLLBACK_PAIR_2026-12-08.md`](../evidence/RELEASE_ROLLBACK_PAIR_2026-12-08.md).
## Sprint 5 — Privacy: pembatalan request hapus — 8 Desember 2026 WIB

Branch `work/sprint5-privacy-cancel`, basis `bafb011`. Merge/deploy/UAT **NOT RUN**.

| Gate | Status | Bukti ringkas |
| --- | --- | --- |
| Audit read-only | **PASS (kode/tes)** | `pam-privacy audit` hanya SELECT; status owner, state/umur request, keberadaan koneksi/token Gmail (boolean), dan timestamp sync; tanpa email, token, atau owner id di output. |
| Pembatalan bertarget | **PASS (kode/tes)** | Hanya satu baris `deletion_requests` dengan `id + owner_id + state='PENDING'` menjadi `CANCELLED`; `completed_at` tetap NULL; receipt dan agregat tidak berubah. |
| Audit trail | **PASS (kode/tes)** | Satu baris `admin_audit` `deletion.request.cancel` dengan aktor, target, reason code, dan timestamp; ditulis dalam transaksi yang sama. |
| Idempotensi | **PASS (kode/tes)** | Replay melaporkan `alreadyCancelled`, tidak menulis audit kedua, dan tidak mengubah timestamp. |
| Isolasi data | **PASS (kode/tes)** | Transaksi, kategori, koneksi/token Gmail, dan owner lain tetap; guard Gmail kembali terbuka setelah cancel. |
| Migrasi | **PASS (kode/tes)** | Fresh/upgrade berakhir di 36 migrasi; baris lama disalin apa adanya. |
| UAT execution | **NOT RUN / AWAITING OWNER APPROVAL** | Perlu deploy migrasi `036` dan satu command `--apply`; sweep tetap OFF. |

Bukti: [`PRIVACY_CANCEL_2026-12-08.md`](../evidence/PRIVACY_CANCEL_2026-12-08.md).

## Sprint 5 — Gmail recovery — 8 Desember 2026 WIB

Branch `work/sprint5-gmail-recovery`, basis `bafb011`, commit `c0d0e21`, `f4cdf60`, dan `7e87581`; remote ref
terverifikasi. Merge/deploy NOT RUN.

| Gate | Status | Bukti ringkas |
| --- | --- | --- |
| Tipifikasi 404 | **PASS** | `history.list` 404 menjadi `history_expired`; `messages.get` 404 menjadi `message_gone`; `users.stop` 404 berarti tidak ada watch. Satu pesan terhapus tidak lagi memicu pemindaian history. |
| Pesan terhapus | **PASS** | `TestRecoverySkipsDeletedMessageInsteadOfLooping`: dua pesan sehat diimpor, satu skip `message_missing`, tidak ada job terbuka, tick berikutnya tidak mengulang skip atau menggandakan baris. |
| Status jujur | **PASS** | `TestRecoveryStatusStaysFailedWhenReplayCursorExpires`: replay gagal tetap `history_expired`, bukan `idle`, `last_success_at` tidak maju, dan baris hasil pemindaian dipertahankan. `TestNoEligibleSourceCloseDoesNotStampSyncSuccess`: penutupan tanpa sumber tidak menstempel `last_sync_at`/`last_success_at`. |
| Anchor pemulihan | **PASS** | `TestRecoveryStartIgnoresNoopSuccessStamp`, `TestRecoveryStartFallsBackToConnectedAtWhenSuccessStampIsPoisoned`, dan `TestRecoveryWindowClampedToRetentionAndActiveBankFilter`: anchor memakai penyelesaian DELTA bersih minus satu detik, bukan `last_attempt_at`; tanpa DELTA bersih anchor memakai `connected_at`, bukan stempel sukses yang tidak memverifikasi kursor; hasilnya dijepit retensi dan bank aktif. |
| Resume dan replay | **PASS** | Restart di tengah pemindaian melanjutkan checkpoint tanpa duplikat; replay dari baseline hanya menghasilkan duplikat dan tetap mengimpor pesan yang tiba selama pemindaian. `TestSecondRecoveryScanImportsNothingAndDoesNotDuplicate`: pemindaian kedua mengimpor 0 dan mencatat duplikat, delta bersih berikutnya 0/0. `TestRecoveryReplayImportsArrivalWithZeroDuplicates`: pesan yang tiba setelah batas pemindaian diimpor tepat sekali dengan 0 duplikat. |
| Notifikasi | **PASS** | Recovery/replay senyap; DELTA berikutnya menautkan tepat satu event per transaksi baru. `TestRecoveryNotificationSilentAndDeltaEmitsOneEventPerTransaction`: id yang diputar ulang provider tidak menambah event/delivery/membership. |
| Verifikasi | **PASS** | `gofmt` bersih, `go vet ./...`, `go test ./... -count=1`, dan `go test ./internal/gmail ./internal/store ./internal/push -race -count=1` PASS di `7e87581`. |
| Kompatibilitas `036` | **PASS** | Merge uji dengan `origin/work/sprint5-integration` `ad24b11` di worktree terpisah: tidak ada konflik kode; konflik hanya pada `PROGRESS.md`/`SPRINTS.md` additive. `go vet`, `go test ./...` (termasuk `cmd/pam-privacy` dan 36 migrasi), dan race subset PASS; tidak ada migrasi `037`. |
| Live recovery | **BLOCKED** | Permintaan penghapusan masih `PENDING`, tindakan data UAT belum disetujui, dan akses host belum tersedia. Kandidat read-only jendela `[2026-12-05, 2026-12-09)`: Mandiri 10 pada halaman (`has_more=true`, bukan total) dan Jago 4; kelayakan impor belum dibuktikan. |

Bukti: [`GMAIL_RECOVERY_2026-12-08.md`](../evidence/GMAIL_RECOVERY_2026-12-08.md).
