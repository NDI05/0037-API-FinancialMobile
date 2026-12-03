# Verifikasi QA final independen — Finance Mobile v0.3 (`4a2f871`)

**Tanggal:** 3 Desember 2026 WIB
**SHA final yang diuji:** `4a2f8718cb13f27013699d6eb7bef33b17cb9aa3`
**Commit:** `merge: independent QA baseline` (2026-12-03 23:43:45 +0700)
**Branch QA:** `feat/fm-live-qa`
**Worktree QA:** `.worktrees/fm-live-qa`
**SRS acuan:** `pam-app/docs/specifications/Finance_Mobile_SRS_v0.3.pdf` (SHA-256 `12726cf6a9037181757cf8229ab3754897e950fda4480571f8b0041e0cf3007c`)

Dokumen ini adalah verifikasi independen, bukan perbaikan kode. Tidak ada kode produksi yang diubah,
tidak ada push/merge ke `main`, dan tidak ada database atau artefak build yang di-commit. Database
bukti Jago, FCM, dan listener UAT `18090` hanya dibuka dengan mode baca-saja.

## 1. Ringkasan gate

| Gate | Hasil | Bukti ringkas |
| --- | --- | --- |
| Integritas worktree | **PASS** | `HEAD` tepat `4a2f871`; `git status` bersih sebelum dokumen QA dibuat. |
| Format | **PASS** | `gofmt -l cmd internal` tidak menghasilkan file. |
| Whitespace diff | **PASS** | `git diff --check` tidak menghasilkan output, exit `0`. |
| Build | **PASS** | `./scripts/go.sh build ./...` exit `0`. |
| Vet | **PASS** | `./scripts/go.sh vet ./...` exit `0`. |
| Test penuh | **PASS** | `./scripts/go.sh test ./... -count=1` exit `0`; 13 paket `ok`, 3 paket tanpa test. |
| Migrasi terarah | **PASS** | 12 test fresh/upgrade/schema/Jago/notification lulus. |
| OpenAPI terarah | **PASS** | 3 test OpenAPI lulus. |
| Smoke runtime `18095` | **PASS** | `/healthz`, `/readyz`, `/openapi.json`, `/docs` semuanya `200`. |
| Schema runtime | **PASS** | 33 migrasi. |
| Katalog bank | **PASS** | 34 katalog aktif. |
| Sumber impor aktif | **PASS** | 5 sumber aktif; 0 sumber Jago aktif. |
| Hash OpenAPI | **PASS** | Dokumen yang disajikan identik dengan `internal/httpapi/openapi.json`. |
| Bukti Jago | **PASS** | 995 transaksi; 8 QRIS Desember; 16 TRANSFER November; replay dan total stabil. |
| Bukti FCM | **PASS** | 3 event DELTA; 3 delivery `SENT`; perangkat/preferensi sesuai; replay tidak menduplikasi. |
| Scan PII/rahasia | **PASS** | Tidak ada email mentah, token, kunci, nomor rekening, atau nominal individu di dokumen baru. |
| Host UAT | **PASS terjangkau** | Empat endpoint `200`; OpenAPI identik; host masih pada kode `24d22ec`, deploy belum dilakukan. |
| Baseline live `18090` | **PASS baca-saja** | PID `28465` hidup; schema 33; 971 transaksi email; Jago `0`; event/delivery `0`. |

**Kesimpulan gate teknis:** seluruh gate build, vet, test, migrasi, OpenAPI, smoke, dan verifikasi
bukti lulus. Status belum release-ready karena keputusan aktivasi Jago dan bukti impor DELTA/FCM
dengan email bank asli masih menjadi blocker terpisah, serta host UAT belum di-deploy ke SHA final.

## 2. Build, vet, test, dan format

Lingkungan: Go `1.27.4 darwin/arm64`, SQLite `3.54.0`.

| Perintah | Hasil |
| --- | --- |
| `gofmt -l cmd internal` | Tidak ada output, exit `0`. |
| `git diff --check` | Tidak ada output, exit `0`. |
| `./scripts/go.sh build ./...` | Exit `0`. |
| `./scripts/go.sh vet ./...` | Exit `0`. |
| `./scripts/go.sh test ./... -count=1` | Exit `0`. |

