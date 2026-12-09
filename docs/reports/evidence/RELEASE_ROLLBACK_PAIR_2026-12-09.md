# Release set `pam-api` + `pam-sweep` + `pam-privacy` — rollback, staging, dan migrasi 036

Tanggal: **9 Desember 2026 WIB**
Branch: `work/sprint5-integration`
Kandidat kode: **`7a574f6cf70fd842ab66a9873cf325c5975ab8eb`** (`build(deploy): carry verified pam-privacy in the release set`)
Basis: `c6e2c82` (kode final terintegrasi `33962f9`)
Lingkungan: build/test/harness lokal pada 9 Desember 2026. Deploy UAT kemudian dijalankan setelah
persetujuan pemilik (lihat §12); tidak ada akses Gmail atau perubahan data nyata selain migrasi yang
dipicu deploy.

## 1. Ringkasan dan batas

Release set sekarang membawa tiga binary dari satu SHA kandidat:

| Binary | Peran | Perlakuan rilis |
| --- | --- | --- |
| `pam-api` | service HTTP | dipasang bersama `pam-sweep`, restart sekali, rollback bersama |
| `pam-sweep` | binary sweep manual/cron | dipasang bersama `pam-api`, rollback bersama |
| `pam-privacy` | operator `schema`/`audit`/`cancel` | **bukan service**; di-staging setelah pasangan committed; tidak restart, tidak rollback |

| Gate | Status | Bukti |
| --- | --- | --- |
| Build tiga binary dari satu SHA + stempel VCS | **PASS lokal** | Ketiganya `vcs.revision=7a574f6…b8eb`, `vcs.modified=false` |
| Manifest checksum + artifact upload/download | **PASS (kode)** | `pam-release.sha256` memuat tiga binary; verifikasi `sha256sum -c` + `cmp` manifest; belum dijalankan di runner |
| Verifikasi byte di host sebelum swap | **PASS (kode + harness)** | Transfer `/tmp` diverifikasi; `release-pair.sh` memverifikasi staged dan release-dir copies |
| Staging `pam-privacy` setelah pair committed | **PASS (harness)** | 18 kasus/133 assertion; kasus sukses dan kegagalan staging |
| Rollback pasangan api+sweep tidak melibatkan privacy | **PASS (harness)** | Semua jalur rollback: `PRIVACY_STATE=skipped_rollback`, tidak ada binary operator |
| `pam-privacy schema` pada schema 35 dan 36 | **PASS (Go test)** | `TestPrivacySchemaReports35Then36WithoutPII`; baris lama utuh setelah `036` |
| Preflight sweep OFF | **PASS (harness)** | Timer/service aktif dan `DELETION_SWEEP_ENABLED=true` menolak deploy (`exit 2`) |
| Deploy host / dispatch / merge | **NOT RUN** | Tidak dijalankan sesuai batas tugas |
| Isi sudoers host | **TIDAK DIVERIFIKASI** | Pemilik melaporkan lima grant terpasang; sesi ini tidak menyentuh host |

## 2. Perubahan

| File | Perubahan |
| --- | --- |
| `.github/workflows/deploy-host.yml` | Build `pam-api`, `pam-sweep`, `pam-privacy` dari `GITHUB_SHA`; tolak `vcs.modified=true`; manifest tiga binary; upload/download + verifikasi ulang; transfer dan verifikasi byte di host; kirim `PRIVACY_SHA256`/`STAGED_PRIVACY`; cetak lokasi operator di step summary; verifikasi checksum/`/readyz`/schema 36 di host. |
| `scripts/deploy/release-pair.sh` | Preflight checksum privacy; preflight `systemctl is-active` timer/service sweep dan flag `DELETION_SWEEP_ENABLED`; staging privacy hanya setelah pair committed; sidecar `.sha256`; `exit 5` bila staging gagal tanpa rollback pasangan; metadata `PRIVACY_*` dan `SWEEP_*`; rollback pair tidak menyentuh privacy. |
| `scripts/deploy/test-release-pair.sh` | 18 kasus/133 assertion: privacy sukses, privacy preflight mismatch, staging gagal, checksum pasca-copy gagal, tidak ada privacy di semua rollback, timer/service/env sweep, env unreadable, pair-only compatibility. |
| `cmd/pam-privacy/main.go` | Subcommand read-only `schema [--require N]`: `schema_migrations`, tabel/kolom cancellation, JSON agregat tanpa owner/PII. |
| `cmd/pam-privacy/main_test.go` | Uji schema 35 dan 36 memakai rantai migrasi asli; `--require 36`; baris `deletion_requests` lama utuh setelah `036`; output tidak memuat penanda owner/request. |
| `docs/operations/FREE_HOST_DEPLOYMENT.md` | Build tiga binary, urutan deploy, lokasi privacy, `exit 5`, verifikasi pasca-deploy, rollback + migrasi `036` forward-only. |
| `docs/operations/DELETION_SWEEP.md` | Preflight timer/service/env, checklist schema 36, urutan deploy `036`, path binary operator, rollback forward-only. |

