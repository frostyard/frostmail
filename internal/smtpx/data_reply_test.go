package smtpx_test

import (
	"errors"
	"net"
	"strconv"
	"strings"
	"testing"

	"github.com/emersion/go-smtp"
	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/smtpx"
	"github.com/frostyard/frostmail/internal/smtpx/smtpxtest"
)

func TestDefiniteFinalDATAReplies(t *testing.T) {
	for _, code := range []int{250, 451, 550} {
		t.Run(strconv.Itoa(code), func(t *testing.T) {
			s := smtpxtest.Start(t, "secret")
			host, port, _ := net.SplitHostPort(s.Addr)
			p, _ := strconv.Atoi(port)
			if code != 250 {
				s.RefuseNextData(&smtp.SMTPError{Code: code, Message: "test refusal after DATA"})
			}
			const raw = "Subject: Test\r\n\r\nHello\r\n"
			accepted := false
			err := smtpx.Send(t.Context(), smtpx.Options{
				Host: host, Port: p, TLS: api.TLSModeInsecure, Username: "ann", Password: "secret",
				OnAccepted: func() { accepted = true },
			}, smtpx.Envelope{From: "ann@x.test", To: []string{"bob@x.test"}}, int64(len(raw)), strings.NewReader(raw))
			if code == 250 {
				if err != nil || !accepted {
					t.Fatalf("positive control: accepted = %v, send = %v", accepted, err)
				}
				return
			}
			if reply, ok := smtpx.ReplyCode(err); !ok || reply != code || accepted || errors.Is(err, smtpx.ErrDeliveryUnknown) || smtpx.Permanent(err) != (code >= 500) {
				t.Fatalf("accepted = %v, send = %v, want definite refusal %d", accepted, err, code)
			}
		})
	}
}
