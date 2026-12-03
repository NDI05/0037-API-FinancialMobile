# QA baseline independen penutupan live Finance Mobile v0.3

**Tanggal:** 3 Desember 2026 WIB
**Branch QA:** `feat/fm-live-qa`
**Worktree QA:** `.worktrees/fm-live-qa`
**SHA baseline:** `24d22ec7d5447a522aa65a5caa0ce8e830cf0060`
**Status:** **PASS baseline** untuk build, vet, test, migrasi, OpenAPI, dan baseline baca-saja.
**Verifikasi final:** **PENDING merge SHA** dari lead. Dokumen ini belum menyatakan penutupan
live dan tidak mengotorisasi merge atau deploy.

Dokumen ini hanya memuat agregat, jumlah, dan status gate. Tidak ada alamat email, ID pesan
Gmail, token, kredensial, nomor rekening, nama merchant, atau nominal transaksi individual yang
dicetak. Database uji dibuka dengan `mode=ro`; listener `18090` tidak dihentikan, tidak diubah,
dan tidak ditulis.

## 1. Integritas worktree dan baseline

| Pemeriksaan | Hasil |
| --- | --- |
| `git status` | Bersih, tidak ada perubahan belum di-commit |
| `git log -1` | `24d22ec7d5447a522aa65a5caa0ce8e830cf0060` — `docs: correct final test package count` |
| Branch aktif | `feat/fm-live-qa` |
| `git diff --check` | Tidak ada output, exit `0` |

## 2. Build, vet, test, dan format

| Gate | Perintah | Hasil |
| --- | --- | --- |
| Build | `./scripts/go.sh build ./...` | **PASS**, exit `0` |
| Vet | `./scripts/go.sh vet ./...` | **PASS**, exit `0` |
| Test penuh | `./scripts/go.sh test ./... -count=1` | **PASS**, 16 paket: 13 paket `ok`, 3 paket tanpa test file |
| Format | `gofmt -l .` | **PASS**, tidak ada file terdaftar |
| Whitespace | `git diff --check` | **PASS**, bersih |

Paket yang menjalankan test: `internal/analysis`, `internal/audit`, `internal/auth`,
`internal/categoryllm`, `internal/config`, `internal/crypto`, `internal/finance`, `internal/gmail`,
`internal/httpapi`, `internal/llm`, `internal/push`, `internal/retention`, `internal/store`.
Tidak ada kegagalan atau skip yang dilaporkan oleh runner.

Lingkungan: Go `1.27.4 darwin/arm64`.

## 3. Migrasi dan skema

Perintah:

```sh
./scripts/go.sh test ./internal/store \
  -run 'TestFresh|TestUpgrade|TestSchema|TestJagoSources|TestNotification' \
  -count=1 -v
```

**Hasil: PASS**, exit `0`. Test yang dijalankan dan lulus:

| Test | Bukti ringkas |
| --- | --- |
| `TestSchemaHasExactly33Migrations` | Tepat 33 migrasi |
| `TestFreshDatabaseReachesOnboardingSchema` | Fresh DB mencapai 33 migrasi; 34 katalog bank aktif; 5 sumber impor aktif; foreign key bersih |
| `TestUpgradeFrom020AppliesGoogleSSO` | Upgrade jalur lama mencapai skema terkini |
| `TestUpgradeRepairsLegacyEmailAmounts` | Perbaikan nominal legacy tetap berjalan |
| `TestUpgradeFrom022PreservesLegacyDataAndLeavesBanksNull` | 33 migrasi; data legacy utuh; bank legacy tetap `NULL`; foreign key bersih |
| `TestUpgradeFrom029KeepsLegacyCoverageSafeAndHoldsJagoSources` | 33 migrasi; cakupan legacy aman; Jago QRIS dan TRANSFER tetap ditahan |
| `TestJagoSourcesAreHeldAfterMigration032` | Kedua sumber Jago tetap nonaktif setelah migrasi 032 |
| `TestFreshNotificationRecoverySchemaDefaults` | Fresh 033: `notification_eligible` default `0`; `claimed_until` `NULL`; 2 indeks tersedia |
| `TestUpgradeFrom032AddsNotificationRecoveryWithoutRetroactiveEvents` | Upgrade 032→033: 33 migrasi; baris legacy `notification_eligible=0`; rekonsiliasi menghasilkan 0 event retroaktif; event/delivery lama tetap 1/1; tautan 0; `claimed_until` `NULL`; foreign key bersih; boot kedua tetap 33 |
| `TestNotificationDeliveriesDecryptTokenAndTrackRetryState` | Token delivery dapat didekripsi dan status retry terlacak |
| `TestNotificationDeliveryClaimIsExclusiveAndLeased` | Klaim delivery eksklusif dan ber-lease |
| `TestNotificationDeliveryClaimIsAtomicUnderParallelWorkers` | Klaim atomik pada worker paralel |

