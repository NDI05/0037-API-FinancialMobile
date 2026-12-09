# Deploy host gratis (Ubuntu/Oracle/GCP)

Panduan ini tersimpan di `docs/operations/`; file bootstrap, service, sudoers, dan Caddy tetap berada di `deploy/free-host/`. Jalankan perintah dari root repo kecuali disebut lain. Push dokumentasi saja tidak memicu deploy otomatis; manual dispatch tetap tersedia.

Artefak ini untuk satu VM Linux kecil yang menjalankan proses Go terus-menerus
(perlu untuk polling Gmail). Database memakai Turso/libSQL, jadi VM tidak butuh
disk persisten besar.

## 1. Bangun binary

`pam-api` dan `pam-sweep` adalah satu pasangan rilis: keduanya dibangun dari
commit yang sama, diverifikasi, dipasang, dan di-rollback bersama. Jangan
memasang salah satunya secara terpisah. `pam-privacy` adalah binary operator
dari commit yang sama; ia tidak dipasang sebagai service dan tidak ikut
restart/rollback pasangan.

```bash
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
  PAM_GOROOT="$(git rev-parse --show-toplevel)/.toolchain/go" \
  ./.toolchain/go/bin/go build -trimpath -buildvcs=true -ldflags="-s -w" -o pam-api ./cmd/api
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
  PAM_GOROOT="$(git rev-parse --show-toplevel)/.toolchain/go" \
  ./.toolchain/go/bin/go build -trimpath -buildvcs=true -ldflags="-s -w" -o pam-sweep ./cmd/sweep
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
  PAM_GOROOT="$(git rev-parse --show-toplevel)/.toolchain/go" \
  ./.toolchain/go/bin/go build -trimpath -buildvcs=true -ldflags="-s -w" -o pam-privacy ./cmd/pam-privacy
sha256sum pam-api pam-sweep pam-privacy
```

Workflow memakai `GOARCH=amd64` sesuai host UAT. Ganti ke `arm64` hanya bila
host tujuan memang ARM.

## 2. Bootstrap host

```bash
scp deploy/free-host -r <user>@<ip>:~/
scp pam-api <user>@<ip>:~/
ssh <user>@<ip> 'cd free-host && sudo ./bootstrap.sh pam-<ip-dengan-dash>.sslip.io ~/pam-api'
```

