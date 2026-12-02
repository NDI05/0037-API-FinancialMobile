# Rencana identitas proyek — Finance Mobile dan PAM

**Tanggal:** 3 Desember 2026 WIB
**Status:** inventaris dan rencana; **belum ada perubahan identitas yang disetujui atau diterapkan**.
**Acuan backend:** branch `feat/finance-mobile-v03` (`ddabed6`).
**Acuan Android:** repo `pam-app` pada `536c94e`; tidak ada source Android yang diubah.
**Arahan nama:** **Finance Mobile adalah nama aplikasi; PAM adalah nama mata kuliah.** PAM tetap sah sebagai konteks akademik dan namespace teknis sampai pemilik menyetujui change request tersendiri.

Dokumen ini menjawab satu pertanyaan: jika identitas "PAM" ingin dipisahkan dari identitas produk "Finance Mobile", apa saja yang terikat dan apa dampaknya? Dokumen ini **tidak** mengubah `applicationId`, namespace, label, deep link, JWT, nama service, repo, atau direktori.

## 1. Ringkasan eksekutif

- Identitas produk dan identitas teknis saat ini bercampur. Layar Android masih berlabel **PAM**, sedangkan SRS/OpenAPI v0.3 dan laporan integrasi memakai **Finance Mobile**.
- Untuk rilis v0.3, rekomendasi default adalah **pertahankan identitas teknis**: `com.pam.recap`, `pam://gmail`, modul/binary `pam-*`, dan JWT `pam-api` / `pam-android`.
- Jika pemilik hanya ingin nama produk terlihat benar di perangkat, lakukan **perubahan label-only** lebih dulu. Ini tidak menyentuh install identity, OAuth, Firebase, atau CI.
- Rename `applicationId`/namespace adalah perubahan terpisah berisiko tinggi: aplikasi menjadi instalasi baru, data lokal dan Keystore tidak terbaca, client OAuth harus dibuat ulang, dan skrip UAT harus diperbarui.
- Ditemukan satu inkonsistensi konfigurasi: `.env.example` memakai `JWT_ISSUER=pam`, sedangkan default `internal/config` dan deploy memakai `pam-api`. Nilai ini harus diputuskan sebelum staging/produksi; belum diubah di dokumen ini.

## 2. Inventaris identitas

Tabel ini memetakan semua kategori yang diminta: label, dokumen, repo, direktori, config, namespace, dan `applicationId`.

