// Package config memuat konfigurasi dari environment variable.
package config

import (
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Addr        string
	DBPath      string
	PublicURL   string // dipakai untuk link unsubscribe
	CountryCode string // kode negara default untuk nomor lokal (08xx -> 628xx)

	AdminUser     string
	AdminPass     string
	SessionSecret string
	UnsubSecret   string
	APIKeySecret  string // enkripsi salinan API key; kosong = pakai SESSION_SECRET

	SMTPHost string
	SMTPPort string
	SMTPUser string
	SMTPPass string
	SMTPFrom string
	// SMTPEncryption: "tls"/"starttls" (STARTTLS wajib, mis. port 587), "ssl" (TLS langsung, port 465),
	// "none" (tanpa enkripsi, mis. Mailpit), kosong = otomatis (465 → ssl, selain itu STARTTLS bila ditawarkan)
	SMTPEncryption string
	EmailInboxURL  string // link inbox (mis. Mailpit) di UI

	WahaURL     string // kosong = mode mock
	WahaAPIKey  string
	WahaSession string
	WahaSecret  string // secret HMAC webhook

	WAMinDelay   time.Duration
	WAMaxDelay   time.Duration
	WADailyLimit int
	EmailRate    int // email per detik
	EmailWorkers int
	MaxAttempts  int
	// ShutdownGrace: waktu bagi kiriman yang sedang berjalan untuk selesai saat shutdown.
	// Harus lebih kecil dari stop_grace_period container (default docker stop: 10 detik).
	ShutdownGrace time.Duration
	MaxRecipient  int
	APIRateLimit  int // request/detik per pemanggil

	WAGroupSync time.Duration // interval sync daftar grup WA per sesi ke SQLite (0 = hanya manual)

	// lampiran file
	FilesDir         string // kosong = <folder db>/files
	FileBaseURL      string // URL producer yang bisa dijangkau WAHA untuk mengunduh lampiran
	FileMaxBytes     int64  // batas ukuran per file unggahan
	MaxAttachments   int    // lampiran per broadcast
	WAMaxFileBytes   int64  // batas per file untuk WhatsApp
	WAFileAsLink     bool   // file > WAMaxFileBytes dikirim ke WA sebagai link unduhan (bukan ditolak)
	FileLinkTTL      time.Duration
	EmailMaxAttBytes int64 // batas total lampiran per email (sebelum base64)
	FileTTL          time.Duration

	// retensi riwayat
	MessageTTL        time.Duration // broadcast selesai lebih tua dari ini dihapus (0 = tidak pernah)
	RetentionInterval time.Duration // seberapa sering worker retensi berjalan

	// callback_url
	CallbackSecret       string        // HMAC SHA-256 header X-Sender-Signature; kosong = tanpa tanda tangan
	CallbackMaxAttempts  int           // percobaan per event sebelum ditandai failed
	CallbackTimeout      time.Duration // batas waktu satu request callback
	CallbackWorkers      int           // pengirim callback paralel
	CallbackBlockPrivate bool          // tolak callback ke IP loopback/privat/link-local (anti-SSRF); default true

	// audit log & bounce
	AuditTTL     time.Duration // catatan audit lebih tua dari ini dihapus (0 = simpan selamanya)
	BounceSecret string        // token webhook bounce (/webhooks/bounce); kosong = webhook nonaktif

	// TrustedProxies: IP, CIDR, atau hostname proxy (mis. "nginx") yang boleh menentukan IP klien lewat
	// X-Real-IP / X-Forwarded-For. Kosong = header itu diabaikan, IP = alamat peer.
	TrustedProxies []string
}

