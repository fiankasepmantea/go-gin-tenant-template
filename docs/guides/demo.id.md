# Panduan Demo

Cara menunjukkan template ini ke client dalam sekitar sepuluh menit, dengan data yang langsung menjelaskan poinnya.
Satu perintah membuat datanya; sisa halaman ini berisi apa yang dijalankan dan apa yang dikatakan.

Pakai database development. Jangan jalankan seed di production.

## 1. Persiapan (sekali)

```bash
make docker-up
make env-init            # hanya pertama kali
make migrate-dev
make run                 # biarkan terminal ini terbuka
```

Di terminal lain:

```bash
read -rsp "Password demo (min 10 karakter): " PW; echo
printf '%s\n' "$PW" | go run ./cmd/cli demo seed --tenant demo --password-stdin
unset PW
```

Untuk mencoba kode sekali pakai dengan inbox dan nomor asli, tambahkan `--email anda@gmail.com --phone 0812xxxxxxxx` pada perintah itu:
setiap pengguna demo mendapat `anda+<username>@gmail.com` (plus addressing: satu inbox, alamat berbeda per pengguna, seperti yang
dibutuhkan login) dan nomor itu, pengguna yang sudah ada juga. Tanpa webhook WhatsApp, kode dicetak di log server.
Untuk mengembalikannya, jalankan `go run ./cmd/cli demo restore-contact --tenant demo`: setiap pengguna demo mendapat lagi `<username>@<tenant>.example.com` dan tanpa nomor WhatsApp.

Perintah ini menyinkronkan endpoint lebih dulu. Aman dijalankan ulang: yang sudah ada dipertahankan, dan
visibility pengguna dikembalikan sesuai rencana di bawah (izin hanya ditambah, tidak pernah dicabut).

## 2. Data yang dibuat seed

Semua pengguna memakai password yang Anda ketik.

| Tenant | Username | Grup | Melihat di daftar pengguna | Boleh memanggil |
|---|---|---|---|---|
| `demo` | `admin` | admin | semua pengguna `demo` | semuanya |
| `demo` | `supervisor` | supervisor | hanya grup supervisor | lihat, baca, tambah, ubah pengguna |
| `demo` | `kasir`, `kasir2` | kasir | hanya grup kasir | lihat dan baca pengguna |
| `demo` | `budi` (position Manajer, level 50) | finansial | seluruh grup finansial | lihat, baca, ubah pengguna |
| `demo` | `dedi`, `agus`, `deni` (position Staf, level 10) | finansial | satu sama lain, tidak `budi` | lihat, baca, ubah pengguna |
| `demo-b` | `outsider` | kasir | hanya `outsider` | lihat dan baca pengguna |

`demo-b` sengaja punya grup bernama sama (`kasir`): ini menunjukkan bahwa nama grup tidak pernah melintasi tenant.

## 3. Skrip demo

1. **Login sebagai `admin`** (tenant `demo`). Daftar menampilkan keempat pengguna beserta grupnya, misalnya
   `kasir · kasir`. Buka Groups: `admin` boleh semuanya, `kasir` dibatasi ke grupnya sendiri.
2. **Login sebagai `kasir`**. Daftar hanya berisi `kasir` dan `kasir2`. `admin` dan `supervisor` tidak muncul, dan
   meminta mereka lewat id menghasilkan 404. Tab Groups hilang karena grup ini tidak punya izin membaca grup.
3. **Login sebagai `outsider`** (tenant `demo-b`). Hanya `outsider` yang tampil. Kasir milik `demo` tidak terlihat
   walaupun nama grupnya sama: tenant diambil dari token, dan database menegakkannya lagi (RLS).
4. **Tunjukkan hierarkinya.** Login sebagai `budi` (atasan grup finansial): daftar menampilkan `budi`, `dedi`, `agus`, dan
   `deni`. Login sebagai `dedi`: hanya `dedi`, `agus`, dan `deni`. `budi` tidak ada di daftar, memintanya lewat id
   menghasilkan 404, dan `dedi` tidak bisa memberi level di atas levelnya sendiri. Level adalah angka per pengguna
   (0-1000), diatur di form pengguna atau dengan `tenantctl user set-rank --tenant demo --username dedi --rank 10`.
5. **Ubah aturan secara langsung.** Sebagai `admin`, buka grup `kasir` lalu ubah "Pengguna yang dapat dilihat grup
   ini" menjadi "Semua pengguna tenant". Login sebagai `kasir` lagi: sekarang semua pengguna `demo` tampil (tidak
   pernah `demo-b`). Kembalikan ke "Hanya pengguna di grup yang sama". Dari terminal:

```bash
go run ./cmd/cli group set-visibility --tenant demo --group kasir --visibility tenant
go run ./cmd/cli group set-visibility --tenant demo --group kasir --visibility group
```

6. **Tunjukkan API-nya** (Postman atau curl). Login adalah panggilan biasa dengan kode tenant di header:

