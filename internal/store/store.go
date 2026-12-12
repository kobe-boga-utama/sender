// Package store: SQLite (WAL) sebagai penyimpanan sekaligus antrean outbox.
package store

import (
	"context"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

const tsFmt = "2006-01-02T15:04:05.000Z"

func TS(t time.Time) string { return t.UTC().Format(tsFmt) }
func Now() string           { return TS(time.Now()) }

// NewID membuat UUID v4 (RFC 4122) untuk semua id. Urutan waktu TIDAK tersirat di id:
// daftar diurutkan lewat created_at / rowid, bukan id.
func NewID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err) // crypto/rand tidak boleh gagal
	}
	b[6] = b[6]&0x0f | 0x40 // versi 4
	b[8] = b[8]&0x3f | 0x80 // varian RFC 4122
	var o [36]byte
	hex.Encode(o[0:8], b[0:4])
	o[8] = '-'
	hex.Encode(o[9:13], b[4:6])
	o[13] = '-'
	hex.Encode(o[14:18], b[6:8])
	o[18] = '-'
	hex.Encode(o[19:23], b[8:10])
	o[23] = '-'
	hex.Encode(o[24:], b[10:])
	return string(o[:])
}

type Store struct {
	DB       *sql.DB
	aead     cipher.AEAD // enkripsi salinan API key (lihat keycrypt.go)
	FilesDir string      // isi lampiran (lihat files.go); default <folder db>/files
}

// Skema database ada di migrations/*.sql (lihat migrate.go).

func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	dsn := "file:" + path + "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(10000)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)&_txlock=immediate"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(8)
	if err := Migrate(context.Background(), db); err != nil {
		return nil, err
	}
	return &Store{DB: db, FilesDir: filepath.Join(filepath.Dir(path), "files")}, nil
}

// ---------- model ----------

type Message struct {
	ID          string                    `json:"id"`
	Source      string                    `json:"source"`
	CreatedBy   string                    `json:"created_by"`
	Channels    []string                  `json:"channels"`
	TemplateID  string                    `json:"template_id,omitempty"`
	Subject     string                    `json:"subject"`
	Body        string                    `json:"body"`
	WABody      string                    `json:"wa_body,omitempty"` // isi khusus WhatsApp (opsional)
	Format      string                    `json:"format"`
	Status      string                    `json:"status"`
	ScheduledAt string                    `json:"scheduled_at,omitempty"`
	CallbackURL string                    `json:"callback_url,omitempty"` // POST status delivery/broadcast ke URL klien
	CreatedAt   string                    `json:"created_at"`
	Counts      map[string]map[string]int `json:"counts,omitempty"` // channel -> status -> n
	Attachments []File                    `json:"attachments,omitempty"`
	RequestHash string                    `json:"-"`
	IdemKey     string                    `json:"-"`
}

type Delivery struct {
	ID                string   `json:"id"`
	MessageID         string   `json:"message_id"`
	Name              string   `json:"name"`
	Channel           string   `json:"channel"`
	Address           string   `json:"address"`
	Session           string   `json:"session,omitempty"` // sesi WAHA (channel wa)
	Subject           string   `json:"subject,omitempty"`
	Format            string   `json:"format,omitempty"`
	RenderedBody      string   `json:"rendered_body,omitempty"`
	Status            string   `json:"status"`
	AttemptCount      int      `json:"attempt_count"`
	NextAttemptAt     string   `json:"next_attempt_at,omitempty"`
	ProviderMessageID string   `json:"provider_message_id,omitempty"`
	LastError         string   `json:"last_error,omitempty"`
	SentAt            string   `json:"sent_at,omitempty"`
	DeliveredAt       string   `json:"delivered_at,omitempty"`
	ReadAt            string   `json:"read_at,omitempty"`
	CreatedAt         string   `json:"created_at"`
	PartsSent         int      `json:"parts_sent,omitempty"` // WA berlampiran: bagian yang sudah terkirim
	Mentions          []string `json:"mentions,omitempty"`   // WA: JID yang di-mention (628…@c.us)
	ContactID         string   `json:"contact_id,omitempty"` // kontak asal penerima (bila dari buku kontak)
	Bounce            string   `json:"bounce,omitempty"`     // email: hard | soft
	BouncedAt         string   `json:"bounced_at,omitempty"`

	// diisi worker sebelum kirim (tidak disimpan)
	Files    []File            `json:"-"`
	FilePath func(File) string `json:"-"` // lokasi isi file di disk
	FileURL  func(File) string `json:"-"` // URL bertanda tangan agar WAHA bisa mengunduh file
	OnPart   func(n int)       `json:"-"` // dipanggil setelah n bagian terkirim
	Links    []File            `json:"-"` // WA: lampiran yang dikirim sebagai link unduhan (melebihi batas WA)
	LinkURL  func(File) string `json:"-"` // URL publik bertanda tangan untuk penerima
}

var ErrNotFound = errors.New("not found")

// ---------- messages ----------

