package mailsync_test

import (
	"bytes"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-message/mail"
	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/activity"
	"github.com/frostyard/frostmail/internal/imapx/imapxtest"
	"github.com/frostyard/frostmail/internal/oauth"
	"github.com/frostyard/frostmail/internal/rpctest"
	"github.com/frostyard/frostmail/internal/smtpx/smtpxtest"
)

// tokenServer grants "tok-1" for the authorization code "c0de" and keeps
// granting it on refresh.
func tokenServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Form.Get("grant_type") == "authorization_code" && r.Form.Get("code") == "c0de":
			_, _ = io.WriteString(w, `{"access_token":"tok-1","expires_in":3600,"refresh_token":"ref-1"}`)
		case r.Form.Get("grant_type") == "refresh_token" && r.Form.Get("refresh_token") == "ref-1":
			_, _ = io.WriteString(w, `{"access_token":"tok-1","expires_in":3600}`)
		default:
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":"invalid_grant"}`)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// TestMovedDraftAuthenticatesThroughGmail signs in through account.authorize,
// moves a draft while its original account is saving it, and sends over XOAUTH2.
// The memory server has no Gmail extensions, so the generic sync path runs.
func TestMovedDraftAuthenticatesThroughGmail(t *testing.T) {
	mem := imapxtest.StartMemFullOAuth(t, "tok-1")
	sm := smtpxtest.Start(t, "unused")
	sm.Token = "tok-1"
	sm.RequireUser = "submission@gmail.test"
	sourceMem, gates := imapxtest.StartMemFullGated(t)
	sourceSMTP := smtpxtest.Start(t, imapxtest.Password)
	ts := tokenServer(t)
	cfg := testConfig
	cfg.DraftQuiet = 20 * time.Millisecond
	srv := rpctest.StartWith(t, rpctest.Options{
		Sync:           &cfg,
		OAuthEndpoints: map[string]oauth.Endpoint{"google": {AuthURL: "https://accounts.test/auth", TokenURL: ts.URL, Scopes: oauth.Google.Scopes}},
	})
	c := srv.Dial(t)
	ctx := t.Context()
	if _, err := c.Events().Subscribe(ctx, nil); err != nil {
		t.Fatal(err)
	}
	o := sourceMem.DialOptions()
	first, err := c.Account().Create(ctx, &api.AccountCreateParams{
		Kind: api.AccountKindIMAP, Email: "ann@x.test", Auth: api.AuthKindPassword,
		IMAP: &api.ServerConfig{Host: o.Host, Port: int64(o.Port), TLS: o.TLS, Username: o.Username},
		SMTP: sourceSMTP.Config("first@x.test"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Account().SetPassword(ctx, &api.AccountSetPasswordParams{ID: first.ID, Password: imapxtest.Password}); err != nil {
		t.Fatal(err)
	}
	source := &sendHarness{harness: &harness{t: t, srv: srv, c: c, acct: first.ID}, mem: sourceMem, smtp: sourceSMTP}
	source.waitPhase(api.SyncPhaseIdle)
	if _, err := c.Oauth().SetClient(ctx, &api.OauthSetClientParams{Provider: api.OAuthProviderGoogle, ClientID: "cid", ClientSecret: ptr("cs")}); err != nil {
		t.Fatal(err)
	}
	o = mem.DialOptions()
	a, err := c.Account().Create(ctx, &api.AccountCreateParams{
		Kind: api.AccountKindGmail, Email: "ann@gmail.com", Auth: api.AuthKindOAuth2,
		IMAP: &api.ServerConfig{Host: o.Host, Port: int64(o.Port), TLS: o.TLS, Username: imapxtest.Username},
		SMTP: sm.Config(sm.RequireUser),
	})
	if err != nil {
		t.Fatal(err)
	}
	h := &sendHarness{harness: &harness{t: t, srv: srv, c: c, acct: a.ID}, mem: mem, smtp: sm}
	h.waitPhase(api.SyncPhaseUnauthorized) // no grant yet

	res, err := c.Account().Authorize(ctx, &api.AccountAuthorizeParams{ID: a.ID})
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(res.URL)
	back := u.Query().Get("redirect_uri") + "?" + url.Values{"code": {"c0de"}, "state": {u.Query().Get("state")}}.Encode()
	resp, err := http.Get(back)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	h.waitPhase(api.SyncPhaseIdle)
	got, err := c.Account().Get(ctx, &api.AccountGetParams{ID: a.ID})
	if err != nil || !got.SignedIn {
		t.Fatalf("account = %+v, %v", got, err)
	}

	d := source.draft("Over OAuth", []api.Address{bob}, []api.Address{carol}, []api.Address{dan})
	upload, err := c.Draft().AttachData(ctx, &api.DraftAttachDataParams{
		ID: d.ID, Filename: "notes.txt", Size: 7, Data: base64.StdEncoding.EncodeToString([]byte("fixture")),
	})
	if err != nil || upload.Attachment == nil {
		t.Fatalf("attach: %+v, %v", upload, err)
	}
	waitUntil(t, 10*time.Second, "the attachment is saved in the original draft", func() bool {
		stored, err := srv.DB.GetDraft(ctx, d.ID)
		return err == nil && stored.SavedAt.Equal(stored.UpdatedAt)
	})
	// An untagged copy of the old draft's Message-ID must survive the move.
	source.waitServer("Drafts", "the original saved copy", func(raws [][]byte) bool {
		return len(raws) == 1
	})
	oldID := draftMessageID(t, source, d.ID)
	untagged := "From: Ann <ann@x.test>\r\nSubject: Other client\r\nMessage-ID: <" + oldID + ">\r\n\r\nSeparate copy"
	if _, err := sourceMem.User.Append("Drafts", strings.NewReader(untagged), &imap.AppendOptions{Flags: []imap.Flag{imap.FlagDraft}}); err != nil {
		t.Fatal(err)
	}

	hold := gates.HoldAppend()
	t.Cleanup(hold.Release)
	content := d.Content
	content.HTML = "<p>Hello from Gmail</p><p>Edited signature</p>"
	if _, err := c.Draft().Update(ctx, &api.DraftUpdateParams{ID: d.ID, Content: content}); err != nil {
		t.Fatal(err)
	}
	waitHold(t, hold)
	ids, err := c.Identity().List(ctx, &api.IdentityListParams{AccountID: &a.ID})
	if err != nil || len(ids) != 1 {
		t.Fatalf("Gmail identities: %+v, %v", ids, err)
	}
	content.IdentityID = ids[0].ID
	moved, err := c.Draft().Move(ctx, &api.DraftMoveParams{ID: d.ID, AccountID: a.ID, Content: content})
	if err != nil || moved.AccountID != a.ID || len(moved.Attachments) != 1 || moved.Attachments[0].ID != upload.Attachment.ID {
		t.Fatalf("move: %+v, %v", moved, err)
	}
	hold.Release()
	waitNoCopyOps(t, source)
	source.waitServer("Drafts", "only the untagged copy remains", func(raws [][]byte) bool {
		return len(raws) == 1 && bytes.Contains(raws[0], []byte("Subject: Other client"))
	})
	for _, entry := range srv.Activity.Recent(activity.MaxRecent) {
		if entry.Kind == api.ActivityKindDraftcopykept {
			t.Fatalf("proven copies from both APPENDs were deleted: unexpected kept entry %+v", entry)
		}
	}

	h.waitServer("Drafts", "Gmail copy", hasSubject("Over OAuth"))
	id := h.deliver("Drafts", untagged, "Other client", imap.FlagDraft)
	// The destination saved its own Message-ID. Reopening the synced
	// destination copy resolves to the same local draft.
	destID := h.find("Drafts", "Over OAuth")
	if destID == 0 {
		t.Fatal("destination copy has not synced")
	}
	reopened, err := c.Draft().Open(ctx, &api.DraftOpenParams{MessageID: destID})
	if err != nil || reopened.ID != moved.ID || reopened.AccountID != a.ID ||
		reopened.MovedFrom == nil || *reopened.MovedFrom != d.ID {
		t.Fatalf("reopened: %+v, %v", reopened, err)
	}

	// Move an adopted untagged copy back to the first account. It is kept
	// and the original account/path and reason appear in Activity.
	adopted, err := c.Draft().Open(ctx, &api.DraftOpenParams{MessageID: id})
	if err != nil {
		t.Fatal(err)
	}
	reverse := adopted.Content
	reverse.IdentityID = d.Content.IdentityID
	base := activitySeq(h)
	if _, err := c.Draft().Move(ctx, &api.DraftMoveParams{ID: adopted.ID, AccountID: first.ID, Content: reverse}); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 10*time.Second, "activity for the kept copy", func() bool {
		for _, entry := range srv.Activity.Recent(activity.MaxRecent) {
			if entry.Seq > base && entry.Kind == api.ActivityKindDraftcopykept &&
				entry.AccountID != nil && *entry.AccountID == a.ID && entry.Path != nil && *entry.Path == "Drafts" &&
				entry.Reason != nil && *entry.Reason == api.DraftCopyKeptReasonUntagged {
				return true
			}
		}
		return false
	})
	h.waitServer("Drafts", "untagged Gmail copy survives", hasSubject("Other client"))

	item, err := c.Draft().Send(ctx, &api.DraftSendParams{ID: moved.ID})
	if err != nil || item.AccountID != a.ID {
		t.Fatalf("queue: %+v, %v", item, err)
	}
	h.waitOutbox(item.ID, api.OutboxStateSent)
	msgs := sm.Messages()
	if len(sourceSMTP.Messages()) != 0 || len(msgs) != 1 {
		t.Fatalf("submission counts: first %d, Gmail %d", len(sourceSMTP.Messages()), len(msgs))
	}
	msg := msgs[0]
	if msg.AuthUser != sm.RequireUser || msg.From != a.Email || !slices.Equal(msg.To, []string{bob.Address, carol.Address, dan.Address}) {
		t.Fatalf("Gmail submitted as %q from %q to %v", msg.AuthUser, msg.From, msg.To)
	}
	checkMovedRecipientMIME(t, msg.Data, a.Email)
}

func checkMovedRecipientMIME(t *testing.T, raw []byte, from string) {
	t.Helper()
	m, err := mail.CreateReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	for field, want := range map[string]string{"From": from, "To": bob.Address, "Cc": carol.Address} {
		parsed, err := m.Header.AddressList(field)
		if err != nil || len(parsed) != 1 || parsed[0].Address != want {
			t.Fatalf("%s: %v, %v, want %s", field, parsed, err, want)
		}
	}
	if m.Header.Has("Bcc") || m.Header.Has("X-Frostmail-Copy") {
		t.Fatal("recipient MIME exposed Bcc or draft copy tag")
	}
	var body, attachment bool
	for {
		part, err := m.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(part.Body)
		if err != nil {
			t.Fatal(err)
		}
		switch header := part.Header.(type) {
		case *mail.InlineHeader:
			body = body || bytes.Contains(data, []byte("Hello from Gmail")) && bytes.Contains(data, []byte("Edited signature"))
		case *mail.AttachmentHeader:
			name, _ := header.Filename()
			attachment = name == "notes.txt" && string(data) == "fixture"
		}
	}
	if !body || !attachment {
		t.Fatalf("recipient MIME: body preserved = %v, attachment preserved = %v", body, attachment)
	}
}