Tidak ada perubahan pada schema/migrasi, `internal/gmail/**`, handler HTTP, service name/user/path, atau `deploy/free-host/pam-deploy.sudoers`.

## 3. Verifikasi build dan test

Dijalankan pada `7a574f6cf70fd842ab66a9873cf325c5975ab8eb`, worktree bersih.

```text
gofmt -l cmd internal          -> (kosong)
go vet ./...                   -> PASS
go build ./...                 -> PASS
go test ./... -count=1         -> PASS (15 paket dengan test, 3 paket tanpa test, 0 FAIL)
bash scripts/deploy/test-release-pair.sh
                               -> SUMMARY cases=18 assertions=133 failed=0 / RESULT PASS
```

Build referensi Linux/amd64 di luar checkout (agar VCS stamp bersih):

```text
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -buildvcs=true \
  -ldflags='-s -w' -o <tmp>/pam-api ./cmd/api
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -buildvcs=true \
  -ldflags='-s -w' -o <tmp>/pam-sweep ./cmd/sweep
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -buildvcs=true \
  -ldflags='-s -w' -o <tmp>/pam-privacy ./cmd/pam-privacy

pam-api      vcs.revision=7a574f6cf70fd842ab66a9873cf325c5975ab8eb  vcs.modified=false
             sha256=c796bc1568d932ef1d0dd9aa43ad6feed4f23604da7096f493db9e469821dccb
pam-sweep    vcs.revision=7a574f6cf70fd842ab66a9873cf325c5975ab8eb  vcs.modified=false
             sha256=759bf308dc38d3d45bddbbabf9f0e95b790c20aba0e71d992518ee86bdc4b216
pam-privacy  vcs.revision=7a574f6cf70fd842ab66a9873cf325c5975ab8eb  vcs.modified=false
             sha256=98b4e32b9d01c0b88e30e1b9ae925856500ac7f2148bea84bf2dbc2575e67f53
```

Hash di atas adalah build referensi lokal dari commit kode `7a574f6`. Workflow membangun ulang
dari `GITHUB_SHA` `main` hasil merge dan memverifikasi artifact-nya sendiri; hash host belum diambil
karena tidak ada deploy. Build pada docs tip `a984ec0` menghasilkan checksum berbeda karena stempel
VCS; target deploy yang diminta tetap commit kode `7a574f6`, dan commit dokumen setelahnya tidak
termasuk SHA deploy.

**Verifikasi ulang lead (9 Desember 2026).** `gofmt -l cmd internal`, `go vet ./...`,
`go build ./...`, `go test ./... -count=1`, dan `bash scripts/deploy/test-release-pair.sh`
dijalankan ulang pada docs tip `a984ec0` (kode sama dengan `7a574f6`): PASS, `cases=18
assertions=133 failed=0`. Build Linux/amd64 pada `a984ec0` juga `vcs.modified=false`; checksumnya
berbeda dari tabel di atas karena stempel VCS, bukan karena perubahan kode.

## 4. Matriks harness

Perintah: `bash scripts/deploy/test-release-pair.sh`
Hasil: `SUMMARY cases=18 assertions=133 failed=0` / `RESULT PASS`.

