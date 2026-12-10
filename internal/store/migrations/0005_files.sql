-- 0005_files: lampiran file untuk broadcast.
--
-- Alur: file diunggah dulu (POST /api/v1/files) → dapat id → id dipakai di
-- "attachments" saat membuat broadcast. Isi file disimpan di disk
-- (FILES_DIR/<sha256>), tabel ini hanya metadata. File dengan isi sama
-- (sha256 sama) berbagi satu blob di disk.
-- File yang tidak pernah dipakai broadcast dihapus otomatis setelah FILE_TTL_HOURS.

CREATE TABLE files (
  id          TEXT PRIMARY KEY,          -- ULID
  name        TEXT NOT NULL,             -- nama file asli (dipakai sebagai nama lampiran)
  mime        TEXT NOT NULL,
  size        INTEGER NOT NULL,          -- byte
  sha256      TEXT NOT NULL,             -- nama blob di disk
  created_by  TEXT,
  created_at  TEXT NOT NULL
);
CREATE INDEX files_sha256 ON files(sha256);
CREATE INDEX files_created_at ON files(created_at);

CREATE TABLE message_files (
  message_id  TEXT NOT NULL REFERENCES messages(id) ON DELETE CASCADE,
  file_id     TEXT NOT NULL REFERENCES files(id),
  pos         INTEGER NOT NULL,          -- urutan lampiran
  PRIMARY KEY (message_id, file_id)
);
CREATE INDEX message_files_file ON message_files(file_id);

-- WA dengan lampiran dikirim sebagai beberapa bagian (teks/file); jumlah bagian
-- yang sudah terkirim dicatat agar retry tidak mengirim ulang bagian yang sudah masuk.
ALTER TABLE deliveries ADD COLUMN parts_sent INTEGER NOT NULL DEFAULT 0;
