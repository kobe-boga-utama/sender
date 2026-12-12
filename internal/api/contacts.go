package api

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"sender/internal/store"
	"sender/internal/validate"
)

var varKeyRe = regexp.MustCompile(`^\w{1,40}$`)

type contactIn struct {
	Name  string            `json:"name"`
	Phone string            `json:"phone"`
	Email string            `json:"email"`
	Vars  map[string]string `json:"vars"`
	Tags  []string          `json:"tags"`
}

// check menormalkan isi kontak; field = nama field yang salah.
func (s *Server) checkContact(in *contactIn) []fieldErr {
	var errs []fieldErr
	bad := func(f, m string) { errs = append(errs, fieldErr{-1, f, m}) }
	in.Name = strings.TrimSpace(in.Name)
	if utf8.RuneCountInString(in.Name) > 120 {
		bad("name", "maks 120 karakter")
	}
	if p := strings.TrimSpace(in.Phone); p != "" {
		n, ok := validate.NormalizePhone(p, s.cfg.CountryCode)
		if !ok {
			bad("phone", "bukan nomor E.164 yang valid")
		}
		in.Phone = n
	} else {
		in.Phone = ""
	}
	if e := strings.TrimSpace(in.Email); e != "" {
		n, ok := validate.NormalizeEmail(e)
		if !ok {
			bad("email", "alamat email tidak valid")
		}
		in.Email = n
	} else {
		in.Email = ""
	}
	if in.Phone == "" && in.Email == "" && len(errs) == 0 {
		bad("phone", "isi nomor atau email")
	}
	if len(in.Vars) > 50 {
		bad("vars", "maks 50 variabel")
	}
	for k, v := range in.Vars {
		if !varKeyRe.MatchString(k) {
			bad("vars", "nama variabel hanya huruf, angka, _ (maks 40): "+k)
		} else if len(v) > 2000 {
			bad("vars", "nilai variabel maks 2000 karakter: "+k)
		}
	}
	tags, badTags := store.NormalizeTags(in.Tags)
	if len(badTags) > 0 {
		bad("tags", "tag tidak valid: "+strings.Join(badTags, ", ")+" (huruf/angka, spasi _ . : / -, maks 40)")
	}
	if len(tags) > 30 {
		bad("tags", "maks 30 tag per kontak")
	}
	in.Tags = tags
	return errs
}

func (in contactIn) model() *store.Contact {
	if in.Vars == nil {
		in.Vars = map[string]string{}
	}
	return &store.Contact{Name: in.Name, Phone: in.Phone, Email: in.Email, Vars: in.Vars, Tags: in.Tags}
}

// withOptOut mengisi opt_out tiap kontak (satu query per kanal).
func (s *Server) withOptOut(ctx context.Context, cs []*store.Contact) {
	var phones, emails []string
	for _, c := range cs {
		if c.Phone != "" {
			phones = append(phones, c.Phone)
		}
		if c.Email != "" {
			emails = append(emails, c.Email)
		}
	}
	wa, _ := s.st.OptOutSet(ctx, "wa", phones)
	em, _ := s.st.OptOutSet(ctx, "email", emails)
	for _, c := range cs {
		if r, ok := wa[c.Phone]; ok && c.Phone != "" {
			c.OptOut = map[string]string{"wa": r}
		}
		if r, ok := em[c.Email]; ok && c.Email != "" {
			if c.OptOut == nil {
				c.OptOut = map[string]string{}
			}
			c.OptOut["email"] = r
		}
	}
}

func splitList(v string) []string {
	var out []string
	for _, x := range strings.Split(v, ",") {
		if x = strings.TrimSpace(x); x != "" {
			out = append(out, x)
		}
	}
	return out
}

// contactFilter: ?q=&tag=a,b&match=any|all&untagged=true
func contactFilter(r *http.Request) store.ContactFilter {
	q := r.URL.Query()
	tags, _ := store.NormalizeTags(splitList(q.Get("tag")))
	return store.ContactFilter{Q: q.Get("q"), Tags: tags, Match: q.Get("match"), Untagged: q.Get("untagged") == "true"}
}

