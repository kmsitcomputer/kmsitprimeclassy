# IMP-011 continuation checkpoint

Date: 2026-11-23 (Asia/Jakarta)

## REM-IMP011-SUBSTOCK — konsistensi detail & rollout DEV (2026-11-24)

- **Root cause:** `GET /api/v1/sub-stock/requests/{id}` sudah menyerialisasi `admin_approved_quantity`, tetapi `SubStockRequestDetailView.vue` hanya merender `quantity`. Daftar SKS juga hanya menampilkan `quantity`, sementara daftar Admin/Gudang sudah menampilkan keputusan per item. Model belum memproyeksikan gerakan aktual per item meski relasi kanonis tersedia lewat `stock_transfer_id` → `stock_transfer_items`.
- **Perbaikan:** response item list/detail kini menambahkan `executed_quantity` dari jumlah transfer stok kanonis yang cocok pada produk/varian. Nilai `null` berarti belum ada transfer; setelah transfer ada, `0` tetap dibedakan dari nilai null. Detail Admin/Gudang/SKS dan daftar SKS menampilkan diminta, disetujui, dan dieksekusi; pada refill berstatus `received`, kuantitas transfer diberi label diterima. Tidak ada tabel/migrasi, perubahan aturan approval, atau mutasi data historis.
- **Data riil lokal (SELECT-only):** `SSR-20261123114950-PLQY6` berstatus `received`; SP-7 3/2/2, SP-6 3/2/2, CMM 2/2/2 (diminta/disetujui/transfer). Transfer #2 memiliki 3 baris transfer, jumlah 6, 6 baris movement berpasangan dengan total absolut 12, dan satu handover. `SSR-20261123085736-J474T` berstatus `received`; 24 item, masing-masing requested=approved=transfer, total kuantitas transfer 177, 48 movement berpasangan total absolut 354, satu handover. Database `primeclassy_go_local` hanya dibaca; nilai historis tidak diubah. Status `received` merupakan konfirmasi header atas transfer, bukan kolom penerimaan per item tersendiri.
- **Scoped tests:** Go `go test ./internal/inventory ./internal/api -run "TestSubRequestApprovesAndExecutesPerItemQuantity|TestSubStockRequests|TestRenderSubRequestItemsKeepsRequestedApprovedAndExecutedQuantitiesDistinct" -count=1` pada `primeclassy_testing` — PASS kedua package; regresi membuktikan list/detail konsisten, API serializer menjaga requested/approved/executed terpisah, requested 4 vs approved/executed 3, item approved 0 dieksekusi 0, null sebelum eksekusi, scope branch dan replay transfer. Frontend Vitest dua berkas — 3/3 PASS; `npm run type-check` PASS; `npm run build-only` PASS. `git diff --check` PASS.
- **Docker DEV lokal:** sebelum update API `sha256:516a578728b2e1e22367224a4913968646c3ebe702db12dce1231cb3c852324e`, SPA `sha256:3e8d0e1046973b8a422ea76c7017aa44404860a3a45eac11c7f24cca0e3cbe7b`. Sesudah build/recreate API `sha256:47b60a9b6a9b4f9de2d6bad923c3ff8dc03f8ffe33de4e04dd01730280c94761`, SPA `sha256:eb779ad0d9f6db2452bd7bfcf3b4a44f8ee2288feff79dc4486dde0fad72b7b4`; API healthy. Smoke lokal `/up` 200, SPA `/` 200, anonymous `/api/v1/auth/me` 401. Hanya service API dan SPA lokal diperbarui; Nuxt, database, volume, kredensial, production dan registry tidak disentuh.
- **Browser UAT:** PENDING OWNER; tidak ada browser automation/screenshot.
- **Verdict:** LOCAL REMEDIATION PASS untuk perbaikan kuantitas stok Sub dan validasi lokal sesuai batas mandat. Jangan menaikkan matriks area IMP-011 menjadi FULL PASS; status IMP-011 keseluruhan tetap OPEN/NOT ACCEPTED sampai UAT Owner dan acceptance area lainnya.
- **Git:** perubahan belum di-commit sesuai instruksi REM-IMP011. `backend/smtp.text` tetap untracked dan tidak dibaca/disertakan.

## Objective and phase

Remediasi OWN-001 sampai OWN-004 dan rekonsiliasi 45 area IMP-011. Fase aktif adalah serah terima UAT kepada Owner. Instruksi terakhir Owner menghentikan pengujian oleh Codex. Status 18 FULL PASS dan 27 PARTIAL. OWN-005–OWN-014 tetap OWNER-VERIFIED PASS.

## Baseline UAT DEV lokal

- Go API dari `47c13f5` tercatat `healthy` di Docker. SPA dari `8d623c9` berjalan. Migrasi 002 telah diterapkan saat rollout DEV setelah backup tabel terkait. Kode dan bukti sebelumnya tercatat di audit dan Git.
- OWN-001 sampai OWN-003 memiliki bukti Chromium, API dan DB testing seperti dirangkum pada tabel Owner findings. Cakupan kompatibilitas bukti ekspedisi legacy memakai fixture file. Akses file historis aktual tetap menunggu sampel yang sah.
- OWN-004 memiliki bukti koneksi dan sync manual pada build testing sebelumnya. UAT image terbaru masih diperlukan untuk verifikasi sinkronisasi Ringkasan Keuangan, Stok Produk, Transaksi per Item dan hasil ketika sync bersamaan dengan edit atau hapus. Penanganan file hilang/rusak pada DEV juga belum diuji melalui runtime. Jalur aktif Sheets adalah endpoint sync manual. Tidak ditemukan job Sheets pada worker Go yang terdaftar.
- **Kelanjutan audit** Gunakan hasil UAT yang diberikan Owner sebagai bukti tambahan, sambil mempertahankan status skenario yang sudah diverifikasi. Status area hanya naik jika cakupan acceptance area terpenuhi.

## Akses bukti ekspedisi historis

Bukti historis yang ditautkan pada metadata serah terima RajaOngkir kini dikecualikan dari penyajian file publik serta daftar dan penghapusan media generik. Koordinator cabang tetap memakai endpoint bukti ekspedisi yang memeriksa hak akses. Aturan ini memakai relasi metadata shipment sehingga bukti pengantaran Kurir pada koleksi lama yang sama tetap dapat dibaca melalui jalur existing. File dan data lama tidak dipindahkan. Sampel bukti historis aktual belum tersedia di basis testing dan verifikasi fungsional menunggu UAT Owner.

## Penguncian konfigurasi Google Sheets

Sync, edit, dan hapus konfigurasi kini memakai kunci cache yang sama per konfigurasi. Sebelumnya sync memakai kunci sesi MariaDB lewat pool, terpisah dari kunci edit dan hapus. Scope dibaca kembali setelah kunci diperoleh agar operasi memakai konfigurasi dan hak akses terkini. DEV menggunakan cache database. Perilaku cache array pada pengujian mengikuti konfigurasi sebelumnya. Image Go API commit `dc200ff` telah dibangun dan container DEV berstatus `healthy`. Validasi konkurensi dan sync live menunggu UAT Owner. Matriks 45 area tetap 18 FULL PASS dan 27 PARTIAL.

## Koreksi kolom Transaksi per Item di Google Sheets

Dataset `transactions` dan alias `transaction_items` kini mengisi kolom Sales dan Korsal yang telah tersedia di kontrak ekspor. Atribusi mengikuti laporan transaksi Go, termasuk pembelian sendiri oleh staf dan fallback nama Agen. Scope cabang, filter, urutan, dan nominal transaksi tetap mengikuti jalur ekspor yang ada. Image Go API commit `95642d4` telah dibuat dan container DEV lokal berstatus `healthy`. Uji runtime dan sinkronisasi menunggu UAT Owner.

## Perbaikan dataset Stok Produk Google Sheets

- Kueri Stok Produk sebelumnya merujuk alias SKU yang tidak tersedia, membaca nama kolom stok yang keliru, dan menambahkan klausa WHERE kedua untuk cabang Agen. Kueri baru mengikuti kontrak proyeksi stok yang terverifikasi dari arsip spesifikasi. Baris mencakup produk dan varian per cabang, termasuk target yang hanya ada di gudang. Stok tersedia berasal dari Transit ditambah Factory Plan yang aktif, dikurangi reservasi. Kuantitas legacy digunakan jika target tidak memiliki baris gudang sama sekali. Lima kolom ekspor dan scope global dipertahankan.
- Image Go API dari commit `89b4764` sudah dibangun dan container DEV lokal berstatus `healthy`. Pengujian fungsional dan sinkronisasi dataset menunggu UAT Owner. Matriks 45 area tetap 18 FULL PASS dan 27 PARTIAL. OWN-005–OWN-014 tetap OWNER-VERIFIED PASS.

## Perbaikan ringkasan finansial Google Sheets

- Dataset `financial_summary` kini memakai satu himpunan order untuk seluruh total, termasuk retur, pembayaran tambahan, serta komisi. Scope Agen diterapkan pada himpunan order itu melalui parameter SQL. Scope global tetap mencakup seluruh cabang. Sumber nominal, nama kolom dan pembatasan role mengikuti kontrak aktif.
- Image Go API DEV lokal dibangun dari commit `504ea5e` dan container API telah dibuat ulang dengan status Docker `healthy`. Koreksi ini diperiksa pada diff. Uji runtime dan sync finansial tetap menunggu UAT Owner sesuai instruksi yang menghentikan pengujian. Matriks 45 area tetap 18 FULL PASS dan 27 PARTIAL. OWN-005–OWN-014 tetap OWNER-VERIFIED PASS.

## Serah terima pengujian kepada Owner

- Sebelum instruksi penghentian, Chromium merekam retur sintetis SKS #13. Permintaan dua unit disetujui satu, Gudang mengeksekusi dan replay mengembalikan transfer #25 yang sama. MariaDB membuktikan satu baris transfer, dua movement, Sub 8→7, Transit 10→11, dan handover `received`. Jumlah dan timestamp kemudian dipulihkan serta fixture dihapus. Akun SKS kedua di cabang sama tidak melihat permintaan di daftar, detail 404, pembatalan 403. Pemilik membaca 200. Permintaan melebihi stok 422 dan konfirmasi SKS setelah retur 422. Akun sementara dihapus secara lunak.
- Owner menghentikan pengujian dan mengambil alih UAT. Temuan pembacaan kode yang belum dijalankan: cabang `financial_summary` pada Sheets memakai potongan filter dengan alias yang tidak tersedia di setiap subkueri. Defect ini saat itu tercatat belum diperbaiki. Pembaruan kode berikutnya tercatat di atas.
- Matriks tetap 18 FULL PASS dan 27 PARTIAL. OWN-005–OWN-014 tetap OWNER-VERIFIED PASS. Ruang lingkup penyerahan perubahan adalah commit dan build Docker pada DEV lokal sesuai instruksi Owner.
- DEV lokal diperbarui dari commit `8d623c9` yang mencakup perbaikan fulfillment `3f6b18d`. Build Go API dan SPA selesai. Migrasi `002_sub_stock_item_approval_quantity.sql` diterapkan pada `primeclassy_go_local` setelah backup tabel terkait disimpan di luar repo. Container API dan SPA dibuat ulang dari image `af06d55f32d6` dan `3e8d0e1046973`. Cakupan update Docker adalah API dan SPA. Pengujian fungsional beralih ke Owner.

## Verifikasi lintas order OWN-001 dan lintas cabang OWN-003

- Chromium dan API testing membuktikan Keuangan membaca bukti #15 (200), Konsumen lain ditolak (403), dan order #18 tanpa bukti tidak dapat diverifikasi dengan referensi milik #15 (422). Setelah bukti #18 diunggah dan ditolak, Admin mendapat 422 saat memproses. Reload dan MariaDB cocok: #18 masih `diterima` / `failed`, pembayaran Rp0, sisa Rp47.500. #15 tetap memiliki satu pembayaran Rp10.000 terverifikasi. Akun Keuangan QA dihapus secara lunak (200).
- Agen dan Koordinator QA dari cabang sementara dibuat melalui API testing. Bukti ekspedisi #13 masih 200 untuk Koordinator cabang pemilik. Koordinator cabang lain tidak melihat shipment #13 pada daftar dan mendapat 404 pada dua URL bukti (ekspedisi #13 dan Gudang proposal #7). Koordinator dihapus secara lunak dan Agen dinonaktifkan (200).
- `TestOpenHandoverProofReadsNewAndLegacyFiles` lulus untuk empat fixture file. `TestPublicStorageExcludesLegacyHandoverProof` lulus. Tidak ada file ekspedisi historis asli pada basis testing untuk browser. Status 45 area tetap 18 FULL PASS dan 27 PARTIAL.
- **EXACT NEXT ACTION** Lanjutkan uji jalur retur dan isolasi dua akun SKS untuk OWN-002 serta role/dataset OWN-004. Simpan keterbatasan akses file ekspedisi historis aktual secara eksplisit.

## Verifikasi lanjutan OWN-002