| # | Kasus | Fault | Exit | Hasil |
| --- | --- | --- | --- | --- |
| 1 | Sukses + `.prev` lama | `.prev` stale | 0 | pair baru, privacy staged, satu restart, backup dihapus |
| 2 | Instalasi pertama | sweep belum ada | 0 | pair baru, privacy staged |
| 3 | Gagal pasang API | `mv` API gagal | 3 | pair lama, privacy tidak ada (`skipped_rollback`) |
| 4 | Gagal pasang sweep | `mv` sweep gagal | 3 | pair lama, privacy tidak ada |
| 5 | Gagal restart | restart pertama gagal | 3 | pair lama, privacy tidak ada |
| 6 | Gagal readiness | `curl` gagal | 3 | pair lama, privacy tidak ada |
| 7 | Checksum pasca-instal | API dikorupsi | 3 | pair lama, privacy tidak ada |
| 8 | Preflight checksum API | SHA salah | 2 | tidak ada swap, tidak ada release dir |
| 9 | Instalasi pertama + sweep gagal | sweep belum ada, `mv` gagal | 3 | sweep tetap absen, privacy tidak ada |
| 10 | Rollback gagal | restart selalu gagal | 4 | `STATE=rollback_failed`, privacy tidak ada |
| 11 | Privacy preflight mismatch | SHA privacy salah | 2 | pair tidak disentuh, tidak ada release dir |
| 12 | Staging privacy gagal | sumber privacy hilang saat restart | 5 | pair committed, `PRIVACY_STATE=failed`, tanpa rollback |
| 13 | Checksum privacy pasca-copy | byte privacy dikorupsi | 5 | pair committed, file privacy dihapus, `failed` |
| 14 | Timer sweep aktif | `is-active=active` | 2 | pair tidak disentuh |
| 15 | Service sweep aktif | `is-active=active` | 2 | pair tidak disentuh |
| 16 | `DELETION_SWEEP_ENABLED="true"` | env quoted true | 2 | pair tidak disentuh |
| 17 | Env file tidak terbaca | mode `000` | 0 | warning operator, deploy lanjut, privacy staged |
| 18 | Pemanggil pair-only | privacy tidak diberikan | 0 | pair baru, `PRIVACY_STATE=not_requested` |

Metadata `release.env` sekarang menyimpan `PRIVACY_REQUESTED`, `PRIVACY_SHA256`, `PRIVACY_STATE`,
`PRIVACY_PATH`, `SWEEP_TIMER_STATE`, `SWEEP_SERVICE_STATE`, dan `SWEEP_ENV_STATE` di samping field
pasangan yang sudah ada.

## 5. Urutan deploy dan migrasi 036

1. **Sweep OFF.** `pam-deletion-sweep.timer` dan `pam-deletion-sweep.service` harus `inactive`;
   `DELETION_SWEEP_ENABLED=false`. Script menolak deploy bila unit aktif atau flag terbaca `true`.
   Bila env tidak terbaca, operator harus mengonfirmasi flag di luar band.
2. **Build dan verifikasi artifact.** Tiga binary dari satu SHA; manifest checksum; upload,
   download, `sha256sum -c`, dan `cmp` manifest lokal; transfer `/tmp` dan verifikasi byte di host.
3. **Preflight host.** Checksum staged, direktori `releases/` writable, sweep tidak aktif. Tidak ada
   binary aktif yang disentuh bila preflight gagal (`exit 2`).
4. **Swap pasangan dan restart.** `pam-api` + `pam-sweep` dipasang dengan `mv -f`, service
   di-restart **sekali**. `store.Open` menerapkan migrasi tertunda, termasuk `036`, sebelum HTTP
   server mendengarkan. `/readyz` dan checksum pasangan diverifikasi.
5. **Staging privacy.** Setelah pasangan committed, `pam-privacy` disalin ke
   `/opt/pam-api/releases/<release-id>/operator/pam-privacy` dan diverifikasi checksum-nya. Tidak
   ada restart. Lokasi dan checksum dicetak di step summary.
6. **Verifikasi pasca-deploy.** Checksum ketiga binary, `/readyz` host, `pam-privacy schema
   --require 36` (otomatis bila `/etc/pam/pam-api.env` terbaca; jika tidak, operator menjalankan
   perintah yang dicetak), lalu `/healthz` dan `/readyz` publik.