| Kategori | Nilai "PAM" yang ditemukan | Lokasi utama | Catatan |
| --- | --- | --- | --- |
| Label aplikasi | `PAM` | `pam-app/app/src/main/res/values/strings.xml`, `values-en/strings.xml`, `AndroidManifest.xml` (`android:label="@string/app_name"`) | Label launcher dan judul aplikasi saat ini. |
| Copy in-app | `PAM` pada disclaimer, consent, akun, penghapusan, dan pesan analisis | `pam-app/app/src/main/res/values/strings.xml` | Rename label saja tidak otomatis mengubah copy; perlu keputusan produk terpisah. |
| Dokumen produk | "Finance Mobile v0.3"; "PAM" pada SRS v0.4–v0.8 dan README lama | `docs/specifications/`, `docs/reports/`, `README.md` backend; `pam-app/docs/` | Dua nama hidup berdampingan; v0.3 memakai Finance Mobile. |
| Kontrak runtime | Deskripsi "PAM/Finance Mobile Go backend" | `internal/httpapi/openapi.json`, `internal/httpapi/server.go` | Nama di kontrak tidak memengaruhi wire format. |
| Repo GitHub | `0037-API-FinancialMobile` (backend), `0037_FinancialMobile` (Android) | `git remote -v`; tautan README | Nama repo tidak mengandung "PAM", tetapi nomor proyek dan nama produk bercampur. |
| Direktori lokal | `0037-Backend-Financial`, `pam-app`, root `Pertemuan_KeenamBelas_TugasAKhir` | checkout pengembang | Root bernama pertemuan kuliah; `pam-app` membawa nama mata kuliah. |
| Namespace Android | `com.pam.recap` | `pam-app/app/build.gradle.kts` (`namespace`) | Menentukan package R/BuildConfig dan lokasi source. |
| `applicationId` Android | `com.pam.recap`; debug `com.pam.recap.debug` | `pam-app/app/build.gradle.kts` (`applicationId`, `applicationIdSuffix`) | Install identity; debug dan release adalah aplikasi terpisah. |
| Deep link | `pam://gmail/connected` | `pam-app/app/src/main/AndroidManifest.xml`; `internal/config/config.go`; `internal/gmail/service.go`; `GMAIL_APP_DEEP_LINK` | Custom scheme, bukan Android App Link terverifikasi. |
| Modul backend | `github.com/pam/recap/backend-go` | `go.mod` | Semua import internal memakai path ini. |
| Binary backend | `pam-api`, `cmd/pam-admin` | `Dockerfile`, `render.yaml`, `.github/workflows/`, `cmd/` | Nama binary/service dan path deploy. |
| JWT | issuer `pam-api` (default/deploy), audience `pam-android` | `internal/config/config.go`, `deploy/free-host/bootstrap.sh`, `render.yaml`, test | `.env.example` memakai issuer `pam`; lihat §5. |
| Environment | `PAM_GOROOT`, `PAM_GOCACHE`, `PAM_GOMODCACHE`, `PAM_BASE_URL`; Android `PAM_BACKEND_BASE_URL`, `PAM_GOOGLE_SSO_CLIENT_ID`, `PAM_ALLOW_SCREEN_CAPTURE` | `scripts/`, `.env.example`, `pam-app/app/build.gradle.kts` | Prefix teknis, bukan nama yang dilihat pengguna. |
| Deploy | service `pam-api`, user `pam`, `/opt/pam-api`, `/var/lib/pam-api`, `/etc/pam/pam-api.env`, `pam-api.service`, log `pam-api.log` | `Dockerfile`, `render.yaml`, `deploy/free-host/`, `.github/workflows/deploy-host.yml` | Rename menyentuh host, secret path, unit systemd, dan rollback. |
| Database lokal | `file:./data/pam.db`; fixture `pam-qa.db` | `.env.example`, dokumentasi/evidence | Nama file, bukan identitas aplikasi. |
| Nama file dokumen | `PAM_SRS_v0.8_*`, `PAM_GOROOT` | `pam-app/docs/specifications/`, dokumentasi operasi | Rename dokumen historis tidak boleh menghapus baseline. |

### 2.1 Android

- `namespace` dan `applicationId` sama-sama `com.pam.recap`.
- Build `debug` menambahkan suffix `.debug`; build `release` memakai `com.pam.recap`.
- Source utama berada di `pam-app/app/src/main/java/com/pam/recap/`; varian debug di `app/src/debug/java/com/pam/recap/debug/`; test di `app/src/test/java/com/pam/recap/`.
- Deep link didaftarkan pada `MainActivity` dengan scheme `pam`, host `gmail`, dan `pathPrefix="/connected"`. Parser dan dedupe ada di `MainActivity.kt` dan `GmailLinkIntentGate.kt`.
- Tidak ada `google-services.json`, plugin Google Services, dependency Firebase, atau implementasi transport FCM di repo Android. Yang ada hanya izin `POST_NOTIFICATIONS` untuk notifikasi lokal dan komentar tentang receiver FCM masa depan.
- Package Android untuk OAuth saat ini didokumentasikan sebagai `com.pam.recap.debug` pada `pam-app/docs/operations/GOOGLE_SSO_OWNER_SETUP.md`; release memakai `com.pam.recap`.

### 2.2 Backend dan deployment

