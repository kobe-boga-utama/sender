-- 0003_api_key_encrypted: simpan salinan key terenkripsi agar bisa disalin ulang dari UI.
--
-- key_enc = base64(nonce || AES-256-GCM(key)), kunci enkripsi diturunkan dari APIKEY_SECRET.
-- Autentikasi tetap memakai key_hash. Key yang dibuat sebelum migrasi ini: key_enc NULL
-- (tidak bisa disalin; buat key baru lalu cabut yang lama).

ALTER TABLE api_keys ADD COLUMN key_enc TEXT;