Paket yang menjalankan test dan lulus: `internal/analysis`, `internal/audit`, `internal/auth`,
`internal/categoryllm`, `internal/config`, `internal/crypto`, `internal/finance`, `internal/gmail`,
`internal/httpapi`, `internal/llm`, `internal/push`, `internal/retention`, `internal/store`.
Tiga paket tanpa test: `cmd/api`, `cmd/pam-admin`, `cmd/pam-audit`.

### 2.1 Migrasi dan notifikasi

Perintah:

```sh
./scripts/go.sh test ./internal/store \
  -run 'TestFresh|TestUpgrade|TestSchema|TestJagoSources|TestNotification' \
  -count=1
```

Hasil: **PASS**, exit `0`, 12 test lulus:

- `TestJagoSourcesAreHeldAfterMigration032`
- `TestSchemaHasExactly33Migrations`
- `TestUpgradeFrom020AppliesGoogleSSO`
- `TestUpgradeRepairsLegacyEmailAmounts`
- `TestFreshDatabaseReachesOnboardingSchema`
- `TestUpgradeFrom022PreservesLegacyDataAndLeavesBanksNull`
- `TestUpgradeFrom029KeepsLegacyCoverageSafeAndHoldsJagoSources`
- `TestFreshNotificationRecoverySchemaDefaults`
- `TestUpgradeFrom032AddsNotificationRecoveryWithoutRetroactiveEvents`
- `TestNotificationDeliveriesDecryptTokenAndTrackRetryState`
- `TestNotificationDeliveryClaimIsExclusiveAndLeased`
- `TestNotificationDeliveryClaimIsAtomicUnderParallelWorkers`

### 2.2 OpenAPI

Perintah:

```sh
./scripts/go.sh test ./internal/httpapi -run 'TestOpenAPI' -count=1
```

Hasil: **PASS**, exit `0`:

- `TestOpenAPISpecIsWellFormed`
- `TestOpenAPICoversActualRoutes`
- `TestOpenAPIDocumentAndSwaggerUIAreServed`

## 3. Smoke runtime pada port `18095`

API dijalankan dari build `4a2f871` dengan database sementara di luar repo, `APP_ENV=development`,
Gmail/FCM/category LLM nonaktif, dan port `18095`. Port `18090` tidak disentuh. Proses dihentikan
dengan `SIGTERM` setelah pemeriksaan; tidak ada listener yang ditinggalkan.

| Endpoint | Status | Isi ringkas |
| --- | ---: | --- |
| `/healthz` | `200` | `{"status":"ok","uptimeSeconds":0}` |
| `/readyz` | `200` | `{"status":"ready"}` |
| `/openapi.json` | `200` | Dokumen OpenAPI. |
| `/docs` | `200` | Halaman Swagger UI dengan `SwaggerUIBundle`. |

| Pemeriksaan database sementara | Hasil |
| --- | ---: |
| `schema_migrations` | 33 |
| `bank_catalog` aktif | 34 |
| `bank_import_sources` aktif | 5 |
| Sumber Jago aktif | 0 |

Lima sumber aktif adalah BRI QRIS/TRANSFER/BI-FAST dan Mandiri QRIS/BI-FAST. Dokumen OpenAPI yang
disajikan memiliki SHA-256
`8c47632b837b7fc79fdff11b30ebf575e82385826e413762fd10f3e850001739`, sama persis dengan
`internal/httpapi/openapi.json`.

## 4. Verifikasi bukti Jago (read-only)

Database: `/tmp/fm-jago-live-uat.XCPRg4/isolated.db`, dibuka baca-saja.

| Pemeriksaan | Hasil |
| --- | ---: |
| Schema | 33 |
| Total transaksi | 995 |
| Transaksi `EMAIL` | 995 |
| Fingerprint unik | 995 / 995 |
| `source_ref_hash` terisi dan unik | 995 / 995 |
| QRIS Desember 2026 | 8 baris; 129.550.000 minor |
| TRANSFER November 2026 | 16 baris; 930.511.900 minor |
| Baris Jago di luar dua kelompok itu | 0 |
| Event notifikasi | 0 |
| Delivery notifikasi | 0 |

Kedua kelompok Jago memiliki fingerprint dan `source_ref_hash` unik (8/8 dan 16/16). Total agregat
QRIS setara Rp1.295.500 dan TRANSFER setara Rp9.305.119; angka ini agregat, bukan nominal individu.

### 4.1 Replay dan stabilitas

