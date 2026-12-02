# Kontrak endpoint

Kontrak aktif yang tersedia di repo ini menjelaskan integrasi berikut:

- [Gmail API](GMAIL_API_CONTRACT.md)
- [Google SSO](GOOGLE_SSO_CONTRACT.md)
- [Bank Onboarding](BANK_ONBOARDING_CONTRACT.md)
- [Finance Mobile v0.3 domain API](FINANCE_MOBILE_V03_DOMAIN_CONTRACT.md)
- [Widget data source](WIDGET_CONTRACT.md)

Belum ada satu dokumen kontrak aktif yang mencakup seluruh API PAM. [Draf API v0.4 lama](../../archive/legacy/API_CONTRACT_v0.4_REVIEW_DRAFT.md) disimpan sebagai arsip dan bukan sumber perilaku runtime saat ini. Untuk route di luar Gmail/SSO, cocokkan handler di `internal/httpapi/`, store/migrasi, dan test Go. Jika menemukan selisih dengan kontrak endpoint, catat sebagai isu dokumen sebelum menyimpulkan perilakunya.

Kontrak ini tidak menetapkan keputusan produk tentang metode login mana yang disahkan; Google-only yang masuk dalam kandidat revisi v0.8 belum diterapkan pada source saat ini.
