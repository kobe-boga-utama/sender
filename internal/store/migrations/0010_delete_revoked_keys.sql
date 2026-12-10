-- 0010_delete_revoked_keys: API key yang dicabut langsung dihapus (bukan lagi soft revoke).
-- Catat bahwa key pertama sudah pernah dibuat, supaya key "default" tidak dibuat ulang
-- otomatis saat semua key sudah dihapus.
INSERT INTO settings(key, value, updated_at)
  SELECT 'api_key_bootstrapped', '1', strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
  WHERE EXISTS (SELECT 1 FROM api_keys)
  ON CONFLICT(key) DO NOTHING;
DELETE FROM api_keys WHERE revoked_at IS NOT NULL;
