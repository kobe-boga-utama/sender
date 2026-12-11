-- 0012_wa_groups: kirim ke grup WhatsApp dengan mention, dan cache daftar grup per sesi WAHA.

-- JID yang di-mention di pesan WA (JSON array, mis. ["628123@c.us"]); kosong = tanpa mention.
ALTER TABLE deliveries ADD COLUMN mentions TEXT NOT NULL DEFAULT '';

-- Cache grup per sesi, diisi worker tiap WA_GROUP_SYNC_MIN menit atau sync manual dari UI/API,
-- supaya klien yang membaca daftar grup tidak memanggil WAHA setiap kali.
CREATE TABLE wa_groups (
  session      TEXT NOT NULL,
  id           TEXT NOT NULL,             -- 120363…@g.us
  name         TEXT NOT NULL DEFAULT '',
  description  TEXT NOT NULL DEFAULT '',
  size         INTEGER NOT NULL DEFAULT 0, -- jumlah anggota
  participants TEXT NOT NULL DEFAULT '[]', -- JSON [{id, phone, admin}]
  synced_at    TEXT NOT NULL,
  PRIMARY KEY (session, id)
);

-- Status sync terakhir per sesi (berhasil maupun gagal).
CREATE TABLE wa_group_syncs (
  session      TEXT PRIMARY KEY,
  synced_at    TEXT,                       -- sync terakhir yang berhasil
  attempted_at TEXT NOT NULL,              -- percobaan terakhir
  error        TEXT NOT NULL DEFAULT '',   -- error percobaan terakhir; kosong = berhasil
  count        INTEGER NOT NULL DEFAULT 0
);