- Uji Go dengan MariaDB testing lulus tiga kali: Admin mengubah dua item menjadi [3,0], pengulangan serentak perubahan Admin, eksekusi Gudang, dan penerimaan SKS menghasilkan satu transfer, satu line qty 3, Transit −3 / Sub +3, dua movement berpasangan, dan satu event untuk tiap aksi. Scope Agen lain, revisi setelah eksekusi dan penerimaan oleh selain pemohon ditolak.
- Percobaan awal tertahan oleh reservasi dari data audit sintetis yang sudah ada. Fixture diberi tiga unit Transit bebas selama uji dan jumlah serta timestamp dipulihkan. Tidak ada perubahan pada reservasi. API dari sesi Chromium membuktikan lima penolakan role (403), approval melebihi kuantitas (422), keputusan nol (200) dan penolakan eksekusi seluruh qty nol (422). Readback DB tidak menunjukkan transfer untuk fixture tersebut. Fixture Go dan Chromium dibersihkan.
- Matriks tetap 18 FULL PASS, 27 PARTIAL. **EXACT NEXT ACTION** Lanjutkan isolasi browser antar pemilik SKS dan jalur retur, serta OWN-001 bukti pembayaran lintas order, OWN-003 akses lintas cabang/kompatibilitas bukti historis, dan OWN-004 role/dataset.

## Verifikasi OWN-003 ekspedisi Koordinator

- Perbaiki antrean yang mencari `expedition` sementara checkout/penulisan resi memakai `rajaongkir`. Antrean kurir internal mengecualikan kode kanonis tersebut. Penyerahan ekspedisi baru menggunakan koleksi privat tersendiri. Pembaca bukti mengikat metadata serah terima, shipment dan cabang Koordinator. Normalisasi validasi PATCH dan POST multipart agar masalah bukti menjadi 422. Tab Dispatch kini membungkus pada mobile.
- Chromium membuat order sintetis #17, unggah transfer simulasi 200, Keuangan verifikasi lunas Rp47.500 (200), Admin memproses 200, Gudang menyerahkan (201), Koordinator menerima (200). Shipment #13 diberi metadata ekspedisi sintetis JNE REG hanya di `primeclassy_testing` setelah stok lengkap. Chromium mengunggah bukti (200). Build terbaru menampilkan tautan yang membuka PNG (200), anonim 401 dan Sales 403. Viewport 390 px tanpa overflow. Multipart TXT 422, replay resi 200 dan resi berbeda 409. DB menyimpan satu foto privat dan satu aktivitas. Sampel ekspedisi lama tidak ada pada DB testing sebelum uji. Uji ini berhenti di pencatatan resi sintetis.
- Go scoped test, kompilasi API/dispatch/orders dan vet lulus. Tes Koordinator 9/9, type-check dan build lulus. API terbaru dan SPA diuji di stack testing. `git diff --check` lulus. Skenario Gudang dan Koordinator telah dibuktikan. Matriks tetap 18 FULL PASS dan 27 PARTIAL, OWN-005–OWN-014 tetap OWNER-VERIFIED PASS.
- **EXACT NEXT ACTION** Uji deny Koordinator lintas cabang pada akses bukti ekspedisi dan inventarisasi kompatibilitas file historis pada lingkungan yang diotorisasi. Tutup gap bukti pembayaran lintas order OWN-001, cakupan isolasi/konkurensi OWN-002 dan role/dataset OWN-004. Jangan gunakan fixture #17 untuk pengiriman nyata.

## Verifikasi lampiran Gudang dan konkurensi DP

- Baseline `6827c90`. Perbaikan lokal mengganti literal model proposal dengan parameter SQL. Bukti Gudang baru memakai disk `local`. Bukti lama di disk `public` tetap bisa dibaca lewat API yang memeriksa otorisasi. Server Go memblokir direktori koleksi lama dari jalur media publik dan mengecualikannya dari pengelolaan media generik. URL detail proposal memakai scope cabang. URL pada ringkasan order memakai policy order serta hanya untuk Admin, Agen, dan Super Admin.
- Build Linux Go terbaru dijalankan di container API testing. Uji Go untuk jalur penyimpanan publik dan validasi media lulus. Paket API, inventory, dan orders berhasil dikompilasi. `go vet` cakupan perubahan lulus.
- Chromium mobile mengunggah PNG sintetis pada order #16 dan menerima 201. Proposal #7 tercatat `pending` dengan satu PNG di disk `local`. Proposal lama #6 tetap tercatat di disk `public`. Keduanya mengembalikan PNG 200 bagi Gudang dan 200 dari konteks order yang sah bagi Admin. API mengembalikan 401 bagi anonim, 403 untuk Sales di detail proposal, dan 404 untuk order yang salah atau role Sales pada URL order. Kedua halaman proposal #7 di Chromium berhasil merender gambar dengan sesi Gudang dan Koordinator.
- OWN-001 order sintetis #16 menerima dua permintaan verifikasi Keuangan serentak melalui API dari sesi Chromium. Hasilnya 200 dan 422. Setelah Admin memproses dan reload, status `diproses` / `partially_paid` dengan DP Rp10.000 dan sisa Rp37.500. MariaDB mencatat satu transaksi Rp10.000 dan satu audit verifikasi. Akun Keuangan sintetis dinonaktifkan melalui API. Uji bukti lintas order untuk pembayaran masih terbuka.
- Matriks tetap 18 FULL PASS dan 27 PARTIAL dari 45 area. Temuan pembacaan lampiran Gudang dapat dinyatakan CODEX-VERIFIED PASS untuk skenario di atas. Uji unggah bukti ekspedisi oleh Koordinator/Kurir dan otorisasi lampirannya masih terbuka. OWN-005–OWN-014 tetap OWNER-VERIFIED PASS.
- **EXACT NEXT ACTION** Siapkan fixture ekspedisi sintetis lunas dengan stok sudah diterima Koordinator, lalu uji unggah dan akses bukti ekspedisi. Audit pemakaian koleksi `shipment_proof` bersama agar perbaikan mencakup alur ekspedisi dengan tetap menjaga bukti pengantaran Kurir yang sudah ada. Lanjutkan acceptance kasus terbuka OWN-001, OWN-002, dan OWN-004. Gunakan `primeclassy_testing`.

## Verifikasi lanjutan OWN-001 dan OWN-003

- Baseline kode dan dokumentasi `6827c90`. Chromium memakai `primeclassy-imp011-web` dan API dengan `APP_ENV=testing` serta `DB_DATABASE=primeclassy_testing`. Semua perubahan data ada pada fixture pengujian. API testing direstart untuk verifikasi persistensi.
- OWN-001 inti terverifikasi. Sales membuat order sintetis #15 dari checkout pickup dengan DP Rp10.000 dari total Rp47.500. Quote 200 dan create 201. Koordinat checkout dipasok oleh stub geolocation browser. Unggah bukti simulasi 200. Admin membaca `pending_verification`, DP terverifikasi 0, sisa Rp47.500. Transisi sebelum verifikasi 422 dan verifikasi oleh Admin 403. Keuangan memverifikasi 200. Replay 422. Admin memproses dari UI 200. Setelah reload halaman dan restart API, order tetap `diproses` / `partially_paid`, DP Rp10.000 dan sisa Rp37.500. MariaDB menyimpan satu transaksi lunas Rp10.000, satu bukti verifikasi Rp10.000, satu audit verifikasi dan satu permintaan stok. Akun Keuangan sementara dinonaktifkan lewat API 200. Pengujian verifikasi simultan dan skenario bukti milik order lain masih terbuka.
- OWN-003 Gudang Chromium lebar 390 px, tanpa overflow dan page error. Komponen menolak TXT dan PNG di atas 5 MB, menghapus pilihan, lalu mengirim PNG sintetis ketika kuantitas diisi. API 201, UI menampilkan sukses, proposal #6 berstatus `pending` dan DB menyimpan satu media. Order #15 dan proposal #6 dipertahankan sebagai fixture sintetis untuk uji akses.
- OWN-003 pembacaan lampiran masih FAIL. GET detail proposal #6 sebagai Gudang 200 tanpa `handover_proof_url`, meski baris media ada. Pembacaan proposal memakai SQL literal nama model dengan escape ganda. Penyimpanan saat ini mencatat `disk=public`, sementara pembatasan akses ke foto belum dibuktikan. Perbaikan proyeksi harus disertai akses berkas yang mengikuti otorisasi agar URL baru tidak membuka file ke publik. Jalur unggah Koordinator/Kurir masih perlu fixture ekspedisi sintetis dan verifikasi.
- 45 area tetap 18 FULL PASS, 27 PARTIAL, 0 FAIL, 0 BLOCKED, 0 NOT RUN pada tingkat area. FAIL akses lampiran dicatat pada tingkat skenario. OWN-005–OWN-014 tetap OWNER-VERIFIED PASS.
- **EXACT NEXT ACTION** Perbaiki pembacaan dan otorisasi lampiran OWN-003 dari detail proposal dan ringkasan order, sambil mempertahankan dukungan lampiran yang sudah tersimpan. Audit jalur bukti serah terima Koordinator/Kurir sebelum membuka URL apa pun dan lanjutkan uji unggah pada fixture ekspedisi sintetis. Selesaikan matriks verifikasi simultan OWN-001 dan verifikasi yang masih terbuka pada OWN-002/004.

## OWNER FINDINGS — 2026-11-23 (latest continuation)

- Session started on `main`, HEAD `da4a84339cdd81268a89f6b9bac34c70b5160cc2`; production/VPS untouched. No push or deploy was made by this continuation. Source commits: `a85a6a5` (OWN-002 per-item Sub stock), `fe7ae4f` (OWN-001 payment transition), `0bd45a5` (OWN-003 upload selection UI), and `86d1505` (OWN-004 Sheets credential path). The authorized Google Sheets connection + sync scenario wrote only its integration status/sync log in `primeclassy_testing`; no primary-local or production DB was written. `backend/smtp.text` remains untracked and was not read.
- Four Owner findings are reconciled in the audit’s matching section. OWN-001 payment transition predicate fixed for canonical `partially_paid`; backend regression covers paid/partial/COD and rejects unpaid, pending verification, and failed. This is code-level verified, while DP-specific DB/API/order refresh evidence remains NOT RUN.
- OWN-002 now follows Owner's explicit 2026-11-23 business decision. Admin sets `admin_approved_quantity` for each item (0 = not approved; positive ≤ requested) and may revise it until execution. Additive migration `002_sub_stock_item_approval_quantity.sql` was applied only to `primeclassy_testing`; historical approved/executed/received rows backfill to requested quantity, rejected rows to 0. Real Chromium: SKS request created 201, Admin saved 3/0 for requested 4/5 (200), API readback matched, Gudang saw 3/0 and UI execution returned 200. DB transfer contained only product qty 3; paired movements totaled absolute 6. Synthetic browser requests/transfer were removed and stock restored (Transit 11, Sub 8). No primary-local or production mutation.
- OWN-003 replaced both native handover inputs with `PrimeFileUpload`, preserving JPEG/PNG/WebP, 5 MB limits, existing submit endpoints, and private media policies. Scoped specs: forms 20/20 + uploader 9/9 = 29/29 PASS. Chromium on rebuilt SPA/API logged in Gudang and Koordinator (200), selected/replaced a file in the Gudang order handover form and Coordinator expedition form, and observed zero page errors. Files were not submitted. Coordinator fixture shipment #10 was temporarily marked `expedition` in `primeclassy_testing`, then restored to original `pickup` provider/meta from a private backup. Three synthetic role hashes were normalized to the canonical fixture hash after the old seeded hashes proved invalid; no primary-local or production users changed. Upload endpoints, file denial, invalid file, and responsive matrix remain open.
- OWN-004 source resolver now shares one path resolution for metadata and token creation; explicit path override remains authoritative, then `STORAGE_ROOT/private/google`, `/srv/storage/private`, and legacy storage path are checked. Metadata and config focused Go tests PASS. Authorized read-only Go integration to the testing spreadsheet PASS (2 sheets). Rebuilt isolated API from sanitized context, mounted the authorized service-account file temporarily, then Chromium against test SPA/API verified connection HTTP 200 (`connected`), sync HTTP 200 (`success`, one row success, zero failures), subsequent GET 200, and zero page errors. Temporary mount copy was removed after the test; repo private source was unchanged and no credential was emitted.
- OWN-005–OWN-014 are preserved exactly as `OWNER-VERIFIED PASS` in the audit matrix; no identical Owner transaction was replayed. OWN-014 scope ends at shipment stage only.
- Matrix reconciliation: keep all 18 historical FULL PASS areas. Consent moves from stale BLOCKED to PARTIAL because email OTP receipt/verification is OWNER-VERIFIED PASS but Consent-specific lifecycle coverage remains open. Current totals: 45 areas; FULL PASS 18 / PARTIAL 27 / FAIL 0 / BLOCKED 0 / NOT RUN 0. This does not satisfy IMP-011 acceptance.
- Scoped backend: `go test ./internal/orders -run '^TestPaymentReadyForProcessing$' -count=1`, config/API credential-path tests, OWN-002 per-item validation test, real DB approval→adjustment→execution integration test, API compile, and scoped `go vet` PASS. OWN-002 DB integration proved stock movement for only the changed approved quantity and cleaned its fixture. Frontend: OWN-003 form/uploader specs 29/29 and OWN-002 Admin quantity UI specs 2/2 PASS; `npm run type-check` and `npm run build-only` PASS (existing large-chunk advisory). Temporary Docker Node dependency volume was absent. A fresh frontend test attempt could not start because host `npm` and workspace node_modules are unavailable; retain the earlier recorded 29/29 + 2/2 scoped UI specs, type-check and build as the frontend evidence. Backend rerun: order predicate test, API compile and `go vet ./internal/inventory ./internal/orders ./internal/api ./internal/config` PASS; real DB integration test PASS inside the healthy `primeclassy_testing` API container. Local-shell DB integration was blocked by the test safety guard before connecting because its default target is `primeclassy_go_local`. Full suite not run. `git diff --check` PASS after source commits; docs final check pending.
- Source and audit/checkpoint changes are committed; the only untracked path is owner-provided `backend/smtp.text`, excluded from all commits. The isolated test API runs the rebuilt Go API binary from `primeclassy-imp011-test-api:20261123-own-findings`; `/up` health was 200 in container logs. Google Sheets and OWN-002/003 scenarios were browser-verified there. SPA build is the previously verified latest frontend build. Authorized mutations were confined to `primeclassy_testing` and cleaned/restored after evidence capture. Main-local database was not accessed in this continuation.
- IMP-011 remains OPEN / NOT ACCEPTED. OWN-002 per-item approval/execution and OWN-003 both-role selection/replacement scenarios are verified. Google Sheets path/metadata/connection/manual sync is verified on the rebuilt test runtime. OWN-001 still lacks DP-specific DB/API refresh evidence; OWN-003 upload/security acceptance remains open; OWN-004 broader Google Sheets route/role matrix remains partial.
- **EXACT NEXT ACTION:** continue OWN-001 DP-specific DB/API/payment refresh proof and OWN-003 upload endpoint/denial/invalid-media coverage, then take the next PARTIAL area from the 45-area audit. Run frontend checks via an isolated Node environment if needed. Keep the API/SPA on `primeclassy_testing`; do not mutate production or `primeclassy_go_local`; never stage `backend/smtp.text` or private credentials; do not close IMP-011 until every active acceptance gap is evidenced.

