package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"sender/internal/store"
	"sender/internal/validate"
)

// ---------- isi pesan: request langsung atau template ----------

type contentReq struct {
	TemplateID, Subject, Body, Format, WABody string
}

// resolveContent menggabungkan template (bila ada) dengan field request.
// Field request yang diisi menimpa isi template.
func (s *Server) resolveContent(ctx context.Context, in contentReq, wa, email bool) (validate.Content, string, []fieldErr) {
	c := validate.Content{Subject: in.Subject, Body: in.Body, Format: in.Format, WABody: in.WABody}
	var errs []fieldErr
	tplID := ""
	if id := strings.TrimSpace(in.TemplateID); id != "" {
		t, err := s.st.GetTemplate(ctx, id)
		switch {
		case errors.Is(err, store.ErrNotFound):
			errs = append(errs, fieldErr{-1, "template_id", "template tidak ditemukan: " + id})
		case err != nil:
			errs = append(errs, fieldErr{-1, "template_id", "gagal membaca template"})
		default:
			tplID = t.ID
			c.Subject = or(c.Subject, t.Subject)
			c.Body = or(c.Body, t.Body)
			c.Format = or(c.Format, t.Format)
			c.WABody = or(c.WABody, t.WABody)
		}
	}
	c.Format = or(c.Format, "text")
	if len(errs) == 0 {
		e := c.Check(wa, email)
		for _, f := range []string{"format", "body", "subject"} {
			if e[f] != "" {
				errs = append(errs, fieldErr{-1, f, e[f]})
			}
		}
	}
	return c, tplID, errs
}

func or(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}

// ---------- template CRUD ----------

type templateIn struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Subject     string `json:"subject"`
	Body        string `json:"body"`
	Format      string `json:"format"`
	WABody      string `json:"wa_body"`
}

// templateOut: template + daftar variabel yang dipakai.
type templateOut struct {
	*store.Template
	Variables []string `json:"variables"`
}

func outTpl(t *store.Template) templateOut {
	return templateOut{t, validate.Variables(t.Subject, t.Body, t.WABody)}
}

// check: template wajib bisa dipakai di kedua kanal (WA dan email).
func (in *templateIn) check() []fieldErr {
	in.Name = strings.TrimSpace(in.Name)
	in.Description = strings.TrimSpace(in.Description)
	in.Format = or(in.Format, "text")
	var errs []fieldErr
	if in.Name == "" || len(in.Name) > 64 {
		errs = append(errs, fieldErr{-1, "name", "nama wajib (maks 64 karakter)"})
	}
	if len(in.Description) > 200 {
		errs = append(errs, fieldErr{-1, "description", "maks 200 karakter"})
	}
	e := validate.Content{Subject: in.Subject, Body: in.Body, Format: in.Format, WABody: in.WABody}.Check(true, true)
	for _, f := range []string{"format", "body", "subject"} {
		if e[f] != "" {
			errs = append(errs, fieldErr{-1, f, e[f]})
		}
	}
	return errs
}

func (in templateIn) model() *store.Template {
	return &store.Template{Name: in.Name, Description: in.Description, Subject: in.Subject,
		Body: in.Body, Format: in.Format, WABody: in.WABody}
}

func readTemplate(w http.ResponseWriter, r *http.Request) (*templateIn, bool) {
	var in templateIn
	if json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in) != nil {
		writeErr(w, 400, "JSON tidak valid", nil)
		return nil, false
	}
	if errs := in.check(); len(errs) > 0 {
		writeErr(w, 400, "validasi gagal", errs)
		return nil, false
	}
	return &in, true
}

func (s *Server) listTemplates(w http.ResponseWriter, r *http.Request, _ caller) {
	ts, err := s.st.ListTemplates(r.Context())
	if err != nil {
		writeErr(w, 500, "gagal membaca", nil)
		return
	}
	items := make([]templateOut, len(ts))
	for i, t := range ts {
		items[i] = outTpl(t)
	}
	writeJSON(w, 200, map[string]any{"items": items})
}

func (s *Server) getTemplate(w http.ResponseWriter, r *http.Request, _ caller) {
	t, err := s.st.GetTemplate(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, 404, "template tidak ditemukan", nil)
		return
	} else if err != nil {
		writeErr(w, 500, "gagal membaca", nil)
		return
	}
	writeJSON(w, 200, outTpl(t))
}

