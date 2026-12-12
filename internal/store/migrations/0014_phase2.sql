-- 0014_phase2: callback_url, audit log, bounce email, dan kontak/tag.

-- ─── callback_url ───────────────────────────────────────────────────────────
-- URL milik klien yang menerima POST status delivery/broadcast (opsional per broadcast).
ALTER TABLE messages ADD COLUMN callback_url TEXT;

-- Outbox callback: satu baris = satu event yang harus dikirim ke callback_url.
-- status: pending → done | failed (setelah CALLBACK_MAX_ATTEMPTS percobaan)
CREATE TABLE callbacks (
  id               TEXT PRIMARY KEY,
  message_id       TEXT NOT NULL,
  delivery_id      TEXT,                            -- NULL untuk event level broadcast
  url              TEXT NOT NULL,
  event            TEXT NOT NULL,                   -- delivery.sent, delivery.read, message.completed, …
  payload          TEXT NOT NULL,                   -- JSON yang dikirim apa adanya
  status           TEXT NOT NULL DEFAULT 'pending',
  attempt_count    INTEGER NOT NULL DEFAULT 0,
  next_attempt_at  TEXT NOT NULL,                   -- juga dipakai sebagai lease saat dikirim
  last_error       TEXT,
  response_code    INTEGER,
  created_at       TEXT NOT NULL,
  done_at          TEXT
);
CREATE INDEX idx_callbacks_queue   ON callbacks (status, next_attempt_at);
CREATE INDEX idx_callbacks_message ON callbacks (message_id);

-- ─── audit log ──────────────────────────────────────────────────────────────
-- Jejak aksi operator UI, pemanggil API, publik (unsubscribe), dan sistem (bounce).
CREATE TABLE audit_log (
  id          TEXT PRIMARY KEY,
  actor       TEXT NOT NULL,                        -- user UI / nama API key / 'system' / 'public'
  source      TEXT NOT NULL,                        -- ui | api | system | public
  action      TEXT NOT NULL,                        -- mis. message.create, apikey.revoke, login.failed
  target      TEXT NOT NULL DEFAULT '',             -- id/nama objek
  detail      TEXT NOT NULL DEFAULT '',             -- JSON ringkas
  ip          TEXT NOT NULL DEFAULT '',
  created_at  TEXT NOT NULL
);
CREATE INDEX idx_audit_created ON audit_log (created_at);
CREATE INDEX idx_audit_action  ON audit_log (action, created_at);

-- ─── bounce email ───────────────────────────────────────────────────────────
-- bounce: '' | 'hard' (alamat tidak ada → otomatis opt-out) | 'soft' (sementara, dicatat saja)
ALTER TABLE deliveries ADD COLUMN bounce TEXT NOT NULL DEFAULT '';
ALTER TABLE deliveries ADD COLUMN bounced_at TEXT;
-- alasan opt-out: unsubscribe (link) | stop (balasan WA) | bounce | manual
ALTER TABLE optouts ADD COLUMN reason TEXT NOT NULL DEFAULT 'unsubscribe';
CREATE INDEX idx_deliveries_address ON deliveries (channel, address);

-- ─── kontak & tag ───────────────────────────────────────────────────────────
CREATE TABLE contacts (
  id          TEXT PRIMARY KEY,
  name        TEXT NOT NULL DEFAULT '',
  phone       TEXT NOT NULL DEFAULT '',             -- E.164 tanpa '+', '' = tidak ada
  email       TEXT NOT NULL DEFAULT '',             -- huruf kecil, '' = tidak ada
  vars        TEXT NOT NULL DEFAULT '{}',           -- JSON object: variabel template per kontak
  created_by  TEXT,
  created_at  TEXT NOT NULL,
  updated_at  TEXT NOT NULL
);
CREATE UNIQUE INDEX idx_contacts_phone ON contacts (phone) WHERE phone <> '';
CREATE UNIQUE INDEX idx_contacts_email ON contacts (email) WHERE email <> '';
CREATE INDEX idx_contacts_name ON contacts (name COLLATE NOCASE);

CREATE TABLE contact_tags (
  contact_id  TEXT NOT NULL REFERENCES contacts(id) ON DELETE CASCADE,
  tag         TEXT NOT NULL,
  PRIMARY KEY (contact_id, tag)
);
CREATE INDEX idx_contact_tags_tag ON contact_tags (tag);
