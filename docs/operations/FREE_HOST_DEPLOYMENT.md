# Deploy host gratis (Ubuntu/Oracle/GCP)

Panduan ini tersimpan di `docs/operations/`; file bootstrap, service, sudoers, dan Caddy tetap berada di `deploy/free-host/`. Jalankan perintah dari root repo kecuali disebut lain. Push dokumentasi saja tidak memicu deploy otomatis; manual dispatch tetap tersedia.

Artefak ini untuk satu VM Linux kecil yang menjalankan proses Go terus-menerus
(perlu untuk polling Gmail). Database memakai Turso/libSQL, jadi VM tidak butuh
disk persisten besar.

## 1. Bangun binary

`pam-api` dan `pam-sweep` adalah satu pasangan rilis: keduanya dibangun dari
commit yang sama, diverifikasi, dipasang, dan di-rollback bersama. Jangan
memasang salah satunya secara terpisah.

```bash
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
  PAM_GOROOT="$(git rev-parse --show-toplevel)/.toolchain/go" \
  ./.toolchain/go/bin/go build -trimpath -buildvcs=true -ldflags="-s -w" -o pam-api ./cmd/api
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
  PAM_GOROOT="$(git rev-parse --show-toplevel)/.toolchain/go" \
  ./.toolchain/go/bin/go build -trimpath -buildvcs=true -ldflags="-s -w" -o pam-sweep ./cmd/sweep
sha256sum pam-api pam-sweep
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
`curl` tanpa sudo. Bila grant belum terpasang, deploy berhenti sebagai
**BLOCKED**, bukan mencoba menaikkan hak akses.

## 4. Deploy pasangan rilis

Workflow: [`.github/workflows/deploy-host.yml`](../../.github/workflows/deploy-host.yml).
Script host: [`scripts/deploy/release-pair.sh`](../../scripts/deploy/release-pair.sh).

Urutan yang dijalankan:

1. `go vet`, seluruh test, lalu build `pam-api` dan `pam-sweep` dari
   `GITHUB_SHA` yang sama. Keduanya harus melaporkan `vcs.revision=<sha>` dan
   `vcs.modified=false`.
2. Checksum kedua binary ditulis ke `pam-release.sha256`, diunggah sebagai
   artifact, diunduh ulang, dan diverifikasi terhadap manifest build lokal
   **sebelum** host disentuh.
3. Binary dan manifest di-`scp` ke `/tmp/pam-release-<sha>-<run>-<attempt>/`,
   lalu checksum byte yang mendarat di host diverifikasi ulang.
4. Script host memverifikasi checksum lagi, menyalin kedua binary ke
   `/opt/pam-api/releases/<release-id>/staged/`, dan memverifikasinya.
5. Backup binary aktif dibuat **di dalam direktori rilis tersebut**. File
   `pam-api.prev`/`pam-sweep.prev` dari deploy lama hanya dilaporkan
   (`legacy_prev_present`), tidak pernah dipakai sebagai backup.
6. Kedua binary di-swap dengan `mv -f` (rename pada filesystem yang sama),
   service di-restart sekali, `/readyz` ditunggu, lalu checksum kedua binary
   aktif diverifikasi.
7. Bila sukses, backup run ini dihapus dan `release.env` ditandai
   `STATE=committed`. Bila gagal, **kedua** binary dipulihkan, service
   di-restart, readiness dan checksum hasil restore diverifikasi.

Kode keluar script: `0` sukses, `2` preflight gagal (binary aktif belum
disentuh), `3` deploy gagal dan rollback terverifikasi, `4` rollback tidak
terverifikasi. Workflow gagal pada `2`/`3`/`4`.

Instalasi pertama tidak memerlukan `pam-sweep` lama: bila
`/opt/pam-api/pam-sweep` belum ada, script mencatat `sweep_existed=0`, memasang
binary baru, dan bila rollback terjadi, memindahkan sweep baru ke karantina
`/opt/pam-api/releases/pam-sweep.quarantine` sehingga kondisi "belum ada"
kembali. Tidak ada `.prev` yang dibuat atau dibutuhkan.

Deploy nyata dan manual dispatch memerlukan persetujuan pemilik terpisah untuk
commit yang akan dijalankan. Persetujuan deploy lama tidak berlaku untuk SHA
baru.

## 5. Rollback

Rollback otomatis terjadi bila salah satu dari ini gagal: pasang `pam-api`,
pasang `pam-sweep`, restart service, readiness, atau checksum pasca-instal.
Rollback memulihkan **kedua** binary dari backup run yang sama, bukan hanya
yang gagal, lalu memverifikasi checksum dan readiness.

Untuk rollback manual setelah rilis dinyatakan sukses:

1. Deploy ulang commit sebelumnya melalui workflow (artifact 14 hari) atau
   jalankan `release-pair.sh` dengan binary dari commit tersebut.
2. Jangan memakai `pam-api.prev`/`pam-sweep.prev` lama; file itu bukan backup
   run saat ini dan tidak diverifikasi.
3. Setelah pulih, cek `/healthz`, `/readyz`, dan checksum kedua binary terhadap
   build commit yang dituju.

Backup otomatis hanya dipertahankan sampai rilis baru dinyatakan sehat. Untuk
investigasi kegagalan, metadata `release.env` dan karantina tetap ada di
`/opt/pam-api/releases/`.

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