Kesimpulan migrasi: fresh DB mencapai **schema 33** dengan 34 katalog bank, 5 sumber impor aktif,
dan 0 sumber Jago aktif; upgrade dari **32** hanya menambah kolom, indeks, dan semantik eligibility
notifikasi tanpa membuat event retroaktif. Migrasi 033 bersifat aditif dan tidak mengubah baris
lama menjadi kandidat notifikasi.

## 4. OpenAPI dan Swagger

Perintah:

```sh
./scripts/go.sh test ./internal/httpapi -run TestOpenAPI -count=1 -v
```

**Hasil: PASS**, exit `0`:

- `TestOpenAPISpecIsWellFormed`
- `TestOpenAPICoversActualRoutes`
- `TestOpenAPIDocumentAndSwaggerUIAreServed`

API sementara dijalankan pada port **18095** dengan database sementara di luar repo. Port
`18090` tidak disentuh. Hasil pemeriksaan HTTP:

| Endpoint | Status | Content-Type | Ukuran |
| --- | --- | ---: | ---: |
| `/healthz` | `200` | `application/json` | 34 B |
| `/readyz` | `200` | `application/json` | 19 B |
| `/openapi.json` | `200` | `application/json` | 52.799 B |
| `/docs` | `200` | `text/html; charset=utf-8` | 747 B |

Dokumen OpenAPI yang disajikan identik byte-per-byte dengan `internal/httpapi/openapi.json`
(SHA-256 `8c47632b837b7fc79fdff11b30ebf575e82385826e413762fd10f3e850001739`). Dokumen memakai
OpenAPI `3.0.3`, judul `Finance Mobile v0.3 backend`, versi `0.3.0`, 48 path, 61 operasi, dan
29 schema. Halaman `/docs` memuat Swagger UI dan memasang `url: "/openapi.json"`.

Proses API sementara dihentikan setelah pemeriksaan; port `18095` dikonfirmasi kosong dan
database sementara dihapus.

## 5. Baseline baca-saja listener UAT `18090`

Listener UAT aktif: PID `28465`, DB `/private/tmp/fm-safari-uat.bVXY7P/isolated.db`. Semua query
memakai `mode=ro`; tidak ada perubahan data, cursor, atau proses.

| Pemeriksaan | Hasil |
| --- | --- |
| `/healthz` | `200` |
| `/readyz` | `200` |
| Skema maksimum | `33` |
| Total transaksi `EMAIL` | `971` |
| Transaksi Jago | `0` |
| Sumber Jago QRIS | `active=0` |
| Sumber Jago TRANSFER | `active=0` |
| Sumber impor aktif | `5` (BRI QRIS/TRANSFER/BI-FAST dan Mandiri QRIS/BI-FAST) |
| Koneksi Gmail | `ACTIVE`, `sync_state=idle`, `last_error_code` kosong |
| Job DELTA terakhir | `COMPLETE`, 0 dilihat / 0 impor / 0 duplikat / 0 dilewati, selesai `2026-12-03T16:02:38Z` |
| Device registrations | `0` |
| Notification preferences | `0` |
| `notification_events` | `0` |
| `notification_deliveries` | `0` |
| `notification_event_transactions` | `0` |

Baseline ini konsisten dengan status penutupan: kedua metode Jago masih ditahan di instance live,
dan belum ada event atau delivery notifikasi live. Angka `971` adalah baseline DELTA yang
dirujuk oleh langkah uji DELTA.

## 6. Inventaris awal bukti Jago (pra-merge)

Database bukti Jago `/tmp/fm-jago-live-uat.XCPRg4/isolated.db` dibuka baca-saja. Ini adalah
inventaris awal pada baseline `24d22ec`, bukan verifikasi final. Verifikasi final tetap harus
diulang pada SHA gabungan setelah merge.

| Pemeriksaan | Hasil |
| --- | --- |
| Skema | `33` |
| Total transaksi `EMAIL` | `995` |
| Komposisi | `971` baseline + `8` QRIS Desember + `16` TRANSFER November |
| Jago QRIS Desember 2026 | `8` baris |
| Jago TRANSFER November 2026 | `16` baris |
| Fingerprint unik QRIS / TRANSFER | `8 / 8` dan `16 / 16` |
| `source_ref_hash` unik QRIS / TRANSFER | `8 / 8` dan `16 / 16` |
| Total agregat QRIS | `129550000` minor |
| Total agregat TRANSFER | `930511900` minor |
| Sumber Jago pada salinan uji | QRIS `active=1`, TRANSFER `active=1` |
| Event / delivery notifikasi | `0 / 0` |

