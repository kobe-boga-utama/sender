-- 0013_wa_communities: bedakan komunitas WhatsApp dari grup biasa di cache grup.
-- Terisi pada sync berikutnya; baris lama bernilai 0/'' sampai sync ulang.

-- 1 = komunitas (grup induk); pesan tidak bisa dikirim ke sini, hanya ke grup di dalamnya.
ALTER TABLE wa_groups ADD COLUMN community INTEGER NOT NULL DEFAULT 0;
-- grup yang tergabung di komunitas: id komunitas induknya.
ALTER TABLE wa_groups ADD COLUMN parent_id TEXT NOT NULL DEFAULT '';
-- 1 = grup pengumuman bawaan komunitas.
ALTER TABLE wa_groups ADD COLUMN announcement INTEGER NOT NULL DEFAULT 0;