// CreateMessage menulis 1 message + N deliveries dalam satu transaksi.
func (s *Store) CreateMessage(ctx context.Context, m *Message, ds []Delivery) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	ch, _ := json.Marshal(m.Channels)
	_, err = tx.ExecContext(ctx, `INSERT INTO messages(id,source,created_by,idempotency_key,request_hash,channels,template_id,subject,body,wa_body,format,status,scheduled_at,created_at,callback_url)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, m.ID, m.Source, m.CreatedBy, nullIf(m.IdemKey), m.RequestHash, string(ch),
		nullIf(m.TemplateID), m.Subject, m.Body, nullIf(m.WABody), m.Format, m.Status, nullIf(m.ScheduledAt), m.CreatedAt, nullIf(m.CallbackURL))
	if err != nil {
		return err
	}
	st, err := tx.PrepareContext(ctx, `INSERT INTO deliveries(id,message_id,name,channel,address,session,subject,format,rendered_body,status,next_attempt_at,last_error,created_at,mentions,contact_id)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer st.Close()
	for i, f := range m.Attachments {
		if _, err := tx.ExecContext(ctx, `INSERT INTO message_files(message_id,file_id,pos) VALUES(?,?,?)`, m.ID, f.ID, i); err != nil {
			return err
		}
	}
	for _, d := range ds {
		if _, err := st.ExecContext(ctx, d.ID, d.MessageID, d.Name, d.Channel, d.Address, d.Session, d.Subject, d.Format,
			d.RenderedBody, d.Status, nullIf(d.NextAttemptAt), nullIf(d.LastError), d.CreatedAt, mentionsJSON(d.Mentions), nullIf(d.ContactID)); err != nil {
			return err
		}
	}
	// delivery yang langsung dilewati saat dibuat (opt-out / tanpa alamat) juga mengirim delivery.skipped;
	// diantre sebelum message.completed (dibuat RefreshMessage setelah ini) agar urutan event benar.
	if m.CallbackURL != "" {
		for _, d := range ds {
			if d.Status == "skipped" {
				s.enqueueDeliveryCallback(ctx, tx, d.ID, "delivery.skipped")
			}
		}
	}
	return tx.Commit()
}

const msgCols = `id,source,COALESCE(created_by,''),channels,COALESCE(template_id,''),COALESCE(subject,''),COALESCE(body,''),COALESCE(wa_body,''),format,status,COALESCE(scheduled_at,''),created_at,COALESCE(request_hash,''),COALESCE(idempotency_key,''),COALESCE(callback_url,'')`

type scanner interface{ Scan(...any) error }

func scanMsg(r scanner) (*Message, error) {
	var m Message
	var ch string
	if err := r.Scan(&m.ID, &m.Source, &m.CreatedBy, &ch, &m.TemplateID, &m.Subject, &m.Body, &m.WABody, &m.Format, &m.Status, &m.ScheduledAt, &m.CreatedAt, &m.RequestHash, &m.IdemKey, &m.CallbackURL); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	_ = json.Unmarshal([]byte(ch), &m.Channels)
	return &m, nil
}

func (s *Store) GetMessage(ctx context.Context, id string) (*Message, error) {
	m, err := scanMsg(s.DB.QueryRowContext(ctx, `SELECT `+msgCols+` FROM messages WHERE id=?`, id))
	if err != nil {
		return nil, err
	}
	c, err := s.counts(ctx, []string{id})
	m.Counts = c[id]
	if err == nil {
		m.Attachments, err = s.MessageFiles(ctx, id)
	}
	return m, err
}

func (s *Store) FindByIdem(ctx context.Context, key string) (*Message, error) {
	m, err := scanMsg(s.DB.QueryRowContext(ctx, `SELECT `+msgCols+` FROM messages WHERE idempotency_key=?`, key))
	if err != nil {
		return nil, err
	}
	c, err := s.counts(ctx, []string{m.ID})
	m.Counts = c[m.ID]
	return m, err
}

// MessageStatuses: status broadcast yang valid untuk filter riwayat.
var MessageStatuses = []string{"scheduled", "processing", "partial", "completed", "cancelled"}

// MessageFilter: filter riwayat broadcast. Waktu kosong = tanpa batas; To eksklusif.
type MessageFilter struct {
	Statuses []string
	From, To time.Time
	Limit    int
	Offset   int
}

// MessageList: satu halaman riwayat + total sesuai filter + jumlah per status (dalam rentang waktu yang sama).
type MessageList struct {
	Items        []*Message     `json:"items"`
	Total        int            `json:"total"`
	Limit        int            `json:"limit"`
	Offset       int            `json:"offset"`
	StatusCounts map[string]int `json:"status_counts"`
}