## Baseline and current source

- Branch: `main`
- Prior backend code baseline: `0dbc4c47e47deb3cbf66b92a08f3356a5d46a56a` (`fix IMP-011 live shipping and returns workflows`). Latest committed frontend remediation: `f876e0d` (`fix product form default weight contract`).
- The pending report/checkpoint documentation changes are to be committed separately from code.
- Production was not accessed or deployed.

## Locked constraints

- All application mutations for this audit use `primeclassy_testing` only. Do not use `primeclassy_go_local` for test writes, and do not touch production.
- Owner authorization for shipping credentials applies to read-only main-local credential source and use on the testing database. Never print, screenshot, log, commit, rotate, or replace credentials; preserve encrypted credentials and do not infer secrets.
- No real payments/refunds, courier bookings, shipments, or customer email/WhatsApp. Only test simulation and safe provider read requests.
- Preserve locked business rules, inventory/order/payment invariants, security and SSRF guards. Do not revive Laravel. REM-11 Historical POS/report-registry routes remain excluded.
- Historical local trigger repair was controlled and documented in `docs/22-IMP011-GO-FUNCTIONAL-BUSINESS-AUDIT.md`; production remained untouched.

## Completed evidence

- Code fixes committed in `0dbc4c4`: live courier-options quote path, disabled-ORS KMSIT fallback, safe blank-key retention and origin ID projection, plus earlier shipment/return/Finance/UI fixes.
- Real RajaOngkir/ORS/KMSIT happy paths, checkout quote/order, representative payment simulation, warehouse/fulfillment/delivery, commissions and return/refund simulation are documented in the audit report.
- Latest follow-up: real Chromium, test Agent, testing SPA/API. KMSIT `motorcycle` profile save + live connection returned HTTP 200 / 3.33 km / 4 minutes; restored `car` profile and retest returned HTTP 200 / 3.33 km / 4 minutes. Blank token retained stored secret. Test DB only.
- At the start of this continued work, report matrix was 45 areas: 23 PARTIAL, 22 NOT RUN, 0 fully audited PASS. IMP-011 is NOT PASS / NOT CLOSED.
- Map is blocked by absent local test `VITE_GOOGLE_MAPS_API_KEY`; exact reverse-geocode region chain does not exist in test master data. Do not guess or fuzzy-map.

## Commands and results during this continuation

- Local `GET /` and `/up`: HTTP 200; isolated test API and temporary SPA proxy running.
- Real Playwright command used the local `mcr.microsoft.com/playwright:v1.64.1-noble` image on `primeclassy-net`, mounting `/private/tmp/imp011-pw`; script stayed outside Git and printed no credential values.
- Latest browser output: login 200; profile PUTs 200; KMSIT test POSTs 200 for both supported profiles; both showed 3.33 km / 4 minutes; final profile restored to `car`.
- Existing scoped backend/frontend tests and builds listed in the audit report passed at code commit `0dbc4c4`; this follow-up changed documentation only.

## Open blockers

- A-01: broad 45-area browser/API/DB/negative/RBAC coverage incomplete, including a fresh Agent creation and its complete product/stock/order workflow.
- A-02: local Google Maps key/config absent, so actual map rendering/picker remains blocked.
- A-03: live reverse-geocode result has no exact row in test region master data; valid authoritative fixture or matching coordinate is needed for automatic match evidence.
- A-04: provider negative/error matrix still incomplete (bad key/origin/destination, no courier, timeout/rate limit/malformed payload, ORS failure-triggered fallback).
- A-05: role-wide browser workflows, traces, responsive checks and console-error assertions incomplete.

## Exact next action

Continue A-01 by expanding Catalog management into the remaining variation, image, authorized stock, and lifecycle matrix, then proceed with the next isolated integrated Agent-to-consumer workflow in `primeclassy_testing`. Keep per-workflow browser/API/DB/RBAC evidence in `docs/22-IMP011-GO-FUNCTIONAL-BUSINESS-AUDIT.md`; fix reproducible defects with regression, rebuild, real-browser retest, and a separate code commit. Keep map/provider unavailable conditions and the Consent/Google Sheets blockers explicit. Recompute matrix counts after each verified unit; IMP-011 must remain NOT CLOSED until every active workflow meets acceptance.

## Follow-up completion (2026-11-23)

- Completed order 9 (`D-112600005`) fulfillment end-to-end in real Chromium against the test SPA/API: Coordinator received proposal #4 (HTTP 200), assigned Courier to shipment #6 (HTTP 200), Courier pickup and delivery with synthetic proof each returned HTTP 200.
- Readback from `primeclassy_testing`: order `terkirim`/`paid`, item `terkirim` 1/1, shipment `delivered` with shipped/delivered timestamps; warehouse ledger moved Transit −1 / Shipping +1; 3 commissions approved. Full detail added to `docs/22-IMP011-GO-FUNCTIONAL-BUSINESS-AUDIT.md`.
- Reset passwords only for synthetic test Coordinator/Courier/Consumer accounts to random temporary values to recover isolated browser access. Never changed main-local or production accounts. Temporary password and hash helper files were kept outside Git and have been deleted.
- Report matrix at that checkpoint was 23 PARTIAL / 22 NOT RUN / 0 fully audited PASS. IMP-011 remains NOT PASS / NOT CLOSED. No source changes in that follow-up.

## Exact next action

Continue A-01 by testing additional active area workflows (next: modules with a safe synthetic write path and clear UI contract) in the isolated testing stack. Reconcile each against the 45-area/API matrix, add bounded fixes with focused regressions for reproducible source defects, and retain A-02 through A-05 as explicit BLOCKED/NOT RUN until required map fixture/configuration, provider error cases, traces, responsive, and console evidence exist. Do not close IMP-011 without full acceptance.

- Additional real-browser authorization probe: synthetic order-9 consumer read own order (`GET /orders/9` 200) and a different consumer’s order (`GET /orders/2` 404); no other-order data was returned. Full IDOR matrix remains open.


## Public storefront verification (2026-11-23)

- Agent public directory tested in real Chromium at desktop/tablet/mobile: 2 cards, API HTTP 200, 2 active-profile rows in test DB, only documented public contact/location/referral fields, no horizontal overflow, referral button routed to registration. Screenshots and a desktop trace are outside Git under `/private/tmp/imp011-pw/`. Admin directory CRUD/RBAC remains untested; area becomes PARTIAL.
- CMS homepage tested at the same breakpoints: `/homepage` HTTP 200, one active product block, no overflow. Initial request reproduced a missing test media file. A valid synthetic JPEG was added only to the isolated test API container storage; image then loaded at desktop/tablet/mobile. CMS homepage remains PARTIAL because CMS admin edit/RBAC and error states are not covered.
- Matrix at that checkpoint was FULL PASS 0 / PARTIAL 32 / FAIL 0 / BLOCKED 0 / NOT RUN 13 after bestseller validation, category browsing, published article/page rendering, locale switching, public site settings, referral attribution, and an isolated synthetic-media rerun. Ten workflow evidence rows were documented; none was fully accepted.

## Exact next action

Continue the remaining 13 NOT RUN areas beginning with a safe public read area (e.g. Consent public/event surface if active); recover or safely seed a synthetic Super Admin identity only in the isolated testing database for CMS admin areas. Test installer separately on a disposable DB/environment. Continue the detailed workflow matrix and preserve PARTIAL/NOT RUN statuses until negative, RBAC, DB, and integration requirements are covered. The CMS image fixture was already supplied in isolated test API storage and verified at three breakpoints; do not mutate the primary local storage or production.

- Safe public read areas also verified: bestseller scope/validation (valid 200 empty because DB has zero eligible receipt rows; four malformed queries 422); category hierarchy → filtered catalog (2 categories, 3 products); published article list/detail and published About page. Details and evidence paths are in the audit report.
- CMS homepage/article covers initially referenced missing test-local assets; valid synthetic JPEGs were added only to the isolated test API container’s media root. Both images subsequently loaded in browser at desktop/tablet/mobile. No source or DB mutation.

- Locale UI test: `/api/v1/languages` returned active content locales `id`,`en`; browser switched to English, persisted through reload, and Arabic rendered with `dir=rtl`. Locale selector is only partially covered; language admin and translation fallback remain open.

- Website settings public read: `/api/v1/settings` returned HTTP 200, visible brand matched `site_title`, and public field names included no credential-like keys. Admin edits/RBAC and SEO metadata remain untested.

- Referral area upgraded to PARTIAL based on the real-browser consumer registration using Agent referral, `/auth/me` Agent attribution, and order-9 commission rows; negative/abuse cases remain untested.

## Promotions browser verification (2026-11-23)

- Branch `main`, starting HEAD `a1877fab340dfcbf79be583a0f06d17914837432`; working tree was clean at start.
- Used real Chromium, current local SPA, and test API configured as `APP_ENV=testing` / `DB_DATABASE=primeclassy_testing`. Main local DB and production were untouched.
- Synthetic Admin opened `/dashboard/promo`; list/products loaded HTTP 200. A voucher submission with value 0 returned 422 for `value`. One unique voucher targeted to product 1 was created inactive (201), verified as `Nonaktif`, and removed in UI (DELETE 200). The list returned 200 with no matching voucher; direct read-only SQL on `primeclassy_testing.vouchers` confirmed count 0. A fresh anonymous browser received HTTP 401 for the protected voucher list.
- No external provider, real customer, payment, or active promotion was involved. Discount CRUD, voucher redemption/applicability, update/toggle, and broad branch/role scopes remain open. No source defect or source change was involved, so no source regression suite was applicable.
- Current matrix: 45 areas; FULL PASS 0 / PARTIAL 33 / FAIL 0 / BLOCKED 0 / NOT RUN 12. Promotions is PARTIAL. IMP-011 remains NOT PASS / NOT CLOSED.
- Temporary Admin password file at `/private/tmp/imp011-pw/admin-pass` was removed after the browser run. Browser scripts are outside Git and contain no literal credentials.
- **EXACT NEXT ACTION:** commit the reviewed report/checkpoint update, then continue another NOT RUN area.

## Consent browser/API scope (2026-11-23)

- Real Chromium used synthetic Admin on `/orders/9`. Consent context and events reads returned 200 (`can_capture=false`, event count 0); the panel was hidden as designed. Fresh anonymous reads returned 401. Authenticated Admin OTP issue attempt returned 403 at the capture-role gate. A pre-CSRF attempt returned 419 and is not counted as domain validation.
- Read-only query in `primeclassy_testing` confirmed `consent_events` row count 0. No consent or order data was written. No email/WhatsApp was sent.
- Consent-events becomes PARTIAL for read/auth evidence. Consent capture and state lifecycle is BLOCKED because successful OTP would email a verified consumer and no non-delivering test mail sink is verified; obtaining one or explicit send authorization is needed. Current 45 area counts: FULL PASS 0 / PARTIAL 34 / FAIL 0 / BLOCKED 1 / NOT RUN 10. IMP-011 remains NOT PASS / NOT CLOSED.
- Synthetic Admin password and bcrypt helper output were removed from `/private/tmp/imp011-pw`. During reset, the initial hash helper command ran outside its Go module and a blank hash was written to that one synthetic test row; the valid bcrypt hash was immediately written before browser login, confirmed by successful authentication. No other account, production, or primary-local DB was changed.
- **EXACT NEXT ACTION:** `git diff --check`, review updated report/checkpoint and verify 45-area counts, commit this evidence, then continue with another safe NOT RUN area. Consent OTP stays blocked unless a safe non-delivering channel becomes available.

## CRM and Reporting read-only workflows (2026-11-23)

