-- 0002_api_key_management: list & revoke API key.
--
-- revoke bersifat soft (revoked_at diisi) agar jejak siapa memakai key tetap ada;
-- key yang di-revoke langsung ditolak saat autentikasi.

ALTER TABLE api_keys ADD COLUMN prefix       TEXT;   -- awal key untuk dikenali, mis. 'sk_1a2b3c4d' (key lama: NULL)
ALTER TABLE api_keys ADD COLUMN last_used_at TEXT;   -- diperbarui paling sering 1×/menit
ALTER TABLE api_keys ADD COLUMN revoked_at   TEXT;

-- nama unik di antara key yang masih aktif, supaya revoke per nama tidak ambigu
CREATE UNIQUE INDEX idx_api_keys_active_name ON api_keys (name) WHERE revoked_at IS NULL;
