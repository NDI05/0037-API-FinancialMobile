# QA acceptance dan traceability — Finance Mobile v0.3

**Tanggal:** 3 Desember 2026 WIB
**Branch:** `feat/fm-qa`, basis integrasi `feat/finance-mobile-v03` commit `2042ca2`
**Lingkungan:** macOS lokal, Go 1.27.4, SQLite `file:`; tidak ada provider Google/Gmail/Azure/FCM nyata, tidak ada perangkat Android.
**Status keseluruhan:** backend lokal/synthetic **PASS dengan gap yang dinyatakan**; gate provider, perangkat, staging Turso, produksi, merge, dan deploy **NOT RUN**.

Tidak ada token, email nyata, nominal produksi, atau Gmail message ID di dokumen ini. Seluruh data uji sintetis (`@example.test`, nominal kecil).

## 1. Hasil perintah

Dijalankan dari worktree `fm-qa` pada tip QA (basis `2042ca2`):

| Perintah | Hasil |
| --- | --- |
| `go build ./...` | PASS |
| `go vet ./...` | PASS |
| `go test ./... -count=1` | PASS — 11 paket berisi test |
| `npx @redocly/cli lint internal/httpapi/openapi.json` | PASS — 0 error, 23 warning advisory |
| Swagger UI di browser (`http://127.0.0.1:18080/docs`) | PASS — 61 operasi dirender, `/openapi.json` dimuat, 0 console error |

Test QA baru:

| Test | Hasil | Cakupan |
| --- | --- | --- |
| `TestQADaftarGateAndIdempotentCompletion` | PASS | Daftar tanpa bank 403/400, completion dengan bank, retry idempoten, login berikutnya langsung Beranda |
| `TestQABankOwnershipIsolation` | PASS | Baca/tulis bank pemilik lain 404/400, daftar bank hanya milik sendiri |
| `TestQADeletionBlocksFinanceAndReceipt` | PASS | Penghapusan memblokir tulis dan receipt publik tetap dapat dibaca |
| `TestQAFR53GoogleLoginRateLimit` | PASS | 5 kegagalan token Google → 429; token valid juga tertahan selama window |
| `TestQAFR53GoogleLoginSuccessDoesNotResetThrottle` | PASS | Login sukses tidak mereset bucket kelas alamat, sehingga tidak menjadi bypass |
| `TestOpenAPISpecIsWellFormed` | PASS | Operation ID unik, `$ref` resolve, tag/response/security, enum tanpa null |
| `TestOpenAPICoversActualRoutes` | PASS | 48 path + method sama dengan route `server.go` |
| `TestOpenAPIDocumentAndSwaggerUIAreServed` | PASS | `/openapi.json` JSON 3.0.3 dan `/docs` memasang Swagger UI |

## 2. Traceability matrix

Legenda: **PASS** = perilaku backend diverifikasi otomatis di lingkungan lokal; **PARTIAL** = backend lulus tetapi gate klien/provider/produk belum; **NOT RUN** = tidak ada bukti yang dijalankan.