- Recovered synthetic branch Admin access using a random password and valid bcrypt hash in `primeclassy_testing`; the temporary password/hash files were removed after browser tests. No main-local or production account was altered.
- CRM UI `/dashboard/crm/customers`: real Chromium initial/FU/Deal/archived reads all HTTP 200; branch 977 has zero `crm_customers` rows in a read-only DB count; API/UI empty state matches. `per_page=101` returned 100; anonymous request 401; Admin has no create control. Desktop/mobile 390px no overflow. No CRM data mutation. Detail, write, OTP/link and IDOR scopes remain open.
- Reporting UI `/dashboard/reports`: five visible Admin tabs all returned HTTP 200. Agent-fee tab absent and direct endpoint 403; anonymous finance-summary 401. 390px mobile no overflow. Counts observed (1/2/1/3/1) are not reconciled with ledger and no export was triggered.
- Matrix: 45 areas; FULL PASS 0 / PARTIAL 36 / FAIL 0 / BLOCKED 1 / NOT RUN 8. CRM and Reporting are PARTIAL; Consent capture/OTP remains BLOCKED because successful flow sends an external email. IMP-011 stays NOT PASS / NOT CLOSED. No source change.
- **EXACT NEXT ACTION:** run `git diff --check`, inspect diff, verify 45 matrix rows and the current totals, commit report/checkpoint, then continue with an active NOT RUN area using safe test data and no external side effects.

## Invoice PDF access workflow (2026-11-23)

- Used synthetic branch Admin in real Chromium on already-issued test order 9. UI download completed; `GET /api/v1/orders/9/invoice` returned 200 `application/pdf` (2,124 bytes). Invoice content was not saved or logged.
- Branch Admin reading invoice for other-branch order 2 received 403; anonymous request for order 9 received 401. Read-only SQL before/after: invoice remains issued and snapshot count remains 1, so no number/snapshot was created.
- Invoices becomes PARTIAL. Payment grouping, config variants, PDF visual/contents and broader role/owner matrix remain untested. Temporary Admin password/hash files were deleted. No source changed.
- Current 45-area totals: FULL PASS 0 / PARTIAL 37 / FAIL 0 / BLOCKED 1 / NOT RUN 7. IMP-011 remains NOT PASS / NOT CLOSED.
- **EXACT NEXT ACTION:** `git diff --check`, inspect and validate the 45-row status counts, commit the documentation, then continue a safe NOT RUN area.

## CMS Admin draft lifecycle (2026-11-23)

- CMS routes enforce `super_admin`. Created one synthetic Super Admin user in `primeclassy_testing`, used a random password, and deleted the test user after the browser run. Password/hash files were removed. No real account was modified.
- Real Chromium: CMS article list 200; duplicate slug returned 422 field `slug`; unique draft create 201 and appeared in UI; public draft detail returned 404; UI delete 200; anonymous admin list 401. Direct read-only SQL after cleanup confirmed the temporary article slug and synthetic user id each have zero rows.
- CMS admin is PARTIAL; only draft Article CRUD/negative case covered. Pages, homepage blocks, media/languages, other-role denial and translation breadth remain open. No source changed. No external traffic.
- Current area counts: 45 areas; FULL PASS 0 / PARTIAL 38 / FAIL 0 / BLOCKED 1 / NOT RUN 6. IMP-011 remains NOT PASS / NOT CLOSED.
- **EXACT NEXT ACTION:** review `git diff`, validate matrix row/status totals and `git diff --check`, commit evidence, then continue with a safe NOT RUN area.

## Notifications read lifecycle (2026-11-23)

- Inserted one synthetic in-app notification row for Admin 978 directly in `primeclassy_testing`; no external email/WhatsApp call. Real Chromium list/unread count returned 200, clicked its row, and mark-read API returned 200. Unread count moved 2→1 and Unread-only view hid it. Read-only SQL confirmed `read_at` set.
- Deleted the exact synthetic row afterward; original notification count/unread baseline returned to 1/1. Anonymous list returned 401. No screenshot/payload retained. Producer/dedupe, cross-user, pagination and external delivery cases remain open.
- Notifications becomes PARTIAL. Current matrix: 45 areas; FULL PASS 0 / PARTIAL 39 / FAIL 0 / BLOCKED 1 / NOT RUN 5. No source change. Consent OTP remains BLOCKED due external email boundary.
- **EXACT NEXT ACTION:** validate report counts and `git diff --check`, review/commit, then continue another NOT RUN area without real external effects.

## Catalog management category cycle (2026-11-23)

- A temporary Super Admin user was seeded only in `primeclassy_testing` and deleted after the test; password/hash files removed. No other role account touched.
- Real Chromium on `/dashboard/products`: duplicate root category `Kue` returned 422; a unique category was created 201, renamed in UI 200, and deleted 200. Public `/categories` remained 200 without the temporary category. Direct SQL count for all temporary names is 0. No product/stock/price/order mutation.
- First run's locator matched parent rows along with the target and stopped. The first synthetic category it had already created was then identified by exact test name and removed by UI; subsequent corrected locator cycle passed. No unintended change remains.
- Catalog management becomes PARTIAL (category path only). Product management/import and create-only role matrix remain NOT RUN. Current matrix: 45 areas; FULL PASS 0 / PARTIAL 40 / FAIL 0 / BLOCKED 1 / NOT RUN 4. Consent OTP remains BLOCKED. IMP-011 NOT PASS / NOT CLOSED.
- **EXACT NEXT ACTION:** validate report matrix and `git diff --check`, self-review, commit docs, then proceed to remaining safe NOT RUN areas.

## Installer installed-state guard (2026-11-23)

- Real Chromium `/setup` against the testing deployment redirected to `/`; `GET /api/v1/install/status` 200 reports installed/tables/Super Admin true. Requirements endpoint 403 due to installation lock. This was read-only; no `.env`, DB, or lock file changed.
- Fresh install remains unverified. `backend/cmd/migrate` only provisions Go runtime-owned `pc_go_sessions`; repository has no full business-schema bootstrap/fresh DB fixture. Do not run the wizard against the existing test DB, and do not claim full installer PASS. Need canonical full schema source or isolated bootstrap fixture.
- Installer area becomes PARTIAL for installed-state guard only. Current matrix: 45 areas; FULL PASS 0 / PARTIAL 41 / FAIL 0 / BLOCKED 1 / NOT RUN 3. Consent OTP remains BLOCKED. IMP-011 is not closed.
- **EXACT NEXT ACTION:** verify report and `git diff --check`, self-review/commit, then continue delivery refusals, Google Sheets status/safe read, or Sub inventory as possible.

## Delivery refusal negative transition (2026-11-23)

- Reset only assigned synthetic Courier user 982 in `primeclassy_testing` to a random password; loaded it in real Chromium and opened `/dashboard/kurir`. Attempted refusal on delivered order item 8 / shipment 6; API returned 422. Courier read of Coordinator-only `/dispatch/refusals` returned 403.
- Read-only DB: zero refusal rows; shipment 6 remains `delivered`; item 8 remains `terkirim`. No state, stock, or order changes. Temporary password/email files deleted.
- Delivery refusals becomes PARTIAL (negative state + role checks only). Positive capture, partial carving, Coordinator reverse custody/disposition/retry remain open. Current matrix: 45 areas; FULL PASS 0 / PARTIAL 42 / FAIL 0 / BLOCKED 1 / NOT RUN 2. IMP-011 remains NOT PASS / NOT CLOSED.
- **EXACT NEXT ACTION:** check report counts, review diff and `git diff --check`, commit, then continue Google Sheets safe status/connectivity and Sub inventory.

## Sub inventory read-scope workflow (2026-11-23)

- Existing synthetic Sales-Kurir-Sub user 16 / Agent 10 was given a random temporary password in `primeclassy_testing`; browser run used `/dashboard/sub-stock`. Temporary email/password/hash files were removed after use.
- Real Chromium/API: `/sub-stock/my` 200 with 2 stock rows; replenishment targets 200 with 4; own requests 200 with 1; request 1 detail 200; nonexistent request 404; anonymous read 401. Adding `requested_by=1` did not change/widen the one-row own result. Read-only DB confirms two rows and request 1 remains requested; no writes.
- Sub inventory becomes PARTIAL. Positive request/cancel/approval/execution/receive, transfer/reservation, concurrency and cross-Sub isolation remain open. Current matrix: 45 areas; FULL PASS 0 / PARTIAL 43 / FAIL 0 / BLOCKED 1 / NOT RUN 1. Google Sheets NOT RUN. Consent OTP remains BLOCKED; IMP-011 NOT PASS / NOT CLOSED.
- **EXACT NEXT ACTION:** validate report counts and `git diff --check`, commit evidence, then inspect Google Sheets availability using only non-secret metadata; do not invoke sync/export or use credentials without Owner authorization.

## Google Sheets prerequisites (2026-11-23)

- Checked only non-secret local metadata: the configured service-account path was not readable in the isolated test API; test DB has 0 destinations, 0 sync configs, and 0 sync-log rows. No credential was opened; no primary-local Google config was read; no Google API request, connection test, sync or export was made.
- Owner authorization in this session covered shipping credentials only. Google Sheets external integration is BLOCKED pending an authorized test service account and destination. Do not claim provider PASS.
- Matrix now: 45 areas; FULL PASS 0 / PARTIAL 43 / FAIL 0 / BLOCKED 2 / NOT RUN 0. Blockers: Consent OTP (no authorized email/safe sink) and Google Sheets (no authorized test credential/destination). Fresh installer remains unverified within PARTIAL; most PARTIAL areas still lack full acceptance matrices. IMP-011 is NOT PASS / NOT CLOSED.
- **EXACT NEXT ACTION:** `git diff --check`, validate all 45 matrix rows and current totals, self-review and commit this update. Then continue broadening incomplete PARTIAL workflows; do not close IMP-011 while acceptance gaps or blockers remain.


## Product draft remediation and verification (2026-11-23)

- Reproduced real-browser product create HTTP 422: new form default sent 0 grams; backend contract requires at least 1. No row was inserted. Variation-create defaults shared the same contract mismatch.
- Fixed Vue simple-product/staged-variation defaults and input minimums; committed as `f876e0d`. Regression asserts simple-product create payload has `weight_grams=1`.
- Scoped frontend evidence in an isolated Linux copy: gallery component test 6/6 PASS; `npm run type-check`, `npm run build-only`, changed-file Oxlint, changed-file ESLint, and `git diff --check` PASS. The generated SPA bundle was copied only into the isolated test web mount.
- Real Chromium against the rebuilt isolated test API/SPA: product create 201; fee save 200; public query 200/0 matches; draft detail 404; duplicate SKU 422 (`sku`); permanent delete 200. Test DB readback confirmed the product, fee, SKU, image, variation, and temporary Super Admin rows each count 0 after cleanup.
- Test API image rebuilt from current backend source and isolated container is `running/healthy` with an HTTP 8082 healthcheck matching its testing-only `HTTP_ADDR`. `GET /up` via test proxy 200. Main local API/SPA and production were untouched.
- Matrix remains 45: FULL PASS 0 / PARTIAL 43 / FAIL 0 / BLOCKED 2 / NOT RUN 0. Catalog management is still PARTIAL; Consent OTP and Google Sheets are blocked.
- **Exact next action:** continue authorized stock and role-scoped product lifecycle tests, then integrated Agent-to-consumer ordering workflow; update this report/checkpoint, commit documentation, and continue without closing IMP-011.


## Product variation and image workflow (2026-11-23)

- Initial real Chromium image upload returned 500 because the isolated test API was configured with `MEDIA_ROOT=/srv/storage/public` but only its separate private-storage root was mounted. Removed the exact partial draft/variation through the authorized test UI (200); DB cleanup confirmed.
- Added a dedicated disposable writable media mount to the isolated test API container; no source or primary-local/production storage changed.
- Rerun real Chromium: draft product 201, variation 201, variation-fee write 200, two product/variation image uploads 201, managed detail 200, public detail 404, permanent delete 200. UI detail showed 1g variation, `Ukuran=1kg`, and separate product/variation primary images.
- Post-cleanup DB counts for product, SKU, variation, fees and image rows are all zero; synthetic Super Admin removed; temporary media file count zero. Catalog remains PARTIAL.
- Matrix remains 45: FULL PASS 0 / PARTIAL 43 / FAIL 0 / BLOCKED 2 / NOT RUN 0.
- **Exact next action:** continue the positive warehouse receipt/transfer lifecycle only when it can be verified without deleting immutable stock movements; then run the integrated Agent-to-consumer order workflow in `primeclassy_testing`; document and commit each evidence unit.


## Warehouse stock request/rejection workflow (2026-11-23)

- Real Chromium: synthetic Gudang selected product 1 and submitted one transit addition request (201). On the successful Admin session, Admin-as-requester was denied 403 with XSRF present; empty reject reason was stopped in the UI without an API call; valid rejection returned 200. Gudang KPI and Admin summary returned 200 after the script waited for dashboard requests to finish.
- Readback: request reached `rejected`; zero stock movements referenced it. The exact rejected test request and both synthetic users were removed; request-table count returned to prior baseline 3. No stock balance changed.
- An initial unfinished request was removed only after verifying no movement; it arose from a temporary Admin password helper overwrite, recovered with a fresh random test-only password. No customer/primary-local/production credentials changed.
- This verifies request/reject and role boundaries, not physical stock receipt. Do not bypass immutable-ledger safety by deleting movement rows.
- Matrix remains 45: FULL PASS 0 / PARTIAL 43 / FAIL 0 / BLOCKED 2 / NOT RUN 0.
- **Exact next action:** trace a positive receipt/transfer plus legitimate reversal/consumption path using the locked stock invariants; if no reversible end-to-end test exists, retain a valid isolated synthetic ledger fixture and continue the Agent-to-consumer workflow.


## SMTP OTP continuation checkpoint (2026-11-23)

