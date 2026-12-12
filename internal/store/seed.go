package store

import (
	"context"
	"fmt"
	"math"
	"math/rand"
	"time"
)

// SeedSource menandai message hasil seeder agar bisa dihapus lagi tanpa menyentuh data asli.
const SeedSource = "seed"

// ClearSeed menghapus semua data demo (message source='seed' beserta delivery & event-nya).
func (s *Store) ClearSeed(ctx context.Context) (int, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	sub := `(SELECT id FROM messages WHERE source=?)`
	for _, q := range []string{
		`DELETE FROM delivery_events WHERE delivery_id IN (SELECT id FROM deliveries WHERE message_id IN ` + sub + `)`,
		`DELETE FROM callbacks WHERE message_id IN ` + sub,
		`DELETE FROM deliveries WHERE message_id IN ` + sub,
	} {
		if _, err := tx.ExecContext(ctx, q, SeedSource); err != nil {
			return 0, err
		}
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM messages WHERE source=?`, SeedSource)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), tx.Commit()
}

var seedErrors = map[string][]string{
	"wa":    {"waha: nomor tidak terdaftar di WhatsApp", "waha: session timeout", "waha: 429 terlalu banyak permintaan"},
	"email": {"smtp: 550 mailbox tidak ditemukan", "smtp: dial tcp: i/o timeout"},
}

// SeedDemo mengisi data riwayat untuk 24 jam terakhir (jendela yang sama dengan grafik dashboard,
// per jam UTC), agar grafik & statistik terisi. Jam di `loc` hanya menentukan bentuk kurva beban
// (puncak ±10.00 dan ±15.00 waktu `loc`). Hanya status akhir (tidak ada 'queued'/'sending'),
// sehingga worker tidak pernah mengirim apa pun dari data ini. Hasil deterministik (seed tetap).
// Data seeder sebelumnya dihapus dulu, jadi aman dijalankan berulang.
func (s *Store) SeedDemo(ctx context.Context, now time.Time, loc *time.Location) (messages, deliveries int, err error) {
	if _, err = s.ClearSeed(ctx); err != nil {
		return
	}
	rng := rand.New(rand.NewSource(20261210))
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return
	}
	defer tx.Rollback()
	insM, err := tx.PrepareContext(ctx, `INSERT INTO messages(id,source,created_by,channels,subject,body,format,status,created_at) VALUES(?,?,?,?,?,?,?,?,?)`)
	if err != nil {
		return
	}
	defer insM.Close()
	insD, err := tx.PrepareContext(ctx, `INSERT INTO deliveries(id,message_id,name,channel,address,session,subject,format,rendered_body,status,
		attempt_count,first_attempt_at,last_error,provider_message_id,sent_at,delivered_at,read_at,created_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`)
	if err != nil {
		return
	}
	defer insD.Close()

	base := now.UTC().Truncate(time.Hour).Add(-23 * time.Hour)
	for i := 0; i < 24; i++ {
		start := base.Add(time.Duration(i) * time.Hour)
		h := start.In(loc).Hour()
		// kurva beban: puncak sekitar jam 10 dan 15, sepi di malam hari
		load := 0.15 + math.Exp(-math.Pow(float64(h)-10, 2)/8) + 0.8*math.Exp(-math.Pow(float64(h)-15, 2)/6)
		for _, ch := range []string{"wa", "email"} {
			n := int(load * map[string]float64{"wa": 40, "email": 55}[ch] * (0.8 + 0.4*rng.Float64()))
			if n == 0 {
				continue
			}
			mid := NewID()
			created := start.Add(time.Duration(rng.Intn(20)) * time.Minute)
			msgStatus := "completed"
			if err = func() error {
				_, e := insM.ExecContext(ctx, mid, SeedSource, "seeder", fmt.Sprintf(`["%s"]`, ch), fmt.Sprintf("Data demo %02d:00", h), "Halo {{name}}", "text", msgStatus, TS(created))
				return e
			}(); err != nil {
				return
			}
			messages++
			for i := 0; i < n; i++ {
				t := start.Add(time.Duration(rng.Int63n(int64(time.Hour))))
				if t.After(now) {
					t = now.Add(-time.Second)
				}
				addr := fmt.Sprintf("seed%d.%d@seed.invalid", h, i)
				session := ""
				lat := 100 + rng.Intn(1900) // email: 0,1–2 dtk
				if ch == "wa" {
					addr = fmt.Sprintf("62800%02d%05d", h, i)
					session = "default"
					lat = 2000 + rng.Intn(6000) // WA: 2–8 dtk (jeda anti-ban)
				}
				var status, lastErr string
				var sent, deliv, read any
				attempts := 1
				r := rng.Float64()
				switch {
				case r < 0.07: // gagal (kadang setelah retry)
					status = "failed"
					lastErr = seedErrors[ch][rng.Intn(len(seedErrors[ch]))]
					attempts = 1 + rng.Intn(3)
				case r < 0.09:
					status = "cancelled"
					attempts = 0
				default:
					status = "sent"
					st := t.Add(time.Duration(lat) * time.Millisecond)
					sent = TS(st)
					if ch == "wa" {
						switch d := rng.Float64(); {
						case d < 0.55:
							status = "read"
							deliv, read = TS(st.Add(5*time.Second)), TS(st.Add(time.Duration(1+rng.Intn(30))*time.Minute))
						case d < 0.9:
							status = "delivered"
							deliv = TS(st.Add(5 * time.Second))
						}
					}
				}
				var first, prov any
				if attempts > 0 {
					first = TS(t)
				}
				if sent != nil {
					prov = NewID()
				}
				if _, err = insD.ExecContext(ctx, NewID(), mid, fmt.Sprintf("Penerima %d", i+1), ch, addr, session, "Data demo", "text", "Halo",
					status, attempts, first, nullIf(lastErr), prov, sent, deliv, read, TS(t)); err != nil {
					return
				}
				deliveries++
			}
		}
	}
	err = tx.Commit()
	return
}
