-- 0011_uuid_ids: ubah id lama berformat ULID (26 karakter) menjadi UUID v4, mengikuti
-- NewID() di kode. Id yang sudah UUID (atau format lain) tidak disentuh.
--
-- Semua referensi ikut diperbarui: deliveries.message_id, delivery_events.delivery_id,
-- message_files, uploads.file_id, messages.template_id. Pemeriksaan foreign key ditunda
-- sampai commit (defer_foreign_keys) karena kunci induk dan anak diubah dalam satu transaksi.
--
-- Sesi unggah yang belum selesai (file_id NULL) dibiarkan: isinya tersimpan di disk dengan
-- nama id-nya (FILES_DIR/uploads/<id>) dan tidak bisa direname dari SQL.
PRAGMA defer_foreign_keys = ON;

CREATE TEMP TABLE id_map (old TEXT PRIMARY KEY, new TEXT NOT NULL);

INSERT INTO id_map (old, new)
SELECT id,
       substr(h, 1, 8) || '-' || substr(h, 9, 4) || '-4' || substr(h, 14, 3) || '-' ||
       substr('89ab', 1 + (instr('0123456789abcdef', substr(h, 17, 1)) - 1) % 4, 1) || substr(h, 18, 3) || '-' ||
       substr(h, 21, 12)
FROM (
  SELECT id, lower(hex(randomblob(16))) AS h
  FROM (
    SELECT id FROM messages
    UNION ALL SELECT id FROM deliveries
    UNION ALL SELECT id FROM delivery_events
    UNION ALL SELECT id FROM api_keys
    UNION ALL SELECT id FROM templates
    UNION ALL SELECT id FROM files
    UNION ALL SELECT id FROM uploads WHERE file_id IS NOT NULL
  )
  WHERE length(id) = 26 AND instr(id, '-') = 0
);

UPDATE messages        SET id          = (SELECT new FROM id_map WHERE old = messages.id)        WHERE id          IN (SELECT old FROM id_map);
UPDATE messages        SET template_id = (SELECT new FROM id_map WHERE old = messages.template_id) WHERE template_id IN (SELECT old FROM id_map);
UPDATE deliveries      SET id          = (SELECT new FROM id_map WHERE old = deliveries.id)      WHERE id          IN (SELECT old FROM id_map);
UPDATE deliveries      SET message_id  = (SELECT new FROM id_map WHERE old = deliveries.message_id) WHERE message_id IN (SELECT old FROM id_map);
UPDATE delivery_events SET id          = (SELECT new FROM id_map WHERE old = delivery_events.id) WHERE id          IN (SELECT old FROM id_map);
UPDATE delivery_events SET delivery_id = (SELECT new FROM id_map WHERE old = delivery_events.delivery_id) WHERE delivery_id IN (SELECT old FROM id_map);
UPDATE message_files   SET message_id  = (SELECT new FROM id_map WHERE old = message_files.message_id) WHERE message_id IN (SELECT old FROM id_map);
UPDATE message_files   SET file_id     = (SELECT new FROM id_map WHERE old = message_files.file_id) WHERE file_id     IN (SELECT old FROM id_map);
UPDATE api_keys        SET id          = (SELECT new FROM id_map WHERE old = api_keys.id)        WHERE id          IN (SELECT old FROM id_map);
UPDATE templates       SET id          = (SELECT new FROM id_map WHERE old = templates.id)       WHERE id          IN (SELECT old FROM id_map);
UPDATE files           SET id          = (SELECT new FROM id_map WHERE old = files.id)           WHERE id          IN (SELECT old FROM id_map);
UPDATE uploads         SET id          = (SELECT new FROM id_map WHERE old = uploads.id)         WHERE id          IN (SELECT old FROM id_map);
UPDATE uploads         SET file_id     = (SELECT new FROM id_map WHERE old = uploads.file_id)    WHERE file_id     IN (SELECT old FROM id_map);

DROP TABLE id_map;