- Branch `main`; source HEAD `482ce2e67ffa035d5f52131b7df9fe12f787bb6b` (`fix email OTP delivery via configured SMTP`). Production remains untouched.
- Owner-authorized local `backend/smtp.text` was used only through the Super Admin UI in isolated `primeclassy_testing` browser/API. File remains untracked; credentials are not in Git or this checkpoint.
- Fixed SMTP settings save 422: integer port was rejected by a string-only completeness check. Added `smtpConfigValue` and a focused regression.
- Added actual SMTP delivery for email verification OTP, with challenge invalidation on send failure and no code/email in the API response. Synthetic Consumer registration and verification request ran in real Chromium; request 201; SMTP connection/auth test 200; DB confirms non-placeholder challenge hash. No OTP code is exposed in logs/API.
- Inbox receipt/code verification is still BLOCKED: no mailbox read capability. User must supply the received code to complete the browser verification; consumer remains unverified. Consent OTP area stays BLOCKED. No additional message was sent.
- Focused API tests PASS; `go vet ./internal/api ./internal/auth ./internal/consent` PASS; test API Docker build PASS; isolated API healthy using `primeclassy-imp011-test-api:20261123-otp`.
- Audit report has a new sanitized evidence section. Current matrix remains 45: FULL PASS 0 / PARTIAL 43 / FAIL 0 / BLOCKED 2 / NOT RUN 0. Google Sheets remains blocked. IMP-011 NOT PASS / NOT CLOSED.
- Current intended dirty files: audit and checkpoint documentation plus untracked user-provided `backend/smtp.text`. Never stage the SMTP file.
- **EXACT NEXT ACTION:** run `git diff --check`, inspect documentation diff, commit only the audit and checkpoint; then continue remaining PARTIAL workflows. Do not resend OTP or repeat completed order/return workflow. If mailbox code arrives, verify once in the isolated browser and reconcile the status; otherwise preserve BLOCKED.


## Integrated variation order + return disposition continuation (2026-11-23)

### Current objective / phase

Continue IMP-011 against the same Go-only repo and test DB. Latest Owner instruction adds use of the local SMTP test data for OTP testing. Do not close IMP-011 until every active workflow is evidenced. Current area matrix remains FULL PASS 0 / PARTIAL 43 / FAIL 0 / BLOCKED 2 / NOT RUN 0.

### Branch, HEAD, production

- Branch `main`; source commit `7f9af5b7dfda5a9704927c43a11e7591d8a92fc8` (`fix IMP-011 variant return restocking`).
- Local source tree has the code committed; audit/checkpoint updates are pending documentation commit.
- `backend/smtp.text` is user-provided, untracked, and contains SMTP test data. Never stage or print its credential values. No SMTP server connection or email send has happened in this continuation.
- All browser/business writes used `primeclassy_testing`. `primeclassy_go_local` was not a write target; production not accessed/deployed.

### Completed workflow and evidence

- Product 22 / variation 5 → warehouse addition request/approval → live RajaOngkir checkout quote → order 10 (`D-112600006`) → synthetic payment proof/Finance approval → fulfillment → courier delivery → invoice download → Admin transaction report. Real Chromium; checkout had 18 RajaOngkir live options; quote 200, order 201, payment approval 200, fulfillment/receipt 200, courier actions 200, PDF 200, report 200. No payment provider/courier booking was called. Order 10 had no commission rows because all applicable fee rates were zero; commission area remains PARTIAL.
- Return request 2/item 2 created through Consumer UI, approved and scheduled by Admin, assigned to synthetic Courier in Coordinator dispatch, picked up and received through Courier tab, inspected by Gudang, finalized by Admin, refund marked in Finance UI as internal test-only simulation. Browser paths produced 201/200 as recorded in the audit. No refund/payment provider was called.
- First return disposition returned 500 due MySQL duplicate key when the query used parent product ID plus variation ID and missed the existing variation bucket. Added canonical exclusive target helper and regression. Rebuilt isolated API image `primeclassy-imp011-test-api:20261123-returnfix`, replayed in real Chromium: disposition 200, duplicate replay 200. Test DB readback: item 2 `good` / `restocked`, refund marker `processed`; Transit quantity 1; exactly one return-restock movement. Failed transaction rolled back; no movement/balance was written by that failure.
- Additional fixed defects: nullable product description scans (NULL caused warehouse GET 500) and fulfillment stock movement writing both parent product and variation IDs (constraint failure). Details and tests are in the audit.
- Regression evidence: focused inventory three-test command PASS against `primeclassy_testing`; `go vet ./internal/inventory` PASS; focused API target tests PASS; `go vet ./internal/api` PASS; Docker Go API image build PASS; isolated API healthy; real browser disposition retry/replay and DB assertion PASS. Source commit above.
- During image recreation the temporary container lost its install-marker/storage mounts; restored the existing isolated test storage mounts and marker before continuing. `/api/v1/install/status` returned installed=true; finalization/browser rerun used the healthy isolated test API. This did not alter testing DB domain data or other local/production services.

### OTP and SMTP findings

- Source review shows `consent.Service.IssueOtp` generates and stores only a hash, and the API handler returns a generic “Kode verifikasi terkirim” response. There is no `email_messages` insert, SMTP call, or job enqueue on the consent OTP path. The code itself never appears in API response. Therefore the prior “OTP email boundary” assumption is superseded: active Go source currently has no OTP delivery path.
- `backend/smtp.text` was audited for its presence and non-secret fields; no SMTP config was copied to the test DB and no external message was sent. User explicitly authorized using this local file for OTP testing, so this can be used in the next phase without another permission prompt. Preserve secret values; test DB only; use only its designated test recipient; do not email customers. Since actual OTP delivery is currently absent, OTP remains BLOCKED until a bounded delivery path is implemented/tested and mailbox verification can be completed. Never report SMTP/OTP PASS from settings metadata alone.
- Google Sheets remains BLOCKED: no authorized test credential/destination. REM-11 remains excluded.

### Open state

- Matrix: 45 areas; FULL PASS 0 / PARTIAL 43 / FAIL 0 / BLOCKED 2 / NOT RUN 0. Blockers are Consent OTP delivery/verification and Google Sheets live integration. All 43 PARTIAL areas still have acceptance gaps. Total sub-workflow count is not finalized; do not close.
- User explicitly asked to continue rather than stop after one workflow.

### EXACT NEXT ACTION

Trace and implement the smallest safe Go consent OTP email delivery path consistent with existing `email_messages`/worker and data-protection contracts, without exposing or persisting plaintext OTP in the API or logs. Use `backend/smtp.text` only as authorized SMTP test data, store any secret only encrypted in `primeclassy_testing` via the supported settings API, and route to its designated test recipient only. Test connection and an actual OTP send, then verify mailbox receipt/code if accessible; if mailbox retrieval is unavailable, keep verification BLOCKED and state the exact missing access. Add scoped regression tests, rebuild the isolated API, run real Chromium and DB assertions, and self-review/commit. Keep the current source commit and return workflow evidence; do not repeat completed order/return runs. Continue the remaining PARTIAL area matrices and update the audit/checkpoint after each verified workflow.


## IMP-011 area acceptance continuation (2026-11-23)

- Branch `main`; starting source HEAD `482ce2e67ffa035d5f52131b7df9fe12f787bb6b`; documentation HEAD `677e30a193c6d9e3ad5e8ccb8089c0ff9c70dc22`. The only repository-untracked file is user-provided `backend/smtp.text`; never stage it.
- Objective: close all remaining PARTIAL area gaps using isolated testing data and real browser/API/DB evidence. The long-term objective is unfinished; do not claim IMP-011 acceptance.
- Completed in this continuation: CMS public articles now qualifies PASS. Read-only DB counts: one published article, two translations, no drafts. API public list 200, unsupported type 422, unknown slug 404; prior isolated CMS-admin real-browser draft create verified public draft detail 404, then removed the exact synthetic row. Public UI list/detail real Chromium desktop/mobile; cover decoded, no overflow or browser errors. A synthetic cover file was added only to the isolated test media mount because the existing fixture path was missing. Browser harness routed the API's canonical absolute asset URLs back through the test proxy, not the primary-local app.
- New area matrix: 45 total; FULL PASS 1 (CMS articles), PARTIAL 42, FAIL 0, BLOCKED 2, NOT RUN 0. Consent email/code verification remains blocked pending the OTP from the user's inbox. Google Sheets remains blocked for missing authorized testing credential/destination.
- No application source changed for the CMS articles verification; docs currently need diff-check/review and commit.
- **EXACT NEXT ACTION:** finish `git diff --check`, self-review and commit only the audit/checkpoint changes (exclude `backend/smtp.text`); then select a remaining PARTIAL area with a self-contained browser/API/DB scope and continue. Prefer an area whose full acceptance can be completed without external credentials or irreversible financial/inventory writes.

### CMS pages follow-up

- Real Chromium Super Admin UI exercised duplicate slug validation (422), draft create (201), edit/publish (200), translation write (Indonesian + English), unpublish (200), and delete (200). Draft and unpublished routes returned 404; published API/page returned 200. English `?lang=en` desktop and Indonesian mobile views rendered correct titles with no overflow or browser errors.
- Anonymous CMS admin list returned 401; authenticated test Consumer returned 403; unknown public slug 404; invalid admin status filter 422. Direct DB reads after cleanup showed zero rows for the synthetic page and its two translation rows.
- First probe used incorrect public URL `/pages/{slug}`; corrected to `/page/{slug}` and reran the full lifecycle successfully. No source changes. Temporary test page was deleted; no production/primary-local access or data changes.
- Updated area totals: FULL PASS 2 (CMS articles, CMS pages), PARTIAL 41, FAIL 0, BLOCKED 2, NOT RUN 0. Two outstanding blockers remain OTP inbox verification and Google Sheets credentials/destination.
- **EXACT NEXT ACTION:** `git diff --check`, review and commit only the report/checkpoint, leaving `backend/smtp.text` untracked; continue the remaining 41 PARTIAL areas, preferring reversible and self-contained UI/API/DB workflows.

### Public Agent directory follow-up

- Anonymous + authenticated Consumer `GET /agents`: 200, two rows; exact response key allowlist (no email/user_id/status). Test DB read-only count: two active Agent profiles.
- Real Chromium desktop/tablet/mobile: two cards, two Google Maps links, referral button routes to registration with referral query; no overflow/request/page errors.
- A missing test homepage image surfaced before navigating to directory. Added only a synthetic JPEG to the disposable test media mount, served as `image/jpeg` 200; no DB/source change. Canonical asset requests were routed back into the test proxy for final browser run.
- Directory route is a public read without input parameters. The `/admin/agents` CRUD endpoints are tracked in User management, which remains PARTIAL.
- Updated matrix: FULL PASS 3 (CMS articles, CMS pages, Agent directory), PARTIAL 40, FAIL 0, BLOCKED 2, NOT RUN 0.
- **EXACT NEXT ACTION:** `git diff --check`, self-review and commit only the audit/checkpoint. Then continue a bounded remaining PARTIAL area; do not stage `backend/smtp.text` or synthetic media from `/private/tmp`.

### Catalog categories follow-up

- Route coverage with real Chromium/API against testing DB: public browse/category filter; Admin and Agen create (201) with server-controlled slug/visibility/order; their update/delete denied 403; Super Admin update/delete 200; anonymous mutation 401; Consumer mutation 403.
- Negative checks: duplicate slug, nonexistent parent, self-parent, hierarchy cycle all 422 without tree mutation. Unknown category product filter 200 empty.
- Public UI at desktop/mobile: two active categories; Kue tree showed four products, matching API (4) and direct recursive DB count (4); no overflow/request/page errors. Synthetic JPEG supplied only in the isolated media mount for the existing missing Kue product path.
- DB after cleanup: 2 active categories baseline, 4 active products in Kue tree, zero synthetic category rows. Two `category.create` activity logs retained as immutable test audit evidence.
- Updated totals: FULL PASS 4 (CMS articles, CMS pages, Agent directory, Catalog categories), PARTIAL 39, FAIL 0, BLOCKED 2, NOT RUN 0.
- **EXACT NEXT ACTION:** `git diff --check`, review and commit report/checkpoint only; continue remaining PARTIAL areas. Keep test fixture media outside Git and SMTP test data untracked.


### Languages acceptance follow-up (2026-11-23)

- Public locale preference was selected in real Chromium and persisted across reload from a neutral URL: English `lang=en/ltr`, Arabic `lang=ar/rtl`. Default Indonesian translation fallback for an English request was verified on a page with no English translation. Public active locale list returned 200.
- Super Admin language UI/API flow: synthetic `zz` create 201; duplicate and malformed input 422; update 200; activate/set-default 200; attempts to deactivate current default and set inactive language as default 422. Public list included/excluded `zz` according to active state. Anonymous admin list 401; Admin/Consumer 403.
- Exact test language row cleaned from `primeclassy_testing` only after verifying inactive, nondefault, and zero translation references. Final DB contains baseline `id` and `en`, with `id` still active/default. No source changes.
- Updated matrix: 45 areas; FULL PASS 5 (CMS articles, CMS pages, Agent directory, Catalog categories, Languages), PARTIAL 38, FAIL 0, BLOCKED 2, NOT RUN 0.
- **EXACT NEXT ACTION:** run `git diff --check`, validate matrix/status counts and inspect the doc diff, commit only the audit/checkpoint, then continue another PARTIAL area with isolated real browser/API/DB coverage. Keep `backend/smtp.text` untracked.


### Website settings acceptance and remediation (2026-11-23)