func (s *Store) ListMessages(ctx context.Context, f MessageFilter) (*MessageList, error) {
	var where []string
	var args []any
	if !f.From.IsZero() {
		where, args = append(where, "created_at>=?"), append(args, TS(f.From))
	}
	if !f.To.IsZero() {
		where, args = append(where, "created_at<?"), append(args, TS(f.To))
	}
	rangeSQL := ""
	if len(where) > 0 {
		rangeSQL = " WHERE " + strings.Join(where, " AND ")
	}
	out := &MessageList{Items: []*Message{}, Limit: f.Limit, Offset: f.Offset, StatusCounts: map[string]int{}}

	// jumlah per status dalam rentang (untuk chip filter)
	rows, err := s.DB.QueryContext(ctx, `SELECT status, COUNT(*) FROM messages`+rangeSQL+` GROUP BY status`, args...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var st string
		var n int
		if err := rows.Scan(&st, &n); err != nil {
			rows.Close()
			return nil, err
		}
		out.StatusCounts[st] = n
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}

	if len(f.Statuses) > 0 {
		where = append(where, "status IN (?"+strings.Repeat(",?", len(f.Statuses)-1)+")")
		for _, st := range f.Statuses {
			args = append(args, st)
		}
	}
	whereSQL := ""
	if len(where) > 0 {
		whereSQL = " WHERE " + strings.Join(where, " AND ")
	}
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM messages`+whereSQL, args...).Scan(&out.Total); err != nil {
		return nil, err
	}
	rows, err = s.DB.QueryContext(ctx, `SELECT `+msgCols+` FROM messages`+whereSQL+` ORDER BY created_at DESC, rowid DESC LIMIT ? OFFSET ?`, append(args, f.Limit, f.Offset)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		m, err := scanMsg(rows)
		if err != nil {
			return nil, err
		}
		out.Items = append(out.Items, m)
		ids = append(ids, m.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	c, err := s.counts(ctx, ids)
	for _, m := range out.Items {
		m.Counts = c[m.ID]
	}
	return out, err
}

// PurgeMessages menghapus broadcast yang sudah selesai (completed/partial/cancelled) dan dibuat sebelum
// `before`, beserta delivery, event, dan kaitan lampirannya (file-nya lalu dibersihkan PurgeFiles).
// Broadcast yang masih terjadwal/diproses atau punya delivery queued/sending tidak disentuh.
// Dihapus per batch agar database tidak terkunci lama. Mengembalikan jumlah broadcast yang dihapus.
func (s *Store) PurgeMessages(ctx context.Context, before time.Time, batch int) (int, error) {
	cut := TS(before)
	total := 0
	for ctx.Err() == nil {
		rows, err := s.DB.QueryContext(ctx, `SELECT id FROM messages m WHERE created_at<? AND status IN ('completed','partial','cancelled')
			AND NOT EXISTS (SELECT 1 FROM deliveries d WHERE d.message_id=m.id AND d.status IN ('queued','sending'))
			ORDER BY created_at LIMIT ?`, cut, batch)
		if err != nil {
			return total, err
		}
		var ids []any
		for rows.Next() {
			var id string
			if rows.Scan(&id) == nil {
				ids = append(ids, id)
			}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return total, err
		}
		rows.Close()
		if len(ids) == 0 {
			return total, nil
		}
		in := "(?" + strings.Repeat(",?", len(ids)-1) + ")"
		tx, err := s.DB.BeginTx(ctx, nil)
		if err != nil {
			return total, err
		}
		for _, q := range []string{
			`DELETE FROM delivery_events WHERE delivery_id IN (SELECT id FROM deliveries WHERE message_id IN ` + in + `)`,
			`DELETE FROM callbacks WHERE message_id IN ` + in,
			`DELETE FROM deliveries WHERE message_id IN ` + in,
			`DELETE FROM messages WHERE id IN ` + in, // message_files ikut terhapus (ON DELETE CASCADE)
		} {
			if _, err := tx.ExecContext(ctx, q, ids...); err != nil {
				tx.Rollback()
				return total, fmt.Errorf("purge messages: %w", err)
			}
		}
		if err := tx.Commit(); err != nil {
			return total, err
		}
		total += len(ids)
		if len(ids) < batch {
			return total, nil
		}
	}
	return total, ctx.Err()
}

func (s *Store) counts(ctx context.Context, ids []string) (map[string]map[string]map[string]int, error) {
	out := map[string]map[string]map[string]int{}
	if len(ids) == 0 {
		return out, nil
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT message_id,channel,status,COUNT(*) FROM deliveries WHERE message_id IN (`+
		strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")+`) GROUP BY 1,2,3`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, ch, st string
		var n int
		if err := rows.Scan(&id, &ch, &st, &n); err != nil {
			return nil, err
		}
		if out[id] == nil {
			out[id] = map[string]map[string]int{}
		}
		if out[id][ch] == nil {
			out[id][ch] = map[string]int{}
		}
		out[id][ch][st] = n
	}
	return out, rows.Err()
}