- Modul Go `github.com/pam/recap/backend-go`; binary utama `pam-api`; CLI admin `pam-admin`.
- JWT default: issuer `pam-api`, audience `pam-android`. Deploy `deploy/free-host/bootstrap.sh` dan `render.yaml` menetapkan nilai yang sama.
- `.env.example` menetapkan `JWT_ISSUER=pam`; ini berbeda dari default dan deploy. Dampaknya: token yang diterbitkan dengan satu issuer akan ditolak setelah proses berjalan dengan issuer lain, sehingga sesi pengguna bisa tidak valid sampai login ulang.
- Service deploy memakai user `pam`, direktori `/opt/pam-api` dan `/var/lib/pam-api`, env `/etc/pam/pam-api.env`, unit `pam-api.service`, dan log Caddy `pam-api.log`.
- Nama host contoh pada evidence (`pam-<ip>.sslip.io`) juga membawa prefix `pam`; ini artefak deployment, bukan kontrak API.

## 3. Dampak perubahan `applicationId`

`applicationId` adalah identitas instalasi Android. `namespace` adalah nama package untuk R/BuildConfig dan source; keduanya bisa diubah terpisah, tetapi rename yang bersih biasanya mengubah keduanya. Perubahan `applicationId` **bukan** sekadar rename kosmetik.

| Area | Dampak jika `applicationId` berubah | Pekerjaan wajib | Risiko bila dilewati |
| --- | --- | --- | --- |
| Instalasi dan upgrade | Android menganggapnya aplikasi baru; tidak ada jalur upgrade dari `com.pam.recap`. APK lama dan baru bisa terpasang berdampingan. | Tentukan strategi cutover: instal baru, ekspor/impor, atau pertahankan ID lama. | Pengguna mengira data hilang; dua ikon/shortcut; rollback membingungkan. |
| Data lokal dan Keystore | Room/SQLCipher, file privat, dan secret yang dibungkus Keystore terikat pada UID/package aplikasi lama. Package baru tidak bisa membacanya. `allowBackup=false` memperkecil jalur pemulihan OS. | Rancang ekspor/impor atau sinkronisasi ulang dari server; uji dekripsi dan migrasi. | Data transaksi lokal, sesi, dan kredensial Gmail hilang atau tidak terbaca. |
| Debug dan release | Debug sudah memakai `com.pam.recap.debug`; rename base ID mengubah keduanya. Build debug bukan pengganti upgrade release. | Perbarui `applicationIdSuffix`, konfigurasi build, dan dokumentasi varian. | UAT menguji package yang salah; screenshot/test resolve activity gagal. |
| Google SSO/OAuth | Client OAuth Android terikat pada package name + SHA-1. Debug dan release punya SHA-1 berbeda. | Buat client OAuth baru untuk setiap package/SHA-1; perbarui `PAM_GOOGLE_SSO_CLIENT_ID` bila Web client ikut berubah. | Login Google gagal `DEVELOPER_ERROR`; bila client Web ikut dibuat ulang, audience backend harus disamakan. |
| Gmail callback | Redirect URI Google adalah endpoint HTTPS backend, bukan package Android. Namun aplikasi harus tetap menerima `pam://gmail/connected`; scheme/host tidak otomatis mengikuti `applicationId`. | Perbarui intent filter, parser, test dedupe, `GMAIL_APP_DEEP_LINK`, dan dokumentasi OAuth. | Callback mendarat di aplikasi lama atau tidak ada handler; deep link salah dibuang. |
| Firebase/FCM | Belum ada Firebase di repo. Jika FCM ditambahkan nanti, `google-services.json` dan token terikat pada package name. | Daftarkan package baru di project Firebase; buat ulang konfigurasi dan token; uji delivery. | FCM tidak bisa mengirim ke aplikasi baru; token lama menjadi yatim. |
| CI dan skrip | Backend CI tidak terpengaruh. Skrip Android yang di-hardcode akan menunjuk package lama: `scripts/dev.sh`, `scripts/qa/e2e_update_status.py`, `scripts/verify/uat_readiness.sh`. | Jadikan package sebagai parameter atau perbarui semua skrip/runbook. | `adb` membuka aplikasi lama; UAT readiness memeriksa APK yang salah. |
| Test dan screenshot | Test Robolectric/screenshot membaca activity dari merged manifest; rename `namespace` memindahkan source dan import. Tidak ada direktori `androidTest` saat ini. | Pindahkan package source/test, perbarui import, filter test, dan baseline screenshot. | Test gagal resolve activity; laporan CI tidak sesuai package. |
| Distribusi dan rollback | Artifact baru adalah aplikasi baru; tidak ada update in-place. Rollback berarti kembali ke aplikasi lama, bukan downgrade. | Siapkan komunikasi pengguna, periode dual-run, dan rencana penghapusan data lama. | Dua aplikasi berjalan permanen; data terpecah. |
| Backend | `applicationId` tidak dikirim ke backend. Audience JWT adalah `pam-android`, bukan package. Rename backend adalah pekerjaan terpisah. | Tidak ada perubahan backend hanya karena `applicationId`. | Tidak ada, selama audience dan kontrak tidak berubah. |

