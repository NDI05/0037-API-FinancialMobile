# Release pair `pam-api` + `pam-sweep` — rollback evidence

> Lanjutan 9 Desember 2026: release set kini juga membawa `pam-privacy` (operator, bukan
> service). Lihat [`RELEASE_ROLLBACK_PAIR_2026-12-09.md`](RELEASE_ROLLBACK_PAIR_2026-12-09.md).

Tanggal: **8 Desember 2026 WIB**
Branch: `work/sprint5-integration`
Kandidat implementasi: **`84f0b3f`** (`build(deploy): install api and sweep as one release pair`)
Basis: `bafb011`
Lingkungan: macOS lokal untuk build/test/harness; **tidak ada** akses, perubahan, atau deploy ke host UAT.

## 1. Ringkasan dan batas

`pam-api` dan `pam-sweep` sekarang diperlakukan sebagai satu pasangan rilis: dibangun
dari commit yang sama, diverifikasi checksum-nya, dipasang bersama, dan di-rollback
bersama. Workflow tidak lagi memakai `pam-api.prev`/`pam-sweep.prev` dari deploy lama
sebagai backup.

| Gate | Status | Bukti |
| --- | --- | --- |
| Build pasangan dari satu SHA + stempel VCS | **PASS lokal** | Kedua binary `vcs.revision=84f0b3f…f894`, `vcs.modified=false` |
| Verifikasi artifact upload sebelum swap | **PASS (kode)** | `upload-artifact` → `download-artifact` → `sha256sum -c` + `cmp` manifest build lokal; belum dijalankan di runner |
| Verifikasi checksum di host sebelum swap | **PASS (kode + harness)** | `release-pair.sh` memeriksa staged dan release-dir copies; transfer host diverifikasi sebelum script |
| Rollback kedua binary pada 5 jalur gagal | **PASS (harness)** | 10 kasus, 57 assertion, 0 gagal |
| Instalasi pertama tanpa `pam-sweep` | **PASS (harness)** | `sweep_existed=0`, tanpa `.prev`, tanpa kegagalan |
| Izin sudo host | **BLOCKED** | Template grant ada di repo; isi sudoers host tidak dapat diverifikasi dari sini |
| Deploy host / manual dispatch | **NOT RUN** | Tidak dijalankan sesuai batas tugas |

