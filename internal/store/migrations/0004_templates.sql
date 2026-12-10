-- 0004_templates: template broadcast tersimpan.
--
-- Satu template berlaku untuk kedua kanal:
--   email    → subject + body (format 'text' atau 'html')
--   WhatsApp → wa_body bila diisi; bila kosong dipakai body
--              (body HTML otomatis diubah menjadi teks berformat WA).
-- Semua teks mendukung variabel {{nama}} / {{var}}.
-- Pesan yang sudah dibuat menyimpan salinan hasil render di deliveries,
-- jadi mengubah / menghapus template tidak memengaruhi broadcast lama.

CREATE TABLE templates (
  id           TEXT PRIMARY KEY,                    -- ULID
  name         TEXT NOT NULL UNIQUE,                -- dipakai juga sebagai template_id
  description  TEXT NOT NULL DEFAULT '',
  subject      TEXT NOT NULL DEFAULT '',            -- subject email
  body         TEXT NOT NULL,                       -- isi utama (email; WA bila wa_body kosong)
  format       TEXT NOT NULL DEFAULT 'text',        -- 'text' | 'html' (untuk email)
  wa_body      TEXT NOT NULL DEFAULT '',            -- versi khusus WhatsApp (opsional)
  created_by   TEXT,
  created_at   TEXT NOT NULL,
  updated_at   TEXT NOT NULL
);

-- Broadcast juga bisa punya isi khusus WhatsApp.
ALTER TABLE messages ADD COLUMN wa_body TEXT;
