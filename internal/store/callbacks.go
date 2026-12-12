package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// Callback: satu event status yang dikirim (POST JSON) ke callback_url broadcast.
//
// Event:
//
//	delivery.sent | delivery.delivered | delivery.read | delivery.failed | delivery.skipped | delivery.bounced
//	message.completed | message.partial | message.cancelled
type Callback struct {
	ID            string          `json:"id"`
	MessageID     string          `json:"message_id"`
	DeliveryID    string          `json:"delivery_id,omitempty"`
	URL           string          `json:"url"`
	Event         string          `json:"event"`
	Payload       json.RawMessage `json:"payload"`
	Status        string          `json:"status"` // pending | done | failed
	AttemptCount  int             `json:"attempt_count"`
	NextAttemptAt string          `json:"next_attempt_at,omitempty"`
	LastError     string          `json:"last_error,omitempty"`
	ResponseCode  int             `json:"response_code,omitempty"`
	CreatedAt     string          `json:"created_at"`
	DoneAt        string          `json:"done_at,omitempty"`
}

type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// enqueueDeliveryCallback mengantre event delivery bila broadcast-nya punya callback_url.
// Payload diambil dari keadaan delivery saat ini (satu statement, tanpa query tambahan bila tanpa callback).
// Gagal mengantre callback tidak boleh menggagalkan perubahan status, jadi error diabaikan.
func (s *Store) enqueueDeliveryCallback(ctx context.Context, ex execer, deliveryID, event string) {
	now := Now()
	_, _ = ex.ExecContext(ctx, `INSERT INTO callbacks(id,message_id,delivery_id,url,event,payload,status,next_attempt_at,created_at)
		SELECT ?, d.message_id, d.id, m.callback_url, ?, json_object(
			'event', ?, 'timestamp', ?, 'message_id', d.message_id, 'delivery_id', d.id,
			'channel', d.channel, 'address', d.address, 'name', d.name, 'contact_id', COALESCE(d.contact_id,''),
			'status', d.status, 'attempt', d.attempt_count, 'error', COALESCE(d.last_error,''),
			'provider_message_id', COALESCE(d.provider_message_id,''), 'bounce', d.bounce,
			'sent_at', COALESCE(d.sent_at,''), 'delivered_at', COALESCE(d.delivered_at,''), 'read_at', COALESCE(d.read_at,'')),
			'pending', ?, ?
		FROM deliveries d JOIN messages m ON m.id = d.message_id
		WHERE d.id = ? AND COALESCE(m.callback_url,'') <> ''`,
		NewID(), event, event, now, now, now, deliveryID)
}

// enqueueMessageCallback: event status akhir broadcast (completed/partial/cancelled) beserta ringkasan jumlah.
func (s *Store) enqueueMessageCallback(ctx context.Context, msgID, url, status string) error {
	c, err := s.counts(ctx, []string{msgID})
	if err != nil {
		return err
	}
	counts := c[msgID]
	if counts == nil {
		counts = map[string]map[string]int{}
	}
	now := Now()
	event := "message." + status
	b, _ := json.Marshal(map[string]any{"event": event, "timestamp": now, "message_id": msgID, "status": status, "counts": counts})
	_, err = s.DB.ExecContext(ctx, `INSERT INTO callbacks(id,message_id,url,event,payload,status,next_attempt_at,created_at) VALUES(?,?,?,?,?,'pending',?,?)`,
		NewID(), msgID, url, event, string(b), now, now)
	return err
}

