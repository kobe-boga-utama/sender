-- 0007_wa_session: sesi WAHA per pengiriman, agar tiap aplikasi bisa memakai nomor WA sendiri.
-- Kosong = sesi bawaan (WAHA_SESSION); diisi saat pesan dibuat untuk delivery channel wa.
ALTER TABLE deliveries ADD COLUMN session TEXT NOT NULL DEFAULT '';
