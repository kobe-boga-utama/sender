package provider

import (
	"errors"
	"net/textproto"
	"strings"
	"testing"
)

const sampleDSN = "From: MAILER-DAEMON@mx.contoh.id\r\n" +
	"To: noreply@sender.test\r\n" +
	"Subject: Undelivered Mail Returned to Sender\r\n" +
	"MIME-Version: 1.0\r\n" +
	"Content-Type: multipart/report; report-type=delivery-status; boundary=\"B1\"\r\n" +
	"\r\n" +
	"--B1\r\nContent-Type: text/plain\r\n\r\nPesan tidak dapat dikirim.\r\n" +
	"--B1\r\nContent-Type: message/delivery-status\r\n\r\n" +
	"Reporting-MTA: dns; mx.contoh.id\r\n\r\n" +
	"Final-Recipient: rfc822; Salah@Contoh.id\r\nAction: failed\r\nStatus: 5.1.1\r\n" +
	"Diagnostic-Code: smtp; 550 5.1.1 <salah@contoh.id>: Recipient address rejected: User unknown\r\n\r\n" +
	"Final-Recipient: rfc822; penuh@contoh.id\r\nAction: delayed\r\nStatus: 4.2.2\r\n\r\n" +
	"Final-Recipient: rfc822; ok@contoh.id\r\nAction: delivered\r\nStatus: 2.0.0\r\n" +
	"--B1\r\nContent-Type: text/rfc822-headers\r\n\r\n" +
	"From: Sender <noreply@sender.test>\r\nMessage-ID: <abc123@sender.test>\r\nSubject: Halo\r\n" +
	"--B1--\r\n"

func TestParseDSN(t *testing.T) {
	got, err := ParseDSN([]byte(sampleDSN))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("2 penerima (failed + delayed), dapat %+v", got)
	}
	if b := got[0]; b.Address != "salah@contoh.id" || b.Kind != "hard" || b.Status != "5.1.1" || b.MessageID != "<abc123@sender.test>" ||
		!strings.Contains(b.Reason, "User unknown") {
		t.Fatalf("hard: %+v", b)
	}
	if b := got[1]; b.Address != "penuh@contoh.id" || b.Kind != "soft" {
		t.Fatalf("soft: %+v", b)
	}
	if _, err := ParseDSN([]byte("Subject: biasa\r\n\r\nhalo")); !errors.Is(err, ErrNotDSN) {
		t.Fatalf("bukan DSN: %v", err)
	}
}

func TestRcptErrBounce(t *testing.T) {
	cases := []struct {
		code   int
		msg    string
		perm   bool
		bounce bool
	}{
		{550, "5.1.1 user unknown", true, true},
		{553, "mailbox name not allowed", true, true},
		{554, "5.1.2 bad destination", true, true},
		{550, "5.7.1 message rejected as spam", true, false},
		{550, "Relay access denied", true, false},
		{550, "Sender rejected (SPF fail)", true, false},
		{550, "Message rejected as spam", true, false},
		{550, "Requested action not taken", true, false},
		{551, "User not local", true, false},
		{550, "No such user here", true, true},
		{550, "5.2.1 mailbox disabled", true, true},
		{550, "5.2.2 mailbox full", true, false},
		{550, "5.4.5 Daily user sending limit exceeded", false, false},
		{451, "4.3.0 try later", false, false},
	}
	for _, c := range cases {
		var se *SendError
		if !errors.As(rcptErr(&textproto.Error{Code: c.code, Msg: c.msg}), &se) || se.Permanent != c.perm || se.Bounce != c.bounce {
			t.Errorf("%d %s: %+v", c.code, c.msg, se)
		}
	}
}