| Metode | Job | Diperiksa | Impor | Duplikat | Dilewati | State |
| --- | --- | ---: | ---: | ---: | ---: | --- |
| QRIS | BACKFILL 2026-12 | 18 | 0 | 8 | 10 | `COMPLETE` |
| TRANSFER | BACKFILL 2026-11 | 87 | 0 | 16 | 71 | `COMPLETE` |

Baris QRIS dibuat `2026-12-03T15:48:14Z`, sebelum job replay QRIS dimulai `15:48:44Z`. Baris
TRANSFER dibuat `15:48:50Z`–`15:49:36Z`, sebelum job replay TRANSFER dimulai `15:50:44Z`. Tidak ada
job impor setelah replay. Jumlah baris dan total agregat saat ini tetap 8/129.550.000 dan
16/930.511.900, sehingga replay tidak menambah baris atau mengubah total.

Jejak impor pertama juga konsisten: QRIS 18 diperiksa / 8 impor / 0 duplikat / 10 dilewati;
TRANSFER terbagi dalam dua job parsial 50/7/0/43 dan 37/9/0/28, total 87/16/0/71, lalu replay
87/0/16/71.

### 4.2 Status dokumen dan aktivasi

`docs/reports/evidence/LIVE_JAGO_DELTA_2026-12-03.md` memuat:

- QRIS: **BLOCKED bukti tip**; 0 dari 148 baris tip pada 150 kandidat terbaru menunjukkan tip > 0,
  sehingga QRIS tidak diaktifkan.
- TRANSFER: parser, worker, storage, replay, private matching, dan pengecualian lulus, tetapi
  **menunggu persetujuan pemilik**; source tetap nonaktif.
- Tidak ada migrasi/seed aktivasi baru. `git diff 24d22ec..4a2f871 -- internal/store/migrations`
  kosong, dan tidak ada pernyataan aktivasi Jago di migrasi.

Pada salinan bukti kedua source Jago bernilai `active=1`; ini hanya salinan uji, bukan aktivasi
live. Pada listener `18090` keduanya tetap `active=0`.

## 5. Verifikasi bukti FCM (read-only)

Database: `/tmp/fm-fcm-live.JG4NWC/isolated.db`, dibuka baca-saja.

| Pemeriksaan | Hasil |
| --- | ---: |
| Schema | 33 |
| Total transaksi | 975 |
| Device registrations | 2 baris; 1 aktif dengan token, 1 sudah dicabut |
| Preferensi notifikasi | `enabled=1`, `notice_version=push-notice-v1` |
| Event notifikasi | 3, semuanya `DELTA`/`SENT`, `tx_count=1` |
| Delivery notifikasi | 3, semuanya `SENT`, `attempts=1` |
| Delivery dengan `provider_ref` | 3 / 3 |
| Delivery dengan `sent_at` | 3 / 3 |
| Tautan event-transaksi | 3 baris, 3 event |
| Duplikat `event_key` | 0 |
| Duplikat delivery | 0 |
| Duplikat tautan event-transaksi | 0 |

`provider_ref` ketiga delivery berformat `projects/pam-recap/messages/...`. Token perangkat tidak
pernah dicetak; pemeriksaan hanya memakai status `push_token_ciphertext IS NOT NULL`.

### 5.1 Replay dan restart

Jendela uji `2026-12-03T16:20Z`–`16:40Z` berisi 103 job: 164 baris diperiksa, 3 diimpor,
161 duplikat, 0 dilewati. Jumlah transaksi/event/delivery tetap 975/3/3 dan tidak ada event,
delivery, atau tautan baru dari replay. Angka 103 job adalah subset jendela uji; total seluruh
`import_jobs` di database adalah 173 job karena mencakup backfill historis, bukan kontradiksi.

Dokumen `docs/reports/evidence/LIVE_FCM_2026-12-03.md` mencatat identitas pengirim UAT memakai
token akses OAuth2 statis tanpa service-account key, tanpa impersonation, dan tanpa perubahan IAM;
jalur produksi tetap service account. Dokumen juga mencatat notifikasi generik, restart recovery,
retry/backoff, klaim paralel, dan batas bahwa pemicu event adalah fixture Gmail sintetis, bukan
email bank asli.

### 5.2 Pemeriksaan perangkat

`adb shell dumpsys notification --noredact` pada `emulator-5554` masih memuat record
`com.pam.recap.debug`:

