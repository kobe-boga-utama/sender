// Package worker: worker per channel (WA, Email) yang mengklaim outbox, membatasi laju, dan me-retry.
package worker

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"math/rand"
	"os"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"

	"sender/internal/config"
	"sender/internal/provider"
	"sender/internal/store"
	"sender/internal/validate"
)

type Worker struct {
	cfg   config.Config
	st    *store.Store
	log   *slog.Logger
	wa    provider.Sender
	email provider.Sender

	// status terakhir sesi WA bawaan, untuk /healthz. Pengiriman tidak memakainya: worker WA
	// memfilter per sesi lewat sessions/workingSessions.
	waStatus atomic.Value // string

	mu       sync.RWMutex
	sessions map[string]string // nama sesi WAHA -> status terakhir
	limitErr atomic.Bool       // hitungan batas harian sedang gagal dibaca (agar log tidak berulang)

	// grace: waktu yang diberikan ke pengiriman yang sedang berjalan saat shutdown, sebelum
	// dihentikan paksa (SHUTDOWN_GRACE_SEC).
	grace time.Duration
	// restartDelay: jeda sebelum goroutine yang panic dijalankan ulang.
	restartDelay time.Duration
}

func New(cfg config.Config, st *store.Store, wa, email provider.Sender, log *slog.Logger) *Worker {
	w := &Worker{cfg: cfg, st: st, wa: wa, email: email, log: log, sessions: map[string]string{},
		grace: cfg.ShutdownGrace, restartDelay: 5 * time.Second}
	w.waStatus.Store("UNKNOWN")
	return w
}

func (w *Worker) WAStatus() string { return w.waStatus.Load().(string) }

// Run memulai semua worker dan blok sampai ctx selesai.
func (w *Worker) Run(ctx context.Context) {
	var wg sync.WaitGroup
	start := func(name string, f func()) { wg.Go(func() { w.supervise(ctx, name, f) }) }

	start("watch-session", func() { w.watchSession(ctx) })
	start("wa", func() {
		w.loop(ctx, loopOpts{channel: "wa", sender: w.wa, pace: w.waPace, sessions: w.workingSessions})
	})

	// satu ticker untuk semua worker email: EMAIL_RATE_PER_SEC adalah laju total, bukan per worker
	tick := time.NewTicker(time.Second / time.Duration(max(1, w.cfg.EmailRate)))
	defer tick.Stop()
	for i := 0; i < max(1, w.cfg.EmailWorkers); i++ {
		start("email", func() { w.loop(ctx, loopOpts{channel: "email", sender: w.email, throttle: tick.C}) })
	}
	start("purge", func() { w.purgeLoop(ctx) })
	start("retention", func() { w.retentionLoop(ctx) })
	start("group-sync", func() { w.groupSyncLoop(ctx) })
	cb := newCallbackClient(w.cfg.CallbackTimeout, w.cfg.CallbackBlockPrivate)
	for i := 0; i < max(1, w.cfg.CallbackWorkers); i++ {
		start("callback", func() { w.callbackLoop(ctx, cb) })
	}
	wg.Wait()
}

// supervise menjalankan f; bila f panic, panic di-log dan f dijalankan ulang setelah jeda,
// sehingga bug di satu goroutine (mis. callback) tidak mematikan pengiriman WA/Email. Jeda: w.restartDelay.
// Berhenti saat f selesai normal atau ctx selesai.
func (w *Worker) supervise(ctx context.Context, name string, f func()) {
	for {
		panicked := func() (p bool) {
			defer func() {
				if r := recover(); r != nil {
					w.log.Error("goroutine worker panic, dijalankan ulang", "goroutine", name, "panic", fmt.Sprint(r), "stack", string(debug.Stack()))
					p = true
				}
			}()
			f()
			return false
		}()
		if !panicked || ctx.Err() != nil {
			return
		}
		sleep(ctx, w.restartDelay)
	}
}

// watchSession memeriksa semua sesi WAHA yang dipakai (bawaan + yang punya antrean).
// Sesi yang bukan WORKING dilewati worker WA tanpa menghambat sesi lain (FR-18).
func (w *Worker) watchSession(ctx context.Context) {
	chk, ok := w.wa.(provider.SessionChecker)
	for ctx.Err() == nil {
		if ok {
			w.checkSessions(ctx, chk)
		}
		sleep(ctx, 15*time.Second)
	}
}