| Workstream / requirement | Bukti utama | Status | Catatan |
| --- | --- | --- | --- |
| T01 FR-01/02/57/58, NFR-17 — sesi, owner, isolasi | `TestAuthAndValidationFailures`, `TestRegisterLoginConsentTransactionSummaryIsolation`, `TestTransactionLimitBoundsAndOwnerIsolation`, `TestQABankOwnershipIsolation` | PASS | Middleware menolak token hilang/stale; query owner-scoped |
| T01 FR-03/04/08, DR-08 — consent terpisah | `TestAnalysisConsentAllowlistCacheAndDeletion`, `TestConsentWithdrawnBeforeApplyBlocksWrite`, `TestGmailOAuthFlowStatusAndOwnerIsolation` | PASS | Gmail, AI processing, AI categorization terpisah |
| T01 FR-05 — logout | `TestQADaftarGateAndIdempotentCompletion`, `TestOnboardingSessionCanLogout` | PASS | Sesi onboarding dan full dapat logout |
| T01 FR-53 — throttle login Google | `TestQAFR53GoogleLoginRateLimit`, `TestQAFR53GoogleLoginSuccessDoesNotResetThrottle` | PASS | Ditambahkan di lane QA; key = kelas alamat klien, bukan identitas; sukses tidak mereset bucket |
| T01 FR-62 — refresh terkoordinasi | `TestRefreshRotationReplayAndConcurrentUse` | PARTIAL | Backend rotasi/replay PASS; koordinasi retry Android NOT RUN |
| T01 FR-72/73/81/82 — Google identity | `TestGoogleSSODirectLogin*`, `TestGoogleLink*`, `TestGoogleOnboardingScopeGateAndCompletion`, `TestLegacyLinkedGoogleAccountWithoutCompletionEntersOnboarding` | PASS backend | Credential Manager Android dan Google nyata NOT RUN |
| T02 FR-83–87/92/95, NFR-33, BR-07 — bank | `TestBankCatalogSearchAliasHTTP`, `TestUserBankManagementAndOwnerIsolationHTTP`, `TestAddUserBankIsIdempotentAndOwnerScoped`, `TestTransactionBankTriggersFailClosed`, `TestTransactionBankDimensionAndPerBankSummary` | PASS | Katalog 34 entri; Bank Lain tanpa katalog; bank terarsip tetap historis |
| T02 FR-89 — Bank Lain tanpa impor | `TestNoEligibleSourceDoesNotScan` (no bank/only inactive Jago) | PASS | Tidak ada scan Gmail bila tidak ada source aktif |
| T02 OI-33 — bank terarsip/terakhir | `TestUpdateUserBankRenamesCustomAndGuardsLastActive`, `TestOnboardingSessionCannotArchiveBank` | PARTIAL | Default konservatif; keputusan produk belum ada |
| T03 FR-06/07/09/10/46/54/55/91 — Gmail lifecycle | `TestGmailOAuthFlowStatusAndOwnerIsolation`, `TestGmailSyncRejectedWhenNeedsReauth`, `TestGmailPushJWTAndIdempotency`, `TestPolling*` | PASS backend | OAuth/Gmail live, callback nyata, dan UAT mailbox NOT RUN |
| T03 FR-74/79 — Gmail UI/status | `TestGmailStatusAttemptSuccessSeparationAndManualSyncSemantics` | PARTIAL | Backend menyediakan status; panel Android NOT RUN |
| T04 FR-11–15/75/76/88–90, NFR-13, BR-05/07 — validasi sumber | `TestV03FixtureParsers`, `TestSourceGateImportsMandiriBIFastAsMandiri`, `TestSourceGateImportsBRIInterbankAsBRI`, `TestSourceGateRejectsInactiveSourceAndUnselectedBank`, `TestSourceGateRejectCases`, `TestSourceGateRejectsSpoofedSenderWithCorrectBody` | PARTIAL | Mandiri QRIS/BI-FAST dan BRI QRIS/TRANSFER/BI-FAST PASS synthetic; Jago ambigu dan sengaja nonaktif; sampel nyata/OI-24 belum ada |
| T04 OI-25 — biaya transfer | `TestSourceGateImportsMandiriBIFastAsMandiri` (principal 100.000, fee 2.500, total 102.500) | PARTIAL | Fee disimpan sebagai atribut audit, bukan transaksi; keputusan produk belum ada |
| T05 FR-16–22/91, NFR-08/15/21, BR-01/05, DR-02/03 — integritas impor | `TestBackfill*`, `TestGmailImportDedupeWritesBankAndMethod`, `TestImportDuplicateFingerprintAcrossMonthsAndFinalizeRetry`, `TestManualSyncSurvivesRestartWithoutDuplicates`, `TestNoEligibleSourceDoesNotScan`, `TestDeltaNotifierOnlyAfterCommittedDeltaImport` | PASS backend | Backfill 12 bulan + bulan parsial, dedupe, retry, dan checkpoint PASS dengan provider fake |
| T06 FR-23–27/60/61/63/64/93/94/95, BR-03/04, DR-01/02/06 — transaksi/kategori | `TestTransactionBankDimensionAndPerBankSummary`, `TestTransactionPatchDeleteRevisionValidationAndAdminIsolation`, `TestCategory*`, `TestTransactionSearchNormalizationAndEnvelope` | PASS | Manual wajib bank; transfer/refund/credit mengikuti aturan; kategori CRUD owner-scoped |
| T07 FR-28–33/77/78/96–98, NFR-11/12, BR-02/09 — ringkasan | `TestTransactionBankDimensionAndPerBankSummary`, `TestSummaryFreshnessAndCoverageCounts`, `TestSummaryUpsertSurvivesBankDimensionMigration`, `TestB5WorkedExample` | PARTIAL | Per-bank summary + previous month PASS; `coverage` tetap owner/bulan karena `import_jobs` tidak punya bank; NFR-06/07 benchmark 10.000 baris NOT RUN |
| T08 FR-34–41/50/66–71, NFR-09/13/19/29/30, BR-06, DR-05 — AI | `TestAnalysisBankDimensionIsCachedSeparately`, `TestAnalysisConsentAllowlistCacheAndDeletion`, `TestAnalysisLifecycleWithConsentWithdrawal`, `TestCategoryJobsRequireConsentCacheAndUserOverride`, `TestDailyCostCeilingStopsMoreProviderCalls` | PARTIAL | Semua gate backend PASS dengan fake provider; Azure nyata, evaluasi berlabel manusia, dan NFR-09 latency NOT RUN |
| T09 FR-47/48/99, NFR-14–20/23, DR-01/08 — penghapusan/retensi | `TestDeletionReauthRequiresLinkedGoogleIdentity`, `TestDeletionRequiresReauthConfirmationAndRevokesSessions`, `TestDeletionSweepRemovesFinanceAndRevokesSessions`, `TestQADeletionBlocksFinanceAndReceipt`, `TestRetention*` | PARTIAL | Reauth Google + konfirmasi + revoke PASS; hapus akun nyata, retensi produksi, dan audit release NFR-20 NOT RUN |
| T10 FR-100–102, NFR-35/36/38, BR-10, DR-07 — widget | Dokumen kontrak domain; tidak ada entity/route widget backend | PARTIAL | Backend hanya menyediakan data per bank; render, rollover, offline/stale, dan paritas widget Android NOT RUN |
| T11 FR-103–107, NFR-34/35/37, BR-11 — notifikasi | `TestNotificationPreferencesDevicesAndDeltaEvents`, `TestDeltaNotifierOnlyAfterCommittedDeltaImport` | PARTIAL | Preferensi default off, device token tersegel, event setelah commit, dedupe PASS; transport FCM, izin Android, dan delivery latency NOT RUN |
| T12 FR-67/71, NFR-29/30 — kualitas kategori | `TestCategory*`, `TestAutoCategoryDrain*`, `TestDailyCostCeilingStopsMoreProviderCalls` | PARTIAL | Guard/cache/budget PASS; evaluasi data berlabel manusia NOT RUN |
| T13 NFR-24/31/32/38, OI-27 — bukti rilis | Laporan ini, `PROGRESS.md`, `SPRINTS.md`, OpenAPI | PARTIAL | Bukti lokal lengkap; build Android, hash artifact, host, dan deployment NOT RUN |