### 3.1 Yang tidak berubah hanya karena `applicationId`

- Format wire API, path `/v1/...`, dan skema database.
- Audience JWT `pam-android` dan issuer `pam-api`, selama tidak ada rename backend.
- Redirect URI HTTPS Gmail di Google Cloud, selama backend tidak berubah.
- Nama produk di dokumen; itu keputusan penamaan, bukan efek teknis package.

## 4. Opsi keputusan

| Opsi | Isi | Dampak teknis | Status |
| --- | --- | --- | --- |
| A. Status quo | Label tetap `PAM`; identitas teknis tetap; dokumen v0.3 memakai Finance Mobile. | Tidak ada. | **Rekomendasi untuk v0.3.** |
| B. Label-only | Ubah `app_name` (id/en) dan copy terpilih menjadi "Finance Mobile"; package, deep link, JWT, dan backend tetap. | Rendering, screenshot baseline, dan teks consent perlu review; tidak ada migrasi data/OAuth. | Perlu persetujuan produk; belum dijalankan. |
| C. Rename Android penuh | Ubah `namespace` + `applicationId` (mis. ke package baru yang disetujui); pertahankan atau ganti deep link. | Migrasi data/Keystore, client OAuth baru, CI/UAT, dual-run, rollback. | Berisiko tinggi; perubahan terpisah. |
| D. Rename backend/deploy | Ubah modul, binary, service, user, path, env, dan/atau JWT issuer/audience. | Import rewrite, sesi lama invalid, deploy/secret/DNS/rollback berubah. | Berisiko tinggi; perubahan terpisah. |
| E. Rename repo/dokumen | Ubah nama repo/direktori atau judul dokumen historis. | Tautan, remote, CI, dan referensi silang rusak; baseline historis tidak boleh dihapus. | Kosmetik; tunda sampai ada kebutuhan nyata. |

**Rekomendasi:** jalankan A untuk v0.3. Jika nama produk harus terlihat di perangkat, jalankan B sebagai change request kecil. Jangan gabungkan B dengan C atau D.

## 5. Inkonsistensi yang harus diputuskan lebih dulu

1. **JWT issuer.** `.env.example` memakai `pam`, sedangkan `internal/config` default, `render.yaml`, dan `deploy/free-host/bootstrap.sh` memakai `pam-api`. Pilih satu nilai sebelum staging/produksi. Rekomendasi: `pam-api`, lalu perbarui `.env.example`. Perubahan nilai setelah ada sesi aktif akan menolak token lama; rencanakan login ulang atau masa transisi dual-issuer.
2. **Label vs copy.** `app_name` adalah `PAM`, tetapi puluhan string lain juga menyebut PAM (disclaimer, consent, akun, penghapusan). Rename label saja menghasilkan UI campuran. Putuskan apakah B mencakup copy atau hanya launcher.
3. **Custom scheme.** `pam://` tidak terverifikasi seperti Android App Link; aplikasi lain bisa mengklaim scheme yang sama. Jika skema diganti, backend `GMAIL_APP_DEEP_LINK`, manifest, parser, dan test harus berubah bersamaan.
4. **Nama repo.** Repo GitHub sudah memakai `0037-API-FinancialMobile` dan `0037_FinancialMobile`, bukan "PAM". Rename repo hanya untuk konsistensi akan memutus tautan dan remote; tidak ada manfaat runtime.