// checkSessions: satu putaran pemeriksaan status semua sesi yang dipakai.
func (w *Worker) checkSessions(ctx context.Context, chk provider.SessionChecker) {
	names := map[string]bool{w.cfg.WahaSession: true}
	if pend, err := w.st.PendingSessions(ctx); err == nil {
		for _, n := range pend {
			if n != "" {
				names[n] = true
			}
		}
	}
	// paralel: WAHA yang lambat/mati tidak membuat satu putaran memakan 10 detik × jumlah sesi
	next := make(map[string]string, len(names))
	var mu sync.Mutex
	var wg sync.WaitGroup
	for n := range names {
		wg.Go(func() {
			c, cancel := context.WithTimeout(ctx, 10*time.Second)
			st, err := chk.SessionStatus(c, n)
			cancel()
			if err != nil {
				st = "UNREACHABLE"
			}
			mu.Lock()
			next[n] = st
			mu.Unlock()
		})
	}
	wg.Wait()
	w.mu.Lock()
	for n, st := range next {
		switch prev, seen := w.sessions[n]; {
		case !seen:
			w.log.Info("sesi WAHA terdeteksi", "session", n, "status", st)
		case prev != st:
			w.log.Warn("sesi WAHA berubah", "session", n, "from", prev, "to", st)
		}
	}
	w.sessions = next
	w.mu.Unlock()
	w.waStatus.Store(next[w.cfg.WahaSession])
}

// workingSessions: sesi yang boleh diambil antreannya: status WORKING dan belum mencapai
// batas harian (WA_DAILY_LIMIT berlaku per sesi). Non-nil walau kosong.
// Bila hitungan harian tidak bisa dibaca, tidak ada sesi yang dikirim (batas harian tidak boleh
// terlewati) dan error di-log sekali per gangguan, bukan di setiap putaran.
func (w *Worker) workingSessions(ctx context.Context) []string {
	now := time.Now()
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	sent, err := w.st.SentBySession(ctx, "wa", day)
	if err != nil {
		if ctx.Err() == nil && !w.limitErr.Swap(true) {
			w.log.Error("gagal membaca hitungan batas harian WA; pengiriman WA ditahan", "err", err)
		}
		return []string{}
	}
	if w.limitErr.Swap(false) {
		w.log.Info("hitungan batas harian WA terbaca lagi; pengiriman WA dilanjutkan")
	}
	limit := w.st.WADailyLimit(ctx, w.cfg.WADailyLimit)
	count := func(n string) int {
		c := sent[n]
		if n == w.cfg.WahaSession {
			c += sent[""] // delivery lama tanpa sesi tercatat = sesi bawaan
		}
		return c
	}
	w.mu.RLock()
	defer w.mu.RUnlock()
	out := []string{}
	for n, st := range w.sessions {
		if st != "WORKING" || count(n) >= limit {
			continue
		}
		out = append(out, n)
		if n == w.cfg.WahaSession {
			out = append(out, "")
		}
	}
	return out
}

// waPace: jeda acak antar pesan WA agar nomor tidak terdeteksi spam.
func (w *Worker) waPace(ctx context.Context) {
	lo, hi := w.cfg.WAMinDelay, w.cfg.WAMaxDelay
	if hi <= lo {
		sleep(ctx, lo)
		return
	}
	sleep(ctx, lo+time.Duration(rand.Int63n(int64(hi-lo))))
}

// loopOpts: cara satu worker channel mengambil dan mengirim antrean. Field opsional boleh nil.
type loopOpts struct {
	channel  string
	sender   provider.Sender
	pace     func(context.Context)          // jeda setelah tiap kiriman (WA: anti-spam)
	sessions func(context.Context) []string // sesi WAHA yang boleh diklaim; nil = semua (email)
	throttle <-chan time.Time               // satu tick per klaim (email: batas laju bersama)
}

func (w *Worker) loop(ctx context.Context, o loopOpts) {
	for ctx.Err() == nil {
		if o.throttle != nil {
			select {
			case <-o.throttle:
			case <-ctx.Done():
				return
			}
		}
		var allowed []string
		if o.sessions != nil {
			allowed = o.sessions(ctx)
		}
		d, err := w.st.Claim(ctx, o.channel, 2*time.Minute, allowed)
		if err != nil {
			w.log.Error("claim gagal", "channel", o.channel, "err", err)
			sleep(ctx, 2*time.Second)
			continue
		}
		if d == nil {
			sleep(ctx, time.Second)
			continue
		}
		w.process(ctx, o.sender, d)
		if o.pace != nil {
			o.pace(ctx)
		}
	}
}

