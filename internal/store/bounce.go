package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// ---------- opt-out ----------

type OptOut struct {
	Channel   string `json:"channel"`
	Address   string `json:"address"`
	Reason    string `json:"reason"`
	CreatedAt string `json:"created_at"`
}

// ListOptOuts: daftar opt-out (terbaru dulu), filter kanal/alasan dan pencarian alamat.
func (s *Store) ListOptOuts(ctx context.Context, channel, reason, q string, limit, offset int) ([]OptOut, int, error) {
	var where []string
	var args []any
	if channel != "" {
		where, args = append(where, "channel=?"), append(args, channel)
	}
	if reason != "" {
		where, args = append(where, "reason=?"), append(args, reason)
	}
	if q = strings.TrimSpace(q); q != "" {
		where, args = append(where, `address LIKE ? ESCAPE '\'`), append(args, "%"+likeEscape(strings.ToLower(q))+"%")
	}
	w := ""
	if len(where) > 0 {
		w = " WHERE " + strings.Join(where, " AND ")
	}
	var total int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM optouts`+w, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT channel,address,reason,created_at FROM optouts`+w+` ORDER BY created_at DESC LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []OptOut{}
	for rows.Next() {
		var o OptOut
		if err := rows.Scan(&o.Channel, &o.Address, &o.Reason, &o.CreatedAt); err != nil {
			return nil, 0, err
		}
		out = append(out, o)
	}
	return out, total, rows.Err()
}

// RemoveOptOut mengizinkan alamat dikirimi lagi (mis. alamat bounce yang sudah diperbaiki).
func (s *Store) RemoveOptOut(ctx context.Context, channel, address string) error {
	r, err := s.DB.ExecContext(ctx, `DELETE FROM optouts WHERE channel=? AND address=?`, channel, address)
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// OptOutSet: alamat yang opt-out di antara addrs (satu query untuk banyak alamat).
func (s *Store) OptOutSet(ctx context.Context, channel string, addrs []string) (map[string]string, error) {
	out := map[string]string{}
	for len(addrs) > 0 {
		n := min(len(addrs), 500)
		args := []any{channel}
		for _, a := range addrs[:n] {
			args = append(args, a)
		}
		rows, err := s.DB.QueryContext(ctx, `SELECT address, reason FROM optouts WHERE channel=? AND address IN (?`+strings.Repeat(",?", n-1)+`)`, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var a, r string
			if err := rows.Scan(&a, &r); err != nil {
				rows.Close()
				return nil, err
			}
			out[a] = r
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
		addrs = addrs[n:]
	}
	return out, nil
}

// ---------- bounce email ----------

// Bounce: laporan bounce untuk satu alamat email.
type Bounce struct {
	MessageID string // Message-ID email asli (provider_message_id), boleh kosong
	Address   string // alamat penerima yang bounce (huruf kecil)
	Kind      string // hard | soft
	Reason    string // mis. "5.1.1 user unknown"
}

// BounceResult: delivery yang cocok (bila ada) dan apakah alamatnya kini opt-out.
type BounceResult struct {
	DeliveryID string `json:"delivery_id,omitempty"`
	MessageID  string `json:"message_id,omitempty"`
	Address    string `json:"address"`
	Kind       string `json:"kind"`
	Suppressed bool   `json:"suppressed"`
}

// RecordBounce mencatat bounce asinkron (DSN / laporan penyedia email).
//
// Delivery dicari lewat Message-ID. Tanpa Message-ID yang cocok, delivery hanya dipilih lewat alamat bila
// dalam 30 hari terakhir tepat SATU email terkirim ke alamat itu; bila lebih, tidak diketahui broadcast mana
// yang bounce, jadi status delivery tidak diubah (hard bounce tetap membuat alamatnya opt-out).
// Hard bounce: delivery menjadi failed (bounce=hard) dan alamat otomatis masuk opt-out (reason=bounce),
// sehingga broadcast berikutnya melewatinya. Soft bounce hanya dicatat (bounce=soft) tanpa mengubah status.
func (s *Store) RecordBounce(ctx context.Context, b Bounce) (*BounceResult, error) {
	b.Address = strings.ToLower(strings.TrimSpace(b.Address))
	if b.Kind != "soft" {
		b.Kind = "hard"
	}
	res := &BounceResult{Address: b.Address, Kind: b.Kind}
	var id, mid, addr, cur string
	err := sql.ErrNoRows
	if mID := strings.Trim(strings.TrimSpace(b.MessageID), "<>"); mID != "" {
		err = s.DB.QueryRowContext(ctx, `SELECT id, message_id, address, status FROM deliveries WHERE channel='email' AND provider_message_id IN (?,?) LIMIT 1`,
			"<"+mID+">", mID).Scan(&id, &mid, &addr, &cur)
	}
	if errors.Is(err, sql.ErrNoRows) && b.Address != "" {
		id, mid, addr, cur, err = s.soleRecentDelivery(ctx, b.Address)
	}
	switch {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return nil, err
	default:
		res.DeliveryID, res.MessageID = id, mid
		if b.Address == "" {
			b.Address, res.Address = addr, addr
		}
		if err := s.applyBounce(ctx, id, mid, cur, b.Kind, b.Reason); err != nil {
			return nil, err
		}
	}
	if b.Kind == "hard" && b.Address != "" {
		if err := s.AddOptOut(ctx, "email", b.Address, OptOutBounce); err != nil {
			return nil, err
		}
		res.Suppressed = true
	}
	return res, nil
}

// soleRecentDelivery: satu-satunya delivery email terkirim ke addr dalam 30 hari; sql.ErrNoRows bila
// tidak ada atau ambigu (lebih dari satu).
func (s *Store) soleRecentDelivery(ctx context.Context, addr string) (id, mid, a, cur string, err error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, message_id, address, status FROM deliveries
		WHERE channel='email' AND address=? AND sent_at IS NOT NULL AND sent_at>=? ORDER BY sent_at DESC LIMIT 2`,
		addr, TS(time.Now().AddDate(0, 0, -30)))
	if err != nil {
		return
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		if n++; n == 1 {
			if err = rows.Scan(&id, &mid, &a, &cur); err != nil {
				return
			}
		}
	}
	if err = rows.Err(); err != nil {
		return
	}
	if n != 1 {
		return "", "", "", "", sql.ErrNoRows
	}
	return
}

