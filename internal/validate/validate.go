// Package validate: normalisasi nomor (E.164), email, dan rendering template {{var}}.
package validate

import (
	"html"
	"net/mail"
	"regexp"
	"strings"
)

// NormalizePhone mengubah input ke digit E.164 tanpa "+" (mis. 628123456789).
// Nomor lokal berawalan 0 diberi kode negara cc.
func NormalizePhone(s, cc string) (string, bool) {
	s = strings.TrimSpace(s)
	plus := strings.HasPrefix(s, "+")
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	d := b.String()
	switch {
	case d == "":
		return "", false
	case plus:
	case strings.HasPrefix(d, "00"):
		d = d[2:]
	case strings.HasPrefix(d, "0"):
		d = cc + d[1:]
	}
	if len(d) < 8 || len(d) > 15 || d[0] == '0' {
		return "", false
	}
	return d, true
}

func NormalizeEmail(s string) (string, bool) {
	s = strings.TrimSpace(s)
	a, err := mail.ParseAddress(s)
	if err != nil || a.Address != s || !strings.Contains(a.Address[strings.LastIndex(a.Address, "@"):], ".") {
		return "", false
	}
	return strings.ToLower(a.Address), true
}

var tplRe = regexp.MustCompile(`\{\{\s*(\w+)\s*\}\}`)

// Render mengganti {{var}}; variabel tak dikenal menjadi string kosong.
func Render(tpl string, vars map[string]string, escape bool) string {
	return tplRe.ReplaceAllStringFunc(tpl, func(m string) string {
		v := vars[tplRe.FindStringSubmatch(m)[1]]
		if escape {
			return html.EscapeString(v)
		}
		return v
	})
}

// Mask menyamarkan alamat untuk log (6281****789).
func Mask(a string) string {
	if i := strings.Index(a, "@"); i > 0 {
		if i <= 2 {
			return "**" + a[i:]
		}
		return a[:2] + "****" + a[i:]
	}
	if len(a) <= 7 {
		return "****"
	}
	return a[:4] + "****" + a[len(a)-3:]
}