func (w *Worker) process(ctx context.Context, s provider.Sender, d *store.Delivery) {
	log := w.log.With("delivery", d.ID, "channel", d.Channel, "to", validate.Mask(d.Address), "attempt", d.AttemptCount)
	// panic (bug provider, data aneh) hanya menggagalkan delivery ini, bukan seluruh service.
	// Bila panic terjadi setelah MarkSent, Mark* di bawah tidak berefek (status bukan 'sending').
	defer func() {
		r := recover()
		if r == nil {
			return
		}
		bg := context.WithoutCancel(ctx)
		msg := fmt.Sprintf("panic saat memproses delivery: %v", r)
		log.Error(msg, "stack", string(debug.Stack()))
		if d.AttemptCount >= w.cfg.MaxAttempts {
			logMark(log, "failed", w.st.MarkFailed(bg, d, msg))
		} else {
			logMark(log, "retry", w.st.MarkRetry(bg, d, msg, time.Now().Add(Backoff(d.AttemptCount))))
		}
	}()
	if w.st.OptedOut(ctx, d.Channel, d.Address) {
		logMark(log, "skipped", w.st.MarkSkipped(ctx, d, "opted_out"))
		log.Info("dilewati: opt-out")
		return
	}
	timeout := 30 * time.Second
	if err := w.attachFiles(ctx, d); err != nil {
		msg := "gagal membaca lampiran: " + err.Error()
		// file hilang tidak akan muncul sendiri; kegagalan lain dibatasi MAX_ATTEMPTS seperti kiriman biasa
		if errors.Is(err, fs.ErrNotExist) || d.AttemptCount >= w.cfg.MaxAttempts {
			log.Error("lampiran tidak bisa disiapkan, delivery gagal", "err", err)
			logMark(log, "failed", w.st.MarkFailed(ctx, d, msg))
			return
		}
		log.Error("gagal membaca lampiran, dijadwalkan ulang", "err", err)
		logMark(log, "retry", w.st.MarkRetry(ctx, d, msg, time.Now().Add(Backoff(d.AttemptCount))))
		return
	} else if len(d.Files) > 0 {
		timeout = SendTimeout(d.Files)
		// klaim jangan kedaluwarsa saat file besar masih dikirim (bila gagal, worker lain bisa mengirim ulang)
		if err := w.st.ExtendLock(ctx, d.ID, timeout+time.Minute); err != nil {
			log.Warn("gagal memperpanjang klaim delivery", "err", err)
		}
	}
	// Shutdown tidak langsung memotong kiriman (WA multi-bagian bisa terkirim setengah):
	// kiriman diberi w.grace untuk selesai, baru dihentikan.
	sc, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
	stop := context.AfterFunc(ctx, func() {
		select {
		case <-time.After(w.grace):
			cancel()
		case <-sc.Done():
		}
	})
	pid, err := s.Send(sc, d)
	stop()
	cancel()
	// Hasil kirim wajib tercatat walau ctx sudah dibatalkan (shutdown): kalau tidak, delivery
	// tertahan di 'sending', diklaim ulang setelah lock kedaluwarsa, dan pesan terkirim dua kali.
	ctx = context.WithoutCancel(ctx)
	if err == nil {
		w.markSent(ctx, log, d, pid)
		w.st.AddEvent(ctx, d.ID, "sent", pid)
		log.Info("terkirim", "provider_id", pid)
		return
	}
	var se *provider.SendError
	perm := errors.As(err, &se) && se.Permanent
	w.st.AddEvent(ctx, d.ID, "error", err.Error())
	if perm && se.Bounce {
		// alamat ditolak server penerima (mis. 550 5.1.1): hard bounce, alamat otomatis opt-out
		logMark(log, "bounced", w.st.MarkBounced(ctx, d, err.Error()))
		w.st.Audit(ctx, "system", "system", "optout.bounce", validate.Mask(d.Address), map[string]string{"delivery_id": d.ID, "error": err.Error()}, "")
		log.Warn("hard bounce, alamat di-opt-out", "err", err)
		return
	}
	if perm || d.AttemptCount >= w.cfg.MaxAttempts {
		logMark(log, "failed", w.st.MarkFailed(ctx, d, err.Error()))
		log.Warn("gagal", "permanent", perm, "err", err)
		return
	}
	logMark(log, "retry", w.st.MarkRetry(ctx, d, err.Error(), time.Now().Add(Backoff(d.AttemptCount))))
	log.Warn("gagal sementara, dijadwalkan ulang", "err", err)
}