Jejak job pada salinan uji menunjukkan replay yang tidak menambah baris:

| Periode / metode | Pemrosesan pertama | Replay |
| --- | --- | --- |
| Desember 2026 / QRIS | 18 diperiksa, 8 impor, 0 duplikat, 10 dilewati | 18 diperiksa, 0 impor, 8 duplikat, 10 dilewati |
| November 2026 / TRANSFER | Dua job parsial: 50 diperiksa / 7 impor / 43 dilewati dan 37 diperiksa / 9 impor / 28 dilewati; total 87 / 16 / 71 | 87 diperiksa, 0 impor, 16 duplikat, 71 dilewati |

Total baris dan total agregat tidak berubah pada replay. Catatan batas: bukti replay transfer
memakai ID pesan yang sama; bila salinan notifikasi transfer datang dengan ID baru tanpa referensi
transaksi stabil, replay ID yang sama tidak membuktikan dua salinan berbeda dikenali identik.
Jangan menggabungkan transaksi berbeda hanya berdasarkan nominal dan waktu.

## 7. Checklist QA independen terhadap SRS

### 7.1 Jago — FR-90, AC04, BR-08

| ID | Gate | Metode verifikasi | Baseline | Final |
| --- | --- | --- | --- | --- |
| J1 | Aktivasi per kombinasi metode terpisah; QRIS dan TRANSFER hanya aktif setelah bukti lolos | Baca konfigurasi/sumber; cek `active` pada DB live dan salinan uji | PASS: keduanya `0` di `18090`; keduanya `1` hanya di salinan bukti | PENDING |
| J2 | Parser menerima QRIS sukses tip nol dan transfer keluar | Fixture/parser test dan sampel MIME tersensor | PASS: 8/8 QRIS dan 8/8 transfer terparse `DEBIT` dengan nominal | PENDING ulang |
| J3 | Parser menolak tip > 0, gagal, VA, top-up, kredit, refund, transfer sendiri, sumber asing, template ambigu | Test negatif per variasi | PASS untuk fixture negatif; **HOLD** untuk QRIS tip > 0 karena belum ada sampel nyata | PENDING |
| J4 | Satu email memenuhi syarat menghasilkan satu debit QRIS/TRANSFER | Impor pada salinan DB dengan sumber aktif | PASS: 8 QRIS Desember dan 16 TRANSFER November | PENDING ulang |
| J5 | Replay tidak menambah baris atau total | Ulangi batch yang sama; bandingkan jumlah dan total | PASS: 0 impor, 8/16 duplikat, jumlah dan total tetap | PENDING ulang |
| J6 | Transfer memakai pokok + biaya tepat satu kali, satu transaksi (BR-08) | Test parser/import dan audit total debit | PASS pada unit/integrasi; bukti agregat transfer tersedia | PENDING ulang |
| J7 | Transfer sendiri, VA, top-up, refund, transaksi masuk, gagal, tertunda, dan sumber asing tidak diimpor | Test negatif dan audit sampel | PASS pada test; sampel live terbatas pada kandidat yang tersedia | PENDING |
| J8 | Keputusan aktivasi QRIS dan TRANSFER terpisah | Audit bukti per metode | PASS: keputusan ditahan sampai bukti final diterima | PENDING |
| J9 | Tidak membuat kredit dari gaji, refund, transfer masuk, pembalikan, atau email ambigu (FR-88 terkait) | Test negatif | PASS pada test | PENDING |

### 7.2 DELTA, FCM, dan notifikasi — FR-103–107, BR-11, NFR-37, AC11