## 3. Acceptance gate yang diminta

| Gate | Hasil | Bukti |
| --- | --- | --- |
| Daftar tanpa bank diblokir | PASS | `TestQADaftarGateAndIdempotentCompletion` — 400 `onboarding_bank_required` |
| Daftar dengan bank selesai sekali walau retry | PASS | Test yang sama — satu baris `user_banks`, timestamp completion sama |
| Login akun terdaftar langsung Beranda | PASS | Test yang sama — scope `full`, `bankCount=1` |
| Perubahan bank tersimpan untuk owner benar | PASS | `TestQABankOwnershipIsolation`, `TestUserBankManagementAndOwnerIsolationHTTP` |
| Transaksi lama tanpa bank dipertahankan | PASS | `TestUpgradeFrom022PreservesLegacyDataAndLeavesBanksNull` |
| Ringkasan per bank + pembanding bulan lalu | PASS | `TestTransactionBankDimensionAndPerBankSummary` |
| Gmail dedupe dan bank/method tersimpan | PASS synthetic | `TestGmailImportDedupeWritesBankAndMethod`, `TestManualSyncSurvivesRestartWithoutDuplicates` |
| AI consent, cache, dan withdrawal | PASS backend | `TestAnalysisConsentAllowlistCacheAndDeletion` |
| Logout | PASS | `TestOnboardingSessionCanLogout`, `TestQADaftarGateAndIdempotentCompletion` |
| Penghapusan akun dan receipt | PASS backend | `TestDeletion*`, `TestQADeletionBlocksFinanceAndReceipt` |
| Notifikasi sesuai SRS | PARTIAL | Event/prefs backend PASS; FCM dan Android NOT RUN |

## 4. Bukti migrasi

Perintah: `go test ./internal/store -run 'TestFreshDatabaseReachesOnboardingSchema|TestUpgradeFrom022PreservesLegacyDataAndLeavesBanksNull' -count=1 -v`.