| Field | Nilai |
| --- | --- |
| Notification ID | 4201 |
| Channel | `pam_transaction_new` |
| Importance | 3 / `DEFAULT` |
| Title | `Transaksi baru tercatat` |
| Body | `Buka Finance Mobile untuk melihat detail` |
| Public version | Judul/body generik yang sama |

Tidak ada nominal, merchant, email, nomor rekening, atau deskripsi transaksi pada record tersebut.
Notifikasi pertama tidak dirender karena izin Android diberikan setelah pengiriman pertama; hal ini
sudah dicatat sebagai urutan izin perangkat, bukan kegagalan FCM.

## 6. Scan PII dan rahasia

Dokumen baru yang dipindai: `LIVE_JAGO_DELTA_2026-12-03.md`, `LIVE_FCM_2026-12-03.md`,
`LIVE_QA_BASELINE_2026-12-03.md`, dan `docs/operations/FCM_DELIVERY.md`.

| Kategori | Hasil |
| --- | --- |
| Alamat email mentah | Tidak ditemukan. |
| Token akses/refresh/push | Tidak ada nilai token; hanya nama variabel/environment dan deskripsi. |
| `private_key` | Tidak ada nilai kunci; hanya nama field pada dokumentasi konfigurasi. |
| Nomor rekening | Tidak ditemukan; tidak ada deretan digit panjang yang menyerupai rekening. |
| Nominal individu | Tidak ditemukan; hanya total agregat QRIS/TRANSFER dan angka hitungan. |
| Artefak sensitif di Git | Tidak ada DB, `.env`, log, kunci, atau sertifikat pada tree `4a2f871`. |

Satu-satunya deretan digit panjang di dokumen Jago adalah sufiks direktori sementara
(`1796314253`), bukan data rekening atau transaksi. Scan seluruh dokumen evidence juga hanya
menemukan alamat email sintetis/placeholder dan alamat service account pada dokumen lama, bukan PII
pemilik atau kredensial.

## 7. Host UAT

Host: `https://pam-70-153-86-163.sslip.io`.

| Endpoint | Status | Content-Type | Ukuran |
| --- | ---: | --- | ---: |
| `/healthz` | `200` | `application/json` | 34 B |
| `/readyz` | `200` | `application/json` | 19 B |
| `/openapi.json` | `200` | `application/json` | 52.799 B |
| `/docs` | `200` | `text/html; charset=utf-8` | 747 B |

OpenAPI host memiliki SHA-256
`8c47632b837b7fc79fdff11b30ebf575e82385826e413762fd10f3e850001739`, sama dengan repo pada
`4a2f871` dan juga pada `24d22ec`. `/docs` memuat `SwaggerUIBundle`.

Catatan penting: host masih berjalan pada kode `24d22ec`; merge ke `main` dan deploy host belum
dilakukan. Karena OpenAPI tidak berubah antara `24d22ec` dan `4a2f871`, kesamaan hash membuktikan
kontrak tidak drift, tetapi tidak dapat membuktikan SHA kode host dari endpoint HTTP saja.

## 8. Baseline live `18090` (read-only)

| Pemeriksaan | Hasil |
| --- | --- |
| PID `28465` | Hidup. |
| `/healthz` | `200`, `{"status":"ok","uptimeSeconds":0}`. |
| Schema | 33 |
| Transaksi `EMAIL` | 971 |
| Transaksi Jago | 0 |
| Sumber Jago QRIS/TRANSFER | `active=0` / `active=0` |
| Event / delivery | 0 / 0 |

Listener, cursor, dan database tidak diubah; semua query memakai mode baca-saja.

## 9. Temuan, risiko, dan batas

1. **Tidak ada gate FAIL.** Build, vet, test, migrasi, OpenAPI, smoke, dan verifikasi bukti lulus.
2. **QRIS masih BLOCKED bukti tip.** Tidak ada transaksi tip > 0 pada sampel; QRIS tetap nonaktif.
3. **TRANSFER menunggu persetujuan.** Secara teknis lulus, tetapi aktivasi belum diotorisasi dan
   tidak ada migrasi aktivasi.
4. **DELTA dengan email bank asli belum terbukti.** Siklus live `18090` kosong; FCM memakai fixture
   Gmail sintetis. Pengiriman FCM-nya nyata, tetapi pemicu impor bank asli belum.