| ID | Gate | Metode verifikasi | Baseline | Final |
| --- | --- | --- | --- | --- |
| D1 | Preferensi notifikasi default nonaktif; event hanya dengan persetujuan aktif (FR-103) | Test store/API preferensi | PASS pada test | PENDING |
| D2 | Event persisten hanya setelah debit delta baru berhasil disimpan; identitas event stabil (FR-103) | Test commit/import, dedupe event key | PASS pada test | PENDING |
| D3 | Satu transaksi memakai teks generik; beberapa transaksi hanya menyebut jumlah; tanpa nominal/merchant/email/rekening/deskripsi (FR-104) | Test teks notifikasi dan pemeriksaan payload | PASS pada test backend; tampilan Android belum diuji | PENDING |
| D4 | Backfill, replay, pemulihan, manual, kredit, kandidat dilewatkan, dan Bank Lain tidak menghasilkan event (FR-105, BR-11) | Test negatif dan audit event | PASS pada test | PENDING |
| D5 | Baseline DELTA `971`; siklus kosong tidak menambah baris | Job DELTA pada `18090` | PASS siklus kosong; **BLOCKED** impor notifikasi baru | PENDING |
| D6 | Satu notifikasi bank asli baru setelah baseline diimpor tepat satu kali | Job DELTA live; korelasi waktu dan agregat | **BLOCKED**: belum ada notifikasi baru | PENDING |
| D7 | Siklus kedua tidak menambah baris/total, atau replay menghasilkan duplikat tanpa impor | Siklus DELTA kedua pada salinan/DB uji | PENDING | PENDING |
| D8 | Perangkat opt-in, preferensi aktif, dan `hasPushToken=true` (FR-107) | `GET /v1/me/notification-preferences`, `GET /v1/me/devices` pada perangkat UAT | PENDING | PENDING |
| D9 | Satu event menghasilkan satu delivery `SENT` dengan `provider_ref`; replay/restart/retry/paralel tidak menduplikasi (FR-103, NFR-37) | Test klaim/lease/paralel dan uji live FCM | PASS pada test backend; live PENDING | PENDING |
| D10 | Notifikasi tampil saat foreground, background, dan aplikasi ditutup normal (AC11, NFR-37) | Uji perangkat Android | PENDING | PENDING |
| D11 | Latensi dan keadaan OS dicatat; force-stop, izin ditolak, kanal nonaktif, dan batas platform dilaporkan terpisah (NFR-37) | Uji perangkat dan catatan waktu | PENDING | PENDING |
| D12 | Ketuk notifikasi memverifikasi sesi dan pemilik; fallback ke daftar aman tanpa data pemilik lama (FR-106) | Uji Android dan API sesi | PENDING | PENDING |
| D13 | Preferensi dan izin Android terpisah; penolakan izin tidak menghentikan impor; UI menjelaskan pengaturan OS (FR-107) | Uji Android dan job import | PENDING | PENDING |
| D14 | Log out, ganti akun, consent dicabut, izin nonaktif tidak membocorkan data atau membuat event tak diinginkan (AC11) | Uji negatif perangkat/API | PENDING | PENDING |
| D15 | Event hanya untuk debit delta baru setelah commit; backfill/replay/manual/kredit/Bank Lain dikecualikan (BR-11) | Test store dan audit event | PASS pada test | PENDING |
| D16 | FCM nonaktif secara default: event/delivery tersimpan tetapi tidak ada klaim terkirim | Test konfigurasi dan worker | PASS pada test | PENDING |

### 7.3 Infrastruktur rilis

| ID | Gate | Baseline |
| --- | --- | --- |
| I1 | Worktree bersih pada SHA yang diuji | PASS `24d22ec` |
| I2 | Build | PASS |
| I3 | Vet | PASS |
| I4 | Seluruh test | PASS |
| I5 | Format | PASS |
| I6 | Whitespace diff | PASS |
| I7 | Fresh DB mencapai schema 33 | PASS |
| I8 | Upgrade 32→33 aditif, tanpa event retroaktif | PASS |
| I9 | Sumber Jago tetap ditahan setelah migrasi | PASS |
| I10 | Test OpenAPI | PASS |
| I11 | `/healthz`, `/readyz`, `/openapi.json`, `/docs` merespons `200`; dokumen identik | PASS |
| I12 | Tidak ada PII/rahasia dalam dokumen baseline | PASS |

## 8. Verifikasi final yang menunggu merge SHA

Semua item berikut **belum** boleh dinyatakan lulus sampai lead memberikan SHA gabungan dan QA
memeriksanya secara independen:

1. Checkout SHA gabungan di worktree QA; pastikan worktree bersih dan SHA benar.
2. Ulangi `build`, `vet`, `test ./... -count=1`, `gofmt -l .`, dan `git diff --check`.
3. Ulangi test migrasi fresh/upgrade dan verifikasi schema 33 serta tidak ada event retroaktif.
4. Ulangi test OpenAPI dan pemeriksaan endpoint `/healthz`, `/readyz`, `/openapi.json`, `/docs`.
5. Verifikasi bukti Jago: 995 baris, 8 QRIS Desember, 16 TRANSFER November, replay 8/16 duplikat,
   total baris dan total agregat tetap, private matching terhadap email sumber, kasus tip dan
   pengecualian, serta keputusan aktivasi per metode.
6. Verifikasi DELTA: baseline 971; satu notifikasi bank asli baru diimpor tepat satu kali; siklus
   kedua kosong atau satu impor tanpa duplikasi; replay tidak menambah baris.
