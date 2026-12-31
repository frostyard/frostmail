package serversearch_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/imapx"
	"github.com/frostyard/frostmail/internal/imapx/imapxtest"
	"github.com/frostyard/frostmail/internal/oauth"
	"github.com/frostyard/frostmail/internal/rpctest"
	"github.com/frostyard/frostmail/internal/secrets"
	"github.com/frostyard/frostmail/internal/store"
)

func archiveAccount(opts imapx.DialOptions, kind api.AccountKind, auth api.AuthKind) store.Account {
	cfg := store.ServerConfig{Host: opts.Host, Port: opts.Port, TLS: opts.TLS, Username: opts.Username}
	return store.Account{Kind: kind, Email: "search@mailtest.test", Auth: auth, IMAP: cfg, SMTP: cfg, SyncDays: 7}
}

func TestArchiveRefreshesExpiredAndRefusedMicrosoftTokens(t *testing.T) {
	ctx := t.Context()
	const grant = "stored-grant"
	const good = "accepted-token"
	var exchanges atomic.Int32
	tokens := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil || r.Form.Get("grant_type") != "refresh_token" || r.Form.Get("refresh_token") != grant {
			http.Error(w, "expected the stored refresh grant", http.StatusBadRequest)
			return
		}
		token := good
		// Seed the cache with a good token. Then each request must refresh
		// an expired token, and retry once after the first new token's NO.
		if n := exchanges.Add(1); n == 2 || n == 4 || n >= 6 {
			token = "refused-token"
		}
		_, _ = fmt.Fprintf(w, `{"access_token":%q,"expires_in":3600}`, token)
	}))
	t.Cleanup(tokens.Close)
	ms := oauth.Microsoft
	ms.TokenURL = tokens.URL
	srv := rpctest.StartWith(t, rpctest.Options{OAuthEndpoints: map[string]oauth.Endpoint{"microsoft": ms}})
	var hours atomic.Int64
	now := time.Now().UTC()
	srv.OAuth.Now = func() time.Time { return now.Add(time.Duration(hours.Load()) * time.Hour) }
	mem := imapxtest.StartMemFullOAuth(t, good)
	opts := mem.DialOptions()
	imapxtest.AppendAt(t, opts, "INBOX", message("sender", "old", false), now.AddDate(0, 0, -20))
	observer := opened(t, opts)
	sel, err := observer.Select(ctx, "INBOX")
	check(t, err)
	var p api.ServersearchSearchParams
	check(t, srv.DB.Tx(ctx, func(tx *store.Tx) error {
		a, err := tx.InsertAccount(ctx, archiveAccount(opts, api.AccountKindMicrosoft, api.AuthKindOAuth2))
		if err != nil {
			return err
		}
		p.AccountID, p.Query = a.ID, phrase
		mb, err := tx.ReplaceMailboxes(ctx, a.ID, []store.ServerMailbox{{Path: "INBOX", Role: api.MailboxRoleInbox, Selectable: true}})
		if err != nil {
			return err
		}
		p.MailboxID = mb[0].ID
		return tx.SetMailboxSyncState(ctx, mb[0].ID, store.SyncState{UIDValidity: sel.UIDValidity, LastSyncAt: now, ServerCount: sel.Messages})
	}))
	check(t, srv.Secrets.Set(ctx, secrets.RefreshToken(p.AccountID), grant))
	token, err := srv.OAuth.AccessToken(ctx, p.AccountID)
	if err != nil || token != good {
		t.Fatalf("prime the account's mail token: %v", err)
	}
	c := srv.Dial(t)
	hours.Store(2)
	out, err := c.Serversearch().Search(ctx, &p)
	if err != nil || out.Status != api.ServerSearchStatusOk || len(out.Hits) != 1 || exchanges.Load() != 3 {
		t.Fatalf("search with expired then refused token: %+v, %v (%d exchanges)", out, err, exchanges.Load())
	}
	hit := &api.ServersearchOpenParams{Handle: out.Hits[0].Handle}
	hours.Store(4)
	assertOpen(t, c, hit, api.ServerSearchStatusOk, "archive needle in old")
	if n := exchanges.Load(); n != 5 {
		t.Fatalf("open refreshed %d times total; want 5 including cache prime and search", n)
	}
	hours.Store(6)
	text, err := c.Serversearch().Open(ctx, hit)
	if text != nil || !strings.Contains(fmt.Sprint(err), "needs a current IMAP sign-in") || exchanges.Load() != 7 {
		t.Fatalf("two refused tokens: %+v, %v (%d exchanges)", text, err, exchanges.Load())
	}
}

