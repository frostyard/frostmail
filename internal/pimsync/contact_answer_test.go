package pimsync_test

import (
	"encoding/json/v2"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/store"
)

func TestOutlookCreateKeepsAnswer(t *testing.T) {
	for _, code := range []int{http.StatusForbidden, http.StatusInternalServerError} {
		t.Run(http.StatusText(code), func(t *testing.T) {
			b := graphWrite("", "", (*bench).createContact)(t)
			ctx := t.Context()
			id := b.contactID()
			b.wire.a = failContactRead(code)
			for range 3 {
				b.sync()
				if got := b.here(); got != "Contacts: mine, no version" || b.contactID() != id {
					t.Fatalf("while the read fails: local %s, want one contact with ID %d", got, id)
				}
				b.now = b.now.Add(2 * time.Hour)
			}
			if len(b.server()) != 1 || posts(b) != 1 {
				t.Fatalf("while the read fails: server %s, requests %v", b.there(), b.wire.sent)
			}
			b.wire.a = &answer{}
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

// failContactRead leaves the folder listing and photo requests working.
func failContactRead(code int) *answer {
	return &answer{reads: true, allReads: true, reply: func(w *wire, r *http.Request) (*http.Response, error) {
		if _, id, ok := strings.Cut(r.URL.Path, "/me/contacts/"); ok && id != "delta" && !strings.Contains(id, "/") {
			return status(code)(w, r)
		}
		return w.base.RoundTrip(r)
	}}
}

func posts(b *bench) int {
	var n int
	for _, method := range b.wire.sent {
		if method == http.MethodPost {
			n++
		}
	}
	return n
}

func TestOutlookCreateDeletedElsewhere(t *testing.T) {
	for _, code := range []int{http.StatusNotFound, http.StatusForbidden, http.StatusInternalServerError} {
		t.Run(http.StatusText(code), func(t *testing.T) {
			b := graphWrite("", "", (*bench).createContact)(t)
			if code == http.StatusNotFound {
				b.wire.a = &answer{reply: func(w *wire, r *http.Request) (*http.Response, error) {
					resp, err := w.base.RoundTrip(r)
					b.theirs("gone") // deleted between the POST and the first read
					return resp, err
				}}
			} else {
				b.wire.a = failContactRead(code)
				b.sync()
				b.theirs("gone")
				b.wire.a = &answer{}
			}
			b.sync()
			b.now = b.now.Add(2 * time.Hour)
			b.sync()
			if got := b.here(); got != "gone" || b.there() != "gone" || len(b.rows()) != 0 || posts(b) != 1 {
				t.Fatalf("after remote deletion: local %s, server %s, queue %s, requests %v", got, b.there(), b.queue(), b.wire.sent)
			}
			copies := must[[]store.KeptCopy](t)(b.db.KeptCopies(t.Context()))
			if len(copies) != 1 || copies[0].Kind != api.KeptKindContact || copies[0].Title != "Mine" ||
				!strings.Contains(string(copies[0].Source), "FN:Mine") {
				t.Fatalf("safety copies: %+v", copies)
			}
		})
	}
}

func TestOutlookCreateCanBeDroppedWhileReadFails(t *testing.T) {
	b := graphWrite("", "", (*bench).createContact)(t)
	id := b.contactID()
	b.wire.a = failContactRead(http.StatusInternalServerError)
	b.sync()
	b.deleteContact()
	if got := b.here(); got != "gone" || len(b.rows()) != 0 {
		t.Fatalf("after local delete: local %s, queue %s", got, b.queue())
	}
	b.now = b.now.Add(2 * time.Hour)
	b.sync()
	if got := b.here(); got != "Contacts: mine, server's version" || b.contactID() == id ||
		b.there() != "mine" || posts(b) != 1 || slices.Contains(b.wire.sent, "DELETE") {
		t.Fatalf("after listing: local %s, server %s, requests %v", got, b.there(), b.wire.sent)
	}
}

func TestOutlookCreate202UsesOrdinaryReadBack(t *testing.T) {
	b := graphWrite("", "", (*bench).createContact)(t)
	id := b.contactID()
	b.wire.a = &answer{reply: func(w *wire, r *http.Request) (*http.Response, error) {
		resp, err := w.base.RoundTrip(r)
		if err != nil {
			return nil, err
		}
		resp.StatusCode = http.StatusAccepted // with the created contact in the body
		w.a = &answer{reads: true, reply: func(w *wire, r *http.Request) (*http.Response, error) {
			if r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/me/contacts/") && !strings.HasSuffix(r.URL.Path, "/delta") {
				if rows := b.rows(); len(rows) == 1 && rows[0].answer != "" {
					t.Fatalf("202 recorded as a confirmed create: %s", rows[0].answer)
				}
			}
			return w.base.RoundTrip(r)
		}}
		return resp, nil
	}}
	b.sync()
	b.now = b.now.Add(2 * time.Hour)
	b.sync()
	if got := b.here(); got != "Contacts: mine, server's version" || b.contactID() != id ||
		b.there() != "mine" || posts(b) != 1 || len(b.rows()) != 0 {
		t.Fatalf("after 202: local %s, server %s, queue %s, requests %v", got, b.there(), b.queue(), b.wire.sent)
	}
}