// logMark mencatat ke log bila status delivery gagal disimpan. Delivery tetap 'sending' dan
// diambil ulang setelah klaim kedaluwarsa; tanpa log ini penyebabnya tidak terlihat.
func logMark(log *slog.Logger, status string, err error) {
	if err != nil {
		log.Error("gagal mencatat status delivery", "status", status, "err", err)
	}
}

// markSent mencatat pengiriman sukses, dicoba ulang beberapa kali (mis. SQLITE_BUSY): pesan sudah
// sampai ke provider, jadi gagal mencatat berarti pesan akan dikirim ulang setelah klaim kedaluwarsa.
func (w *Worker) markSent(ctx context.Context, log *slog.Logger, d *store.Delivery, pid string) {
	var err error
	for i := range 3 {
		if err = w.st.MarkSent(ctx, d, pid); err == nil {
			return
		}
		time.Sleep(time.Duration(i+1) * 500 * time.Millisecond)
	}
	log.Error("gagal mencatat sent; pesan bisa terkirim ulang setelah klaim kedaluwarsa", "provider_id", pid, "err", err)
}

// attachFiles memuat lampiran broadcast ke delivery beserta cara mengakses isinya.
func (w *Worker) attachFiles(ctx context.Context, d *store.Delivery) error {
	files, err := w.st.MessageFiles(ctx, d.MessageID)
	if err != nil || len(files) == 0 {
		return err
	}
	// isi file harus ada di disk (producer dan worker berbagi volume data); bila hilang,
	// gagal di sini daripada provider mencoba ulang kiriman yang pasti gagal
	for i := range files {
		if _, err := os.Stat(w.st.BlobPath(&files[i])); err != nil {
			return fmt.Errorf("%s: %w", files[i].Name, err)
		}
	}
	d.Files = files
	d.FilePath = func(f store.File) string { return w.st.BlobPath(&f) }
	if d.Channel == "wa" && w.cfg.WAFileAsLink {
		// file di atas batas WA dikirim sebagai link unduhan di isi pesan
		d.Files = nil
		for _, f := range files {
			if f.Size > w.cfg.WAMaxFileBytes {
				d.Links = append(d.Links, f)
			} else {
				d.Files = append(d.Files, f)
			}
		}
		if len(d.Links) > 0 {
			exp := time.Now().Add(w.cfg.FileLinkTTL)
			d.LinkURL = func(f store.File) string {
				return provider.SignFileURL(w.cfg.PublicURL, w.cfg.SessionSecret, f.ID, exp)
			}
		}
	}
	if d.Channel == "wa" && w.cfg.WahaURL != "" {
		exp := time.Now().Add(SendTimeout(d.Files) + 6*time.Hour)
		d.FileURL = func(f store.File) string {
			return provider.SignFileURL(w.cfg.FileBaseURL, w.cfg.SessionSecret, f.ID, exp)
		}
	}
	// tetap dicatat walau shutdown: bagian yang sudah terkirim tidak boleh dikirim ulang saat retry
	pctx := context.WithoutCancel(ctx)
	d.OnPart = func(n int) {
		if err := w.st.SetPartsSent(pctx, d.ID, n); err != nil {
			w.log.Error("gagal mencatat bagian terkirim", "delivery", d.ID, "parts", n, "err", err)
		}
	}
	return nil
}

// SendTimeout: batas waktu kirim sesuai total ukuran lampiran (asumsi upload ≥ 128 KiB/detik).
func SendTimeout(files []store.File) time.Duration {
	var total int64
	for _, f := range files {
		total += f.Size
	}
	return 60*time.Second + time.Duration(total/(128<<10))*time.Second
}

// maxBackoff: jeda retry terpanjang.
const maxBackoff = 6 * time.Hour

// Backoff eksponensial: 30s, 1m, 2m, 4m, ... sampai maxBackoff (+ jitter hingga 10%).
// Dibatasi maxBackoff; shift dihentikan sebelum overflow int64 (yang membuat rand.Int63n panic).
func Backoff(attempt int) time.Duration {
	d := 30 * time.Second
	for i := 1; i < attempt && d < maxBackoff; i++ {
		d *= 2
	}
	d = min(d, maxBackoff)
	return d + time.Duration(rand.Int63n(int64(d)/10+1))
}

