-- 0015_deliveries_sent: hitungan kirim harian per sesi (SentBySession, WA_DAILY_LIMIT) dibaca
-- worker WA di setiap putaran; tanpa index ini query memindai semua delivery WA.
CREATE INDEX IF NOT EXISTS idx_deliveries_sent ON deliveries (channel, sent_at);