Domain `*.sslip.io` gratis dan TLS otomatis dari Caddy (Let's Encrypt). Profil
`APP_ENV=production` bersifat Google-only: isi `GOOGLE_SSO_ENABLED=true`,
`GOOGLE_SSO_CLIENT_ID`, dan biarkan `AUTH_PASSWORD_ENABLED=false`. Config menolak
startup bila password diaktifkan atau Google SSO dimatikan. Setelah env
`/etc/pam/pam-api.env` diisi, jalankan:

```bash
sudo systemctl restart pam-api
curl -fsS https://<domain>/healthz
curl -fsS https://<domain>/readyz
```

## 3. Siapkan deploy pasangan rilis (sekali)

Workflow deploy memakai akun SSH pada secret `DEPLOY_USER`. Akun itu bukan
tentunya user service `pam`; `bootstrap.sh` membuat `pam` dengan shell
`nologin`. Konfirmasi akun SSH yang benar sebelum melanjutkan.

Pemilik/operator host menyiapkan dua hal sekali:

```bash
# 1. Direktori rilis milik akun deploy (staging, backup, metadata).
sudo install -d -o <deploy-user> -g <deploy-user> -m 0755 /opt/pam-api/releases

# 2. Grant sudo minimum dari deploy/free-host/pam-deploy.sudoers.
sed 's/@DEPLOY_USER@/<deploy-user>/g' deploy/free-host/pam-deploy.sudoers \
  | sudo tee /etc/sudoers.d/pam-deploy >/dev/null
sudo chmod 0440 /etc/sudoers.d/pam-deploy
sudo visudo -c
```

Grant yang dibutuhkan hanya lima perintah: `mv -f` dari `releases/` ke
`/opt/pam-api/pam-api` dan `/opt/pam-api/pam-sweep`, `mv -f` kedua binary aktif
ke karantina bila rollback harus memulihkan kondisi "belum ada", dan
`systemctl restart pam-api`. Staging, backup, verifikasi checksum, dan
pembersihan berjalan sebagai akun deploy di dalam `releases/`; readiness memakai
`curl` tanpa sudo. `pam-privacy` di-staging ke
`releases/<release-id>/operator/` yang juga milik akun deploy, jadi **tidak ada
grant sudo baru** untuk binary operator ini. Bila grant belum terpasang, deploy
berhenti sebagai **BLOCKED**, bukan mencoba menaikkan hak akses.

## 4. Deploy set rilis

Workflow: [`.github/workflows/deploy-host.yml`](../../.github/workflows/deploy-host.yml).
Script host: [`scripts/deploy/release-pair.sh`](../../scripts/deploy/release-pair.sh).

Urutan yang dijalankan:

1. **Preflight operator.** Pastikan `pam-deletion-sweep.timer` dan
   `pam-deletion-sweep.service` tidak aktif dan `DELETION_SWEEP_ENABLED=false`
   di `/etc/pam/pam-api.env`. Script host memeriksa `systemctl is-active` untuk
   kedua unit; bila salah satu `active`/`activating`, deploy berhenti `exit 2`
   sebelum binary disentuh. Bila env file tidak dapat dibaca akun deploy, script
   mencetak `sweep_preflight_warning` dan operator wajib mengonfirmasi flag itu
   di luar band sebelum memberi persetujuan.
2. `go vet`, seluruh test, lalu build `pam-api`, `pam-sweep`, dan `pam-privacy`
   dari `GITHUB_SHA` yang sama. Ketiganya harus melaporkan
   `vcs.revision=<sha>` dan `vcs.modified=false`.
3. Checksum ketiga binary ditulis ke `pam-release.sha256`, diunggah sebagai
   artifact, diunduh ulang, dan diverifikasi terhadap manifest build lokal
   **sebelum** host disentuh.
4. Binary dan manifest di-`scp` ke `/tmp/pam-release-<sha>-<run>-<attempt>/`,
   lalu checksum byte yang mendarat di host diverifikasi ulang.
5. Script host memverifikasi checksum lagi, menyalin `pam-api` dan `pam-sweep`
   ke `/opt/pam-api/releases/<release-id>/staged/`, dan memverifikasinya.
6. Backup binary aktif dibuat **di dalam direktori rilis tersebut**. File
   `pam-api.prev`/`pam-sweep.prev` dari deploy lama hanya dilaporkan
   (`legacy_prev_present`), tidak pernah dipakai sebagai backup.
7. Kedua binary service di-swap dengan `mv -f` (rename pada filesystem yang
   sama), service di-restart sekali, `/readyz` ditunggu, lalu checksum kedua
   binary aktif diverifikasi. Pada restart inilah `store.Open` menerapkan
   migrasi yang tertunda, termasuk `036` (lihat §5).
8. Bila pasangan sukses, backup run ini dihapus dan `release.env` ditandai
   `STATE=committed`. **Setelah itu** `pam-privacy` disalin ke
   `releases/<release-id>/operator/pam-privacy`, diverifikasi checksum-nya, dan
   ditulis sidecar `pam-privacy.sha256`. Tidak ada restart service untuk langkah
   ini.
9. Bila pasangan gagal, **kedua** binary service dipulihkan, service
   di-restart, readiness dan checksum hasil restore diverifikasi. `pam-privacy`
   tidak pernah disalin ke direktori rilis pada jalur ini, sehingga binary dari
   deploy gagal/rollback tidak dapat disalahartikan sebagai binary rilis
   committed.

Kode keluar script: `0` sukses, `2` preflight gagal (binary aktif belum
disentuh), `3` deploy gagal dan rollback terverifikasi, `4` rollback tidak
terverifikasi, `5` pasangan sudah committed tetapi staging/verifikasi
`pam-privacy` gagal. Pada `exit 5` pasangan **tidak** di-rollback karena
`pam-privacy` bukan service; workflow gagal dan `release.env` mencatat
`STATE=committed` + `PRIVACY_STATE=failed`. Workflow gagal pada
`2`/`3`/`4`/`5`.

Lokasi operator setelah sukses (juga dicetak di step summary workflow):

```text
/opt/pam-api/releases/<sha>-<run>-<attempt>/operator/pam-privacy
/opt/pam-api/releases/<sha>-<run>-<attempt>/operator/pam-privacy.sha256
```

Gunakan binary dari direktori rilis yang `release.env`-nya `STATE=committed`
dan `API_SHA256`-nya sama dengan checksum `/opt/pam-api/pam-api` yang sedang
aktif. Jangan memakai binary operator dari rilis yang gagal, di-rollback, atau
tidak cocok dengan API aktif.

### 4.1 Verifikasi pasca-deploy

Workflow menjalankan, setelah `release-pair.sh` sukses:

1. `sha256sum` terhadap `/opt/pam-api/pam-api`, `/opt/pam-api/pam-sweep`, dan
   `releases/<release-id>/operator/pam-privacy`, dibandingkan dengan manifest
   artifact.
2. `curl http://127.0.0.1:8080/readyz` di host.
3. `pam-privacy schema --require 36` bila `/etc/pam/pam-api.env` dapat dibaca
   akun deploy. Output hanya JSON agregat (`schemaVersion`,
   `cancellationColumns`, `migration036Applied`, `readyForCancel`) tanpa owner
   id atau PII. Bila env tidak terbaca, step mencetak
   `schema_check=skipped reason=env_unreadable` dan perintah operator; schema
   harus diverifikasi operator sebelum UAT dinyatakan siap.
4. `/healthz` dan `/readyz` publik.

Perintah operator untuk langkah 3 (setelah approval yang sama, tanpa grant baru):

```bash
cd /opt/pam-api
set -a; . /etc/pam/pam-api.env; set +a
/opt/pam-api/releases/<release-id>/operator/pam-privacy schema --require 36
```

`--require 36` mencetak laporan agregat lebih dulu, lalu keluar non-zero bila
versi < 36 atau kolom cancellation belum ada. Perintah ini hanya membaca
`schema_migrations`, `sqlite_master`, dan `pragma_table_info`; tidak menulis dan
tidak memuat owner/PII.

Instalasi pertama tidak memerlukan `pam-sweep` lama: bila
`/opt/pam-api/pam-sweep` belum ada, script mencatat `sweep_existed=0`, memasang
binary baru, dan bila rollback terjadi, memindahkan sweep baru ke karantina
`/opt/pam-api/releases/pam-sweep.quarantine` sehingga kondisi "belum ada"
kembali. Tidak ada `.prev` yang dibuat atau dibutuhkan.

Deploy nyata dan manual dispatch memerlukan persetujuan pemilik terpisah untuk
commit yang akan dijalankan. Persetujuan deploy lama tidak berlaku untuk SHA
baru.

## 5. Rollback dan migrasi 036

Rollback otomatis terjadi bila salah satu dari ini gagal: pasang `pam-api`,
pasang `pam-sweep`, restart service, readiness, atau checksum pasca-instal.
Rollback memulihkan **kedua** binary service dari backup run yang sama, bukan
hanya yang gagal, lalu memverifikasi checksum dan readiness. `pam-privacy` tidak
pernah menjadi bagian rollback: ia bukan service dan baru di-staging setelah
pasangan committed. Kegagalan staging-nya (`exit 5`) tidak memicu rollback
pasangan.

Untuk rollback manual setelah rilis dinyatakan sukses:

1. Deploy ulang commit sebelumnya melalui workflow (artifact 14 hari) atau
   jalankan `release-pair.sh` dengan binary dari commit tersebut.
2. Jangan memakai `pam-api.prev`/`pam-sweep.prev` lama; file itu bukan backup
   run saat ini dan tidak diverifikasi.
3. Setelah pulih, cek `/healthz`, `/readyz`, dan checksum kedua binary terhadap
   build commit yang dituju. Gunakan `pam-privacy` dari direktori rilis yang
   cocok dengan API aktif, bukan dari rilis terbaru yang gagal/rollback.

Backup otomatis hanya dipertahankan sampai rilis baru dinyatakan sehat. Untuk
investigasi kegagalan, metadata `release.env` dan karantina tetap ada di
`/opt/pam-api/releases/`.

### 5.1 Migrasi 036 bersifat forward-only

API memakai `store.Open` dan menerapkan migrasi saat start, sebelum HTTP server
mendengarkan. Migrasi `036` membangun ulang `deletion_requests` (menambah state
`CANCELLED` dan kolom `cancelled_at`, `cancel_reason`, `cancelled_by`) di dalam
satu transaksi. **Rollback binary API tidak mengembalikan schema ke versi 35.**
Setelah `036` tercatat di `schema_migrations`, database tetap schema 36 meskipun
API lama dipasang kembali.

Konsekuensi yang harus disetujui pemilik sebelum deploy:

- Rollback API pasca-`036` hanya aman bila API lama masih kompatibel dengan
  tabel `deletion_requests` yang lebih lebar. API lama tidak mengenal state
  `CANCELLED`; bila ada baris `CANCELLED`, perilaku receipt/guard lama belum
  diuji terhadap state itu.
- Rollback penuh ke schema 35 memerlukan restore backup database yang diambil
  **sebelum** deploy (snapshot Turso/backup terverifikasi) dan menerima
  kehilangan tulisan setelah snapshot. Tidak ada migrasi down yang disediakan.
- Tanpa backup pra-deploy, satu-satunya jalur aman adalah forward-fix (deploy
  perbaikan dari commit berikutnya), bukan rollback schema.
- Persetujuan deploy karena itu harus menyebut salah satu: (a) backup database
  pra-deploy sudah dibuat dan diverifikasi, atau (b) pemilik memberi waiver
  tertulis bahwa rollback pasca-`036` hanya akan dilakukan dengan forward-fix
  dan tidak mengharapkan schema kembali ke 35.

Urutan yang benar: sweep OFF → deploy pasangan (API menerapkan `036` saat
restart) → verifikasi `schema --require 36` → baru pertimbangkan mengaktifkan
sweep pada perubahan terpisah. Jangan menjalankan `pam-sweep --once` di sela
deploy.

## 6. Validasi artefak

- **25 November 2026** — `bash -n bootstrap.sh` lolos (sintaks). `Caddyfile`
  divalidasi dengan image resmi `caddy:2` (`caddy validate`) → **Valid
  configuration**. Image Docker dibangun di mesin pengembang dan smoke
  container membuktikan `/healthz` + `/readyz` **200** (DB sementara, provider
  fake). Unit systemd belum bisa divalidasi di macOS; `bootstrap.sh` menjalankan
  `systemctl daemon-reload` dan `systemctl restart pam-api`.
- **8 Desember 2026** — harness terisolasi
  [`scripts/deploy/test-release-pair.sh`](../../scripts/deploy/test-release-pair.sh)
  menjalankan 10 kasus dengan fake `/opt` tree serta stub `systemctl`, `curl`,
  `sudo`, dan `sha256sum`: sukses, instalasi pertama tanpa sweep, gagal pasang
  API, gagal pasang sweep, gagal restart, gagal readiness, checksum pasca-instal
  tidak cocok, preflight checksum tidak cocok, rollback instalasi pertama, dan
  rollback yang gagal. Bukti: [`RELEASE_ROLLBACK_PAIR_2026-12-08.md`](../reports/evidence/RELEASE_ROLLBACK_PAIR_2026-12-08.md).
- **9 Desember 2026** — release set diperluas dengan `pam-privacy` (operator,
  bukan service). Harness yang sama menjalankan 18 kasus / 133 assertion:
  staging privacy setelah pair committed, privacy tidak ada pada setiap jalur
  rollback, checksum privacy pra-staging/pasca-copy, kegagalan staging privacy
  `exit 5` tanpa rollback pasangan, preflight timer/service/env sweep, dan
  kompatibilitas pemanggil pair-only. `pam-privacy schema` diuji pada database
  lokal schema 35 dan 36 (termasuk `--require 36`) dan tidak mengeluarkan owner
  id/PII. Bukti: [`RELEASE_ROLLBACK_PAIR_2026-12-09.md`](../reports/evidence/RELEASE_ROLLBACK_PAIR_2026-12-09.md).