func TestArchiveGmailLabelUsesAllMailWindowAndItsOwnGeneration(t *testing.T) {
	ctx := t.Context()
	mem := imapxtest.StartMemFull(t)
	opts := mem.DialOptions()
	writer := opened(t, opts)
	const all, label = "All Mail", "Projects"
	check(t, writer.Create(ctx, all))
	check(t, writer.Create(ctx, label))
	// The applied All Mail cutoff is intentionally not based on today's date.
	applied := time.Now().UTC().AddDate(0, 0, -2)
	cutoff := applied.Truncate(24*time.Hour).AddDate(0, 0, -7)
	var boundaryUID, oldLabelUID uint32
	for _, path := range []string{all, label} {
		old := imapxtest.AppendAt(t, opts, path, message("sender", "old", false), cutoff.Add(-time.Second))
		boundary := imapxtest.AppendAt(t, opts, path, message("sender", "boundary", false), cutoff)
		if path == all {
			boundaryUID = boundary
		} else {
			oldLabelUID = old
		}
	}
	labelSel, err := writer.Select(ctx, label)
	check(t, err)
	allSel, err := writer.Select(ctx, all)
	check(t, err)
	if labelSel.UIDValidity == allSel.UIDValidity {
		t.Fatal("fixture must give All Mail and the label different UID generations")
	}
	uids, err := writer.UIDsSince(ctx, cutoff)
	if err != nil || !slices.Equal(uids, []uint32{boundaryUID}) || boundaryUID == 0 {
		t.Fatalf("All Mail local window: %v, %v; want only boundary UID %d", uids, err, boundaryUID)
	}
	srv := rpctest.Start(t)
	var p api.ServersearchSearchParams
	check(t, srv.DB.Tx(ctx, func(tx *store.Tx) error {
		a, err := tx.InsertAccount(ctx, archiveAccount(opts, api.AccountKindGmail, api.AuthKindPassword))
		if err != nil {
			return err
		}
		p.AccountID, p.Query = a.ID, phrase
		mbs, err := tx.ReplaceMailboxes(ctx, a.ID, []store.ServerMailbox{
			{Path: all, Role: api.MailboxRoleAll, Selectable: true}, {Path: label, Role: api.MailboxRoleNone, Selectable: true},
		})
		if err != nil {
			return err
		}
		if err := tx.MarkGmailLabels(ctx, a.ID); err != nil {
			return err
		}
		p.MailboxID = mbs[1].ID
		labels, err := tx.GmailLabels(ctx, a.ID)
		if err != nil {
			return err
		}
		// As in Gmail sync, only All Mail gets sync state and a UID
		// membership. Its boundary-day message populates the local label.
		_, err = tx.InsertGmail(ctx, a.ID, mbs[0].ID, true, labels, []store.MessageHeader{{
			UID: uids[0], GmMsgID: 42, Labels: []string{label}, InternalDate: cutoff, Subject: subject,
		}})
		if err != nil {
			return err
		}
		return tx.SetMailboxSyncState(ctx, mbs[0].ID, store.SyncState{UIDValidity: allSel.UIDValidity, LastSyncAt: applied, ServerCount: allSel.Messages})
	}))
	check(t, srv.Secrets.Set(ctx, secrets.AccountPassword(p.AccountID), opts.Password))
	mb, err := srv.DB.MailboxByPath(ctx, p.AccountID, label)
	check(t, err)
	ids, err := srv.DB.ViewIDs(ctx, store.ViewFilter{MailboxID: mb.ID})
	if err != nil || len(ids) != 1 || p.MailboxID != mb.ID || !mb.Label {
		t.Fatalf("the All Mail boundary message should populate the label: %+v, %v, %v", mb, ids, err)
	}
	c := srv.Dial(t)
	out, err := c.Serversearch().Search(ctx, &p)
	if err != nil || out.Status != api.ServerSearchStatusOk || out.Folder != label || out.Cutoff == nil || !out.Cutoff.Equal(cutoff) || len(out.Hits) != 1 {
		t.Fatalf("search label outside the applied All Mail window: %+v, %v", out, err)
	}
	hit := &api.ServersearchOpenParams{Handle: out.Hits[0].Handle}
	assertOpen(t, c, hit, api.ServerSearchStatusOk, "archive needle in old")
	check(t, writer.Rename(ctx, label, label+"Previous"))
	check(t, writer.Create(ctx, label))
	newUID := imapxtest.AppendAt(t, opts, label, message("sender", "replacement", false), cutoff.Add(-time.Second))
	next, err := writer.Select(ctx, label)
	check(t, err)
	if next.UIDValidity == labelSel.UIDValidity || newUID == 0 || newUID != oldLabelUID {
		t.Fatalf("fixture must reuse the label UID in a different generation: %d/%d → %d/%d", labelSel.UIDValidity, oldLabelUID, next.UIDValidity, newUID)
	}
	assertOpen(t, c, hit, api.ServerSearchStatusStale, "")
}
