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
