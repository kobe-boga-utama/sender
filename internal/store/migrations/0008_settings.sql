-- 0008_settings: pengaturan runtime yang bisa diubah dari UI (mis. wa_daily_limit).
CREATE TABLE settings (
  key        TEXT PRIMARY KEY,
  value      TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