Migrasi `036` berjalan di dalam satu transaksi: tabel `deletion_requests` dibangun ulang dengan
state `CANCELLED` dan kolom cancellation, baris lama disalin, lalu index dibuat. Bila migrasi gagal,
API gagal start; tidak ada schema setengah jadi. Uji lokal schema 35 → 36 memastikan baris
`PENDING` dan `receipt_hash` lama tidak berubah.

## 6. Rollback

- **Pasangan service** tetap rollback bersama seperti sebelumnya. Kegagalan pasang API/sweep,
  restart, readiness, atau checksum pasca-instal memulihkan kedua binary dari backup run yang sama
  dan memverifikasi checksum + readiness.
- **Privacy tidak pernah menggagalkan rollback pasangan.** Privacy baru di-staging setelah pasangan
  committed; pada semua jalur rollback, direktori `operator/` tidak ada dan metadata mencatat
  `PRIVACY_STATE=skipped_rollback`. Kegagalan staging privacy setelah commit menghasilkan `exit 5`
  dengan `STATE=committed` + `PRIVACY_STATE=failed`, tanpa rollback pasangan.
- **Rilis gagal tidak meninggalkan privacy committed.** Binary privacy di `/tmp` dihapus pada
  sukses maupun gagal; direktori rilis yang di-rollback tidak pernah menerima salinan privacy.
- **Setelah rollback manual**, gunakan binary privacy dari direktori rilis yang `release.env`-nya
  `STATE=committed` dan `API_SHA256`-nya cocok dengan `/opt/pam-api/pam-api` yang aktif. Jangan
  memakai privacy dari rilis terbaru yang gagal.
- **Migrasi 036 forward-only.** Rollback API tidak mengembalikan schema 35. Rollback penuh
  memerlukan restore backup database pra-deploy (dengan kehilangan tulisan setelah snapshot) atau
  forward-fix. Persetujuan pemilik harus menyebut backup pra-deploy yang terverifikasi **atau**
  waiver tertulis bahwa rollback pasca-`036` hanya dilakukan dengan forward-fix.

## 7. Perizinan dan lokasi

Tidak ada grant sudo baru. Lima grant di `deploy/free-host/pam-deploy.sudoers` tetap sama:
`mv` ke dua binary aktif, `mv` kedua binary aktif ke karantina, dan `systemctl restart pam-api`.
Staging privacy, backup, dan verifikasi berjalan sebagai akun deploy di dalam
`/opt/pam-api/releases/`; `systemctl is-active`, `sha256sum`, `curl`, dan `pam-privacy schema`
tidak memerlukan sudo.

Lokasi operator setelah sukses:

```text
/opt/pam-api/releases/<sha>-<run>-<attempt>/operator/pam-privacy
/opt/pam-api/releases/<sha>-<run>-<attempt>/operator/pam-privacy.sha256
```

## 8. Persetujuan yang dibutuhkan (belum dieksekusi)

Teks persetujuan yang harus diberikan pemilik sebelum dispatch/merge:

> Saya menyetujui deploy Finance Mobile Sprint 5 dari kandidat kode
> `7a574f6cf70fd842ab66a9873cf325c5975ab8eb` pada branch `work/sprint5-integration`
> (commit bukti setelahnya hanya dokumen) setelah di-merge ke `main`, sehingga workflow
> membangun dan memverifikasi `GITHUB_SHA` hasil merge. Deploy ini mencakup `pam-api`,
> `pam-sweep`, dan `pam-privacy` dari SHA yang sama, serta migrasi `036` yang membangun ulang
> `deletion_requests` secara forward-only. Saya mengonfirmasi deletion sweep tetap **OFF**
> (`pam-deletion-sweep.timer`/`.service` inactive dan `DELETION_SWEEP_ENABLED=false`) selama
> deploy. Saya memahami rollback binary tidak mengembalikan schema 35 dan menyetujui salah satu:
> backup database pra-deploy sudah dibuat dan diverifikasi, **atau** rollback pasca-`036` hanya
> dilakukan dengan forward-fix. Saya juga mengonfirmasi `/opt/pam-api/releases` dan lima grant
> sudo sudah terpasang untuk akun deploy.