## 6. Rencana eksekusi jika rename disetujui

Tahapan ini belum dijalankan dan tidak diotorisasi oleh dokumen ini.

1. **Keputusan dan change request.** Tetapkan nama produk, package target, scheme, issuer/audience, tanggal cutover, strategi data, dan rollback. Catat pemilik keputusan.
2. **Bekukan baseline.** Tandai commit Android/backend, APK, dan konfigurasi OAuth yang berlaku. Jangan rename dokumen SRS historis.
3. **Label-only (opsional lebih dulu).** Ubah `app_name` id/en dan copy yang disetujui; perbarui screenshot baseline; verifikasi launcher, widget, dan notifikasi.
4. **Rename Android (jika disetujui).** Pindahkan source/test ke package baru, ubah `namespace` dan `applicationId`, intent filter, parser deep link, serta skrip `dev.sh`, `e2e_update_status.py`, dan `uat_readiness.sh`.
5. **OAuth dan data.** Buat client OAuth Android baru untuk debug/release; siapkan ekspor/impor atau sinkronisasi ulang; uji Keystore dan sesi.
6. **Rename backend (jika termasuk).** Ubah modul, binary, service, user, path, env, dan JWT secara terkoordinasi; siapkan masa transisi token dan rollback.
7. **Verifikasi.** Fresh install, jalur upgrade (jika ada), login Google/password, callback Gmail, notifikasi, widget, CI, dan UAT perangkat. Catat hasil per gate; jangan klaim PASS tanpa bukti.
8. **Serah terima.** Perbarui README, runbook, kontrak, dan evidence; umumkan nama baru dan batas rollback.

Kriteria selesai minimum jika C dijalankan:

- APK release dan debug memakai package yang disetujui.
- Tidak ada data pengguna yang hilang tanpa jalur ekspor/impor yang diuji.
- Login Google berhasil pada build debug dan release.
- Callback Gmail mendarat di aplikasi yang benar.
- Semua skrip UAT/CI memakai package baru.
- Rollback terdokumentasi dan diuji pada perangkat.

## 7. Keputusan pemilik yang diminta

1. Nama tampilan rilis: tetap **PAM**, atau **Finance Mobile** (label-only)?
2. Pertahankan `com.pam.recap` dan `com.pam.recap.debug`? Rekomendasi: ya, untuk v0.3.
3. Pertahankan `pam://gmail/connected`? Rekomendasi: ya, sampai ada keputusan App Links.
4. Issuer JWT: `pam-api` (rekomendasi) atau `pam`? Samakan `.env.example`, default, dan deploy.
5. Apakah rename `applicationId`/namespace masuk scope rilis berikutnya? Jika ya, siapa pemilik migrasi data dan client OAuth?
6. Apakah nama repo/direktori perlu diubah? Rekomendasi: tidak, sampai ada kebutuhan non-kosmetik.

## 8. Batas dokumen

- Inventaris dibaca dari source pada commit yang tercantum di atas; tidak ada build, test runtime, provider OAuth/Gmail, FCM, atau perangkat Android yang dijalankan untuk dokumen ini.
- Tidak ada rahasia, token, email nyata, atau data transaksi di dokumen ini.
- Dokumen ini tidak mengotorisasi rename, merge ke `main`, deploy, atau migrasi database produksi.