- Reproduced invalid `site_contact_email` accepted/persisted with 200 and unused SEO settings on the SSR homepage. Fixed email validation in `backend/internal/api/handlers_admin.go`; connected `site_seo_title`/`site_seo_description` from public settings to the Nuxt homepage while keeping untranslated description out of English pages. Added Go integration test and frontend helper regression tests.
- PASS evidence: Go scoped integration test against `primeclassy_testing`; Go API image build; real Chromium invalid email 422 with no DB change; real Super Admin settings save/restore; public API 200 and invalid JSON 422; anonymous 401 / Admin and Consumer 403; real rebuilt Nuxt SSR showed configured Indonesian title/description/OG tags and English title without untranslated description. Unknown key ignored as contract specifies.
- Frontend checks passed from an isolated Linux package install/copy: focused Vitest (3), `npm run type-check`, `npm run build-only`, `npm run nuxt:typecheck`, `npm run nuxt:build`, scoped oxlint and ESLint. No repository `node_modules` changes.
- Test settings were restored and exact newly created default rows removed. Final test DB `site` settings are the four preexisting rows: header, slogan, social, title. Temporary verification API/Nuxt containers stopped. Existing testing API and primary local runtime were not restarted; production untouched.
- Updated matrix: 45 areas; FULL PASS 6 (CMS articles, CMS pages, Agent directory, Catalog categories, Languages, Website settings), PARTIAL 37, FAIL 0, BLOCKED 2, NOT RUN 0.
- **EXACT NEXT ACTION:** review complete source/doc diff, run `git diff --check`, commit only source/tests/docs (never `backend/smtp.text`), then continue a remaining PARTIAL area with isolated real UI/API/DB evidence.


### Notifications acceptance (2026-11-23)

- Built isolated current SPA/API test stack and ran real Chromium workflows. Admin pagination 10/10/9, list/unread counts, unread filter, mark-one, mark-all and idempotent repeats passed. Invalid boolean/per_page cases returned 422; invalid/nonexistent IDs returned 404. Consumer 403 and anonymous 401.
- All 11 roles checked: Super Admin/Agen/Admin/Keuangan allowed (200); Consumer/Sales/Gudang/Sales-Kurir-Sub/Koordinator-Kurir/Kurir/Korsal denied (403); anonymous denied (401). Cross-recipient mark returned 404; Agen list exposed only own rows. Final browser run reported no request/page errors.
- `go test ./internal/notifications -count=1` passed against `primeclassy_testing` with temporary event tables, verifying branch recipients and idempotent order/return/payment-failure producers.
- Cleaned the exact 25 synthetic rows; Admin and Agen baseline each returned to 5 unread rows, and `updated_at` reset to each baseline row's `created_at`. No synthetic dedupe keys remain.
- Updated matrix: 45 areas; FULL PASS 7, PARTIAL 36, FAIL 0, BLOCKED 2, NOT RUN 0.
- **EXACT NEXT ACTION:** `git diff --check`, validate current matrix counts and review the report/checkpoint update. Commit only the report/checkpoint; then continue a safe PARTIAL workflow. Keep user SMTP file untracked.


### Consent-events read/access acceptance (2026-11-23)

- Synthetic, explicitly non-customer consent event on order 2 verified order context/events and real browser panel against the latest test SPA/API. Admin context/events 200 (`can_capture=false`); owner Consumer 200; other Consumer 404; anonymous 401; Admin capture gate 403; unknown/nonnumeric order 404. No OTP route/email. Browser request/page errors: 0.
- Exact synthetic DB event deleted; `consent_events` count returned to 0. No application source changes. Consent OTP capture and state-transition workflows remain separately BLOCKED.
- Updated matrix: 45 areas; FULL PASS 8, PARTIAL 35, FAIL 0, BLOCKED 2, NOT RUN 0.
- **EXACT NEXT ACTION:** `git diff --check`, validate the 45-row matrix and review the audit/checkpoint diff; commit only docs, then continue remaining PARTIAL workflows. Preserve both existing blocker statuses.


### CMS homepage acceptance follow-up (2026-11-23)

- Built a temporary browser stack from the current frontend `dist` and isolated API image `primeclassy-imp011-website-api:20261123`, connected only to `primeclassy_testing`. No source changes.
- Real Chromium + Super Admin UI/API: list 200, create text block 201, toggle inactive and public response omitted it, toggle active, edit 200 and public response showed updated content, delete 200. Invalid block type returned 422 (`type` field). Anonymous list 401; authenticated Admin and Consumer 403.
- Anonymous public homepage rendered the synthetic block at 390px: no overflow, request failures, or page errors. (The SPA homepage path is `/`; `/homepage` is not the SPA route.)
- A follow-up used two synthetic blocks to exercise list reorder from the UI: both reorder requests returned 200, order changed `[1,8,9]` → `[8,9,1]` → `[1,8,9]`, then both fixtures were deleted. Reorder normalization plus fixture deletion left the original row at sort order 0; a guarded update in `primeclassy_testing` restored the prior value 1. Final direct readback: exactly one original active product block at sort order 1; no synthetic blocks remain. No other database was used; production untouched. No source changed, so no regression suite applicable.
- Temporary homepage API and web containers stopped. Existing local test API/web containers were not restarted.
- Current matrix: 45 areas; FULL PASS 9, PARTIAL 34, FAIL 0, BLOCKED 2, NOT RUN 0. IMP-011 remains NOT PASS / NOT CLOSED.

**EXACT NEXT ACTION:** continue with a bounded PARTIAL area; prioritize an area whose complete acceptance can be exercised without external side effects. For each new area capture browser/API/DB and negative/RBAC evidence, cleanup test writes, update both docs and commit the documentation. Preserve Consent OTP and Google Sheets as BLOCKED until their prerequisites are met. Keep `backend/smtp.text` untracked.


### CMS admin route-set acceptance (2026-11-23)

- Super Admin UI against the latest isolated SPA/API and `primeclassy_testing`: synthetic article draft create 201, edit/publish PATCH 200, public detail 200, unpublish PATCH 200/public detail 404, delete 200. Duplicate slug validation remained 422. Direct DB count after cleanup: synthetic slug 0.
- CMS list RBAC across articles/pages/homepage blocks: Admin 403, Consumer 403, anonymous 401. Existing CMS page and homepage cycles cover their list/create/update/delete routes; homepage reorder and toggle also returned 200. The 14 active CMS Admin routes have functional lifecycle coverage.
- Test DB homepage block baseline remains exactly one active product block at `sort_order=1`. Temporary CMS API/web containers stopped; no source change; production untouched.
- Current matrix: 45 areas; FULL PASS 10, PARTIAL 33, FAIL 0, BLOCKED 2, NOT RUN 0. IMP-011 remains NOT PASS / NOT CLOSED.

**EXACT NEXT ACTION:** continue a remaining PARTIAL workflow using only isolated testing data. Prefer a full module whose positive, negative, authorization, UI/API contract, and database integrity paths can be established without new external side effects. Update the audit and checkpoint after cleanup, and preserve Consent OTP and Google Sheets as BLOCKED. Keep `backend/smtp.text` untracked.


### Verifikasi area Media (2026-11-23)

- Stack browser/API sementara memakai build terkini dan hanya `primeclassy_testing`. Super Admin mengunggah JPEG sintetis ke `cms_content` (201); URL asset 200; halaman `/admin/media` menampilkan berkas dengan filter; hapus dari UI 200 dan kartu hilang.
- Koleksi tidak valid, isi bukan gambar, dan file hilang masing-masing 422. Dengan CSRF valid, Admin/Konsumen mendapat 403 untuk list/upload; anonim 401. Uji asset yang aktif 200 dan sesudah dihapus 404.
- Uji `user_avatar`: pemilik Super Admin upload 201, Agen lain mencoba delete 403, pemilik menghapus 200. Query final menunjukkan 0 baris media dengan nama file sintetis `imp011-*`. Storage hanya pada mount test sementara; container dihentikan; production/database utama tidak disentuh. Tidak ada perubahan kode.
- Matrix: 45 area; FULL PASS 11, PARTIAL 32, FAIL 0, BLOCKED 2, NOT RUN 0. IMP-011 belum PASS/CLOSED.

**LANGKAH BERIKUTNYA:** lanjutkan satu area PARTIAL yang dapat diuji tanpa efek eksternal. Simpan bukti browser/API/DB, bersihkan fixtures, perbarui matriks dan checkpoint. Pertahankan Consent OTP dan Google Sheets sebagai BLOCKED sampai prasyarat tersedia. Jangan stage `backend/smtp.text`.


### Verifikasi area Komisi (2026-11-23)

- Super Admin membuka `/dashboard/commissions` di Chromium: 14 baris, 0 error browser. API daftar/ringkasan 200; pagination 3 dari 14 (5 halaman); Sales filter 5 baris; pending filter 2 baris. DB global: 14 baris/Rp68.000, cocok dengan ringkasan API Rp40.000 Agen + Rp20.000 Sales + Rp8.000 Kurir dan rincian role/status.
- Scope: Agen 11 baris; Admin/Keuangan masing-masing 7; role tanpa komisi terkait 0. Dari 11 role, 9 role yang diizinkan 200, Konsumen/Gudang 403, anonim 401 pada kedua endpoint.
- Akun fixture Gudang dan Sales-Kurir-Sub sementara diberi hash uji untuk autentikasi lalu hash tersimpan awal dipulihkan otomatis. Tidak ada komisi berubah. API/web verifikasi dihentikan; database testing saja; production tidak disentuh.
- Matrix: 45 area; FULL PASS 12, PARTIAL 31, FAIL 0, BLOCKED 2, NOT RUN 0. IMP-011 tetap belum PASS/CLOSED.

**LANGKAH BERIKUTNYA:** lanjutkan area PARTIAL berikutnya dengan bukti UI/API/DB yang cukup untuk kriteria seluruh area; hindari transaksi atau efek eksternal baru. Perbarui laporan/checkpoint dan pertahankan dua blocker yang tersisa. Jangan stage `backend/smtp.text`.


### Tindak lanjut konfigurasi Invoice (2026-11-23)

- Super Admin menyimpan config global; Agen menerima fallback global dan menyimpan override cabang; Super Admin tetap melihat nilai global. Semua operasi UI/API 200. Input tipe tidak benar, string terlalu panjang, dan logo ID tidak ada masing-masing 422 tanpa mengubah config global.
- Admin/Konsumen mendapat 403 untuk GET/PUT config (CSRF valid). PDF order 9 tetap 200; `invoice_issued_at` dan satu snapshot tidak berubah. Baseline invoice_configs kosong; tepat dua config sintetis (scope 0 dan Agent 10) dihapus dengan guard, hasil akhir nol row.
- Area Invoices masih PARTIAL karena isi PDF pada toggle, logo, grouping multi-payment/partial-refund dan render visual belum dibuktikan. Production/database utama tidak disentuh. Stack browser/API sementara dihentikan. Matrix tetap FULL PASS 12 / PARTIAL 31 / BLOCKED 2.

**LANGKAH BERIKUTNYA:** lanjutkan verifikasi area PARTIAL berikutnya. Untuk Invoices, jangan tandai PASS sebelum PDF yang dihasilkan benar-benar diperiksa untuk variasi konfigurasi dan payment grouping; gunakan order testing yang aman dan jangan mencetak data pribadi.

### Sinkronisasi matriks status (2026-11-23)

- Matriks ringkas 45 area di laporan audit sudah diselaraskan dengan tabel bukti terbaru: tidak ada area `NOT RUN`; status saat ini FULL PASS 12, PARTIAL 31, BLOCKED 2, FAIL 0. Baris Bahasa, Website settings, order/trigger dan shipping kini mencerminkan bukti terkini.
- IMP-011 belum PASS/CLOSED. Invoice tetap PARTIAL hingga variasi isi PDF dan payment grouping diverifikasi; Consent OTP dan Google Sheets tetap BLOCKED.

**LANGKAH BERIKUTNYA:** pilih area PARTIAL lain dan lanjutkan loop reproduksi → analisis → remediasi bila perlu → uji regresi cakupan perubahan → verifikasi browser/API/DB. Pertahankan status PASS hanya untuk acceptance yang lengkap; jangan stage `backend/smtp.text`.

### Tindak lanjut Referral (2026-11-23)

- Chromium dengan build SPA/API terbaru pada `primeclassy_testing`: direktori Agen anonim 200, dua kode referral aktif masing-masing memberi preview API 200 dengan kontrak tepat; `agent_store_name` cocok dengan direktori. Kode tidak dikenal memberi 422 pada `referral_code`.
- `/register?ref=<kode valid>` menampilkan preview. Referral terisi ke state form melalui query dan dipakai saat submit; tidak ada input referral terpisah. Kode invalid menyembunyikan preview, sementara formulir tetap tersedia. Tidak melakukan submit/OTP.
- Browser tidak menghasilkan error. Jumlah user aktif testing tetap 25; tidak ada data yang berubah. Stack sementara dihentikan. Source tidak berubah sehingga test regresi source tidak berlaku.
- Referral masih PARTIAL: skenario reuse/expired dan submit dengan atribusi lintas Agen belum diuji. Matrix tetap FULL PASS 12 / PARTIAL 31 / BLOCKED 2 / FAIL 0 / NOT RUN 0. Production dan database utama tidak disentuh.

**LANGKAH BERIKUTNYA:** lanjutkan area PARTIAL berikutnya pada `primeclassy_testing`, dengan alur browser yang aman, API dan DB readback. Prioritaskan bukti lengkap seluruh modul sebelum mengubah status. Pertahankan Consent OTP dan Google Sheets sebagai BLOCKED. Jangan stage `backend/smtp.text`.

