package validate

import (
	"html"
	"regexp"
	"strings"
)

// Content: isi broadcast (dari request atau template) yang dirender per kanal.
//
//	email    → Subject + Body (Format text / html)
//	WhatsApp → WABody bila diisi; bila kosong Body. Body HTML diubah menjadi
//	           teks dengan format WhatsApp (*tebal*, _miring_, ~coret~, • list).
type Content struct {
	Subject string
	Body    string
	Format  string // text | html
	WABody  string
}

// Rendered: hasil render untuk satu penerima di satu kanal.
type Rendered struct {
	Subject string `json:"subject,omitempty"`
	Body    string `json:"body"`
	Format  string `json:"format"`
	Text    string `json:"text,omitempty"` // versi teks email HTML (multipart/alternative)
}

// Check memeriksa kelengkapan isi untuk kanal yang dipakai; kunci = nama field.
func (c Content) Check(wa, email bool) map[string]string {
	errs := map[string]string{}
	if c.Format != "text" && c.Format != "html" {
		errs["format"] = "harus text atau html"
	}
	if strings.TrimSpace(c.Body) == "" && !(wa && !email && strings.TrimSpace(c.WABody) != "") {
		errs["body"] = "isi pesan wajib"
	}
	if email && strings.TrimSpace(c.Subject) == "" {
		errs["subject"] = "subject wajib untuk channel email"
	}
	return errs
}

// Render menghasilkan isi untuk kanal "wa" atau "email".
func (c Content) Render(channel string, vars map[string]string) Rendered {
	if channel == "wa" {
		switch {
		case strings.TrimSpace(c.WABody) != "":
			return Rendered{Body: strings.TrimSpace(Render(c.WABody, vars, false)), Format: "text"}
		case c.Format == "html":
			return Rendered{Body: HTMLToText(Render(c.Body, vars, true), true), Format: "text"}
		default:
			return Rendered{Body: strings.TrimSpace(Render(c.Body, vars, false)), Format: "text"}
		}
	}
	r := Rendered{Subject: oneLine(Render(c.Subject, vars, false)), Format: c.Format}
	r.Body = Render(c.Body, vars, c.Format == "html")
	if c.Format == "html" {
		r.Text = HTMLToText(r.Body, false)
	}
	return r
}

// Variables: daftar nama {{var}} unik (urutan kemunculan) dari teks-teks.
func Variables(texts ...string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, t := range texts {
		for _, m := range tplRe.FindAllStringSubmatch(t, -1) {
			if !seen[m[1]] {
				seen[m[1]] = true
				out = append(out, m[1])
			}
		}
	}
	return out
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

var (
	reDrop    = regexp.MustCompile(`(?is)<!--.*?-->|<(script|style|head|title)\b[^>]*>.*?</(script|style|head|title)>`)
	reSpace   = regexp.MustCompile(`[ \t\r\n\f]+`)
	reAnchor  = regexp.MustCompile(`(?is)<a\b[^>]*?\bhref\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+))[^>]*>(.*?)</a\s*>`)
	reInline  = regexp.MustCompile(`(?is)<(b|strong|i|em|s|strike|del)\b[^>]*>(.*?)</(?:b|strong|i|em|s|strike|del)\s*>`)
	reHeading = regexp.MustCompile(`(?is)<h[1-6]\b[^>]*>(.*?)</h[1-6]\s*>`)
	reBreak   = regexp.MustCompile(`(?i)<br\s*/?>`)
	reHR      = regexp.MustCompile(`(?i)<hr\b[^>]*>`)
	reItem    = regexp.MustCompile(`(?i)<li\b[^>]*>`)
	reBlock   = regexp.MustCompile(`(?i)</?(p|div|section|article|header|footer|table|tr|ul|ol|blockquote|pre)\b[^>]*>`)
	reCell    = regexp.MustCompile(`(?i)</t[dh]\s*>`)
	reTag     = regexp.MustCompile(`<[^>]*>`)
	reBlank   = regexp.MustCompile(`\n{3,}`)
)

var waMark = map[string]string{"b": "*", "strong": "*", "i": "_", "em": "_", "s": "~", "strike": "~", "del": "~"}

// HTMLToText mengubah HTML sederhana menjadi teks biasa. wa=true memakai
// penanda format WhatsApp (*tebal*, _miring_, ~coret~) untuk tag inline.
func HTMLToText(s string, wa bool) string {
	s = reDrop.ReplaceAllString(s, "")
	s = reSpace.ReplaceAllString(s, " ") // spasi/baris baru di HTML tidak bermakna
	plain := func(x string) string { return strings.TrimSpace(reTag.ReplaceAllString(x, "")) }

	s = reAnchor.ReplaceAllStringFunc(s, func(m string) string {
		g := reAnchor.FindStringSubmatch(m)
		href, text := strings.TrimSpace(g[1]+g[2]+g[3]), plain(g[4])
		short := strings.TrimPrefix(strings.TrimPrefix(href, "mailto:"), "tel:")
		switch {
		case href == "" || strings.HasPrefix(href, "#"):
			return text
		case text == "" || html.UnescapeString(text) == html.UnescapeString(short):
			return short
		}
		return text + " (" + short + ")"
	})
	s = reInline.ReplaceAllStringFunc(s, func(m string) string {
		g := reInline.FindStringSubmatch(m)
		// spasi di tepi isi dipindah ke luar penanda: "<b> x </b>" → " *x* "
		inner := strings.TrimSpace(g[2])
		if !wa || inner == "" {
			return g[2]
		}
		lead := g[2][:len(g[2])-len(strings.TrimLeft(g[2], " "))]
		trail := g[2][len(strings.TrimRight(g[2], " ")):]
		mark := waMark[strings.ToLower(g[1])]
		return lead + mark + inner + mark + trail
	})
	s = reHeading.ReplaceAllStringFunc(s, func(m string) string {
		inner := plain(reHeading.FindStringSubmatch(m)[1])
		if wa && inner != "" {
			inner = "*" + inner + "*"
		}
		return "\n\n" + inner + "\n\n"
	})
	s = reBreak.ReplaceAllString(s, "\n")
	s = reHR.ReplaceAllString(s, "\n\n———\n\n")
	s = reItem.ReplaceAllString(s, "\n• ")
	s = reBlock.ReplaceAllString(s, "\n\n")
	s = reCell.ReplaceAllString(s, "  ")
	s = reTag.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	s = strings.ReplaceAll(s, " ", " ")

	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = strings.Join(strings.Fields(l), " ")
	}
	s = reBlank.ReplaceAllString(strings.Join(lines, "\n"), "\n\n")
	return strings.TrimSpace(s)
}