**Persetujuan deploy lama tidak berlaku.** Deploy `273344b` (run
[47632192275](https://github.com/NDI05/0037-API-FinancialMobile/actions/runs/47632192275))
hanya mengotorisasi commit itu pada workflow lama yang memasang `pam-api` saja.
Persetujuan tersebut **tidak mencakup** `84f0b3f`, commit evidence ini, atau SHA
merge `main` yang akan datang. Deploy baru memerlukan persetujuan pemilik tertulis
untuk SHA yang benar-benar akan dijalankan.

## 2. Perubahan

| File | Perubahan |
| --- | --- |
| `.github/workflows/deploy-host.yml` | Build kedua binary dari `GITHUB_SHA`; tolak `vcs.modified=true`; manifest `pam-release.sha256`; upload/download artifact dan verifikasi ulang; staging per-run di `/tmp/pam-release-<sha>-<run>-<attempt>`; verifikasi checksum byte di host; jalankan `release-pair.sh`. |
| `scripts/deploy/release-pair.sh` | Preflight checksum, staging + backup per-run di `/opt/pam-api/releases/<id>/`, swap `mv -f`, satu restart, readiness, verifikasi checksum pasca-instal, rollback kedua binary (termasuk karantina untuk instalasi pertama), state `release.env`. |
| `scripts/deploy/test-release-pair.sh` | Harness 10 kasus dengan fake `/opt` tree dan stub `systemctl`, `curl`, `sudo`, `sha256sum`; assertion, bukan hanya log. |
| `deploy/free-host/pam-deploy.sudoers` | Template lima grant minimum + satu perintah persiapan direktori rilis. Tidak dipasang otomatis. |
| `docs/operations/FREE_HOST_DEPLOYMENT.md` | Prosedur pasangan rilis, prasyarat host, semantik rollback, dan batas persetujuan. |
| `docs/operations/DELETION_SWEEP.md` | Menegaskan `pam-sweep` tidak dipasang terpisah di host UAT. |

Tidak ada perubahan pada `internal/gmail/**`, file penghapusan/privacy, service
name/user/path (`pam-api`, user `pam`, `/opt/pam-api`, `/var/lib/pam-api`,
`/etc/pam/pam-api.env`), atau `main`.

## 3. Verifikasi build dan test

Dijalankan pada `84f0b3fd52fa527ac2b9d2c3cb1eae82128ff894`, worktree bersih.

```text
gofmt -l cmd internal          -> (kosong)
go vet ./...                   -> PASS
go build ./...                 -> PASS
go test ./... -count=1         -> PASS (15 paket, 0 FAIL)
```

Build referensi Linux/amd64 di luar checkout (agar VCS stamp bersih):

```text
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -buildvcs=true -ldflags='-s -w' -o <tmp>/pam-api ./cmd/api
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -buildvcs=true -ldflags='-s -w' -o <tmp>/pam-sweep ./cmd/sweep

pam-api    vcs.revision=84f0b3fd52fa527ac2b9d2c3cb1eae82128ff894  vcs.modified=false
           sha256=b586d3e80d27a0afbce475c210de3427c970c90331280d7b473b017759cb5bc7
pam-sweep  vcs.revision=84f0b3fd52fa527ac2b9d2c3cb1eae82128ff894  vcs.modified=false
           sha256=c65a2d48030658ca2c27540dd5ea83e1db449a8707b0b6d3bc3ada93b1016127
```

Hash di atas adalah build referensi lokal; CI menghitung ulang dan memverifikasi
artifact-nya sendiri. Hash host **belum** diambil karena tidak ada deploy.

## 4. Matriks kegagalan harness

Perintah: `bash scripts/deploy/test-release-pair.sh`
Hasil: `SUMMARY cases=10 assertions=57 failed=0` / `RESULT PASS`.

| # | Kasus | Fault yang disuntikkan | Exit | Binary aktif setelah | Verifikasi rollback |
| --- | --- | --- | --- | --- | --- |
| 1 | Sukses + `.prev` lama | `.prev` stale ada, tidak dipakai | 0 | api+sweep baru | `STATE=committed`, backup run dihapus, `.prev` tidak disentuh, `legacy_prev_present=1` |
| 2 | Instalasi pertama | `pam-sweep` tidak ada, tanpa `.prev` | 0 | api baru, sweep baru | `sweep_existed=0`, `STATE=committed` |
| 3 | Gagal pasang API | `mv` staged API gagal | 3 | api+sweep lama | `rollback_ok`, `STATE=rolled_back` |
| 4 | Gagal pasang sweep (API sudah tertukar) | `mv` staged sweep gagal | 3 | api+sweep lama | API yang sudah tertukar dipulihkan, `rollback_ok` |
| 5 | Gagal restart | restart pertama gagal | 3 | api+sweep lama | Restore + restart + readiness, `rollback_ok` |
| 6 | Gagal readiness | `curl` gagal sampai batas percobaan | 3 | api+sweep lama | Readiness pasca-restore dicek ulang, `readiness=ok` |
| 7 | Checksum pasca-instal tidak cocok | API aktif dikorupsi setelah restart | 3 | api+sweep lama | `post_install_api_checksum_mismatch` → rollback + verifikasi checksum |
| 8 | Preflight checksum tidak cocok | SHA expected salah | 2 | api+sweep lama | Tidak ada swap, release dir tidak dibuat |
| 9 | Instalasi pertama + sweep gagal | sweep belum ada, `mv` sweep gagal | 3 | api lama, sweep **absen** | Sweep baru dikarantina, kondisi "belum ada" dipulihkan |
| 10 | Rollback gagal | restart selalu gagal | 4 | api+sweep lama | `STATE=rollback_failed`, exit 4 (tidak diklaim sukses) |

Contoh log kasus 4 (dipangkas, path sandbox):

```text
injected_sudo_failure: mv -f .../sweep_install_failed/staged/pam-sweep .../opt/pam-api/pam-sweep
deploy_failed reason=sweep_install_failed
rollback_start reason=sweep_install_failed
rollback_ok reason=sweep_install_failed api_sha256=f516df5e… sweep_sha256=5382a910… readiness=ok
```

Metadata `release.env` menyimpan `STATE`, `REASON`, SHA baru, SHA sebelumnya
(atau `absent`), `API_EXISTED`/`SWEEP_EXISTED`, dan `LEGACY_PREV_PRESENT`.
Backup hanya berada di direktori rilis run tersebut dan dihapus setelah sukses.

## 5. Perizinan akun deploy

`release-pair.sh` membutuhkan tepat lima perintah `sudo -n`:

| # | Grant | Dipakai untuk |
| --- | --- | --- |
| 1 | `/usr/bin/mv -f /opt/pam-api/releases/* /opt/pam-api/pam-api` | swap/restore API |
| 2 | `/usr/bin/mv -f /opt/pam-api/releases/* /opt/pam-api/pam-sweep` | swap/restore sweep |
| 3 | `/usr/bin/mv -f /opt/pam-api/pam-api /opt/pam-api/releases/pam-api.quarantine` | rollback instalasi pertama API |
| 4 | `/usr/bin/mv -f /opt/pam-api/pam-sweep /opt/pam-api/releases/pam-sweep.quarantine` | rollback instalasi pertama sweep |
| 5 | `/usr/bin/systemctl restart pam-api` | restart saat deploy dan rollback |

Prasyarat sekali jalan (dijalankan pemilik sebagai root, bukan oleh CI):
`install -d -o <deploy-user> -g <deploy-user> -m 0755 /opt/pam-api/releases`.

Template lengkap: [`deploy/free-host/pam-deploy.sudoers`](../../../deploy/free-host/pam-deploy.sudoers).

**Status: BLOCKED untuk deploy host.** Repo tidak pernah mendokumentasikan isi
sudoers host sebelum perubahan ini. Workflow lama memakai `cp -p`, `install`, dan
`systemctl restart`; grant `mv` yang dibutuhkan pasangan rilis belum tentu ada.
Isi `/etc/sudoers.d` host tidak diperiksa dan tidak diubah dari sesi ini, jadi
tidak ada bukti bahwa kelima grant terpasang untuk akun pada secret `DEPLOY_USER`.

Catatan akun: komentar workflow lama menyebut `DEPLOY_USER=pam`, tetapi
`deploy/free-host/bootstrap.sh` membuat user service `pam` dengan shell
`/usr/sbin/nologin`. Akun SSH deploy yang sebenarnya tidak tercatat di repo.
Pemilik harus mengonfirmasi akun itu dan memasang grant di atas sebelum deploy.

Bila grant `mv` tidak ada, swap pertama gagal dan rollback juga tidak dapat
memindahkan binary; deploy berhenti tanpa mengubah binary aktif (exit 3/4),
bukan melanjutkan dengan hak yang lebih tinggi.

## 6. Kandidat dan persetujuan yang dibutuhkan

- Kandidat implementasi: `84f0b3fd52fa527ac2b9d2c3cb1eae82128ff894`.
- Deploy candidate yang diusulkan: commit tersebut setelah di-merge ke `main`;
  workflow akan membangun `GITHUB_SHA` dari merge/push itu.
- Persetujuan yang diperlukan: **persetujuan tertulis pemilik untuk SHA `main`
  hasil merge** (bukan `273344b`, bukan `84f0b3f` sebelum merge), plus konfirmasi
  bahwa `/opt/pam-api/releases` dan lima grant sudo sudah terpasang.
- Manual dispatch juga memerlukan persetujuan untuk SHA yang dipilih.

Tidak ada merge, push `main`, deploy, manual dispatch, atau kontak dengan host
UAT dalam pekerjaan ini. Push hanya ke `work/sprint5-integration`.

## 7. Perintah reproduksi

```bash
git checkout work/sprint5-integration
git rev-parse HEAD                       # 84f0b3f… untuk kandidat ini
gofmt -l cmd internal
go vet ./...
go build ./...
go test ./... -count=1
bash scripts/deploy/test-release-pair.sh # 10 kasus, 57 assertion
```

## Kandidat final terintegrasi `33962f9` — 8 Desember 2026

Setelah lane Gmail digabung, kode kandidat final adalah `33962f9` (release pair + privacy `036` +
Gmail recovery). Build Linux/amd64 dari tree bersih pada SHA tersebut:

| Binary | SHA-256 | VCS |
| --- | --- | --- |
| `pam-api` | `d3944014…985408` | `vcs.revision=33962f9…b83d8`, `modified=false` |
| `pam-sweep` | `9d258b36…b16879` | sama |
| `pam-privacy` | `7e1b130d…3a6ce0` | sama; binary operator satu kali |

`go vet ./...`, `go build ./...`, dan `go test ./... -count=1` PASS; harness rollback 10 kasus/57
assertion PASS. Deploy dari `main` tetap menghasilkan checksum baru yang wajib diverifikasi workflow.

## Kandidat integrasi antara `10fca93` — 8 Desember 2026

Setelah lane privacy digabung, kandidat deploy kode menjadi `10fca93` (release pair + migrasi `036`
+ `pam-privacy`). Branch tip `501171c` hanya menambah dokumen ini; checksum runtime mengikuti SHA
`main` hasil merge dan wajib diverifikasi ulang oleh workflow. Build Linux/amd64 dari tree kode
`10fca93`:

| Binary | SHA-256 | VCS |
| --- | --- | --- |
| `pam-api` | `06b24556…e2fa0` | `vcs.revision=10fca93…bd82`, `modified=false` |
| `pam-sweep` | `a3c8b6d9…331c9` | sama |
| `pam-privacy` | `37c34b95…491ef` | sama; binary operator satu kali, bukan pasangan layanan |

`go vet ./...` dan `go test ./... -count=1` PASS pada tree yang sama; harness rollback tetap
10 kasus/57 assertion. Persetujuan deploy harus menyebut SHA `main` hasil merge, bukan `84f0b3f`.

Untuk build referensi Linux/amd64 dan pemeriksaan stempel VCS, lihat §3.