// listContacts: GET /api/v1/contacts?q=&tag=&match=&untagged=&limit=&offset=
func (s *Server) listContacts(w http.ResponseWriter, r *http.Request, _ caller) {
	f := contactFilter(r)
	f.Limit, f.Offset = page(r)
	items, total, err := s.st.ListContacts(r.Context(), f)
	if err != nil {
		s.log.Error("list contacts", "err", err)
		writeErr(w, 500, "gagal membaca", nil)
		return
	}
	s.withOptOut(r.Context(), items)
	writeJSON(w, 200, map[string]any{"items": items, "total": total, "limit": f.Limit, "offset": f.Offset})
}

func (s *Server) getContact(w http.ResponseWriter, r *http.Request, _ caller) {
	c, err := s.st.GetContact(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, 404, "kontak tidak ditemukan", nil)
		return
	} else if err != nil {
		writeErr(w, 500, "gagal membaca", nil)
		return
	}
	s.withOptOut(r.Context(), []*store.Contact{c})
	writeJSON(w, 200, c)
}

func (s *Server) readContact(w http.ResponseWriter, r *http.Request) (*contactIn, bool) {
	var in contactIn
	if json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in) != nil {
		writeErr(w, 400, "JSON tidak valid", nil)
		return nil, false
	}
	if errs := s.checkContact(&in); len(errs) > 0 {
		writeErr(w, 400, "validasi gagal", errs)
		return nil, false
	}
	return &in, true
}

func (s *Server) createContact(w http.ResponseWriter, r *http.Request, c caller) {
	in, ok := s.readContact(w, r)
	if !ok {
		return
	}
	ct := in.model()
	ct.CreatedBy = c.name
	if err := s.st.CreateContact(r.Context(), ct); errors.Is(err, store.ErrContactDuplicate) {
		writeErr(w, 409, err.Error(), nil)
		return
	} else if err != nil {
		writeErr(w, 500, "gagal menyimpan", nil)
		return
	}
	s.audit(r, c, "contact.create", ct.ID, map[string]any{"name": ct.Name, "tags": ct.Tags})
	writeJSON(w, 201, ct)
}

func (s *Server) updateContact(w http.ResponseWriter, r *http.Request, c caller) {
	in, ok := s.readContact(w, r)
	if !ok {
		return
	}
	ct, err := s.st.UpdateContact(r.Context(), r.PathValue("id"), in.model())
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeErr(w, 404, "kontak tidak ditemukan", nil)
		return
	case errors.Is(err, store.ErrContactDuplicate):
		writeErr(w, 409, err.Error(), nil)
		return
	case err != nil:
		writeErr(w, 500, "gagal menyimpan", nil)
		return
	}
	s.audit(r, c, "contact.update", ct.ID, map[string]any{"name": ct.Name, "tags": ct.Tags})
	s.withOptOut(r.Context(), []*store.Contact{ct})
	writeJSON(w, 200, ct)
}

func (s *Server) deleteContact(w http.ResponseWriter, r *http.Request, c caller) {
	id := r.PathValue("id")
	n, err := s.st.DeleteContacts(r.Context(), []string{id})
	if err != nil {
		writeErr(w, 500, "gagal menghapus", nil)
		return
	}
	if n == 0 {
		writeErr(w, 404, "kontak tidak ditemukan", nil)
		return
	}
	s.audit(r, c, "contact.delete", id, nil)
	w.WriteHeader(http.StatusNoContent)
}

// contactTags: GET /api/v1/contacts/tags — semua tag beserta jumlah kontak.
func (s *Server) contactTags(w http.ResponseWriter, r *http.Request, _ caller) {
	tags, err := s.st.ContactTags(r.Context())
	if err != nil {
		writeErr(w, 500, "gagal membaca", nil)
		return
	}
	var total int
	_ = s.st.DB.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM contacts`).Scan(&total)
	writeJSON(w, 200, map[string]any{"items": tags, "contacts": total})
}

// bulkContacts: POST /api/v1/contacts/bulk {ids, action: delete|tag|untag, tags}
func (s *Server) bulkContacts(w http.ResponseWriter, r *http.Request, c caller) {
	var in struct {
		IDs    []string `json:"ids"`
		Action string   `json:"action"`
		Tags   []string `json:"tags"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&in) != nil {
		writeErr(w, 400, "JSON tidak valid", nil)
		return
	}
	if len(in.IDs) == 0 || len(in.IDs) > 10000 {
		writeErr(w, 400, "ids wajib (1–10000)", nil)
		return
	}
	tags, badTags := store.NormalizeTags(in.Tags)
	var n int64
	var err error
	switch in.Action {
	case "delete":
		n, err = s.st.DeleteContacts(r.Context(), in.IDs)
	case "tag", "untag":
		if len(tags) == 0 || len(badTags) > 0 {
			writeErr(w, 400, "tags wajib dan harus valid", nil)
			return
		}
		var k int
		if in.Action == "tag" {
			k, err = s.st.TagContacts(r.Context(), in.IDs, tags, nil)
		} else {
			k, err = s.st.TagContacts(r.Context(), in.IDs, nil, tags)
		}
		n = int64(k)
	default:
		writeErr(w, 400, "action harus delete, tag, atau untag", nil)
		return
	}
	if err != nil {
		s.log.Error("bulk contacts", "err", err)
		writeErr(w, 500, "gagal memproses", nil)
		return
	}
	s.audit(r, c, "contact.bulk_"+in.Action, "", map[string]any{"count": n, "tags": tags})
	writeJSON(w, 200, map[string]any{"affected": n})
}