func (s *Server) createTemplate(w http.ResponseWriter, r *http.Request, c caller) {
	in, ok := readTemplate(w, r)
	if !ok {
		return
	}
	t := in.model()
	t.CreatedBy = c.name
	if err := s.st.CreateTemplate(r.Context(), t); errors.Is(err, store.ErrTemplateNameTaken) {
		writeErr(w, 409, err.Error(), nil)
		return
	} else if err != nil {
		writeErr(w, 500, "gagal menyimpan", nil)
		return
	}
	s.log.Info("template dibuat", "name", t.Name, "id", t.ID, "by", c.name)
	s.audit(r, c, "template.create", t.Name, map[string]string{"id": t.ID})
	writeJSON(w, 201, outTpl(t))
}

func (s *Server) updateTemplate(w http.ResponseWriter, r *http.Request, c caller) {
	in, ok := readTemplate(w, r)
	if !ok {
		return
	}
	t, err := s.st.UpdateTemplate(r.Context(), r.PathValue("id"), in.model())
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeErr(w, 404, "template tidak ditemukan", nil)
		return
	case errors.Is(err, store.ErrTemplateNameTaken):
		writeErr(w, 409, err.Error(), nil)
		return
	case err != nil:
		writeErr(w, 500, "gagal menyimpan", nil)
		return
	}
	s.log.Info("template diubah", "name", t.Name, "id", t.ID, "by", c.name)
	s.audit(r, c, "template.update", t.Name, map[string]string{"id": t.ID})
	writeJSON(w, 200, outTpl(t))
}

func (s *Server) deleteTemplate(w http.ResponseWriter, r *http.Request, c caller) {
	if err := s.st.DeleteTemplate(r.Context(), r.PathValue("id")); errors.Is(err, store.ErrNotFound) {
		writeErr(w, 404, "template tidak ditemukan", nil)
		return
	} else if err != nil {
		writeErr(w, 500, "gagal menghapus", nil)
		return
	}
	s.log.Info("template dihapus", "id", r.PathValue("id"), "by", c.name)
	s.audit(r, c, "template.delete", r.PathValue("id"), nil)
	w.WriteHeader(http.StatusNoContent)
}

// ---------- pratinjau ----------

// preview merender isi (langsung atau dari template) untuk satu penerima,
// persis seperti yang akan dikirim ke WhatsApp dan email.
func (s *Server) preview(w http.ResponseWriter, r *http.Request, _ caller) {
	var in struct {
		TemplateID string    `json:"template_id"`
		Subject    string    `json:"subject"`
		Body       string    `json:"body"`
		Format     string    `json:"format"`
		WABody     string    `json:"wa_body"`
		Channels   []string  `json:"channels"`
		WASession  string    `json:"wa_session"`
		Recipient  recipient `json:"recipient"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in) != nil {
		writeErr(w, 400, "JSON tidak valid", nil)
		return
	}
	ch := map[string]bool{}
	for _, c := range in.Channels {
		ch[c] = true
	}
	if len(ch) == 0 {
		ch["wa"], ch["email"] = true, true
	}
	c, tplID, errs := s.resolveContent(r.Context(), contentReq{in.TemplateID, in.Subject, in.Body, in.Format, in.WABody}, ch["wa"], ch["email"])
	vars := map[string]string{"nama": in.Recipient.Name, "name": in.Recipient.Name}
	for k, v := range in.Recipient.Vars {
		vars[k] = v
	}
	var mentions []string
	var gname string
	if ch["wa"] && (in.Recipient.Group != "" || len(in.Recipient.Mentions) > 0) {
		sess := strings.TrimSpace(in.WASession)
		if sess == "" || !validSessionName(sess) {
			sess = s.cfg.WahaSession
		}
		var terrs []fieldErr
		_, mentions, gname, terrs = s.waTarget(r.Context(), sess, in.Recipient)
		errs = append(errs, terrs...)
	}
	wvars := waVars(vars, mentions, gname)
	used := validate.Variables(c.Subject, c.Body, c.WABody)
	missing := []string{}
	for _, v := range used {
		if strings.TrimSpace(wvars[v]) == "" {
			missing = append(missing, v)
		}
	}
	out := map[string]any{"template_id": tplID, "variables": used, "missing": missing, "errors": errs}
	if ch["wa"] {
		rd := c.Render("wa", wvars)
		rd.Body = validate.ApplyMentions(rd.Body, mentions)
		out["wa"] = rd
		out["mentions"] = mentions
	}
	if ch["email"] {
		out["email"] = c.Render("email", vars)
	}
	if errs == nil {
		out["errors"] = []fieldErr{}
	}
	writeJSON(w, 200, out)
}
