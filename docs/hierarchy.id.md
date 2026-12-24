# Hierarki: siapa melihat dan mengelola apa

Satu aturan berlaku untuk pengguna, group, satuan, dan position: **dari atas Anda melihat dan mengelola semua yang
ada di bawah; dari bawah Anda tidak melihat dan tidak mengelola yang ada di atas.** Rekan sejajar (level sama di
satuan dan group yang sama) saling melihat, tetapi tidak bisa mengubah satu sama lain.

"Atas" ditentukan oleh dua hal: **level** (0-1000, lihat [positions](positions.id.md)) di dalam group dan satuan,
dan **kode satuan** (satuan yang kodenya diawali kode Anda ada di bawah Anda). Pengguna yang melihat seluruh tenant
(group dengan visibilitas `tenant`, misalnya administrator) tidak dibatasi.

## Pengguna

| Aksi | Pengguna yang melihat group sendiri | Pengguna yang melihat satuan (komandan) |
|---|---|---|
| Melihat | group, sampai level sendiri | satuan sendiri sampai level sendiri, dan semua satuan di bawahnya |
| Ubah, nonaktifkan, hapus, atur kata sandi, baca riwayat | pengguna group dengan level **lebih rendah** | pengguna group sendiri di satuan **di bawah**, dan di satuan sendiri dengan level **lebih rendah** |
| Diri sendiri | selalu | selalu |

Setiap pengguna di daftar dan di baca satu data membawa `can_manage` (`true` atau `false`): tampilan memakainya untuk
menyembunyikan tombol. Server tetap menolak (`403`, kode `forbidden`).

## Group, satuan, position

Pengguna terbatas (bukan tenant-wide) hanya melihat cabangnya:

- **Group**: group sendiri (utama dan tambahan). Pengguna terbatas tidak bisa membuat, mengubah, menghapus group,
  atau membuka izinnya (`403`); itu tugas administrator.
- **Satuan**: jalur dari puncak sampai satuan sendiri (untuk Polsek Cibiru: Mabes, Polda, Polres, Polsek), satuan
  sendiri, dan satuan di bawahnya. Satuan di samping (Polsek lain) tidak muncul dan dijawab `404`. Satuan dibuat,
  diubah, dan dihapus hanya **di bawah** satuan sendiri (selain itu `403`).
- **Position**: sampai level sendiri. Position dibuat, diubah, dan dihapus hanya **di bawah** level sendiri, dan
  tidak pernah dinaikkan ke level sendiri atau lebih tinggi.

Group, satuan, dan position juga membawa `can_manage` untuk tujuan yang sama.

## Apa yang ditampilkan layar: `GET /api/v1/auth/permissions`

Mengembalikan `{"permissions": ["GET /api/v1/users", "POST /api/v1/units", ...]}`: endpoint yang boleh dipanggil
pengguna yang login (gabungan izin semua group-nya). Layar menyembunyikan tombol (tambah, import, ubah, hapus) bila
endpoint-nya tidak ada. Ini hanya kemudahan: setiap permintaan tetap diperiksa lagi di server.

## Import dari Excel

Pengguna, group, satuan, dan position punya template dan endpoint import. File diperiksa lebih dulu; satu baris
yang salah menolak seluruh file (`dry_run=true` hanya memeriksa).

| Data | Template | Import | Kolom |
|---|---|---|---|
| Pengguna | `GET /users/import/template` | `POST /users/import` | `username, email, name, password`; opsional `group, is_active` |
| Group | `GET /groups/import/template` | `POST /groups/import` | `name`; opsional `description, user_visibility, default_rank` |
| Satuan | `GET /units/import/template` | `POST /units/import` | `code, name` |
| Position | `GET /positions/import/template` | `POST /positions/import` | `name, level`; opsional `description` |

Komandan mengimpor pengguna ke group sendiri dan group di bawahnya, dari satuan sendiri ke bawah, satuan di bawah
satuan sendiri, position di bawah level sendiri, dan group di bawah level sendiri. Berikan izin endpoint per group
seperti biasa (`endpoint sync`, lalu layar izin).

## Group di bawah komandan

Sebuah group berada **di bawah** komandan bila level bawaannya di atas 0 dan di bawah level komandan itu. Group tanpa
level (group administrator) tidak pernah berada di bawah siapa pun. Seorang komandan:

- melihat group sendiri dan group di bawahnya, tidak ada yang lain;
- menambah, mengubah, menghapus, dan mengimpor group di bawahnya, tetapi tidak group yang selevel atau di atasnya,
  dan tidak group yang melihat seluruh tenant (group yang ditambahkan melihat satuan sendiri ke bawah secara bawaan);
- mengelola pengguna di group sendiri dan group di bawahnya, di satuan di bawah satuan sendiri (serta pengguna di
  satuan sendiri dengan level lebih rendah), dan boleh menambah pengguna ke group itu;
- tidak pernah menentukan izin: izin sebuah group tetap di tangan pengguna yang melihat seluruh tenant.

Seorang anggota (selevel dengan anggota lain, atau group yang hanya menampilkan anggotanya sendiri) melihat group
sendiri dan tidak mengubah satu pun.

Kepala satuan terendah (group demo `kapolsek`) bisa mengelola anggota di bawahnya, tetapi tidak punya izin menambah
pengguna, impor, atau mengubah struktur: layar menyembunyikan tombol-tombol itu.

## Demo

`demo seed` membuat organisasi `demo-mabes` dengan group `komando` (komandan), `kapolsek` (kepala satuan terendah: mengelola anggota, tidak menambah apa pun), dan `anggota` (hanya baca), serta dua
rekan sejajar `anggotacibiru` (A) dan `anggotacibiru2` (B) di Polsek Cibiru, ditambah Polsek Buahbatu di sampingnya.
Login sebagai A: B terlihat tetapi tidak bisa diubah; Buahbatu tidak muncul di satuan; group dan position hanya
menampilkan yang menjadi bagian A.