// ---------- impor / ekspor CSV ----------

// Kolom CSV yang dikenali (header, huruf besar/kecil bebas). Kolom lain menjadi variabel ({{kolom}}).
var csvCols = map[string]string{
	"name": "name", "nama": "name",
	"phone": "phone", "nomor": "phone", "wa": "phone", "whatsapp": "phone", "hp": "phone", "telepon": "phone",
	"email": "email", "e-mail": "email", "surel": "email",
	"tags": "tags", "tag": "tags", "label": "tags",
}

const (
	maxImportRows  = 50000
	maxImportBytes = 20 << 20
)

// importContacts: POST /api/v1/contacts/import?tags=a,b — CSV (baris pertama = header) sebagai body mentah
// (text/csv) atau multipart field "file". Kontak yang sudah ada (nomor/email sama) diperbarui.
// dry_run=true hanya memvalidasi.
func (s *Server) importContacts(w http.ResponseWriter, r *http.Request, c caller) {
	// MaxBytesReader (bukan LimitReader): file yang melebihi batas ditolak, tidak dipotong diam-diam
	// (baris terakhir yang terpotong bisa tersimpan sebagai kontak dengan nomor salah).
	r.Body = http.MaxBytesReader(w, r.Body, maxImportBytes)
	tooBig := func(err error) bool {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			writeErr(w, 413, "file CSV terlalu besar", map[string]int64{"max_bytes": maxImportBytes})
			return true
		}
		return false
	}
	var src io.Reader = r.Body
	if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt == "multipart/form-data" {
		f, _, err := r.FormFile("file")
		if err != nil {
			if !tooBig(err) {
				writeErr(w, 400, "field file wajib", nil)
			}
			return
		}
		defer f.Close()
		src = f
	}
	raw, err := io.ReadAll(src)
	if err != nil {
		if !tooBig(err) {
			writeErr(w, 400, "body tidak terbaca", nil)
		}
		return
	}
	extra, badTags := store.NormalizeTags(splitList(r.URL.Query().Get("tags")))
	if len(badTags) > 0 {
		writeErr(w, 400, "tag tidak valid: "+strings.Join(badTags, ", "), nil)
		return
	}
	rows, errs, err := s.parseContactsCSV(raw, extra)
	if err != nil {
		writeErr(w, 400, err.Error(), nil)
		return
	}
	if r.URL.Query().Get("dry_run") == "true" {
		writeJSON(w, 200, map[string]any{"valid": len(rows), "errors": errs, "dry_run": true})
		return
	}
	res, err := s.st.ImportContacts(r.Context(), rows, c.name)
	if err != nil {
		s.log.Error("impor kontak", "err", err)
		writeErr(w, 500, "gagal menyimpan", nil)
		return
	}
	res.Errors = append(errs, res.Errors...)
	sort.Slice(res.Errors, func(i, j int) bool { return res.Errors[i].Line < res.Errors[j].Line })
	s.audit(r, c, "contact.import", "", map[string]any{"created": res.Created, "updated": res.Updated, "errors": len(res.Errors), "tags": extra})
	writeJSON(w, 200, res)
}