Persetujuan ini **tidak** diberikan atau dijalankan oleh sesi ini. Manual dispatch juga memerlukan
persetujuan untuk SHA yang dipilih; persetujuan lama (`273344b` atau `84f0b3f`) tidak berlaku.

## 9. Status sebelum deploy

- **Deploy, merge, push `main`, dan manual dispatch: NOT RUN pada saat bagian ini ditulis**; deploy
  kemudian dijalankan setelah persetujuan (lihat §12).
- **Verifikasi isi sudoers host: BLOCKED** — tidak ada akses host dari sesi ini. Pemilik melaporkan
  lima grant sudah terdaftar; repo hanya memuat template.
- **Verifikasi schema 36 pada database UAT: BELUM TERVERIFIKASI EKSPLISIT** — workflow melewati
  pemeriksaan karena env service tidak terbaca akun deploy; API readiness setelah restart menunjukkan
  migrasi diterapkan. Perintah operator ada di §12. **Superseded:** verifikasi operator langsung
  sesudah §12 mengembalikan `schemaVersion=36`, `appliedCount=36`, dan `migration036Applied=true`.
- **Build/verifikasi artifact di GitHub runner: PASS setelah deploy** — run `48252147904` membangun
  dan memverifikasi artifact (lihat §12).
- **Binary Linux/amd64 diuji eksekusinya di host: PASS untuk `pam-api`/`pam-sweep` (readiness);
  `pam-privacy` belum dieksekusi operator** — lihat §12.
- Risiko yang tersisa: API lama pasca-rollback tidak mengenal state `CANCELLED`; backup/snapshot
  database dan retensi backup tetap di luar cakupan tooling ini.

## 10. Bukti di repo vs artefak lokal

Tersimpan di repo:

- Perubahan workflow, script rilis, harness, subcommand `schema`, test, dan dokumentasi operasi.
- Dokumen bukti ini.
- Checksum build referensi di §3 (bukan binary).

Hanya di mesin lokal (tidak di-commit, tidak diunggah):

- Build referensi Linux/amd64 dari `7a574f6` di
  `/private/var/folders/8l/n4m_jl991dx892sxytfby8fh0000gn/T/opencode/fm-sprint5-release-7a574f6/`.
- Artefak referensi lama `pam-privacy` dari `c6e2c82` di
  `~/.local/share/finance-mobile/uat-prep-2026-12-09/` (`sha256=ef3f295f…e7813`). Artefak ini
  **bukan** kandidat baru dan tidak boleh dipakai untuk deploy.

## 11. Perintah reproduksi

```bash
git checkout work/sprint5-integration
git rev-parse HEAD                       # 7a574f6… untuk commit kode
gofmt -l cmd internal
go vet ./...
go build ./...
go test ./... -count=1
bash scripts/deploy/test-release-pair.sh # 18 kasus, 133 assertion
```

Build referensi Linux/amd64 dan pemeriksaan stempel VCS mengikuti §3. Perintah di atas dijalankan
lokal sebelum deploy.

## 12. Deploy UAT 9 Desember 2026

Persetujuan pemilik: merge `work/sprint5-integration` (`73bc085`, kode `7a574f6`) ke `main`, deploy
tiga binary, migrasi `036` forward-only, sweep OFF, dan backup database pra-deploy yang sudah
dibuat/diverifikasi (lokasi tidak dicatat di repo).

