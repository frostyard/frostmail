package engine

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/blob"
	"github.com/frostyard/frostmail/internal/render"
	"github.com/frostyard/frostmail/internal/store"
)

func TestRemoteImagePolicy(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	path := filepath.Join(root, "mail.db")
	blobs := blob.New(filepath.Join(root, "blobs"))
	var requests sync.Map
	img, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jX1sAAAAASUVORK5CYII=")
	if err != nil {
		t.Fatal(err)
	}
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Store(r.URL.Path, true)
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(img)
	}))
	t.Cleanup(endpoint.Close)

	var m messages
	open := func(allow func(netip.Addr) bool) {
		t.Helper()
		db, err := store.Open(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		parts := &render.PartsCache{Root: filepath.Join(root, "parts")}
		m = messages{Deps{DB: db, Blobs: blobs, Render: &render.Renderer{Parts: parts, Fetcher: render.NewFetcher(parts, allow)}}}
	}
	restart := func(allow func(netip.Addr) bool) {
		t.Helper()
		if err := m.DB.Close(); err != nil {
			t.Fatal(err)
		}
		m = messages{}
		open(allow)
	}
	loopback := func(a netip.Addr) bool { return a.IsLoopback() }
	open(loopback)
	t.Cleanup(func() {
		if m.DB != nil {
			_ = m.DB.Close()
		}
	})

	var accountID, mailboxID int64
	err = m.DB.Tx(ctx, func(tx *store.Tx) error {
		a, err := tx.InsertAccount(ctx, store.Account{Kind: api.AccountKindIMAP, Email: "reader@example.test", Auth: api.AuthKindPassword,
			IMAP: store.ServerConfig{Host: "example.test", Port: 993, TLS: api.TLSModeTLS, Username: "reader@example.test"},
			SMTP: store.ServerConfig{Host: "example.test", Port: 587, TLS: api.TLSModeStartTLS, Username: "reader@example.test"}})
		if err != nil {
			return err
		}
		boxes, err := tx.ReplaceMailboxes(ctx, a.ID, []store.ServerMailbox{{Path: "INBOX", Role: api.MailboxRoleInbox, Selectable: true}})
		if err != nil {
			return err
		}
		accountID, mailboxID = a.ID, boxes[0].ID
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	var uid uint32
	add := func(address, auth, imagePath string) int64 {
		t.Helper()
		raw := fmt.Sprintf("From: Same Name <%s>\r\nSubject: %s\r\nContent-Type: text/html\r\n\r\n"+
			`<p>Hello</p><img src="%s%s"><img src="%s%s-pixel" width="1" height="1">`,
			address, imagePath, endpoint.URL, imagePath, endpoint.URL, imagePath)
		blobID, err := blobs.Put(ctx, strings.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		uid++
		var id int64
		err = m.DB.Tx(ctx, func(tx *store.Tx) error {
			ids, err := tx.InsertHeaders(ctx, accountID, mailboxID, []store.MessageHeader{{
				UID: uid, InternalDate: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), Subject: imagePath,
				From: store.Address{Name: "Same Name", Addr: address}, AuthResults: auth,
			}})
			if err != nil {
				return err
			}
			id = ids[0]
			return tx.SetBody(ctx, id, blobID)
		})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	set := func(id int64, policy api.RemoteImagePolicy) {
		t.Helper()
		if err := m.SetRemoteImagePolicy(ctx, &api.MessageSetRemoteImagePolicyParams{ID: id, Policy: policy}); err != nil {
			t.Fatal(err)
		}
	}
	check := func(id int64, imagePath string, explicit *bool, policy api.RemoteImagePolicy, loaded bool) {
		t.Helper()
		r, err := m.Render(ctx, &api.MessageRenderParams{ID: id, Remote: explicit})
		if err != nil {
			t.Fatal(err)
		}
		_, requested := requests.Load(imagePath)
		_, tracked := requests.Load(imagePath + "-pixel")
		if r.RemoteImagePolicy == nil || *r.RemoteImagePolicy != policy ||
			requested != loaded || strings.Contains(r.HTML, "data:image/png;base64,") != loaded ||
			(r.Remote == 0) != loaded || tracked || r.Trackers != 1 {
			t.Errorf("%s: expected %s/loaded=%t, got %+v, endpoint requested=%t tracked=%t", imagePath, policy, loaded, r, requested, tracked)
		}
	}

	const (
		a = "a@example.test"
		b = "b@example.test"
		c = "c@example.test"
	)
	yes, no := true, false
	set(add(a, "", "/setup-a"), api.RemoteImagePolicyAlways)
	bID := add(b, "", "/setup-b")
	set(bID, api.RemoteImagePolicyNever)
	restart(loopback)
	check(add("A@EXAMPLE.TEST", "", "/always"), "/always", nil, api.RemoteImagePolicyAlways, true)
	check(add(a, "", "/explicit-false"), "/explicit-false", &no, api.RemoteImagePolicyAlways, false)
	check(add(b, "", "/never"), "/never", nil, api.RemoteImagePolicyNever, false)
	check(add(b, "", "/never-manual"), "/never-manual", &yes, api.RemoteImagePolicyNever, false)
	check(add(c, "", "/unset"), "/unset", nil, api.RemoteImagePolicyDefault, false)
	check(add(c, "", "/unset-manual"), "/unset-manual", &yes, api.RemoteImagePolicyDefault, true)
	check(add(a, "mx.example; dmarc=fail", "/sender-check-fail"), "/sender-check-fail", nil, api.RemoteImagePolicyAlways, false)
	if err := m.DB.Tx(ctx, func(tx *store.Tx) error { return tx.Block(ctx, []string{a}) }); err != nil {
		t.Fatal(err)
	}
	check(add(a, "", "/blocked"), "/blocked", nil, api.RemoteImagePolicyAlways, false)
	check(add(a, "mx.example; dmarc=fail", "/warned-manual"), "/warned-manual", &yes, api.RemoteImagePolicyAlways, true)
	if err := m.DB.Tx(ctx, func(tx *store.Tx) error { return tx.Unblock(ctx, []string{a}) }); err != nil {
		t.Fatal(err)
	}
	set(bID, api.RemoteImagePolicyDefault)
	restart(loopback)
	check(add(b, "", "/reset"), "/reset", nil, api.RemoteImagePolicyDefault, false)
	check(add(b, "", "/reset-manual"), "/reset-manual", &yes, api.RemoteImagePolicyDefault, true)
	restart(nil) // use the real fetcher's non-public destination check
	check(add(a, "", "/non-public"), "/non-public", nil, api.RemoteImagePolicyAlways, false)
}
