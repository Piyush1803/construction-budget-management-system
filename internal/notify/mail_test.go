package notify

import (
	"strings"
	"testing"
	"time"
)

func TestCompose(t *testing.T) {
	at := time.Date(2026, 12, 8, 8, 0, 0, 0, time.UTC)
	b, err := Compose("CBMS <alerts@example.com>", Message{To: "pm@example.com", Subject: "Forecast ₹ overrun", Body: "line 1\nline ₹2"}, at)
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, want := range []string{
		"To: pm@example.com\r\n", "Subject: =?utf-8?q?Forecast_=E2=82=B9_overrun?=\r\n",
		"Content-Transfer-Encoding: quoted-printable", "line 1\r\nline =E2=82=B92",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in\n%s", want, s)
		}
	}
	if _, err := Compose("CBMS <alerts@example.com>", Message{To: "x@example.com", Subject: "a\r\nBcc: evil@example.com"}, at); err == nil {
		t.Error("a subject with a line break was accepted")
	}
	if _, err := Compose("CBMS <alerts@example.com>", Message{To: "not an address"}, at); err == nil {
		t.Error("a bad recipient was accepted")
	}
}