| Langkah | Hasil |
| --- | --- |
| Merge | fast-forward `4d025dc` → `73bc085`; push `main` memicu `deploy-host` |
| Workflow | run [`48252147904`](https://github.com/NDI05/0037-API-FinancialMobile/actions/runs/48252147904), **success**, 2m38s |
| Build | ketiga binary `vcs.revision=73bc085…`, `vcs.modified=false` |
| Release ID | `73bc08596966936de5dee3c0fe666931564f2da3-48252147904-1` |
| Operator path | `/opt/pam-api/releases/73bc08596966936de5dee3c0fe666931564f2da3-48252147904-1/operator/pam-privacy` |

Checksum artifact yang terverifikasi dan terpasang:

| Binary | SHA-256 |
| --- | --- |
| `pam-api` | `1978cb62303278d9c92e29a55ff5ed973314a5dda5f3b4aae840c9e1a2786b00` |
| `pam-sweep` | `827b63223ad084514fdea420b0eda035709be7c50b71da7e2997ffb6c80cdf79` |
| `pam-privacy` | `5079df0b4e05ee1d28bb7160c68eeebb02041d47a648abf6f021c80946c9994a` |

Checksum ini berbeda dari build referensi `7a574f6` di §3 karena stempel VCS `GITHUB_SHA`, bukan
karena perubahan kode.

Verifikasi host dan publik:

- `release_pair_ok … privacy_state=staged readiness=ok`
- `host_checksums_ok`, `host_readiness_ok`, `/healthz` dan `/readyz` publik 200
- `/openapi.json` host identik dengan kandidat: 48 path, parameter `day`, state `CANCELLED`
- **Schema 36 belum diverifikasi eksplisit:** `schema_check=skipped reason=env_unreadable` karena
  `/etc/pam/pam-api.env` tidak terbaca akun deploy. API siap setelah restart, sehingga migrasi
  diterapkan; verifikasi operator tetap diperlukan. **Superseded:** verifikasi langsung di bagian
  akhir dokumen mengembalikan `schemaVersion=36`, `appliedCount=36`, `migration036Applied=true`.
- **Sweep:** timer/service tidak aktif (preflight tidak gagal); `DELETION_SWEEP_ENABLED` tidak
  terbaca (`sweep_preflight_warning env=unreadable`), pemilik mengonfirmasi false.

Verifikasi operator yang belum dijalankan (butuh env/root dan ID out-of-band):

```bash
set -a; . /etc/pam/pam-api.env; set +a
/opt/pam-api/releases/73bc08596966936de5dee3c0fe666931564f2da3-48252147904-1/operator/pam-privacy \
  schema --require 36
pam-privacy audit --owner "$OWNER_ID" --request "$REQUEST_ID"
pam-privacy cancel --owner "$OWNER_ID" --request "$REQUEST_ID" \
  --actor "$ACTOR_OWNER_ID" --reason owner-requested --dry-run
```

`audit` dan `cancel --dry-run` adalah read-only; `--apply` memerlukan persetujuan terpisah setelah
dry-run ditinjau. Tidak ada rollback pada deploy ini; pasangan api+sweep committed dan privacy
di-staging.

## Verifikasi operator langsung, 9 Desember 2026

Akses SSH `pam@<host>` dengan kunci deploy dan `sudo` read-only. Angka di bawah diukur langsung,
bukan dari log workflow.

| Pemeriksaan | Hasil |
| --- | --- |
| `pam-privacy schema --require 36` | `schemaVersion=36`, `appliedCount=36`, `migration036Applied=true`, `readyForCancel=true` |
| `sha256sum` `/opt/pam-api/pam-api` | `1978cb62303278d9c92e29a55ff5ed973314a5dda5f3b4aae840c9e1a2786b00` |
| `sha256sum` `/opt/pam-api/pam-sweep` | `827b63223ad084514fdea420b0eda035709be7c50b71da7e2997ffb6c80cdf79` |
| `sha256sum` operator `pam-privacy` | `5079df0b4e05ee1d28bb7160c68eeebb02041d47a648abf6f021c80946c9994a` |
| `/openapi.json` | 200; sha256 `772bb18b12288c0851fbe1c650ea4db3e5da4aac925bcd4daf8d335b0670f520`, byte-identik dengan kandidat |
| Sweep | `pam-deletion-sweep.timer` dan service `inactive`; `DELETION_SWEEP_ENABLED` tidak ada di env/unit, sehingga default kode `false` |
| Audit privacy | `ownerFound=true`, `ownerStatus=ACTIVE`, `pendingRequestCount=0`, `requestStateCounts={"CANCELLED":1}`, `cancelAuditCount=1` |

Dengan ini klaim “schema 36 belum diverifikasi eksplisit” dan “checksum host hanya attestasi
workflow” sudah digantikan oleh pengukuran langsung. Tidak ada deploy ulang, rollback, atau
perubahan data pada verifikasi ini.