func (s *Store) ListDeliveries(ctx context.Context, msgID, status, channel string, limit, offset int) ([]Delivery, int, error) {
	where, args := `message_id=?`, []any{msgID}
	if status != "" {
		where += ` AND status=?`
		args = append(args, status)
	}
	if channel != "" {
		where += ` AND channel=?`
		args = append(args, channel)
	}
	var total int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM deliveries WHERE `+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id,message_id,name,channel,address,session,status,attempt_count,COALESCE(next_attempt_at,''),COALESCE(provider_message_id,''),COALESCE(last_error,''),COALESCE(sent_at,''),COALESCE(delivered_at,''),COALESCE(read_at,''),created_at,mentions,COALESCE(contact_id,''),bounce,COALESCE(bounced_at,'')
		FROM deliveries WHERE `+where+` ORDER BY rowid LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []Delivery{}
	for rows.Next() {
		var d Delivery
		var mentions string
		if err := rows.Scan(&d.ID, &d.MessageID, &d.Name, &d.Channel, &d.Address, &d.Session, &d.Status, &d.AttemptCount, &d.NextAttemptAt, &d.ProviderMessageID, &d.LastError, &d.SentAt, &d.DeliveredAt, &d.ReadAt, &d.CreatedAt, &mentions, &d.ContactID, &d.Bounce, &d.BouncedAt); err != nil {
			return nil, 0, err
		}
		if mentions != "" {
			_ = json.Unmarshal([]byte(mentions), &d.Mentions)
		}
		out = append(out, d)
	}
	return out, total, rows.Err()
}

// RefreshMessage menghitung ulang status agregat message dari deliveries.
func (s *Store) RefreshMessage(ctx context.Context, id string) error {
	var pending, failed, cancelled, active int
	err := s.DB.QueryRowContext(ctx, `SELECT
		COALESCE(SUM(status IN ('queued','sending')),0), COALESCE(SUM(status='failed'),0),
		COALESCE(SUM(status='cancelled'),0), COALESCE(SUM(status!='skipped'),0)
		FROM deliveries WHERE message_id=?`, id).Scan(&pending, &failed, &cancelled, &active)
	if err != nil {
		return err
	}
	st := "processing"
	switch {
	case pending > 0:
	case failed > 0:
		st = "partial"
	case active > 0 && cancelled == active:
		st = "cancelled"
	default:
		st = "completed"
	}
	if pending > 0 {
		// pesan terjadwal tetap 'scheduled' sampai worker mengklaim baris pertama
		_, err = s.DB.ExecContext(ctx, `UPDATE messages SET status='processing' WHERE id=? AND status IN ('completed','partial','cancelled')`, id)
		return err
	}
	var cb string
	err = s.DB.QueryRowContext(ctx, `UPDATE messages SET status=? WHERE id=? AND status<>? RETURNING COALESCE(callback_url,'')`, st, id, st).Scan(&cb)
	if errors.Is(err, sql.ErrNoRows) {
		return nil // status tidak berubah
	}
	if err == nil && cb != "" && st != "processing" {
		err = s.enqueueMessageCallback(ctx, id, cb, st)
	}
	return err
}

// CancelMessage membatalkan delivery yang masih queued.
func (s *Store) CancelMessage(ctx context.Context, id string) (int64, error) {
	r, err := s.DB.ExecContext(ctx, `UPDATE deliveries SET status='cancelled' WHERE message_id=? AND status='queued'`, id)
	if err != nil {
		return 0, err
	}
	n, _ := r.RowsAffected()
	return n, s.RefreshMessage(ctx, id)
}

// RetryDelivery mengantre ulang satu delivery failed. Mengembalikan message_id.
func (s *Store) RetryDelivery(ctx context.Context, id string) (string, error) {
	var mid string
	err := s.DB.QueryRowContext(ctx, `UPDATE deliveries SET status='queued', attempt_count=0, next_attempt_at=?, locked_until=NULL
		WHERE id=? AND status='failed' RETURNING message_id`, Now(), id).Scan(&mid)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	return mid, s.RefreshMessage(ctx, mid)
}

func (s *Store) RetryFailed(ctx context.Context, msgID string) (int64, error) {
	r, err := s.DB.ExecContext(ctx, `UPDATE deliveries SET status='queued', attempt_count=0, next_attempt_at=?, locked_until=NULL
		WHERE message_id=? AND status='failed'`, Now(), msgID)
	if err != nil {
		return 0, err
	}
	n, _ := r.RowsAffected()
	return n, s.RefreshMessage(ctx, msgID)
}

// ---------- worker queue ----------

// Claim mengklaim satu delivery siap kirim (atau yang kliamnya kedaluwarsa).
// PendingSessions mengembalikan sesi WAHA yang masih punya delivery WA belum selesai.
func (s *Store) PendingSessions(ctx context.Context) ([]string, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT DISTINCT session FROM deliveries WHERE channel='wa' AND status IN ('queued','sending')`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// Claim mengambil satu delivery siap kirim. sessions (bila non-nil) membatasi delivery
// ke sesi WAHA tersebut, sehingga sesi yang putus tidak menghambat sesi lain.
func (s *Store) Claim(ctx context.Context, channel string, lock time.Duration, sessions []string) (*Delivery, error) {
	now := time.Now()
	var d Delivery
	var mentions string
	filter, fargs := "", []any{}
	if sessions != nil {
		if len(sessions) == 0 {
			return nil, nil
		}
		filter = " AND session IN (?" + strings.Repeat(",?", len(sessions)-1) + ")"
		for _, n := range sessions {
			fargs = append(fargs, n)
		}
	}
	args := append([]any{TS(now.Add(lock)), TS(now), channel, TS(now), TS(now)}, fargs...)
	err := s.DB.QueryRowContext(ctx, `UPDATE deliveries SET status='sending', locked_until=?, attempt_count=attempt_count+1,
		first_attempt_at=COALESCE(first_attempt_at,?)
		WHERE id=(SELECT id FROM deliveries WHERE channel=? AND
		  ((status='queued' AND next_attempt_at<=?) OR (status='sending' AND locked_until<?))`+filter+`
		  ORDER BY next_attempt_at LIMIT 1)
		RETURNING id,message_id,name,channel,address,session,subject,format,rendered_body,attempt_count,COALESCE(provider_message_id,''),parts_sent,mentions`,
		args...).
		Scan(&d.ID, &d.MessageID, &d.Name, &d.Channel, &d.Address, &d.Session, &d.Subject, &d.Format, &d.RenderedBody, &d.AttemptCount, &d.ProviderMessageID, &d.PartsSent, &mentions)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if mentions != "" {
		_ = json.Unmarshal([]byte(mentions), &d.Mentions)
	}
	_, err = s.DB.ExecContext(ctx, `UPDATE messages SET status='processing' WHERE id=? AND status='scheduled'`, d.MessageID)
	return &d, err
}

func mentionsJSON(m []string) string {
	if len(m) == 0 {
		return ""
	}
	b, _ := json.Marshal(m)
	return string(b)
}

func (s *Store) MarkSent(ctx context.Context, d *Delivery, providerID string) error {
	r, err := s.DB.ExecContext(ctx, `UPDATE deliveries SET status='sent', provider_message_id=?, sent_at=?, last_error=NULL, locked_until=NULL WHERE id=? AND status='sending'`,
		providerID, Now(), d.ID)
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n > 0 {
		s.enqueueDeliveryCallback(ctx, s.DB, d.ID, "delivery.sent")
	}
	return s.RefreshMessage(ctx, d.MessageID)
}

func (s *Store) MarkRetry(ctx context.Context, d *Delivery, errMsg string, next time.Time) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE deliveries SET status='queued', last_error=?, next_attempt_at=?, locked_until=NULL WHERE id=? AND status='sending'`,
		errMsg, TS(next), d.ID)
	return err
}

func (s *Store) MarkFailed(ctx context.Context, d *Delivery, errMsg string) error {
	r, err := s.DB.ExecContext(ctx, `UPDATE deliveries SET status='failed', last_error=?, locked_until=NULL WHERE id=? AND status='sending'`, errMsg, d.ID)
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n > 0 {
		s.enqueueDeliveryCallback(ctx, s.DB, d.ID, "delivery.failed")
	}
	return s.RefreshMessage(ctx, d.MessageID)
}

func (s *Store) MarkSkipped(ctx context.Context, d *Delivery, reason string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE deliveries SET status='skipped', last_error=?, locked_until=NULL WHERE id=?`, reason, d.ID)
	if err != nil {
		return err
	}
	s.enqueueDeliveryCallback(ctx, s.DB, d.ID, "delivery.skipped")
	return s.RefreshMessage(ctx, d.MessageID)
}

