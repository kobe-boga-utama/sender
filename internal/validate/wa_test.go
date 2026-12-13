package validate

import "testing"

func TestNormalizeGroup(t *testing.T) {
	for in, want := range map[string]string{
		"120363025246125486@g.us":       "120363025246125486@g.us",
		" 120363025246125486 ":          "120363025246125486@g.us",
		"6281234567890-1612345678@g.us": "6281234567890-1612345678@g.us",
	} {
		if got, ok := NormalizeGroup(in); !ok || got != want {
			t.Errorf("%q -> %q %v", in, got, ok)
		}
	}
	for _, in := range []string{"", "abc@g.us", "6281234567@c.us", "123@g.us"} {
		if got, ok := NormalizeGroup(in); ok {
			t.Errorf("%q harus ditolak, dapat %q", in, got)
		}
	}
}

func TestNormalizeMention(t *testing.T) {
	for in, want := range map[string]string{
		"081234567890":                 "6281234567890@c.us",
		"+62 812-3456-7890":            "6281234567890@c.us",
		"6281234567890@c.us":           "6281234567890@c.us",
		"6281234567890@s.whatsapp.net": "6281234567890@c.us",
		"123456789012345@lid":          "123456789012345@lid",
		"@081234567890":                "6281234567890@c.us",
		"@123456789012345@lid":         "123456789012345@lid",
	} {
		if got, ok := NormalizeMention(in, "62"); !ok || got != want {
			t.Errorf("%q -> %q %v", in, got, ok)
		}
	}
	for _, in := range []string{"", "budi", "120363025246125486@g.us", "12@c.us"} {
		if _, ok := NormalizeMention(in, "62"); ok {
			t.Errorf("%q harus ditolak", in)
		}
	}
}

func TestApplyMentions(t *testing.T) {
	j := []string{"6281111@c.us", "6282222@c.us"}
	if got := ApplyMentions("Halo semua", j); got != "Halo semua\n\n@6281111 @6282222" {
		t.Errorf("append: %q", got)
	}
	// token yang sudah ada tidak diulang; @62811110 bukan @6281111
	if got := ApplyMentions("Halo @6281111 dan @62822220", j); got != "Halo @6281111 dan @62822220\n\n@6282222" {
		t.Errorf("sebagian: %q", got)
	}
	if got := ApplyMentions("", j[:1]); got != "@6281111" {
		t.Errorf("kosong: %q", got)
	}
	if got := ApplyMentions("tanpa mention", nil); got != "tanpa mention" {
		t.Errorf("nil: %q", got)
	}
}

func TestMentionText(t *testing.T) {
	for _, c := range []struct {
		in   []string
		want string
	}{
		{nil, ""},
		{[]string{"628111@c.us"}, "@628111"},
		{[]string{"628111@c.us", "628222@s.whatsapp.net", "628333"}, "@628111 @628222 @628333"},
	} {
		if got := MentionText(c.in); got != c.want {
			t.Errorf("MentionText(%q) = %q, mau %q", c.in, got, c.want)
		}
	}
}