5. **Host UAT belum pada SHA final.** Host masih `24d22ec`; merge/deploy belum dilakukan.
6. **Bukti live dihasilkan pada lane pra-merge.** Database Jago/FCM dibuat pada baseline lane
   `24d22ec` dan diverifikasi ulang secara read-only; tidak ada impor live baru yang dijalankan pada
   `4a2f871`.
7. **Transfer dengan message ID baru.** Replay aman untuk ID pesan yang sama; salinan dengan ID baru
   tanpa referensi stabil tidak dapat digabungkan hanya dari nominal dan waktu.
8. **FCM UAT memakai token akses statis.** Ini seam UAT, bukan pengganti service account produksi;
   tidak ada impersonation atau perubahan IAM.
9. **Notifikasi pertama tidak dirender.** Disebabkan izin `POST_NOTIFICATIONS` diberikan setelah
   pesan pertama; notifikasi kedua/ketiga tampil generik.
10. **Inkonsistensi kecil dokumen baseline.** `LIVE_QA_BASELINE` menyebut 0/100 kandidat tip,
    sedangkan `LIVE_JAGO_DELTA` menyebut 150 kandidat dengan 148 baris tip nol dan 2 tanpa baris
    tip. Keduanya menyimpulkan 0 tip positif; angka final yang dipakai adalah 150/148. Ini temuan
    dokumentasi, bukan kegagalan kode.
11. **FCM total job.** Dokumen menyebut 103 job untuk jendela uji; total seluruh database 173 job
    karena backfill historis. Subset 103/164/3/161/0 terverifikasi tepat.
12. **Keterbatasan verifikasi host.** Endpoint HTTP tidak menyediakan SHA kode; status `24d22ec`
    adalah catatan lane, bukan hasil pembacaan versi dari host.

## 10. Perintah reproduksi

```sh
# Integritas dan gate statis
git status
git log -1 --format='%H %s'
gofmt -l cmd internal
git diff --check
./scripts/go.sh build ./...
./scripts/go.sh vet ./...
./scripts/go.sh test ./... -count=1

# Migrasi dan OpenAPI
./scripts/go.sh test ./internal/store \
  -run 'TestFresh|TestUpgrade|TestSchema|TestJagoSources|TestNotification' -count=1
./scripts/go.sh test ./internal/httpapi -run 'TestOpenAPI' -count=1

# Bukti Jago (read-only)
sqlite3 -readonly /tmp/fm-jago-live-uat.XCPRg4/isolated.db \
  "select count(*) from transactions;
   select t.method_code, count(*), sum(t.amount_minor)
     from transactions t
     join user_banks b on b.owner_id=t.owner_id and b.bank_id=t.bank_id
    where b.catalog_id='bank_jago'
    group by t.method_code;"

# Bukti FCM (read-only)
sqlite3 -readonly /tmp/fm-fcm-live.JG4NWC/isolated.db \
  "select count(*) from notification_events;
   select state, count(*) from notification_deliveries group by state;"

# Host
curl -sS -o /dev/null -w '%{http_code}\n' https://pam-70-153-86-163.sslip.io/healthz
```

## 11. Status penutupan

| Area | Status |
| --- | --- |
| Build, vet, test, format | **PASS** |
| Migrasi fresh 33 dan upgrade 32→33 | **PASS** |
| OpenAPI dan Swagger | **PASS** |
| Smoke runtime `18095` | **PASS** |
| Bukti Jago (995/8/16, replay, total stabil) | **PASS** |
| Bukti FCM (3 event/3 delivery, perangkat, replay) | **PASS** |
| Scan PII/rahasia dokumen baru | **PASS** |
| Host UAT terjangkau | **PASS** |
| Host pada SHA final | **BELUM** — masih `24d22ec`; merge/deploy menunggu otorisasi |
| Aktivasi QRIS | **BLOCKED** — bukti tip belum ada |
| Aktivasi TRANSFER | **MENUNGGU PERSETUJUAN** |
| DELTA/FCM dengan email bank asli | **BLOCKED** — pemicu masih sintetis/kosong |

Dokumen ini di-commit di atas `4a2f871` pada branch `feat/fm-live-qa`. Penutupan live dan deploy
tetap memerlukan keputusan pemilik serta merge/deploy terpisah; QA tidak melakukan merge, push, atau
deploy.
