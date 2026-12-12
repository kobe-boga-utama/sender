// Contoh awal untuk template baru (belum tersimpan sampai pengguna menekan Simpan).
export const STARTERS = [
  {
    key: 'pesanan',
    title: 'Konfirmasi pesanan',
    blurb: 'Notifikasi pesanan dikirim lengkap dengan nomor resi.',
    tpl: {
      name: 'pesanan-dikirim',
      description: 'Notifikasi pesanan dikirim',
      subject: 'Pesanan {{order}} sedang dalam perjalanan',
      format: 'html',
      body: '<p>Halo <b>{{nama}}</b>,</p>\n<p>Pesanan <b>{{order}}</b> sudah kami kirim melalui {{kurir}}.</p>\n<ul>\n  <li>No. resi: {{resi}}</li>\n  <li>Estimasi tiba: {{estimasi}}</li>\n</ul>\n<p><a href="{{link}}">Lacak pesanan</a></p>\n<p>Terima kasih telah berbelanja.</p>',
      wa_body: '',
    },
  },
  {
    key: 'tagihan',
    title: 'Pengingat tagihan',
    blurb: 'Pengingat jatuh tempo dengan nominal dan tanggal.',
    tpl: {
      name: 'pengingat-tagihan',
      description: 'Pengingat tagihan jatuh tempo',
      subject: 'Tagihan {{bulan}} jatuh tempo {{tanggal}}',
      format: 'text',
      body: 'Halo {{nama}},\n\nTagihan bulan {{bulan}} sebesar {{total}} akan jatuh tempo pada {{tanggal}}.\nMohon lakukan pembayaran sebelum tanggal tersebut.\n\nAbaikan pesan ini bila sudah membayar.',
      wa_body:
        'Halo *{{nama}}* 👋\n\nTagihan bulan {{bulan}} sebesar *{{total}}* jatuh tempo pada _{{tanggal}}_.\n\nAbaikan pesan ini bila sudah membayar. Terima kasih 🙏',
    },
  },
  {
    key: 'pengumuman',
    title: 'Pengumuman',
    blurb: 'Info umum seperti jadwal maintenance atau libur.',
    tpl: {
      name: 'pengumuman',
      description: 'Pengumuman umum',
      subject: '{{judul}}',
      format: 'text',
      body: 'Halo {{nama}},\n\n{{isi}}\n\nSalam,\nTim Layanan',
      wa_body: '',
    },
  },
]
