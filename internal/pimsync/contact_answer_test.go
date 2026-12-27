package pimsync_test

import (
	"encoding/json/v2"
	"io"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/frostyard/frostmail/api"
)

func TestOutlookCreateKeepsAnswer(t *testing.T) {
	for _, code := range []int{http.StatusForbidden, http.StatusInternalServerError} {
		t.Run(http.StatusText(code), func(t *testing.T) {
			b := graphWrite("", "", (*bench).createContact)(t)
			ctx := t.Context()
			id := b.contactID()
			b.wire.a = &answer{reads: true, reply: status(code)}
			if err := b.m.Replay(ctx, b.acct); err != nil {
				t.Fatal(err)
			}
			if got := b.here(); got != "Contacts: mine, no version" {
				t.Errorf("after the refused read: %s", got)
			}
			b.wire.a = &answer{}
			b.now = b.now.Add(2 * time.Hour)
			b.wire.sent = nil
			if err := b.m.Pass(ctx, b.acct); err != nil {
				t.Fatal(err)
			}
			if got := b.there(); got != "mine" || slices.Contains(b.wire.sent, "POST") {
				t.Fatalf("after recovery: server %s, requests %v", got, b.wire.sent)
			}
			if got := b.contactID(); got != id {
				t.Fatalf("contact changed ID: got %d, want %d", got, id)
			}
		})
	}
}

func TestOutlookCreateKeepsHeadersBeforeRead(t *testing.T) {
	b := graphWrite("", "", (*bench).createContact)(t)
	ctx := t.Context()
	id := b.contactID()
	type answerFields struct {
		Status   int    `json:"status"`
		ID       string `json:"id"`
		Location string `json:"location"`
		ETag     string `json:"etag"`
	}
	var expected answerFields
	b.wire.a = &answer{reply: func(w *wire, req *http.Request) (*http.Response, error) {
		resp, err := w.base.RoundTrip(req)
		if err != nil {
			return nil, err
		}
		for id, c := range b.server() {
			expected.ID, expected.ETag = id, c.etag
		}
		expected.Status = http.StatusCreated
		expected.Location = "https://graph.microsoft.com/v1.0/me/contacts('" + expected.ID + "')"
		resp.Header.Set("Location", expected.Location)
		resp.Header.Set("ETag", expected.ETag)
		_ = resp.Body.Close()
		resp.Body, resp.ContentLength = io.NopCloser(brokenBody{}), -1
		w.a = &answer{reads: true, reply: func(_ *wire, r *http.Request) (*http.Response, error) {
			rows := b.rows()
			if len(rows) != 1 {
				t.Fatalf("at first GET, got %d change rows", len(rows))
			}
			var got answerFields
			if err := json.Unmarshal([]byte(rows[0].answer), &got); err != nil || got != expected || rows[0].answerID != expected.ID {
				t.Fatalf("at first GET, want %+v saved, got %q (%v)", expected, rows[0].answer, err)
			}
			return status(http.StatusForbidden)(w, r)
		}}
		return resp, nil
	}}
	if err := b.m.Replay(ctx, b.acct); err != nil {
		t.Fatal(err)
	}
	if got := b.wire.sent; !slices.Equal(got, []string{"POST", "GET"}) {
		t.Fatalf("requests = %v", got)
	}
	// A later edit waits for a read; it isn't folded into another POST.
	b.updateContact(api.ContactFields{Note: ptr("Later")})
	b.wire.a = &answer{}
	b.wire.sent = nil
	for range 2 {
		if err := b.m.Replay(ctx, b.acct); err != nil {
			t.Fatal(err)
		}
	}
	if got := b.there(); got != "mine+later" || slices.Contains(b.wire.sent, "POST") || b.contactID() != id {
		t.Fatalf("after read and edit: server %s, requests %v", got, b.wire.sent)
	}
}