### Tindak lanjut Dashboard (2026-11-23)

- Di Chromium, halaman dashboard berhasil dibuka untuk Super Admin, Agen, Admin, Korsal, Sales. `GET /dashboard/summary` 200 pada kelima role; `GET /dashboard/kpis` 200 untuk Agen/Korsal/Sales dan 403 untuk Super Admin/Admin. Tidak ada page/request error pada probe awal.
- Percobaan role fixture lainnya tidak berhasil; login berulang menerima 429 (rate limit), lalu endpoint tanpa sesi 401. Login dihentikan; tidak melakukan reset throttle atau perubahan akun. Jumlah order DB testing tetap 6 dan komisi 14, sama dengan baseline sebelum uji ini. Tidak ada write bisnis.
- Dashboard masih PARTIAL karena nilai numerik belum direkonsiliasi terhadap DB, role matrix lengkap tertahan oleh kredensial/rate limit, dan seluruh UI role belum diperiksa. Tidak ada source change/regression test.

**LANGKAH BERIKUTNYA:** pilih area PARTIAL yang tidak membutuhkan login berulang atau stateful mutation. Untuk uji role berikut, gunakan session testing yang sudah tersedia atau kredensial valid tanpa mengakali rate limiter. Selalu perbarui laporan/checkpoint; pertahankan Consent OTP dan Google Sheets sebagai BLOCKED; jangan stage `backend/smtp.text`.

### Rekonsiliasi Dashboard Super Admin (2026-11-23)

Setelah cooldown rate-limit, satu login Super Admin berhasil. Chromium menampilkan 8 kartu, tanpa error. `/dashboard/summary` 200: 6 order, revenue paid Rp157.820, 3 konsumen unik, 1 Korsal, 2 Sales gabungan, 4 Kurir. `/dashboard/kpis` 403. Query SQL read-only dengan rumus sepadan mencocokkan 6 / Rp157.820 / 3 dan hitungan Korsal/Sales/kurir 1 / 2 / 4. Tidak ada perubahan bisnis. Dashboard masih PARTIAL untuk cakupan role/KPI yang belum lengkap.

**LANGKAH BERIKUTNYA:** lanjutkan area PARTIAL lain dengan test terisolasi dan metode yang tidak memicu kredensial berulang. Lakukan browser/API/DB readback, hindari state berbiaya/eksternal, catat hasil dan commit dokumen. Pertahankan dua BLOCKED dan file `backend/smtp.text` tetap untracked.

### Integrasi live sesuai mandat Owner (23 November 2026, 14.29 WIB)

Branch `main`, HEAD awal `3673630`, file untracked yang terlihat `backend/smtp.text`. Stack `primeclassy-imp011-test-api` dan SPA lokal 8094 memakai `APP_ENV=testing` serta `DB_DATABASE=primeclassy_testing`.

| Status | Sebelum | Sesudah |
|---|---:|---:|
| FULL PASS | 12 | 12 |
| PARTIAL | 31 | 32 |
| FAIL | 0 | 0 |
| BLOCKED | 2 | 1 |
| NOT RUN | 0 | 0 |
| TOTAL | 45 | 45 |

- Google Sheets menjadi PARTIAL. OAuth dan metadata live 200, ID fiktif 404. Chromium membuktikan tujuan 201, duplikat 422, koneksi 200, config 201, dan dua sync 200. Mapping invalid 422, update dan delete fixture konfigurasi 200. Agen 403 untuk tujuan global, anonim 401 untuk daftar. Chromium Admin menerima 200 tanpa tujuan global dan tanpa dataset ringkasan keuangan, sedangkan Sales menerima 403. Spreadsheet memiliki satu baris agregat yang cocok dengan SQL pada tab khusus QA, dan tab awal tetap kosong. Database testing menyimpan satu tujuan, satu konfigurasi dengan lima kolom, dan dua log berhasil. Salinan sementara Service Account di container sudah dihapus.
- Consent tetap BLOCKED. Implicit TLS 1.3 dan autentikasi SMTP 235. Agen lintas cabang ditolak 403, purpose invalid 422, dan challenge Consent untuk akun testing tetap nol. Inbox dan verifikasi email akun harus diselesaikan secara manual oleh pemilik inbox sebelum happy path Consent. Setelah itu uji expiry, resend, percobaan invalid, penggunaan ulang, dan grant/revoke.
- Scoped regression dari `backend`: `go test ./internal/api -run '^(TestGoogleSheetsReplaceWritesConfiguredRows|TestGoogleSheetsReplaceKeepsProtectedCellsOutOfUpdate|TestGoogleSheetsMetadataUsesServiceAccountAndReturnsTitle|TestGoogleSheetsDisabledAndGoogleErrorsMapToLaravelCodes)$' -count=1` lulus. Dua file dokumentasi diperbarui. Perubahan runtime hanya pada fixture Google Sheets di lingkungan uji yang diotorisasi.

**Langkah berikutnya** lanjutkan cakupan Google Sheets pada sinkronisasi cabang dan rekonsiliasi dataset lain, serta area PARTIAL yang independen. Gunakan profil konsumen testing pada browser untuk verifikasi akun dengan bantuan pemilik inbox. Verdict IMP-011 tetap `IN PROGRESS`.

### Addendum audit mail VPS dan tindak lanjut area PARTIAL (23 November 2026, 14.40 WIB)

Baseline branch `main`, HEAD `05e558d`. Commit aplikasi `a217e18` menambah guard penerima SMTP testing dan mengecualikan file SMTP lokal dari Docker build context. Stack loopback `http://localhost:8098` memakai image `primeclassy-imp011-smtp-guard:20261123`, `APP_ENV=testing`, dan `DB_DATABASE=primeclassy_testing`. File `backend/smtp.text` masih untracked.

| Status | Sebelum | Sesudah |
|---|---:|---:|
| FULL PASS | 12 | 12 |
| PARTIAL | 32 | 32 |
| FAIL | 0 | 0 |
| BLOCKED | 1 | 1 |
| NOT RUN | 0 | 0 |
| TOTAL | 45 | 45 |

- VPS diperiksa melalui SSH baca saja. Postfix 465 implicit TLS dan 587 STARTTLS, AUTH lewat Dovecot, TLS 1.3 dan hostname valid. Parameter submission mewajibkan autentikasi. MX/SPF/DMARC terverifikasi, PTR dan DKIM selector yang teramati belum ditemukan. Laporan memuat hitungan log tersanitasi.
- Stack testing memakai nilai SMTP yang sudah cocok. Chromium mendapat 200/`ok=true` untuk test-connection dan 200/`ok=false`/`recipient_not_allowed` pada pengiriman ke Super Admin fixture. Tes Go SMTP/API terarah, vet dan build API lulus. Consent masih BLOCKED untuk inbox. Profil Konsumen uji terverifikasi siap menampilkan tombol meminta kode, akun masih belum memverifikasi email.
- Regresi MariaDB `TestConsentOTPLifecycleWithTestingDatabase` lulus dengan pengujian valid/mismatch/replay/resend/expiry/rate limit dan scope Agen. Nol fixture user dan challenge tersisa. Commit tes `ee6616a`. Probe ini tidak mengirim email.
- Referral 3 registrasi 201, kode dipakai ulang dan cabang kedua cocok hingga audit/closure, kode invalid 422. Tiga fixture dibersihkan, 25 user/6 order/14 komisi. Installer pada instance disposable menunjukkan DB kosong ditolak 422 dan wizard pada skema prasyarat berhasil 201 → finalisasi 200 → lock 200, pengulangan ditolak. Kedua area tetap PARTIAL.

**Langkah berikutnya** setelah konfirmasi inbox dari Owner, baca state akun dan audit OTP tanpa mengeluarkan kode. Lanjutkan alur Consent dengan Agen yang memiliki scope atas konsumen. Dasar SMTP testing tetap menggunakan pembatas penerima. Verdict `IN PROGRESS`.

### Produk terlaris dan penerimaan item (23 November 2026)

Baseline `b43ba85` pada `main`. Kode `2220586` diuji dengan API Go dan SPA baru di stack loopback 8103, dipastikan memakai `APP_ENV=testing` dan `primeclassy_testing`. File SMTP lokal tetap untracked.

| Status | Sebelum | Sesudah |
|---|---:|---:|
| FULL PASS | 12 | 14 |
| PARTIAL | 32 | 30 |
| FAIL | 0 | 0 |
| BLOCKED | 1 | 1 |
| NOT RUN | 0 | 0 |
| TOTAL | 45 | 45 |

- Catalog bestsellers PASS. Sebelumnya blok CMS kosong walau ranking API terisi. Setelah perbaikan, endpoint berbagi scope Agen dan ranking. Chromium referral cabang pertama tampil [1,3] untuk 7 hari, sepanjang waktu [3,1] sebelum retur. Scope kosong/cabang tanpa receipt tersembunyi, pilihan cabang Admin tidak melebar, dan input invalid 422. Alokasi retur dua unit setelah inspeksi menghasilkan satu alokasi dan satu audit event setelah replay, ranking sepanjang waktu berubah ke [1,3].
- Order item receipts PASS. UI menunjukkan 1 diterima/2 tersisa lalu 3 diterima/0 tersisa. Replay stabil dalam ID dan tanggal. Konflik kunci 409, invalid atau overreceipt 422, dua request paralel untuk satu unit menghasilkan satu sukses. Admin baca/tulis cabang sendiri sukses, cabang lain 403, anonim 401. Tidak ada mutasi stok.
- Delapan tes Go terarah pada DB testing, tiga tes frontend, go vet, type-check, build Go/SPA/PWA, dan lint terarah lulus. Pagination test diperbaiki karena jumlah fixture aktual delapan, bukan tiga. DB setelah cleanup kembali 6 order, 14 komisi, nol receipt/alokasi, dan satu blok CMS awal pada sort 1.

**Langkah berikutnya** lanjutkan area PARTIAL, termasuk katalog import/export dan pengujian cabang Google Sheets. Consent tetap BLOCKED untuk inbox. Verdict `IN PROGRESS`.

### Import/export katalog (23 November 2026)

Baseline `9da3726` pada `main`. Commit kode `0c08bb6`, image `primeclassy-imp011-catalog-roundtrip:20261123` dan SPA terbaru aktif pada stack testing 8103 dengan `primeclassy_testing`. Matriks tetap 14 FULL PASS, 30 PARTIAL, 1 BLOCKED dari 45.

- Chromium mengunduh CSV/XLSX, menguji preview dan apply CSV, kasus duplikat, RBAC, dan scope stok. Staging Transit semula gagal dan meninggalkan produk. Patch menggunakan snapshot opname resmi serta transaksi tunggal. Regresi MariaDB rollback/replay lulus, dan browser menghasilkan satu draft opname dengan snapshot 0, target 2, replay stabil, dan konflik payload yang ditolak.
- XLSX ekspor semula ditolak parser karena pola worksheet. Unit roundtrip Excelize dan penolakan formula lulus. Pratinjau Chromium kini 200 dengan 9 baris terbaca, 3 valid dan 6 invalid. FK/registry SKU fixture dan berat tidak valid menyebabkan penolakan baris lama. Tidak ada koreksi pada SKU lama.
- Cleanup tepat dua fixture produk dan satu draft opname. Baseline dipulihkan: 8 produk, 1 SKU registry, 2 opname, 2 item opname, 8 baris stok/44 unit, 20 stock movements dan nol SKU audit. `go vet`, tes Go terarah, Docker build, Chromium, dan `git diff --check` lulus.
- Katalog tetap PARTIAL sampai input workbook lama direkonsiliasi dan putar balik penuh diuji. Consent tetap BLOCKED untuk inbox.

**Langkah berikutnya** telusuri asal record SKU hilang dan berat tak valid di fixture sebelum mengubah data, lalu lanjutkan area PARTIAL yang independen. Verdict `IN PROGRESS`.

### Penutupan verifikasi Katalog (23 November 2026)

Baseline `2e35dfc`, branch `main`. Kode `eeaca72` mempertahankan berat NULL sebagai sel kosong pada CSV/XLSX. Tes Go roundtrip dan integrasi staging/rollback/replay serta ekspor berat kosong lulus di DB testing. Vet dan build API lulus. Build SPA terbaru dan image `primeclassy-imp011-catalog-weights:20261123` terverifikasi pada stack loopback 8103.

- Ekspor XLSX terbaru dan pratinjau Chromium lulus parser. Empat baris berat NULL tidak lagi mendapat `weight_invalid`. Enam baris fixture masih ditolak ketika registry lama tidak lengkap. Delapan mapping SKU sintetis ditambahkan sementara dari identitas produk/varian yang diketahui, lalu file yang sama menghasilkan 9 valid/9 update/0 invalid tanpa error browser. Mapping dikembalikan ke baseline satu baris. Jumlah produk/stok/movement tetap 8, 44 unit pada 8 baris, dan 20 movement.
- Digabung dengan bukti create/replay impor CSV, staging, scope, penolakan, dan rollback, tiga rute Katalog naik ke PASS. Area Catalog management dan Catalog products tetap memiliki cakupan terpisah.

**Matriks** 15 FULL PASS, 29 PARTIAL, 1 BLOCKED dari 45, dengan 0 FAIL dan 0 NOT RUN. Verdict `IN PROGRESS`. Lanjutkan area tersisa pada stack testing. Consent masih memerlukan bukti inbox.


### Regions dan buku alamat Konsumen (23 November 2026)