7. Verifikasi FCM: device opt-in, preferensi aktif, satu event menghasilkan satu delivery `SENT`
   dengan `provider_ref`, notifikasi tampil, serta replay/restart/retry/paralel tidak menduplikasi.
8. Pindai seluruh dokumen bukti untuk PII/rahasia: email mentah, token, `private_key`,
   `access_token`, `refresh_token`, push token, nomor rekening, dan nominal individu.
9. Catat dampak deploy otomatis (bila ada) dan kesiapan serah terima PM.
10. Tulis dan commit `docs/reports/evidence/LIVE_QA_FINAL_<sha>.md` dengan PASS/FAIL per gate.

## 9. Temuan, risiko, dan batas bukti

1. **Jago QRIS tip > 0 belum terbukti pada data nyata.** Audit sampel melaporkan 0/100 kandidat
   bertip; pola ini harus tetap ditahan sampai ada bukti transaksi nyata dan pencocokan struk.
   Fixture negatif sudah ada, tetapi bukan bukti live.
2. **Aktivasi Jago masih ditahan di instance live.** Kedua sumber `active=0` pada `18090`. Salinan
   bukti memakai `active=1`; ini bukan aktivasi produksi dan tidak mengubah keputusan pemilik.
3. **DELTA live belum memiliki notifikasi baru.** Baseline hanya membuktikan siklus kosong dan
   penanganan `202`/job `COMPLETE`; impor notifikasi asli baru masih `BLOCKED`.
4. **FCM live belum dijalankan pada baseline.** Jalur server (event, delivery, klaim, lease,
   retry, paralel) lulus test, tetapi opt-in perangkat, pengiriman nyata, `provider_ref`, dan
   tampilan notifikasi masih menunggu uji perangkat pada SHA final.
5. **Replay transfer dengan ID pesan baru.** Bila salinan notifikasi transfer memiliki ID Gmail
   baru tanpa referensi transaksi stabil, replay tidak membuktikan dua salinan berbeda adalah
   transaksi yang sama. Jangan menggabungkan berdasarkan nominal dan waktu saja.
6. **Migrasi 033 tidak membuat event retroaktif.** Baris lama tetap `notification_eligible=0`;
   rekonsiliasi upgrade menghasilkan 0 event. Ini perilaku yang diharapkan, bukan kekurangan.
7. **Database live tetap tidak tersentuh.** Seluruh pemeriksaan `18090` memakai koneksi read-only;
   listener, cursor, dan data tidak diubah.

## 10. Perintah reproduksi

```sh
# Baseline
git status
git log -1 --format='%H %s'
./scripts/go.sh build ./...
./scripts/go.sh vet ./...
./scripts/go.sh test ./... -count=1
gofmt -l .
git diff --check

# Migrasi
./scripts/go.sh test ./internal/store \
  -run 'TestFresh|TestUpgrade|TestSchema|TestJagoSources|TestNotification' \
  -count=1 -v

# OpenAPI
./scripts/go.sh test ./internal/httpapi -run TestOpenAPI -count=1 -v

# Baseline live (read-only)
sqlite3 'file:/private/tmp/fm-safari-uat.bVXY7P/isolated.db?mode=ro' \
  "select version from schema_migrations order by version desc limit 1;"
sqlite3 'file:/private/tmp/fm-safari-uat.bVXY7P/isolated.db?mode=ro' \
  "select id, method_code, active from bank_import_sources where id like 'src_jago%';"
sqlite3 'file:/private/tmp/fm-safari-uat.bVXY7P/isolated.db?mode=ro' \
  "select (select count(*) from notification_events),
          (select count(*) from notification_deliveries);"
```

## 11. Status penutupan

| Area | Status baseline |
| --- | --- |
| Build, vet, test, format | **PASS** |
| Migrasi fresh 33 dan upgrade 32→33 | **PASS** |
| OpenAPI dan endpoint dokumentasi | **PASS** |
| Baseline live `18090` (Jago ditahan, notifikasi kosong) | **PASS** |
| Bukti Jago pra-merge (995 baris, 8 QRIS, 16 TRANSFER) | **PASS inventaris; final PENDING** |
| DELTA impor notifikasi baru | **BLOCKED** |
| FCM live perangkat | **PENDING** |
| Verifikasi final pada SHA gabungan | **PENDING merge SHA** |

Dokumen ini adalah baseline QA independen. Penutupan live hanya dapat dinyatakan setelah SHA
gabungan diberikan, seluruh gate final diulang, dan `LIVE_QA_FINAL_<sha>.md` ditulis.
