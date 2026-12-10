-- 0006_uploads: unggahan bertahap yang bisa dilanjutkan (resumable) untuk koneksi tidak stabil.
--
-- Alur: POST /api/v1/uploads (nama, ukuran, sha256 opsional) → sesi; isi dikirim per potongan
-- PATCH /api/v1/uploads/{id} (header Upload-Offset, opsional Upload-Checksum per potongan).
-- Bila koneksi putus, klien bertanya offset terakhir (GET) lalu melanjutkan dari sana.
-- Saat offset = size, isi diverifikasi (ukuran + sha256) lalu dipindah menjadi baris `files`;
-- sesi tetap dicatat (file_id) agar klien yang kehilangan respons terakhir tetap bisa mengetahui hasilnya.
-- Isi sementara ada di FILES_DIR/uploads/<id>; offset = ukuran file itu di disk.
-- Sesi yang tidak disentuh 24 jam dihapus otomatis.

CREATE TABLE uploads (
  id          TEXT PRIMARY KEY,          -- ULID
  name        TEXT NOT NULL,
  mime_hint   TEXT NOT NULL DEFAULT '',
  size        INTEGER NOT NULL,          -- ukuran total yang dijanjikan klien
  sha256      TEXT NOT NULL DEFAULT '',  -- hex, opsional: diverifikasi saat selesai
  file_id     TEXT,                      -- terisi setelah selesai: GET/PATCH ulang mengembalikan file ini
  created_by  TEXT,
  created_at  TEXT NOT NULL,
  updated_at  TEXT NOT NULL
);
CREATE INDEX uploads_updated_at ON uploads(updated_at);