func (s *Server) parseContactsCSV(raw []byte, extraTags []string) ([]store.ImportRow, []store.ImportError, error) {
	raw = bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf")) // BOM dari Excel
	if !utf8.Valid(raw) {
		return nil, nil, errors.New("file harus UTF-8")
	}
	// pemisah ; (Excel lokal Indonesia) atau , — ditebak dari baris header
	first, _, _ := bytes.Cut(raw, []byte("\n"))
	cr := csv.NewReader(bytes.NewReader(raw))
	if bytes.Count(first, []byte(";")) > bytes.Count(first, []byte(",")) {
		cr.Comma = ';'
	}
	cr.FieldsPerRecord = -1
	cr.TrimLeadingSpace = true
	header, err := cr.Read()
	if err != nil {
		return nil, nil, errors.New("CSV kosong atau tidak valid")
	}
	cols := make([]string, len(header))
	seen := map[string]bool{}
	for i, h := range header {
		h = strings.TrimSpace(h)
		key := csvCols[strings.ToLower(h)]
		if len(h) > 4 && strings.EqualFold(h[:4], "var:") {
			// "var:nama" = variabel bernama "nama" (dipakai ekspor untuk nama variabel yang bentrok dengan header baku)
			h, key = h[4:], ""
		}
		if key == "" {
			if !varKeyRe.MatchString(h) {
				return nil, nil, fmt.Errorf("kolom %q: nama variabel hanya huruf, angka, _ (maks 40)", h)
			}
			key = "var:" + h
		}
		if seen[key] {
			return nil, nil, fmt.Errorf("kolom %q muncul dua kali", h)
		}
		seen[key] = true
		cols[i] = key
	}
	if !seen["phone"] && !seen["email"] {
		return nil, nil, errors.New("header wajib punya kolom phone/nomor atau email")
	}
	var rows []store.ImportRow
	errs := []store.ImportError{}
	for {
		rec, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			var pe *csv.ParseError
			if errors.As(err, &pe) {
				return nil, nil, fmt.Errorf("CSV rusak di baris %d: %v", pe.Line, pe.Err)
			}
			return nil, nil, err
		}
		line, _ := cr.FieldPos(0) // nomor baris di file (bukan urutan record: field bertanda kutip bisa multi-baris)
		if len(rows)+len(errs) >= maxImportRows {
			return nil, nil, fmt.Errorf("maks %d baris per impor", maxImportRows)
		}
		in := contactIn{Vars: map[string]string{}, Tags: slices.Clone(extraTags)}
		empty := true
		for i, v := range rec {
			if i >= len(cols) {
				break
			}
			v = unCSVSafe(strings.TrimSpace(v))
			if v != "" {
				empty = false
			}
			switch k := cols[i]; k {
			case "name":
				in.Name = v
			case "phone":
				in.Phone = v
			case "email":
				in.Email = v
			case "tags":
				in.Tags = append(in.Tags, strings.FieldsFunc(v, func(r rune) bool { return r == '|' || r == ';' || r == ',' })...)
			default:
				if v != "" {
					in.Vars[strings.TrimPrefix(k, "var:")] = v
				}
			}
		}
		if empty {
			continue
		}
		if fe := s.checkContact(&in); len(fe) > 0 {
			msgs := make([]string, len(fe))
			for i, e := range fe {
				msgs[i] = e.Field + ": " + e.Error
			}
			errs = append(errs, store.ImportError{Line: line, Error: strings.Join(msgs, "; ")})
			continue
		}
		rows = append(rows, store.ImportRow{Line: line, Name: in.Name, Phone: in.Phone, Email: in.Email, Vars: in.Vars, Tags: in.Tags})
	}
	return rows, errs, nil
}

