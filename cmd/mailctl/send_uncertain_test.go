package main

import (
	"strings"
	"testing"
)

func TestSendWaitReportsUnknownDelivery(t *testing.T) {
	e := newSendEnv(t, 0)
	e.smtp.LoseNextDataReply(nil)
	out, err := runWithStdin(t, "Hello", "--socket", e.srv.Socket, "send", "--to", "bob@x.test", "--wait")
	if err == nil || !strings.Contains(err.Error(), "may have been sent") || strings.Contains(err.Error(), "not sent") {
		t.Fatalf("send = %v\n%s, want a warning without claiming non-delivery", err, out)
	}
}