| Skenario | Hasil |
| --- | --- |
| Fresh install | `migrations=29`, `catalogActive=34`, `importSourcesActive=5`, `foreignKeys=clean` |
| Upgrade dari snapshot `022` | `migrations=29`, `transactions=2`, `amountMinor=6912`, `banked=0`, `methoded=0`, `summaries=1`, `userBanks=0`, `legacyAccountsWithoutBanks=2`, `foreignKeys=clean` |

Migrasi berjalan **forward-only**; tidak ada down migration. Buka ulang database setelah upgrade adalah no-op (tetap 29 migrasi). Ciphertext ringkasan legacy identik dan `bank_id` tetap NULL. Trigger `manual_bank_required` menolak transaksi manual baru tanpa bank setelah upgrade.

## 5. Gate eksternal dan blocker

| Gate | Status | Alasan / input yang dibutuhkan |
| --- | --- | --- |
| Google Sign-In nyata | NOT RUN | Client ID/konfigurasi OAuth, akun uji, callback resmi |
| Gmail live (Mandiri/BRI) | NOT RUN | OAuth Gmail, akun uji, sampel email merahasiakan; Mandiri prioritas |
| Jago import aktif | BLOCKED | Fixture tidak membuktikan penanda QRIS/sukses/referensi; source sengaja `active=0` |
| Azure AI nyata | NOT RUN | Endpoint/deployment/key, plafon biaya, akun uji |
| FCM delivery | NOT RUN | Kredensial FCM, perangkat uji, implementasi transport belum ada |
| Staging Turso/libSQL | NOT RUN | URL/token staging atau snapshot terredaksi |
| Android smoke/UAT | NOT RUN | Android Studio/emulator tidak tersedia; `adb devices` kosong |
| Migrasi/deploy produksi | NOT RUN | Otorisasi pemilik terpisah |
| Merge ke `main` | NOT RUN | Otorisasi pemilik terpisah |

Keputusan pemilik yang masih terbuka:

1. **OI-25** — apakah biaya transfer menjadi transaksi terpisah, bagian dari nominal, atau atribut.
2. **OI-33** — aturan bank terarsip, nama kustom, dan bank aktif terakhir; default saat ini konservatif.
3. **Data legacy tanpa bank** — jumlah terukur 2 akun dan 2 transaksi pada fixture; perlu keputusan pemetaan/edit UI. Tidak ada tebakan otomatis.
4. **Jago** — sampel tambahan yang membuktikan QRIS/transfer sebelum aktivasi.
5. **FCM/AI/OAuth** — konfigurasi dan biaya untuk gate provider.

## 6. Build, recovery, dan URL

```bash
./scripts/go.sh build ./...
./scripts/go.sh vet ./...
./scripts/go.sh test ./... -count=1

DATABASE_URL="file:/tmp/pam-qa.db" PORT=8080 ./scripts/go.sh run ./cmd/api
```

- Swagger UI: <http://localhost:8080/docs>
- OpenAPI JSON: <http://localhost:8080/openapi.json>
- Spesifikasi: `internal/httpapi/openapi.json`
- Dokumentasi kontrak: [`docs/specifications/contracts/FINANCE_MOBILE_V03_OPENAPI.md`](../../specifications/contracts/FINANCE_MOBILE_V03_OPENAPI.md)
- ERD/data dictionary: [`docs/architecture/ERD_DATA_DICTIONARY_V03.md`](../../architecture/ERD_DATA_DICTIONARY_V03.md)
- Rencana identitas proyek: [`docs/architecture/PROJECT_IDENTITY_PLAN_V03.md`](../../architecture/PROJECT_IDENTITY_PLAN_V03.md) — inventaris saja; tidak ada perubahan `applicationId`/namespace/label/deep link/JWT

Recovery: migrasi hanya maju. Untuk rollback, pulihkan backup database sebelum migrasi; jangan menghapus baris `schema_migrations`. Uji upgrade selalu dari salinan database, bukan database produksi.

## 7. Keselarasan Android

Repo Android `pam-app` pada `536c94e` belum memanggil route bank/onboarding/notifikasi. Perubahan backend bersifat aditif: route, field, dan status lama tetap ada; tidak ada perubahan source Android di lane ini. Identitas Android juga tidak diubah: `applicationId`/namespace tetap `com.pam.recap` (debug `com.pam.recap.debug`), label tetap `PAM`, dan deep link tetap `pam://gmail/connected`; rencana pemisahan nama produk ada di [PROJECT_IDENTITY_PLAN_V03.md](../../architecture/PROJECT_IDENTITY_PLAN_V03.md). Karena itu kompilasi, smoke emulator, dan UAT perangkat **NOT RUN** dan tidak diklaim lulus.
