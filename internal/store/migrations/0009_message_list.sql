-- 0009_message_list: filter riwayat (status + rentang waktu) dan retensi pesan (MESSAGE_TTL_DAYS).
CREATE INDEX IF NOT EXISTS idx_messages_created ON messages (created_at);
CREATE INDEX IF NOT EXISTS idx_messages_status  ON messages (status, created_at);
CREATE INDEX IF NOT EXISTS idx_deliveries_msg_created ON deliveries (created_at);