func (s *Store) CountSentSince(ctx context.Context, channel string, since time.Time) (int, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM deliveries WHERE channel=? AND sent_at>=?`, channel, TS(since)).Scan(&n)
	return n, err
}

// SentBySession menghitung pengiriman sejak waktu tertentu per sesi WAHA (kosong = sesi bawaan).
func (s *Store) SentBySession(ctx context.Context, channel string, since time.Time) (map[string]int, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT session, COUNT(*) FROM deliveries WHERE channel=? AND sent_at>=? GROUP BY session`, channel, TS(since))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var n string
		var c int
		if err := rows.Scan(&n, &c); err != nil {
			return nil, err
		}
		out[n] = c
	}
	return out, rows.Err()
}

var rank = map[string]int{"queued": 0, "sending": 1, "sent": 2, "delivered": 3, "read": 4}

// ackShortID mengambil id pesan dari id WhatsApp berseri: "true_<chat>_<msgid>" atau, di grup,
// "true_<grup>@g.us_<msgid>_<peserta>". Segmen terakhir di grup adalah JID peserta (sama untuk
// semua pesan dari akun itu), jadi yang dipakai selalu segmen ketiga.
func ackShortID(providerID string) string {
	parts := strings.Split(providerID, "_")
	if len(parts) >= 3 && (parts[0] == "true" || parts[0] == "false") {
		return parts[2]
	}
	if strings.Contains(providerID, "@") {
		return providerID // bentuk tak dikenal yang memuat JID: jangan tebak dari segmen terakhir
	}
	if i := strings.LastIndex(providerID, "_"); i >= 0 {
		return providerID[i+1:]
	}
	return providerID
}

