package validate

import "testing"

func TestNormalizePhone(t *testing.T) {
	for in, want := range map[string]string{
		"0812-3456-789": "628123456789", "+62 812 3456 789": "628123456789",
		"6281234567890": "6281234567890", "0062812345678": "62812345678", "": "", "abc": "", "0812": "",
	} {
		got, ok := NormalizePhone(in, "62")
		if got != want || ok != (want != "") {
			t.Errorf("%q => %q,%v; want %q", in, got, ok, want)
		}
	}
}

func TestNormalizeEmail(t *testing.T) {
	if _, ok := NormalizeEmail("Budi <b@x.id>"); ok {
		t.Error("display name harus ditolak")
	}
	if a, ok := NormalizeEmail("B@Contoh.ID"); !ok || a != "b@contoh.id" {
		t.Error(a)
	}
	if _, ok := NormalizeEmail("b@localhost"); ok {
		t.Error("tanpa domain titik harus ditolak")
	}
}

func TestRender(t *testing.T) {
	if got := Render("Hi {{ nama }} {{x}}", map[string]string{"nama": "<B>"}, true); got != "Hi &lt;B&gt; " {
		t.Error(got)
	}
}
