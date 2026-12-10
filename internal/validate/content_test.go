package validate

import (
	"reflect"
	"testing"
)

func TestHTMLToTextWA(t *testing.T) {
	in := `<h2>Pesanan  dikirim</h2>
<p>Halo <b>Budi</b>, pesanan <strong> INV-1 </strong> &amp; <em>bonus</em> sudah <s>diproses</s> dikirim.</p>
<ul><li>Kaos</li><li>Topi</li></ul>
<p>Lacak di <a href="https://x.id/t/1">sini</a> atau <a href="https://x.id">https://x.id</a>.<br>Terima&nbsp;kasih</p>
<style>p{color:red}</style><!-- komentar -->`
	want := "*Pesanan dikirim*\n\nHalo *Budi*, pesanan *INV-1* & _bonus_ sudah ~diproses~ dikirim.\n\n• Kaos\n• Topi\n\nLacak di sini (https://x.id/t/1) atau https://x.id.\nTerima kasih"
	if got := HTMLToText(in, true); got != want {
		t.Errorf("got:\n%s\n\nwant:\n%s", got, want)
	}
	if got := HTMLToText(`<p>Halo <b>Budi</b></p>`, false); got != "Halo Budi" {
		t.Errorf("plain: %q", got)
	}
}

func TestContentRender(t *testing.T) {
	vars := map[string]string{"nama": "A<b>", "order": "INV-9"}
	html := Content{Subject: "Pesanan\n{{order}}", Body: "<p>Halo <b>{{nama}}</b></p>", Format: "html"}

	e := html.Render("email", vars)
	if e.Subject != "Pesanan INV-9" || e.Body != "<p>Halo <b>A&lt;b&gt;</b></p>" || e.Text != "Halo A<b>" {
		t.Errorf("email: %+v", e)
	}
	// WA tanpa wa_body: HTML → teks WA, variabel tidak hilang walau berisi '<'
	if w := html.Render("wa", vars); w.Body != "Halo *A<b>*" || w.Format != "text" {
		t.Errorf("wa: %+v", w)
	}
	// wa_body diutamakan
	html.WABody = "Hai {{nama}} ({{order}})"
	if w := html.Render("wa", vars); w.Body != "Hai A<b> (INV-9)" {
		t.Errorf("wa_body: %+v", w)
	}
	text := Content{Subject: "s", Body: " Hai *{{nama}}* ", Format: "text"}
	if w := text.Render("wa", vars); w.Body != "Hai *A<b>*" {
		t.Errorf("wa text: %+v", w)
	}
}

func TestContentCheck(t *testing.T) {
	if e := (Content{Body: "x", Format: "text"}).Check(true, true); e["subject"] == "" {
		t.Error("email tanpa subject harus ditolak")
	}
	if e := (Content{WABody: "x", Format: "text"}).Check(true, false); len(e) != 0 {
		t.Errorf("WA saja cukup wa_body: %v", e)
	}
	if e := (Content{WABody: "x", Subject: "s", Format: "text"}).Check(true, true); e["body"] == "" {
		t.Error("email butuh body")
	}
}

func TestVariables(t *testing.T) {
	got := Variables("Hi {{nama}} {{ order }}", "{{order}} {{total}}")
	if !reflect.DeepEqual(got, []string{"nama", "order", "total"}) {
		t.Error(got)
	}
}