// exportContacts: GET /api/v1/contacts/export?q=&tag=&match= — CSV: name,phone,email,tags,<variabel…>
func (s *Server) exportContacts(w http.ResponseWriter, r *http.Request, c caller) {
	items, _, err := s.st.ListContacts(r.Context(), contactFilter(r))
	if err != nil {
		writeErr(w, 500, "gagal membaca", nil)
		return
	}
	varSet := map[string]bool{}
	for _, ct := range items {
		for k := range ct.Vars {
			varSet[k] = true
		}
	}
	vars := make([]string, 0, len(varSet))
	for k := range varSet {
		vars = append(vars, k)
	}
	sort.Strings(vars)
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="kontak-`+time.Now().Format("20060102")+`.csv"`)
	cw := csv.NewWriter(w)
	hdr := []string{"name", "phone", "email", "tags"}
	for _, k := range vars {
		if csvCols[strings.ToLower(k)] != "" {
			k = "var:" + k // bentrok dengan header baku (nama, wa, tag, …): beri awalan agar bisa diimpor ulang
		}
		hdr = append(hdr, k)
	}
	_ = cw.Write(hdr)
	for _, ct := range items {
		rec := []string{csvSafe(ct.Name), csvSafe(ct.Phone), csvSafe(ct.Email), csvSafe(strings.Join(ct.Tags, "|"))}
		for _, k := range vars {
			rec = append(rec, csvSafe(ct.Vars[k]))
		}
		_ = cw.Write(rec)
	}
	cw.Flush()
	s.audit(r, c, "contact.export", "", map[string]any{"count": len(items)})
}

// csvSafe mencegah formula injection saat CSV dibuka di spreadsheet.
func csvSafe(v string) string {
	if v != "" && strings.ContainsRune("=+-@\t\r", rune(v[0])) {
		return "'" + v
	}
	return v
}

// unCSVSafe membalik csvSafe saat impor: "'" di depan karakter pemicu formula dibuang, supaya
// ekspor → impor ulang tidak mengubah nilai (mis. "-5000" menjadi "'-5000").
func unCSVSafe(v string) string {
	if len(v) > 1 && v[0] == '\'' && strings.ContainsRune("=+-@\t\r", rune(v[1])) {
		return v[1:]
	}
	return v
}

// ---------- penerima dari kontak (POST /api/v1/messages) ----------

// contactSel: memilih penerima dari buku kontak. tags + match (any|all) dan/atau ids; hasilnya digabung.
type contactSel struct {
	Tags  []string `json:"tags"`
	Match string   `json:"match"`
	IDs   []string `json:"ids"`
}

func (sel *contactSel) empty() bool { return sel == nil || (len(sel.Tags) == 0 && len(sel.IDs) == 0) }

// contactRecipients mengubah pilihan kontak menjadi penerima (tanpa duplikat kontak).
func (s *Server) contactRecipients(ctx context.Context, sel *contactSel) ([]recipient, []fieldErr) {
	if sel.empty() {
		return nil, nil
	}
	var errs []fieldErr
	if sel.Match != "" && sel.Match != "any" && sel.Match != "all" {
		errs = append(errs, fieldErr{-1, "contacts.match", "harus any atau all"})
	}
	tags, bad := store.NormalizeTags(sel.Tags)
	if len(bad) > 0 {
		errs = append(errs, fieldErr{-1, "contacts.tags", "tag tidak valid: " + strings.Join(bad, ", ")})
	}
	if len(sel.IDs) > 10000 {
		errs = append(errs, fieldErr{-1, "contacts.ids", "maks 10000 id"})
	}
	if len(errs) > 0 {
		return nil, errs
	}
	seen := map[string]bool{}
	var out []recipient
	add := func(cs []*store.Contact) {
		for _, c := range cs {
			if seen[c.ID] {
				continue
			}
			seen[c.ID] = true
			out = append(out, recipient{Name: c.Name, Phone: c.Phone, Email: c.Email, Vars: c.Vars, contactID: c.ID})
		}
	}
	if len(tags) > 0 {
		cs, _, err := s.st.ListContacts(ctx, store.ContactFilter{Tags: tags, Match: sel.Match})
		if err != nil {
			return nil, []fieldErr{{-1, "contacts", "gagal membaca kontak"}}
		}
		if len(cs) == 0 {
			errs = append(errs, fieldErr{-1, "contacts.tags", "tidak ada kontak dengan tag " + strings.Join(tags, ", ")})
		}
		add(cs)
	}
	if len(sel.IDs) > 0 {
		cs, _, err := s.st.ListContacts(ctx, store.ContactFilter{IDs: sel.IDs})
		if err != nil {
			return nil, []fieldErr{{-1, "contacts", "gagal membaca kontak"}}
		}
		found := map[string]bool{}
		for _, c := range cs {
			found[c.ID] = true
		}
		for _, id := range sel.IDs {
			if !found[id] {
				errs = append(errs, fieldErr{-1, "contacts.ids", "kontak tidak ditemukan: " + id})
				break
			}
		}
		add(cs)
	}
	return out, errs
}