// Ack memperbarui status dari event provider (hanya maju; failed hanya dari sending/sent).
func (s *Store) Ack(ctx context.Context, providerID, status, raw string) (bool, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var id, cur, mid string
	short := ackShortID(providerID)
	err = tx.QueryRowContext(ctx, `SELECT id,status,message_id FROM deliveries WHERE provider_message_id=? LIMIT 1`, providerID).Scan(&id, &cur, &mid)
	if errors.Is(err, sql.ErrNoRows) && short != "" && !strings.Contains(short, "@") {
		// WAHA bisa mengirim id panjang (true_628..@c.us_XXXX) vs id pendek di respons kirim
		esc := strings.NewReplacer("%", "", "_", "").Replace(short)
		err = tx.QueryRowContext(ctx, `SELECT id,status,message_id FROM deliveries WHERE provider_message_id=? OR provider_message_id LIKE ? ESCAPE '\' OR provider_message_id LIKE ? ESCAPE '\' LIMIT 1`,
			short, "%\\_"+esc, "%\\_"+esc+"\\_%").Scan(&id, &cur, &mid)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	_, _ = tx.ExecContext(ctx, `INSERT INTO delivery_events(id,delivery_id,kind,payload,created_at) VALUES(?,?,?,?,?)`, NewID(), id, "ack:"+status, raw, Now())
	now := Now()
	changed := false
	switch {
	case status == "failed" && (cur == "sending" || cur == "sent"):
		_, err = tx.ExecContext(ctx, `UPDATE deliveries SET status='failed', last_error='ack error dari provider' WHERE id=?`, id)
		changed = true
	case status == "sent" || status == "delivered" || status == "read":
		if rank[status] > rank[cur] {
			changed = true
			col := map[string]string{"sent": "sent_at", "delivered": "delivered_at", "read": "read_at"}[status]
			_, err = tx.ExecContext(ctx, `UPDATE deliveries SET status=?, `+col+`=COALESCE(`+col+`,?) WHERE id=?`, status, now, id)
			// ack read yang melompati delivered tetap mengisi delivered_at
			if err == nil && status == "read" {
				_, err = tx.ExecContext(ctx, `UPDATE deliveries SET delivered_at=COALESCE(delivered_at,?) WHERE id=?`, now, id)
			}
		}
	}
	if err != nil {
		return false, err
	}
	if changed {
		s.enqueueDeliveryCallback(ctx, tx, id, "delivery."+status)
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, s.RefreshMessage(ctx, mid)
}

func (s *Store) AddEvent(ctx context.Context, deliveryID, kind, payload string) {
	_, _ = s.DB.ExecContext(ctx, `INSERT INTO delivery_events(id,delivery_id,kind,payload,created_at) VALUES(?,?,?,?,?)`, NewID(), deliveryID, kind, payload, Now())
}

// ---------- opt-out ----------

// Alasan opt-out (kolom optouts.reason).
const (
	OptOutUnsubscribe = "unsubscribe" // link berhenti berlangganan
	OptOutStop        = "stop"        // balasan "stop" di WhatsApp
	OptOutBounce      = "bounce"      // hard bounce email
	OptOutManual      = "manual"      // ditambahkan operator/API
)

// AddOptOut mencatat alamat yang tidak boleh dikirimi lagi dan melewati antrean yang belum terkirim ke alamat itu.
func (s *Store) AddOptOut(ctx context.Context, channel, address, reason string) error {
	if reason == "" {
		reason = OptOutUnsubscribe
	}
	_, err := s.DB.ExecContext(ctx, `INSERT OR IGNORE INTO optouts(channel,address,created_at,reason) VALUES(?,?,?,?)`, channel, address, Now(), reason)
	if err != nil {
		return err
	}
	// batalkan antrean yang belum terkirim ke alamat ini
	rows, err := s.DB.QueryContext(ctx, `UPDATE deliveries SET status='skipped', last_error='opted_out' WHERE channel=? AND address=? AND status='queued' RETURNING id, message_id`, channel, address)
	if err != nil {
		return err
	}
	var ids, mids []string
	var iterErr error
	for rows.Next() {
		var id, mid string
		if iterErr = rows.Scan(&id, &mid); iterErr != nil {
			break
		}
		ids, mids = append(ids, id), append(mids, mid)
	}
	if iterErr == nil {
		iterErr = rows.Err()
	}
	if err := rows.Close(); err != nil && iterErr == nil {
		iterErr = err
	}
	for i, id := range ids {
		s.enqueueDeliveryCallback(ctx, s.DB, id, "delivery.skipped")
		_ = s.RefreshMessage(ctx, mids[i])
	}
	if iterErr != nil {
		// UPDATE ... RETURNING sudah menerapkan semua perubahan walau pembacaan hasilnya terputus:
		// segarkan status semua broadcast yang punya delivery ke alamat ini yang dilewati karena opt-out,
		// supaya tidak tertahan di 'processing' (RefreshMessage idempoten).
		if r2, err := s.DB.QueryContext(context.WithoutCancel(ctx), `SELECT DISTINCT message_id FROM deliveries WHERE channel=? AND address=? AND status='skipped' AND last_error='opted_out'`, channel, address); err == nil {
			var all []string
			for r2.Next() {
				var mid string
				if r2.Scan(&mid) == nil {
					all = append(all, mid)
				}
			}
			if e := r2.Err(); e != nil {
				iterErr = errors.Join(iterErr, e)
			}
			_ = r2.Close()
			for _, mid := range all {
				_ = s.RefreshMessage(context.WithoutCancel(ctx), mid)
			}
		}
		return fmt.Errorf("opt-out: membaca delivery yang dilewati: %w", iterErr)
	}
	return nil
}

func (s *Store) OptedOut(ctx context.Context, channel, address string) bool {
	var n int
	_ = s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM optouts WHERE channel=? AND address=?`, channel, address).Scan(&n)
	return n > 0
}

// ---------- api keys ----------

func HashKey(k string) string { h := sha256.Sum256([]byte(k)); return hex.EncodeToString(h[:]) }

type APIKey struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Prefix     string `json:"prefix,omitempty"`
	CreatedAt  string `json:"created_at"`
	LastUsedAt string `json:"last_used_at,omitempty"`
	RevokedAt  string `json:"revoked_at,omitempty"`
	Copyable   bool   `json:"copyable"` // key utuh tersimpan terenkripsi
}

var ErrKeyNameTaken = errors.New("nama API key sudah dipakai key aktif lain")

// CreateAPIKey membuat key baru; key asli hanya dikembalikan sekali (yang disimpan hash-nya).
func (s *Store) CreateAPIKey(ctx context.Context, name string) (string, *APIKey, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 64 {
		return "", nil, errors.New("nama API key wajib (maks 64 karakter)")
	}
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	key := "sk_" + hex.EncodeToString(b)
	k := &APIKey{ID: NewID(), Name: name, Prefix: key[:11], CreatedAt: Now()}
	k.Copyable = s.aead != nil
	_, err := s.DB.ExecContext(ctx, `INSERT INTO api_keys(id,name,key_hash,key_enc,prefix,created_at) VALUES(?,?,?,?,?,?)`,
		k.ID, k.Name, HashKey(key), s.sealKey(key), k.Prefix, k.CreatedAt)
	if err != nil && strings.Contains(err.Error(), "UNIQUE") {
		return "", nil, ErrKeyNameTaken
	}
	return key, k, err
}

// APIKeyName memvalidasi key (aktif) dan mencatat last_used_at (maks 1×/menit).
func (s *Store) APIKeyName(ctx context.Context, key string) (string, bool) {
	var id, n string
	err := s.DB.QueryRowContext(ctx, `SELECT id, name FROM api_keys WHERE key_hash=? AND revoked_at IS NULL`, HashKey(key)).Scan(&id, &n)
	if err != nil {
		return "", false
	}
	now := time.Now()
	_, _ = s.DB.ExecContext(ctx, `UPDATE api_keys SET last_used_at=? WHERE id=? AND (last_used_at IS NULL OR last_used_at<?)`,
		TS(now), id, TS(now.Add(-time.Minute)))
	return n, true
}

// ListAPIKeys: semua key aktif, terbaru di atas (key yang dicabut sudah dihapus).
func (s *Store) ListAPIKeys(ctx context.Context) ([]APIKey, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, name, COALESCE(prefix,''), created_at, COALESCE(last_used_at,''), COALESCE(revoked_at,''), key_enc IS NOT NULL
		FROM api_keys WHERE revoked_at IS NULL ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []APIKey{}
	for rows.Next() {
		var k APIKey
		if err := rows.Scan(&k.ID, &k.Name, &k.Prefix, &k.CreatedAt, &k.LastUsedAt, &k.RevokedAt, &k.Copyable); err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

// RevokeAPIKey mencabut key berdasarkan id atau nama: barisnya langsung dihapus permanen.
func (s *Store) RevokeAPIKey(ctx context.Context, idOrName string) (*APIKey, error) {
	var k APIKey
	err := s.DB.QueryRowContext(ctx, `DELETE FROM api_keys WHERE (id=? OR name=?) AND revoked_at IS NULL
		RETURNING id, name, COALESCE(prefix,''), created_at, COALESCE(last_used_at,'')`, idOrName, idOrName).
		Scan(&k.ID, &k.Name, &k.Prefix, &k.CreatedAt, &k.LastUsedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &k, err
}

const settingKeyBootstrapped = "api_key_bootstrapped"

// EnsureFirstAPIKey membuat key "default" hanya sekali seumur database: bila semua key
// kemudian dicabut (dan terhapus), key tidak dibuat ulang otomatis saat restart.
func (s *Store) EnsureFirstAPIKey(ctx context.Context) (string, bool, error) {
	if _, ok := s.Setting(ctx, settingKeyBootstrapped); ok {
		return "", false, nil
	}
	var n int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM api_keys`).Scan(&n); err != nil {
		return "", false, err
	}
	var key string
	if n == 0 {
		k, _, err := s.CreateAPIKey(ctx, "default")
		if err != nil {
			return "", false, err
		}
		key = k
	}
	return key, key != "", s.SetSetting(ctx, settingKeyBootstrapped, "1")
}

// ---------- ops ----------

type QueueStat struct {
	Queued        int `json:"queued"`
	Sending       int `json:"sending"`
	OldestAgeSecs int `json:"oldest_age_seconds"`
}

func (s *Store) QueueStats(ctx context.Context) (map[string]QueueStat, error) {
	out := map[string]QueueStat{"wa": {}, "email": {}}
	rows, err := s.DB.QueryContext(ctx, `SELECT channel, COALESCE(SUM(status='queued'),0), COALESCE(SUM(status='sending'),0),
		COALESCE(MIN(CASE WHEN status='queued' AND next_attempt_at<=? THEN next_attempt_at END),'') FROM deliveries
		WHERE status IN ('queued','sending') GROUP BY channel`, Now())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var ch, oldest string
		var q QueueStat
		if err := rows.Scan(&ch, &q.Queued, &q.Sending, &oldest); err != nil {
			return nil, err
		}
		if t, err := time.Parse(tsFmt, oldest); err == nil {
			q.OldestAgeSecs = int(time.Since(t).Seconds())
		}
		out[ch] = q
	}
	return out, rows.Err()
}

