# Position

Position adalah pekerjaan di organisasi Anda dengan **level** 0 sampai 1000. Makin tinggi level, makin senior. Tabel yang sama
melayani perusahaan (Direktur, Manajer, Supervisor, Staf) dan instansi (Kapolres, Wakapolres, Kapolsek, Anggota).

## Kenapa

Tanpa position, level tiap pengguna adalah angka yang diketik orang. Ada yang mengetik 88, ada yang 3, dan tidak ada yang tahu
artinya. Dengan position, tangga ditulis sekali, lengkap dengan nama, dan pengguna cukup memilih pekerjaannya.

## Cara level dipakai

- Level menentukan siapa melihat siapa. Di grup dengan `group`, pengguna melihat pengguna di grup yang sama dengan level lebih
  rendah atau sama dengan miliknya. Di grup dengan `unit`, pengguna melihat orang di satuannya sendiri dengan level lebih rendah
  atau sama, dan semua pengguna di satuan di bawahnya.
- Level yang sama setara: saling melihat dan tidak ada yang di atas.
- Level hanya dibandingkan di dalam satu grup atau satuan dan satu tenant. Level di tenant lain tidak berarti apa-apa di sini.
- Tidak ada yang bisa memberi level di atas levelnya sendiri.
- Administrator (grup yang melihat seluruh tenant) tidak dibatasi level.

## Tiga angka bernama level

| Di mana | Nama | Gunanya |
|---|---|---|
| Position | `level` | Level sebuah jabatan (Kapolsek 50, Wakil Kapolsek 40). **Saat pengguna diberi position, ia mendapat level ini.** |
| Grup | `default_rank` | Level awal anggota baru bila tidak memilih position, sekaligus posisi grup di tangga: atasan hanya mengelola grup yang `default_rank`-nya **di bawah** levelnya sendiri. |
| Pengguna | `group_rank` | Level orang ini sekarang. Disalin saat pengguna dibuat atau berganti position; boleh diisi manual sebagai pengecualian. Semua keputusan (siapa melihat siapa, siapa mengubah siapa) memakai angka ini. |

Jaga agar searah: grup wakil, position "Wakil Kapolsek", dan orangnya harus punya level yang sama, di bawah level
atasannya. Pengguna baru yang levelnya (dari position, grup, atau ketikan) tidak di bawah level orang yang
menambahkannya **ditolak**, tidak diturunkan diam-diam: wakil dengan level atasannya adalah rekan setara, dan rekan
setara hanya bisa dilihat, tidak bisa dikelola.

## Memilih level

Beri jarak. Pakai kelipatan 10 (Staf 10, Supervisor 30, Manajer 50, Direktur 100), supaya position baru bisa disisipkan di antara
dua position tanpa mengubah siapa pun. Level hanya memberi urutan, bukan menghitung orang. Satu manajer dengan 100 staf dan satu
manajer dengan 3 staf sama-sama level 50.

Level tidak memisahkan tim. Dua manajer berlevel sama di grup yang sama saling melihat staf masing-masing. Untuk memisahkan tim,
pakai satuan (satu satuan per tim) dengan grup yang menampilkan satuan.

## API

`/api/v1/positions` mengikuti daftar lain (filter `level`, mengandung `name`, urut `level`, `name`, `created_at`):

| Method | Body | Catatan |
|---|---|---|
| `POST` | `{"name":"Manajer","level":50,"description":""}` | nama unik di tenant, huruf besar/kecil tidak dibedakan |
| `PATCH /:id` | salah satu dari `name`, `level`, `description` | level baru ditulis ke semua pengguna yang memegang position |
| `DELETE /:id` | | 409 selama masih ada pengguna yang memegangnya |

Pengguna diberi position lewat `position_id` saat dibuat atau diubah. Tanpa `group_rank`, levelnya adalah level position;
`group_rank` yang dikirim menang (pengecualian untuk satu orang). Mengirim position yang sudah dimiliki pengguna tidak mengubah
apa-apa, sehingga level yang diatur manual tetap.

Beri `GET /positions` ke semua yang menambah pengguna (formulir menampilkan daftar position); beri izin tulis hanya ke administrator.

`tenantctl demo seed` membuat position untuk tenant demo.

## Pemegang per satuan

`max_per_unit` (bawaan `0`, tanpa batas) adalah jumlah terbanyak pengguna dalam satu satuan yang boleh memegang position: `1` untuk kepala satuan (Kapolri, Kapolda, Kapolres, Kapolsek), `2` untuk "wakil paling banyak dua" (Wakapolres), `0` untuk anggota. Dicek saat pengguna ditambah, saat position berubah (juga lewat Naik jabatan atau Turun jabatan) dan saat pengguna dimutasi ke satuan lain (409, kode `position_taken`). Pemegang yang sudah ada tidak dihapus saat batas diisi.