// MarkBounced: penolakan permanen langsung saat kirim (mis. RCPT TO dibalas 550 5.1.1). Delivery yang
// sedang dikirim menjadi failed dengan bounce=hard dan alamatnya otomatis opt-out.
func (s *Store) MarkBounced(ctx context.Context, d *Delivery, reason string) error {
	if err := s.applyBounce(ctx, d.ID, d.MessageID, "sending", "hard", reason); err != nil {
		return err
	}
	return s.AddOptOut(ctx, d.Channel, d.Address, OptOutBounce)
}

func (s *Store) applyBounce(ctx context.Context, id, mid, cur, kind, reason string) error {
	now := Now()
	msg := "bounce (" + kind + ")"
	if reason = strings.TrimSpace(reason); reason != "" {
		msg += ": " + truncateStr(reason, 300)
	}
	var err error
	if kind == "hard" && cur != "skipped" && cur != "cancelled" {
		// guard status=cur: bila delivery sudah berubah sejak dibaca (mis. worker lain), jangan menimpanya
		r, e := s.DB.ExecContext(ctx, `UPDATE deliveries SET status='failed', bounce='hard', bounced_at=?, last_error=?, locked_until=NULL WHERE id=? AND status=?`, now, msg, id, cur)
		if e != nil {
			return e
		}
		if n, _ := r.RowsAffected(); n == 0 {
			return nil
		}
		// delivery menjadi failed: konsumen callback yang menunggu delivery.sent/failed tetap menerima event akhir
		s.enqueueDeliveryCallback(ctx, s.DB, id, "delivery.failed")
	} else {
		// soft bounce (atau delivery yang sudah dilewati): catat saja, jangan turunkan status / timpa hard
		_, err = s.DB.ExecContext(ctx, `UPDATE deliveries SET bounce=CASE WHEN bounce='hard' THEN 'hard' ELSE ? END, bounced_at=COALESCE(bounced_at,?) WHERE id=?`, kind, now, id)
	}
	if err != nil {
		return err
	}
	s.AddEvent(ctx, id, "bounce:"+kind, reason)
	s.enqueueDeliveryCallback(ctx, s.DB, id, "delivery.bounced")
	return s.RefreshMessage(ctx, mid)
}

func truncateStr(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