func (w *Worker) purgeLoop(ctx context.Context) {
	var last time.Time
	for ctx.Err() == nil {
		if time.Since(last) >= 24*time.Hour {
			if err := w.st.Purge(ctx); err != nil {
				w.log.Error("purge", "err", err)
			}
			last = time.Now()
		}
		if w.cfg.AuditTTL > 0 {
			if n, err := w.st.PurgeAudit(ctx, time.Now().Add(-w.cfg.AuditTTL)); err != nil {
				w.log.Error("purge audit", "err", err)
			} else if n > 0 {
				w.log.Info("audit log lama dihapus", "n", n)
			}
		}
		// lampiran yang diunggah tapi tidak pernah dipakai broadcast
		if n, err := w.st.PurgeFiles(ctx, w.cfg.FileTTL); err != nil {
			w.log.Error("purge files", "err", err)
		} else if n > 0 {
			w.log.Info("lampiran tak terpakai dihapus", "n", n)
		}
		sleep(ctx, time.Hour)
	}
}

// retentionLoop: worker retensi riwayat. Menghapus broadcast yang sudah selesai dan lebih tua dari
// MESSAGE_TTL_DAYS (beserta delivery, event, dan lampiran yang tidak dipakai lagi), tiap RETENTION_INTERVAL_MIN.
func (w *Worker) retentionLoop(ctx context.Context) {
	if w.cfg.MessageTTL <= 0 {
		w.log.Info("retensi riwayat nonaktif (MESSAGE_TTL_DAYS=0)")
		return
	}
	w.log.Info("retensi riwayat aktif", "ttl_days", int(w.cfg.MessageTTL.Hours()/24), "interval", w.cfg.RetentionInterval.String())
	for ctx.Err() == nil {
		n, err := w.st.PurgeMessages(ctx, time.Now().Add(-w.cfg.MessageTTL), 500)
		if err != nil {
			w.log.Error("retensi riwayat", "err", err)
		}
		if n > 0 {
			w.log.Info("riwayat lama dihapus", "broadcast", n, "lebih_tua_dari", w.cfg.MessageTTL.String())
			// lampiran yang kini tidak dipakai broadcast mana pun ikut dibersihkan
			if f, err := w.st.PurgeFiles(ctx, w.cfg.FileTTL); err == nil && f > 0 {
				w.log.Info("lampiran riwayat lama dihapus", "n", f)
			}
		}
		sleep(ctx, w.cfg.RetentionInterval)
	}
}

// groupSyncLoop: tiap WA_GROUP_SYNC_MIN menit, daftar grup setiap sesi WORKING diambil dari WAHA
// dan disimpan di SQLite; klien yang membaca grup cukup membaca cache ini.
func (w *Worker) groupSyncLoop(ctx context.Context) {
	src, ok := w.wa.(provider.GroupSource)
	lister, ok2 := w.wa.(provider.SessionLister)
	if !ok || !ok2 || w.cfg.WAGroupSync <= 0 {
		w.log.Info("sync grup WA berkala nonaktif")
		return
	}
	sleep(ctx, 10*time.Second) // beri waktu sesi WAHA siap setelah start
	for ctx.Err() == nil {
		c, cancel := context.WithTimeout(ctx, 15*time.Second)
		sessions, err := lister.Sessions(c)
		cancel()
		if err != nil {
			w.log.Warn("sync grup: daftar sesi gagal", "err", err)
		}
		for _, s := range sessions {
			if s.Status != "WORKING" || ctx.Err() != nil {
				continue
			}
			c, cancel := context.WithTimeout(ctx, 2*time.Minute)
			n, err := provider.SyncGroups(c, src, w.st, s.Name)
			cancel()
			var rl *provider.RateLimitError
			switch {
			case errors.As(err, &rl) && rl.Skipped:
				w.log.Debug("sync grup dilewati: masih jeda rate limit", "session", s.Name, "until", rl.Until)
			case errors.As(err, &rl):
				w.log.Warn("sync grup dibatasi WhatsApp, ditunda", "session", s.Name, "until", rl.Until, "err", rl.Err)
			case err != nil:
				w.log.Warn("sync grup gagal", "session", s.Name, "err", err)
			default:
				w.log.Debug("sync grup", "session", s.Name, "groups", n)
			}
		}
		sleep(ctx, w.cfg.WAGroupSync)
	}
}

func sleep(ctx context.Context, d time.Duration) {
	if d <= 0 {
		return
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
	case <-ctx.Done():
	}
}
