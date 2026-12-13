package provider

import "testing"

func TestNotOnWhatsApp(t *testing.T) {
	if !notOnWhatsApp(`waha 500: {"message":"2 UNKNOWN: recipient is not on WhatsApp: no LID found for 62895151231559@s.whatsapp.net"}`) {
		t.Error("harus terdeteksi permanen")
	}
	if notOnWhatsApp("waha 500: session not ready") {
		t.Error("error sesi harus tetap sementara")
	}
}

func TestSessionMissingIsTemporary(t *testing.T) {
	if notOnWhatsApp(`waha 422: session "x" does not exist`) {
		t.Error("sesi tidak ada bukan masalah nomor")
	}
}

func TestSignVerifyToken(t *testing.T) {
	tok := SignToken("rahasia", "email", "a.b@contoh.id")
	if ch, addr, ok := VerifyToken("rahasia", tok); !ok || ch != "email" || addr != "a.b@contoh.id" {
		t.Fatalf("token sah ditolak: %q %q %v", ch, addr, ok)
	}
	for _, bad := range []string{"", "tanpa-titik", tok + "x", tok[:len(tok)-1], "." + tok} {
		if _, _, ok := VerifyToken("rahasia", bad); ok {
			t.Errorf("token rusak diterima: %q", bad)
		}
	}
	if _, _, ok := VerifyToken("lain", tok); ok {
		t.Error("token dengan secret lain diterima")
	}
}