// QueueDashboard: ringkasan antrean untuk dashboard monitoring.
type QueueDashboard struct {
	ByStatus   map[string]map[string]int `json:"by_status"` // channel → status → jumlah (24 jam terakhir + yang masih aktif)
	Retrying   map[string]int            `json:"retrying"`  // queued dengan attempt_count > 0
	Hourly     []HourBucket              `json:"hourly"`    // 24 jam terakhir, terlama dulu
	AvgSendSec map[string]float64        `json:"avg_send_seconds"`
	Queue      map[string]QueueStat      `json:"queue"`
	TopErrors  []ErrorCount              `json:"top_errors"`
}

type HourBucket struct {
	Hour   string `json:"hour"`
	Sent   int    `json:"sent"`
	Failed int    `json:"failed"`
}

type ErrorCount struct {
	Error string `json:"error"`
	Count int    `json:"count"`
}

func (s *Store) QueueDashboard(ctx context.Context) (*QueueDashboard, error) {
	d := &QueueDashboard{ByStatus: map[string]map[string]int{"wa": {}, "email": {}},
		Retrying: map[string]int{"wa": 0, "email": 0}, AvgSendSec: map[string]float64{}}
	since := TS(time.Now().Add(-24 * time.Hour))

	q, err := s.QueueStats(ctx)
	if err != nil {
		return nil, err
	}
	d.Queue = q

	rows, err := s.DB.QueryContext(ctx, `SELECT channel, status, COUNT(*) FROM deliveries
		WHERE created_at>=? OR status IN ('queued','sending') GROUP BY channel, status`, since)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var ch, st string
		var n int
		if err := rows.Scan(&ch, &st, &n); err != nil {
			rows.Close()
			return nil, err
		}
		if d.ByStatus[ch] == nil {
			d.ByStatus[ch] = map[string]int{}
		}
		d.ByStatus[ch][st] = n
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}

	rows, err = s.DB.QueryContext(ctx, `SELECT channel, COUNT(*) FROM deliveries WHERE status='queued' AND attempt_count>0 GROUP BY channel`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var ch string
		var n int
		if err := rows.Scan(&ch, &n); err != nil {
			rows.Close()
			return nil, err
		}
		d.Retrying[ch] = n
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}

	// rata-rata waktu dari dibuat → terkirim (detik), 24 jam terakhir
	rows, err = s.DB.QueryContext(ctx, `SELECT channel, AVG((julianday(sent_at)-julianday(created_at))*86400.0)
		FROM deliveries WHERE sent_at IS NOT NULL AND sent_at>=? GROUP BY channel`, since)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var ch string
		var avg sql.NullFloat64
		if err := rows.Scan(&ch, &avg); err != nil {
			rows.Close()
			return nil, err
		}
		d.AvgSendSec[ch] = avg.Float64
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}

	// throughput per jam
	start := time.Now().UTC().Truncate(time.Hour).Add(-23 * time.Hour)
	for i := 0; i < 24; i++ {
		h := start.Add(time.Duration(i) * time.Hour).Format("2006-01-02T15")
		d.Hourly = append(d.Hourly, HourBucket{Hour: h})
	}
	idx := map[string]int{}
	for i, b := range d.Hourly {
		idx[b.Hour] = i
	}
	rows, err = s.DB.QueryContext(ctx, `SELECT substr(sent_at,1,13), COUNT(*) FROM deliveries WHERE sent_at>=? GROUP BY 1`, TS(start))
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var h string
		var n int
		if err := rows.Scan(&h, &n); err != nil {
			rows.Close()
			return nil, err
		}
		if i, ok := idx[h]; ok {
			d.Hourly[i].Sent = n
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	rows, err = s.DB.QueryContext(ctx, `SELECT substr(created_at,1,13), COUNT(*) FROM deliveries WHERE status='failed' AND created_at>=? GROUP BY 1`, TS(start))
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var h string
		var n int
		if err := rows.Scan(&h, &n); err != nil {
			rows.Close()
			return nil, err
		}
		if i, ok := idx[h]; ok {
			d.Hourly[i].Failed = n
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}

	d.TopErrors = []ErrorCount{}
	rows, err = s.DB.QueryContext(ctx, `SELECT substr(last_error,1,120), COUNT(*) FROM deliveries
		WHERE status='failed' AND last_error IS NOT NULL AND last_error<>'' AND created_at>=?
		GROUP BY 1 ORDER BY 2 DESC LIMIT 5`, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var e ErrorCount
		if err := rows.Scan(&e.Error, &e.Count); err != nil {
			return nil, err
		}
		d.TopErrors = append(d.TopErrors, e)
	}
	return d, rows.Err()
}

