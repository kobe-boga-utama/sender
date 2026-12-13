package validate

import (
	"regexp"
	"strings"
)

var groupRe = regexp.MustCompile(`^[0-9]{5,30}(-[0-9]{5,20})?@g\.us$`)

// NormalizeGroup menerima id grup WhatsApp ("120363…@g.us", atau tanpa akhiran "@g.us")
// dan mengembalikan bentuk lengkapnya.
func NormalizeGroup(s string) (string, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return "", false
	}
	if !strings.Contains(s, "@") {
		s += "@g.us"
	}
	return s, groupRe.MatchString(s)
}

// IsGroupJID: chat id berupa grup.
func IsGroupJID(s string) bool { return strings.HasSuffix(s, "@g.us") }

// IsUserJID: JID nomor telepon ("628…@c.us"), bukan grup atau LID.
func IsUserJID(s string) bool { return strings.HasSuffix(s, "@c.us") }

// MentionAll: nilai khusus di "mentions" untuk menyebut semua anggota grup.
const MentionAll = "all"

var lidRe = regexp.MustCompile(`^[0-9]{5,30}@lid$`)

// NormalizeMention mengubah satu entri mention (nomor telepon, "628…@c.us",
// "628…@s.whatsapp.net", atau "…@lid") menjadi JID WhatsApp.
func NormalizeMention(s, cc string) (string, bool) {
	s = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(s)), "@") // "@0812…" seperti diketik di chat
	if lidRe.MatchString(s) {
		return s, true
	}
	if user, dom, ok := strings.Cut(s, "@"); ok {
		if dom != "c.us" && dom != "s.whatsapp.net" {
			return "", false
		}
		s = user
	}
	p, ok := NormalizePhone(s, cc)
	if !ok {
		return "", false
	}
	return p + "@c.us", true
}

// JIDUser: bagian sebelum "@" (628123@c.us -> 628123).
func JIDUser(jid string) string {
	u, _, _ := strings.Cut(jid, "@")
	return u
}

// MentionText: teks "@628… @628…" untuk daftar JID; WhatsApp hanya menampilkan
// mention bila token "@<nomor>" ada di isi pesan.
func MentionText(jids []string) string {
	var b strings.Builder
	for i, j := range jids {
		if i > 0 {
			b.WriteByte(' ')
		}
		b.WriteByte('@')
		b.WriteString(JIDUser(j))
	}
	return b.String()
}

// ApplyMentions menambahkan token "@<nomor>" yang belum ada di teks ke akhir pesan.
// Token yang sudah ditulis sendiri (mis. lewat {{mention}}) tidak diulang.
func ApplyMentions(text string, jids []string) string {
	var miss []string
	for _, j := range jids {
		if !hasToken(text, "@"+JIDUser(j)) {
			miss = append(miss, j)
		}
	}
	if len(miss) == 0 {
		return text
	}
	if t := strings.TrimRight(text, " \n"); t != "" {
		return t + "\n\n" + MentionText(miss)
	}
	return MentionText(miss)
}

// hasToken: tok muncul di s dan tidak diikuti digit (@6281 bukan bagian dari @62812).
func hasToken(s, tok string) bool {
	for i := 0; ; {
		j := strings.Index(s[i:], tok)
		if j < 0 {
			return false
		}
		end := i + j + len(tok)
		if end == len(s) || s[end] < '0' || s[end] > '9' {
			return true
		}
		i = end
	}
}
