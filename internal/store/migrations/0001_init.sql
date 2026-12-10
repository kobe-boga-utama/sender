-- 0001_init: skema awal.
--
-- Alur data:
--   messages (1 broadcast) ──< deliveries (1 penerima × 1 kanal) ──< delivery_events
--
-- Tabel deliveries sekaligus menjadi antrean outbox: worker mengklaim baris
-- berstatus 'queued' yang next_attempt_at-nya sudah lewat.
-- Semua timestamp disimpan sebagai TEXT UTC ISO-8601 (2006-01-02T15:04:05.000Z).

-- ─── messages ───────────────────────────────────────────────────────────────
-- Satu permintaan broadcast.
-- status: scheduled | processing | partial | completed | cancelled
CREATE TABLE messages (
  id               TEXT PRIMARY KEY,                -- ULID
  source           TEXT NOT NULL,                   -- 'api' | 'ui'
  created_by       TEXT,                            -- nama API key / user UI
  idempotency_key  TEXT UNIQUE,
  request_hash     TEXT,                            -- sha256 body, deteksi konflik idempotensi
  channels         TEXT NOT NULL,                   -- JSON array, mis. ["wa","email"]
  template_id      TEXT,
  subject          TEXT,
  body             TEXT,
  format           TEXT NOT NULL DEFAULT 'text',    -- 'text' | 'html'
  status           TEXT NOT NULL,
  scheduled_at     TEXT,
  created_at       TEXT NOT NULL
);

-- ─── deliveries ─────────────────────────────────────────────────────────────
-- Satu pengiriman ke satu alamat di satu kanal (= satu item antrean).
-- status: queued → sending → sent → delivered → read
--         atau failed | skipped | cancelled
CREATE TABLE deliveries (
  id                   TEXT PRIMARY KEY,            -- ULID
  message_id           TEXT NOT NULL REFERENCES messages(id),
  contact_id           TEXT,
  name                 TEXT NOT NULL DEFAULT '',
  channel              TEXT NOT NULL,               -- 'wa' | 'email'
  address              TEXT NOT NULL,               -- nomor E.164 tanpa '+' / email
  subject              TEXT NOT NULL DEFAULT '',
  format               TEXT NOT NULL DEFAULT 'text',
  rendered_body        TEXT NOT NULL,               -- body setelah {{var}} dirender
  status               TEXT NOT NULL,

  -- antrean & retry
  attempt_count        INTEGER NOT NULL DEFAULT 0,
  next_attempt_at      TEXT,                        -- kapan boleh diklaim lagi
  locked_until         TEXT,                        -- lease worker saat 'sending'
  first_attempt_at     TEXT,
  last_error           TEXT,

  -- hasil provider
  provider_message_id  TEXT,                        -- id dari WAHA / Message-ID SMTP
  sent_at              TEXT,
  delivered_at         TEXT,
  read_at              TEXT,

  created_at           TEXT NOT NULL
);

CREATE INDEX idx_deliveries_queue    ON deliveries (channel, status, next_attempt_at);
CREATE INDEX idx_deliveries_provider ON deliveries (provider_message_id);
CREATE INDEX idx_deliveries_message  ON deliveries (message_id, status);

-- ─── delivery_events ────────────────────────────────────────────────────────
-- Jejak audit per delivery: percobaan kirim, ack provider, dsb.
-- kind: 'sent' | 'error' | 'ack:<status>' (mis. ack:delivered, ack:read)
CREATE TABLE delivery_events (
  id           TEXT PRIMARY KEY,
  delivery_id  TEXT NOT NULL,
  kind         TEXT NOT NULL,
  payload      TEXT,                                -- JSON mentah
  created_at   TEXT NOT NULL
);

CREATE INDEX idx_events_delivery ON delivery_events (delivery_id);

-- ─── api_keys ───────────────────────────────────────────────────────────────
-- Hanya hash sha256 yang disimpan; key asli ditampilkan sekali saat dibuat.
CREATE TABLE api_keys (
  id          TEXT PRIMARY KEY,
  name        TEXT NOT NULL,
  key_hash    TEXT NOT NULL UNIQUE,
  created_at  TEXT NOT NULL
);

-- ─── optouts ────────────────────────────────────────────────────────────────
-- Alamat yang berhenti berlangganan (link unsubscribe / balasan STOP).
CREATE TABLE optouts (
  channel     TEXT NOT NULL,
  address     TEXT NOT NULL,
  created_at  TEXT NOT NULL,
  PRIMARY KEY (channel, address)
);