// Purge menghapus data lama sesuai retensi (deliveries/events 90 hari, messages 1 tahun).
func (s *Store) Purge(ctx context.Context) error {
	d90 := TS(time.Now().AddDate(0, 0, -90))
	y1 := TS(time.Now().AddDate(-1, 0, 0))
	for _, q := range []struct {
		sql string
		arg string
	}{
		{`DELETE FROM delivery_events WHERE created_at<?`, d90},
		{`DELETE FROM callbacks WHERE created_at<? AND status<>'pending'`, d90},
		{`DELETE FROM deliveries WHERE created_at<? AND status NOT IN ('queued','sending')`, d90},
		{`DELETE FROM messages WHERE created_at<? AND id NOT IN (SELECT message_id FROM deliveries)`, y1},
	} {
		if _, err := s.DB.ExecContext(ctx, q.sql, q.arg); err != nil {
			return fmt.Errorf("purge: %w", err)
		}
	}
	return nil
}

func nullIf(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// Setting membaca pengaturan; ok=false bila belum pernah diatur.
func (s *Store) Setting(ctx context.Context, key string) (string, bool) {
	var v string
	if err := s.DB.QueryRowContext(ctx, `SELECT value FROM settings WHERE key=?`, key).Scan(&v); err != nil {
		return "", false
	}
	return v, true
}

func (s *Store) SetSetting(ctx context.Context, key, value string) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO settings(key,value,updated_at) VALUES(?,?,?)
		ON CONFLICT(key) DO UPDATE SET value=excluded.value, updated_at=excluded.updated_at`, key, value, Now())
	return err
}

const SettingWADailyLimit = "wa_daily_limit"

// WADailyLimit: batas kirim WA per sesi per hari; pengaturan UI menimpa nilai bawaan (env).
func (s *Store) WADailyLimit(ctx context.Context, def int) int {
	if v, ok := s.Setting(ctx, SettingWADailyLimit); ok {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			return n
		}
	}
	return def
}