```bash
curl -s -X POST http://localhost:8080/api/v1/auth/login -H 'Content-Type: application/json' \
  -H 'X-Tenant-Code: demo' -d '{"username":"kasir","password":"<password demo>"}'
curl -s http://localhost:8080/api/v1/users -H "Authorization: Bearer <access_token>"
```

   Setiap pengguna di jawaban punya `group_id` dan `group_name`.

## 4. Poin yang disampaikan

- Tenant terisolasi dua kali: di aplikasi (setiap query membawa tenant dari token) dan di PostgreSQL (RLS).
- Izin dimiliki grup dan ditolak kecuali diizinkan (`docs/rbac.md`).
- Apa yang dilihat grup di daftar pengguna adalah pengaturan terpisah (`user_visibility`), jadi kasir tidak melihat seluruh perusahaan.
- Semuanya juga tersedia lewat API dan CLI, dan console, aplikasi web, serta aplikasi mobile memakai API yang sama.

## 4b. Satu organisasi dengan pohon satuan

Tenant demo ketiga (`<kode>-mabes`, misalnya `demo-mabes`) adalah satu organisasi: Mabes (`1`), Polda Jabar (`123`), Polda Jateng (`124`), Polres Bandung (`12345`), Polrestabes Semarang (`12456`), Polsek Cibiru (`1234567`), Polsek Buahbatu (`1234568`) dan Polsek Banyumanik (`1245678`). Kode unit membentuk pohonnya. Masuk sebagai `mabes` untuk melihat semua orang, sebagai `poldajabar` untuk hanya melihat Jabar, Bandung dan Cibiru (bukan Mabes, bukan Jateng), dan sebagai `polsekcibiru` untuk hanya melihat Cibiru. User `orgadmin` (grup `admin`) mengelola unit dan menentukan izin setiap grup.

Grup membentuk tangga; level bawaan grup, level posisinya dan level penggunanya adalah angka yang sama, dan seorang kepala hanya mengelola grup di bawah levelnya sendiri:

| Grup (posisi) | Level | Pengguna | Yang bisa dilakukan |
|---|---|---|---|
| `komando` (Kapolri) | 100 | `mabes` | semua tombol Users, Groups, Units dan Positions di bawah levelnya (bukan izin grup) |
| `kapolda` (Kapolda) | 90 | `poldajabar`, `poldajateng` | sama, di dalam Poldanya |
| `wakapolda` (Wakapolda) | 80 | `wakapoldajabar`, `wakapoldajateng` | membaca cabangnya, mengubah orang di bawahnya; tombol tambah, hapus dan struktur tidak diberikan |
| `kapolres` (Kapolres) | 70 | `polresbandung`, `polrestabes` | seperti kepala Polda, di dalam Polresnya |
| `wakapolres` (Wakapolres) | 60 | `wakapolresbandung`, `wakapolrestabes` | seperti Wakapolda |
| `kapolsek` (Kapolsek) | 50 | `polsekcibiru`, `polsekbuahbatu`, `polsekbanyumanik` | menambah, mengubah, menonaktifkan, menghapus dan membaca riwayat anggota di bawahnya; tanpa impor, tanpa tombol struktur, dan tanpa Mutasi, Naik jabatan, Turun jabatan (hanya Mabes, Polda, dan Polres yang memindahkan orang dan mengubah level) |
| `wakapolsek` (Wakapolsek) | 40 | `wakapolsekcibiru`, `wakapolsekbuahbatu`, `wakapolsekbuahbatu2`, `wakapolsekbanyumanik` | seperti Wakapolda; dikelola oleh Kapolsek |
| `anggota` (Anggota) | 10 | `anggotacibiru`, `anggotacibiru2`, `anggotabuahbatu` | hanya membaca |

`anggotacibiru` dan `anggotacibiru2` setara di Polsek Cibiru: masing-masing melihat yang lain dan tidak ada yang bisa mengubah, menonaktifkan, menghapus atau membaca riwayat yang lain; mereka tidak melihat Kapolsek di unit yang sama, atau Polsek Buahbatu di sebelahnya, dan layar grup, unit dan posisi mereka hanya menampilkan cabangnya sendiri (lihat [hierarki](../hierarchy.id.md)). Seorang wakil ada di bawah kepala unit yang sama, sehingga kepala bisa mengelolanya; beri wakil tombol lebih banyak di Groups → Permissions sebagai administrator. Level yang tidak di bawah level orang yang menambah pengguna ditolak, tidak pernah diturunkan diam-diam (0 sampai 1000, makin tinggi makin senior; level sama adalah setara). Setelah mengubah demo, jalankan lagi `endpoint sync` dan `demo seed` untuk menambah izin baru.

## 5. Reset

Jalankan seed lagi untuk mengembalikan visibility pengguna ke rencana (izin yang Anda tambah tetap ada). Untuk menghapus seluruhnya:

```bash
go run ./cmd/cli tenant suspend --code demo
go run ./cmd/cli tenant delete --code demo --confirm demo
go run ./cmd/cli tenant suspend --code demo-b
go run ./cmd/cli tenant delete --code demo-b --confirm demo-b
```
