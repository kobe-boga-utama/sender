package main

import "testing"

func TestDotEnvValue(t *testing.T) {
	cases := map[string]string{
		"tls":                     "tls",
		" 18     # komentar":      "18",
		"abc#def":                 "abc#def", // # tanpa spasi sebelumnya bagian dari nilai
		`"Sender <a@b.id>"`:       "Sender <a@b.id>",
		`"pass # bukan komentar"`: "pass # bukan komentar",
		`'x' # komentar`:          "x",
		"":                        "",
	}
	for in, want := range cases {
		if got := dotEnvValue(in); got != want {
			t.Errorf("%q = %q, mau %q", in, got, want)
		}
	}
}