- Pada stack Chromium 8103 / `primeclassy_testing`, dropdown address book memilih keempat tingkat wilayah; endpoint `provinces`, `regencies`, `districts`, `villages` positif 200 dan ID hirarkis cocok. Parent kosong/tidak dikenal 422.
- UI Konsumen membuat alamat dengan geolocation browser sintetis, mengeditnya sambil memindahkan default, mengembalikan default lama, dan menghapus fixture. Invalid address 422. Admin GET 403; Konsumen lain melihat 0 row dan PATCH/DELETE foreign ID 404; anonim GET address 401, region province 200. Tidak ada page error.
- Satu alamat baseline Konsumen (id 1) dan `is_default=1` dipulihkan; tidak ada fixture `IMP011 QA`. Database hanya dibaca untuk verifikasi. Source tidak berubah, maka tidak ada regression suite sumber. GPS perangkat, peta/Places, dan reverse-geocode live tetap di luar bukti area ini dan Checkout masih PARTIAL.
- Status terbaru: 17 FULL PASS, 27 PARTIAL, 1 BLOCKED, 0 FAIL, 0 NOT RUN. Working tree sebelum perubahan dokumen: hanya `backend/smtp.text` untracked; jangan stage file tersebut.

**LANGKAH BERIKUTNYA:** lanjutkan area PARTIAL berikutnya pada stack test terisolasi, lakukan browser/API/DB verifikasi serta remediasi bila ditemukan defect. Pertahankan Consent sebagai BLOCKED sampai inbox OTP diverifikasi; jangan menyatakan IMP-011 selesai.

### Verifikasi lanjutan Dashboard dan Invoice (23 November 2026)

- Dashboard stack 8103: login valid Super Admin/Agen/Admin/Korsal/Sales; summary 200 semua; KPI 403 sesuai policy Super Admin/Admin dan 200 Agen/Korsal/Sales; anon 401. Summary Agen 4 order/Rp104.320/1 konsumen/1 Korsal/2 Sales/Sub/2 Kurir cocok dengan SQL read-only testing. Login Sub dan 4 akun berkas-kredensial lain 401; tidak mencoba password tambahan. Dashboard tetap PARTIAL.
- Invoice: order 9 invoice PDF diunduh dua kali sebagai variasi config di `primeclassy_testing`; marker global dibuat lalu dihapus guarded. Poppler mengekstrak flag konten saja, dua render visual satu halaman diperiksa. Konfigurasi lengkap menampilkan Produk dan total; konfigurasi compact menghilangkan tabel item dan ringkasan pembayaran; recipient disembunyikan. Nilai finansial sesuai order: total/paid/balance Rp53.500/Rp53.500/Rp0. Snapshot tetap satu; config kembali kosong. Tidak ada transaksi/refund. Invoice tetap PARTIAL karena belum ada fixture multi-payment/refund dan logo belum diuji.
- PDF dan PNG sementara berada di `/private/tmp/imp011-pdfs` di luar Git. Tidak ada perubahan source. Matrix tetap 17 PASS / 27 PARTIAL / 1 BLOCKED.

**LANGKAH BERIKUTNYA:** lanjutkan area PARTIAL dengan fixture isolasi dan bukti browser/API/DB. Untuk Dashboard, dapatkan session akun aktif yang kredensialnya valid tanpa menebak/menembus rate-limit; untuk Invoice, siapkan order test resmi multi-payment/refund sebelum menilai grouping. Jaga Consent sebagai BLOCKED sampai inbox OTP diverifikasi.


### Catalog management list/detail (23 November 2026)

- Browser SPA 8103 menampilkan halaman Produk & Kategori untuk Agen/Admin; 8 product rows plus header; kedua role `GET /manage/products` dan `/manage/products/1` 200. Filter status invalid 422. Sales 403, anonymous 401. Tidak ada page error. DB count tetap 8 produk/3 variasi. Read-only, source tidak berubah. Dua rute area Catalog management memenuhi bukti; perubahan status PARTIAL → PASS.
- Matriks terbaru 18 FULL PASS, 26 PARTIAL, 1 BLOCKED, 0 FAIL, 0 NOT RUN. Dashboard dan Invoices tetap PARTIAL; ringkasan bukti tambahan ada di audit terbaru.

**LANGKAH BERIKUTNYA:** lanjutkan area PARTIAL berikutnya dengan workflow browser dan DB terisolasi. Jangan ulangi PASS tanpa regresi terarah; jangan klaim IMP-011 selesai sebelum semua area aktif memenuhi acceptance.


### Promosi dan checkout quote (23 November 2026)

- Admin UI membuat/mengubah/menghapus diskon dan voucher; seluruh 8 route CRUD memberi status yang diharapkan. Voucher value 0 422. Agen Super Admin branch read diuji, Sales 403, anonim 401.
- Quote browser/API: diskon produk 10% menghasilkan total Rp49.000 aktif dibanding Rp53.500 nonaktif (delta harga produk Rp4.500); voucher fixed Rp5.000 menghasilkan quote 200; kode invalid/nonaktif 422. Preview tidak mengonsumsi `used_count`.
- Cleanup marker QA nol; order tetap 6, komisi 14. Tanpa order valid akibat stok testing, redemption/order consumption belum dibuktikan; Promotions tetap PARTIAL. Matrix 18 PASS / 26 PARTIAL / 1 BLOCKED.

**LANGKAH BERIKUTNYA:** lanjutkan area PARTIAL yang dapat diselesaikan di database testing. Untuk Promotions, siapkan stok lewat alur Gudang resmi dan uji pemakaian voucher pada order testing sebelum status PASS. Jangan gunakan direct stock edits atau pembayaran nyata.


### User management dan Dashboard Gudang (23 November 2026)

- Agen menggunakan UI Pengguna untuk membuat akun Gudang QA di cabangnya, membaca detail 200, memperbarui nama/status inactive→active dan menghapus akun lewat soft-delete UI; detail setelah delete 404. Payload create invalid 422, Sales create 403 (roster GET 200), anonymous GET 401. Gudang session uji menunjukkan `/auth/me` 200, `/dashboard/kpis` 200 dengan `available_stock`, `/dashboard/summary` 403, dan kartu UI tampil tanpa page error.
- Akun QA tidak mengirim email; DB testing setelah cleanup: deleted marker saja, tidak ada akun aktif/courier row, dua audit events; order 6/komisi 14. Tidak ada perubahan stok/order/komisi. Role conversion, referral reassignment, foreign-agent IDOR dan rekonsiliasi KPI Gudang belum selesai. User management dan Dashboard tetap PARTIAL.
- Matriks 18 PASS, 26 PARTIAL, 1 BLOCKED, 0 FAIL/NOT RUN. Synthetic password hanya di skrip private sementara, tidak masuk repo/output.

**LANGKAH BERIKUTNYA:** lanjutkan area PARTIAL lainnya. Jangan membuat klaim PASS untuk Dashboard/User management sebelum role matrix, seluruh endpoint terkait dan integrity/error cases terverifikasi. Consent tetap BLOCKED untuk inbox OTP.

### Dashboard Keuangan (23 November 2026)

- Akun Keuangan testing dibuat terbatas branch 10, diverifikasi lewat browser `/dashboard/finance` (lima kartu, nol error), kemudian di-soft-delete. Finance summary 200, finance orders 200 dengan 4 baris. Nilai API cocok dengan SQL read-only: 4 order; transaksi paid 104320; received 111480; outstanding 98500; DP outstanding 45000; refunds 45000 (adjustment 0 + return 45000). Dashboard summary/KPI Keuangan 403 sesuai role; Sales finance endpoints 403.
- Order/komisi tetap 6/14; satu tombstone QA nonaktif. Tidak ada order/refund/ledger baru. Dashboard dan User management tetap PARTIAL; matrix 18 PASS / 26 PARTIAL / 1 BLOCKED.

**LANGKAH BERIKUTNYA:** lanjutkan area PARTIAL; role Courier/Coordinator/Sub dan rekonsiliasi Gudang masih perlu session test yang sah untuk Dashboard.


### Ajuan stok Gudang positif dan checkout order (23 November 2026)

- Stack browser `/private/tmp/imp011-pw` dijalankan di image Chromium lokal `mcr.microsoft.com/playwright:v1.64.1-noble` pada network test. API stack `imp011-api-bestseller` terverifikasi `APP_ENV=testing` dan `DB_DATABASE=primeclassy_testing`; koneksi DB primary hanya dipakai SELECT.
- Browser flow Gudang membuat ajuan Transit +1 dan +10 (201); Admin UI menyetujui keduanya (200), replay approval 200. Read-only API/DB: requests #7/#8 approved, dua movement terhubung total +11, stok Transit 11, reserved 5, available 6, tanpa commitment deficit. Gudang test accounts dihapus secara resmi; Admin DELETE 403, owning Agent soft-delete 200.
- Checkout Chromium Konsumen menjalankan produk → cart → alamat tersimpan → pickup → payment method transfer bank → quote 200 → order 201. Total Rp47.500: Rp45.000 subtotal, Rp0 pickup, Rp2.500 admin. Order #13 `diterima/unpaid`; tidak ada pembayaran nyata atau bukti transfer. Order #12 merupakan submit duplikat dari percobaan checkout terpisah dan dibatalkan lewat UI Konsumen, POST 200. Tak ada live provider shipping dipanggil. `email_messages=0`; testing consumer email belum verified, dan tidak ada outbound email.
- End-state DB testing: request #7/#8 tetap approved; total two linked movement rows +11; order #12 dibatalkan, order #13 diterima/unpaid, satu line item order #13; 8 orders / 18 commissions. Primary local read-only; production tidak disentuh. Checkout, Orders, Inventory/Warehouse, Promotions masih PARTIAL. Matriks 18 PASS / 26 PARTIAL / 1 BLOCKED.
- File bukti script sementara di `/private/tmp/imp011-pw`; tidak masuk repo. Tidak ada source change, jadi tidak menjalankan suite source. `git diff --check` wajib setelah edit dokumen.

**LANGKAH BERIKUTNYA:** cek `git diff --check`, audit perubahan dokumen dan SQL read-only akhir (terutama reservations/movements), commit audit/checkpoint saja, lalu lanjut ke area PARTIAL. Prioritaskan redemption voucher pada order, payment simulasi yang tidak menyentuh provider nyata, dan workflow fulfillment. Jangan menutup IMP-011; Consent masih BLOCKED pada verifikasi inbox.


### Redemption voucher pada checkout order (23 November 2026)

- Chromium Admin membuat voucher test `IMP011ORDER1`, produk 1, fixed Rp5.000, `max_uses=1`. Browser Konsumen menjalankan produk → cart → alamat → pickup → transfer bank → quote 200 (subtotal Rp45.000, diskon Rp5.000, admin Rp2.500, total Rp42.500) → order 201. Order #14 `diterima/unpaid`; tidak ada pembayaran nyata atau provider shipping.
- Read-only DB: voucher #6 active, used_count 1/max 1/target 1; order #14 voucher id 6, discount 5000, total 42500, satu item dan satu reserve movement. Quote replay setelah habis 422 (`voucher_code`). Voucher dibiarkan aktif tapi exhausted karena order historis merujuk row; tidak dihapus. `email_messages=0`; tidak ada outbound email.
- End-state testing: 9 orders / 20 commissions, stok Agent10/product1 Transit 11, reserved 7, available 4, no commitment deficit. Primary lokal tetap SELECT-only dan production tidak disentuh. Promotions masih PARTIAL; seluruh area terkait belum lulus menyeluruh.
- `git diff --check` setelah report/checkpoint edit; tidak ada source change sehingga tidak menjalankan suite source.

**LANGKAH BERIKUTNYA:** review diff, commit audit/checkpoint tanpa `backend/smtp.text`, lalu lanjutkan partials dengan real browser/API evidence. Uji payment proof verification di test-only dengan artefak eksplisit sintetis dan tanpa gateway; lanjut fulfillment tanpa carrier booking. Provider decryption/OTP inbox tetap blocker Owner bila key/inbox tidak tersedia.


### Bukti pembayaran simulasi (23 November 2026)

- File PNG dibuat oleh test browser dan ditandai terang “SIMULASI TESTING — BUKAN BUKTI TRANSAKSI NYATA”; hanya `/private/tmp/imp011-pw`, tidak masuk repo. Konsumen upload order #14 200; Admin verify denied 403; Finance testing branch 10 approve 200; replay approve 422. Order #14 payment `paid`, verification `verified`, nominal 42.500 dalam `primeclassy_testing` saja.
- Pada order #13, Konsumen upload image simulasi 200; Finance reject dengan alasan tidak ada dana nyata 200; replay reject 422. Order tetap diterima secara operasional, payment projection `failed`, verification rejected, verified amount 0. Finance test users telah soft-deleted dan detail 404.
- SQL read-only: dua verification rows (#14 verified Rp42.500; #13 rejected dengan verified Rp0); email payment events tiga baris semua `skipped`, `sent_at` kosong, mail jobs 0. Tidak ada dana/payment gateway atau outbound email. `Payments — proofs` tetap PARTIAL (invalid MIME/size dan cross-owner belum lengkap). Matrix 18 PASS/26 PARTIAL/1 BLOCKED.

**LANGKAH BERIKUTNYA:** lanjutkan workflow operasional order14 yang sudah terbayar secara simulasi melalui status proses dan Gudang/fulfillment; pastikan efek movement/stock request terekonsiliasi. Recheck email/notification skipped. Pertahankan catatan tegas bahwa paid hanya status sintetis test DB.