func Load() Config {
	c := Config{
		Addr:        env("SENDER_ADDR", ":8080"),
		DBPath:      env("SENDER_DB", "data/sender.db"),
		PublicURL:   env("PUBLIC_URL", "http://localhost:8080"),
		CountryCode: env("DEFAULT_COUNTRY_CODE", "62"),

		AdminUser:     env("ADMIN_USER", "admin"),
		AdminPass:     env("ADMIN_PASS", "admin"),
		SessionSecret: env("SESSION_SECRET", "dev-session-secret-change-me"),
		UnsubSecret:   env("UNSUBSCRIBE_SECRET", "dev-unsub-secret-change-me"),
		APIKeySecret:  env("APIKEY_SECRET", ""),

		SMTPHost:       env("SMTP_HOST", "127.0.0.1"), // mailpit (lerd)
		SMTPPort:       env("SMTP_PORT", "1025"),
		SMTPUser:       env("SMTP_USER", ""),
		SMTPPass:       env("SMTP_PASSWORD", env("SMTP_PASS", "")),
		SMTPFrom:       env("SMTP_FROM", ""),
		SMTPEncryption: strings.ToLower(strings.TrimSpace(env("SMTP_ENCRYPTION", ""))),
		EmailInboxURL:  env("EMAIL_INBOX_URL", ""),

		WahaURL:     env("WAHA_URL", ""),
		WahaAPIKey:  env("WAHA_API_KEY", ""),
		WahaSession: env("WAHA_SESSION", "default"),
		WahaSecret:  env("WAHA_WEBHOOK_SECRET", ""),

		WAMinDelay:    time.Duration(envInt("WA_MIN_DELAY_SEC", 3)) * time.Second,
		WAMaxDelay:    time.Duration(envInt("WA_MAX_DELAY_SEC", 8)) * time.Second,
		WADailyLimit:  envInt("WA_DAILY_LIMIT", 500),
		EmailRate:     envInt("EMAIL_RATE_PER_SEC", 10),
		EmailWorkers:  envInt("EMAIL_WORKERS", 4),
		MaxAttempts:   envInt("MAX_ATTEMPTS", 5),
		ShutdownGrace: time.Duration(max(0, envInt("SHUTDOWN_GRACE_SEC", 8))) * time.Second,
		MaxRecipient:  envInt("MAX_RECIPIENTS", 10000),
		APIRateLimit:  envInt("API_RATE_LIMIT", 200),
		WAGroupSync:   time.Duration(max(0, envInt("WA_GROUP_SYNC_MIN", 30))) * time.Minute,

		FilesDir:         env("FILES_DIR", ""),
		FileBaseURL:      env("FILE_BASE_URL", env("PUBLIC_URL", "http://localhost:8080")),
		FileMaxBytes:     int64(envInt("FILE_MAX_MB", 100)) << 20,
		MaxAttachments:   envInt("MAX_ATTACHMENTS", 10),
		WAMaxFileBytes:   int64(envInt("WA_MAX_FILE_MB", 100)) << 20,
		WAFileAsLink:     env("WA_FILE_AS_LINK", "true") != "false",
		FileLinkTTL:      time.Duration(envInt("FILE_LINK_DAYS", 30)) * 24 * time.Hour,
		EmailMaxAttBytes: int64(envInt("EMAIL_MAX_ATTACH_MB", 18)) << 20,
		FileTTL:          time.Duration(envInt("FILE_TTL_HOURS", 24)) * time.Hour,

		MessageTTL:        time.Duration(envInt("MESSAGE_TTL_DAYS", 7)) * 24 * time.Hour,
		RetentionInterval: time.Duration(max(1, envInt("RETENTION_INTERVAL_MIN", 60))) * time.Minute,

		CallbackSecret:       env("CALLBACK_SECRET", ""),
		CallbackMaxAttempts:  max(1, envInt("CALLBACK_MAX_ATTEMPTS", 8)),
		CallbackTimeout:      time.Duration(max(1, envInt("CALLBACK_TIMEOUT_SEC", 10))) * time.Second,
		CallbackWorkers:      max(1, envInt("CALLBACK_WORKERS", 2)),
		CallbackBlockPrivate: env("CALLBACK_BLOCK_PRIVATE", "true") != "false",

		AuditTTL:     time.Duration(max(0, envInt("AUDIT_TTL_DAYS", 90))) * 24 * time.Hour,
		BounceSecret: env("BOUNCE_WEBHOOK_SECRET", ""),

		TrustedProxies: splitList(env("TRUSTED_PROXIES", "")),
	}
	// pengirim bawaan: akun SMTP (Gmail dkk. menulis ulang From yang bukan milik akun)
	if c.SMTPFrom == "" {
		c.SMTPFrom = "Sender <noreply@sender.test>"
		if strings.Contains(c.SMTPUser, "@") {
			c.SMTPFrom = "Sender <" + c.SMTPUser + ">"
		}
	}
	// link unduhan lampiran tidak boleh hidup lebih lama dari pesannya (file dihapus bersama pesan)
	if c.MessageTTL > 0 && c.FileLinkTTL > c.MessageTTL {
		c.FileLinkTTL = c.MessageTTL
	}
	return c
}

func env(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

func envInt(k string, d int) int {
	if v, err := strconv.Atoi(os.Getenv(k)); err == nil {
		return v
	}
	return d
}

// splitList: "a, b,,c" -> [a b c]
func splitList(v string) []string {
	var out []string
	for p := range strings.SplitSeq(v, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