// ClaimCallback mengambil satu callback siap kirim. Lease = next_attempt_at dimajukan sebesar lock,
// jadi callback yang worker-nya mati di tengah jalan otomatis dicoba lagi.
//
// Urutan per broadcast dijaga: callback hanya diambil bila tidak ada callback pending yang lebih awal
// untuk broadcast yang sama (sedang dikirim worker lain atau menunggu retry). Jadi event satu broadcast
// terkirim berurutan walau CALLBACK_WORKERS > 1; broadcast berbeda tetap paralel.
func (s *Store) ClaimCallback(ctx context.Context, lock time.Duration) (*Callback, error) {
	now := time.Now()
	var c Callback
	var payload string
	err := s.DB.QueryRowContext(ctx, `UPDATE callbacks SET attempt_count=attempt_count+1, next_attempt_at=?
		WHERE id=(SELECT c.id FROM callbacks c WHERE c.status='pending' AND c.next_attempt_at<=?
			AND NOT EXISTS (SELECT 1 FROM callbacks p WHERE p.message_id=c.message_id AND p.status='pending' AND p.rowid<c.rowid)
			ORDER BY c.next_attempt_at, c.rowid LIMIT 1)
		RETURNING id, message_id, COALESCE(delivery_id,''), url, event, payload, attempt_count, created_at`,
		TS(now.Add(lock)), TS(now)).Scan(&c.ID, &c.MessageID, &c.DeliveryID, &c.URL, &c.Event, &payload, &c.AttemptCount, &c.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	c.Payload = json.RawMessage(payload)
	c.Status = "pending"
	return &c, nil
}

// MarkCallbackDone: klien membalas 2xx.
func (s *Store) MarkCallbackDone(ctx context.Context, id string, code int) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE callbacks SET status='done', response_code=?, last_error=NULL, done_at=? WHERE id=?`, code, Now(), id)
	return err
}

// MarkCallbackRetry: dicoba lagi pada next; final=true menandai gagal permanen.
func (s *Store) MarkCallbackRetry(ctx context.Context, id string, code int, errMsg string, next time.Time, final bool) error {
	if final {
		_, err := s.DB.ExecContext(ctx, `UPDATE callbacks SET status='failed', response_code=?, last_error=?, done_at=? WHERE id=?`, nullZero(code), errMsg, Now(), id)
		return err
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE callbacks SET response_code=?, last_error=?, next_attempt_at=? WHERE id=?`, nullZero(code), errMsg, TS(next), id)
	return err
}

// ListCallbacks: riwayat callback satu broadcast (terbaru dulu) + jumlah per status.
func (s *Store) ListCallbacks(ctx context.Context, msgID, status string, limit, offset int) ([]Callback, map[string]int, int, error) {
	counts := map[string]int{"pending": 0, "done": 0, "failed": 0}
	rows, err := s.DB.QueryContext(ctx, `SELECT status, COUNT(*) FROM callbacks WHERE message_id=? GROUP BY status`, msgID)
	if err != nil {
		return nil, nil, 0, err
	}
	for rows.Next() {
		var st string
		var n int
		if err := rows.Scan(&st, &n); err != nil {
			rows.Close()
			return nil, nil, 0, err
		}
		counts[st] = n
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, nil, 0, err
	}
	where, args := `message_id=?`, []any{msgID}
	if status != "" {
		where += ` AND status=?`
		args = append(args, status)
	}
	var total int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM callbacks WHERE `+where, args...).Scan(&total); err != nil {
		return nil, nil, 0, err
	}
	rows, err = s.DB.QueryContext(ctx, `SELECT id, message_id, COALESCE(delivery_id,''), url, event, payload, status, attempt_count,
		next_attempt_at, COALESCE(last_error,''), COALESCE(response_code,0), created_at, COALESCE(done_at,'')
		FROM callbacks WHERE `+where+` ORDER BY created_at DESC, rowid DESC LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return nil, nil, 0, err
	}
	defer rows.Close()
	out := []Callback{}
	for rows.Next() {
		var c Callback
		var payload string
		if err := rows.Scan(&c.ID, &c.MessageID, &c.DeliveryID, &c.URL, &c.Event, &payload, &c.Status, &c.AttemptCount,
			&c.NextAttemptAt, &c.LastError, &c.ResponseCode, &c.CreatedAt, &c.DoneAt); err != nil {
			return nil, nil, 0, err
		}
		if c.Status != "pending" {
			c.NextAttemptAt = ""
		}
		c.Payload = json.RawMessage(payload)
		out = append(out, c)
	}
	return out, counts, total, rows.Err()
}

// RetryCallbacks mengantre ulang callback yang gagal permanen untuk satu broadcast.
func (s *Store) RetryCallbacks(ctx context.Context, msgID string) (int64, error) {
	r, err := s.DB.ExecContext(ctx, `UPDATE callbacks SET status='pending', attempt_count=0, next_attempt_at=?, done_at=NULL
		WHERE message_id=? AND status='failed'`, Now(), msgID)
	if err != nil {
		return 0, err
	}
	return r.RowsAffected()
}

func nullZero(n int) any {
	if n == 0 {
		return nil
	}
	return n
}
