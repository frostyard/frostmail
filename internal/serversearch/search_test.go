package serversearch_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/imapx"
	"github.com/frostyard/frostmail/internal/imapx/imapxtest"
	"github.com/frostyard/frostmail/internal/mailsync"
	"github.com/frostyard/frostmail/internal/notify"
	"github.com/frostyard/frostmail/internal/rpctest"
	"github.com/frostyard/frostmail/internal/store"
)

const (
	fold        = "ServerSearchProof"
	phrase      = "archive needle"
	queryPhrase = "aRCHIVE nEEDLE"
	subject     = "Old project"
)

func TestServerSearchOverRPC(t *testing.T) {
	for _, extended := range []bool{false, true} {
		t.Run(fmt.Sprintf("esearch=%t", extended), func(t *testing.T) {
			var mem *imapxtest.Mem
			if extended {
				mem = imapxtest.StartMemFull(t)
			} else {
				mem = imapxtest.StartMem(t)
			}
			proveSearch(t, mem.DialOptions(), false)
		})
	}
}

type proof struct {
	t     *testing.T
	srv   *rpctest.Server
	c     *api.Client
	query api.ServersearchSearchParams
	data  string
	ann   *atomic.Int64
}

type snapshot struct {
	seq      int64
	mail     []int64
	boxes    []store.Mailbox
	flags    []store.FlagUpdate
	selected imapx.Selected
	ann      int64
	files    []string
}

func must[T any](t *testing.T, got T, err error) T {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func opened(t *testing.T, opts imapx.DialOptions) *imapx.Session {
	t.Helper()
	s, err := imapx.Open(t.Context(), opts)
	s = must(t, s, err)
	t.Cleanup(s.Disconnect)
	return s
}

func newProof(t *testing.T, opts imapx.DialOptions, now time.Time, logs *proofLog) proof {
	t.Helper()
	data := t.TempDir()
	ann := new(atomic.Int64)
	srv := rpctest.StartWith(t, rpctest.Options{DataDir: data, Log: slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
		Sync: &mailsync.Config{NoPrefetch: true, PollInterval: time.Hour, Now: func() time.Time { return now },
			Trace: func(int64) io.Writer { return logs },
			Announce: func(_ context.Context, _ int64, mail []notify.Mail) error {
				ann.Add(int64(len(mail)))
				return nil
			}}})
	c := srv.Dial(t)
	ctx := t.Context()
	_, err := c.Events().Subscribe(ctx, nil)
	check(t, err)
	server := api.ServerConfig{Host: opts.Host, Port: int64(opts.Port), TLS: opts.TLS, Username: opts.Username}
	a, err := c.Account().Create(ctx, &api.AccountCreateParams{Kind: api.AccountKindIMAP,
		Email: "search@mailtest.test", Auth: api.AuthKindPassword, IMAP: &server, SMTP: &server, SyncDays: new(int64(7))})
	a = must(t, a, err)
	p := proof{t: t, srv: srv, c: c, data: data, ann: ann, query: api.ServersearchSearchParams{AccountID: a.ID}}
	check(t, c.Account().SetPassword(ctx, &api.AccountSetPasswordParams{ID: a.ID, Password: opts.Password}))
	p.waitIdle()
	mb, err := srv.DB.MailboxByPath(ctx, a.ID, fold)
	p.query.MailboxID = must(t, mb, err).ID
	p.query.Query = `"` + queryPhrase + `" from:sender subject:"` + subject + `"`
	return p
}

func (p proof) waitIdle() {
	p.t.Helper()
	selectFor(p.t, "sync idle", func(ctx context.Context) bool {
		select {
		case e, ok := <-p.c.Notifications():
			if !ok {
				p.t.Fatal("RPC disconnected")
			}
			ev, err := api.DecodeEvent(e.Event, e.Data)
			v, ok := must(p.t, ev, err).(api.SyncProgress)
			return ok && v.Status.AccountID == p.query.AccountID && v.Status.Phase == api.SyncPhaseIdle
		case <-ctx.Done():
			return false
		}
	})
}

func selectFor(t *testing.T, what string, ready func(context.Context) bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	for ctx.Err() == nil {
		if ready(ctx) {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

func await(t *testing.T, what string, ch <-chan struct{}) {
	t.Helper()
	selectFor(t, what, func(ctx context.Context) bool {
		select {
		case <-ch:
			return true
		case <-ctx.Done():
			return false
		}
	})
}

func (p proof) observe(observer *imapx.Session) snapshot {
	p.t.Helper()
	ctx := p.t.Context()
	seq, err := p.srv.DB.LatestSeq(ctx)
	check(p.t, err)
	ids, err := p.srv.DB.ViewIDs(ctx, store.ViewFilter{AccountID: p.query.AccountID})
	check(p.t, err)
	boxes, err := p.srv.DB.ListMailboxes(ctx, p.query.AccountID)
	check(p.t, err)
	sel, err := observer.Select(ctx, fold)
	check(p.t, err)
	uids, err := observer.UIDs(ctx)
	check(p.t, err)
	flags, err := observer.FetchFlags(ctx, uids, 0)
	check(p.t, err)
	var files []string
	for _, name := range []string{"blobs", "parts"} {
		err = filepath.WalkDir(filepath.Join(p.data, name), func(path string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				files = append(files, path)
			}
			return err
		})
		if !errors.Is(err, os.ErrNotExist) {
			check(p.t, err)
		}
	}
	return snapshot{seq: seq, mail: ids, boxes: boxes, selected: sel, flags: flags, ann: p.ann.Load(), files: files}
}

func proveSearch(t *testing.T, upstream imapx.DialOptions, reset bool) {
	t.Helper()
	ctx := t.Context()
	now := time.Now().UTC().Truncate(24 * time.Hour).Add(13 * time.Hour)
	cutoff := mailsync.WindowStart(7, now)
	writer := opened(t, upstream)
	check(t, writer.Create(ctx, fold))
	old := strings.Replace(message("sender", "old", true), "From: sender@mailtest.test",
		"From: =?UTF-8?Q?Jos=C3=A9?= <sender@mailtest.test>", 1)
	oldUID := imapxtest.AppendAt(t, upstream, fold, old, cutoff.Add(-time.Second))
	imapxtest.AppendAt(t, upstream, fold, message("sender", "boundary", false), cutoff)
	imapxtest.AppendAt(t, upstream, fold, message("other", "not-a-hit", false), cutoff.Add(-48*time.Hour))
	observerOpts := upstream
	observerOpts.ReadOnly = true
	observer := opened(t, observerOpts)
	px, opts := proxyTo(t, upstream)
	logs := new(proofLog)
	p := newProof(t, opts, now, logs)
	before := p.observe(observer)
	if before.selected.Messages != 3 || len(before.mail) != 1 || before.ann != 0 {
		t.Fatalf("fixture: server=%d local=%d notifications=%d", before.selected.Messages, len(before.mail), before.ann)
	}
	out, err := p.c.Serversearch().Search(ctx, &p.query)
	if out = must(t, out, err); out.Status != api.ServerSearchStatusOk || out.Folder != fold || out.Cutoff == nil || !out.Cutoff.Equal(cutoff) ||
		len(out.Hits) != 1 || out.Hits[0].From != "José <sender@mailtest.test>" || out.Hits[0].Subject != subject {
		t.Fatalf("wrong archive hit or scope: %+v", out)
	}
	hit := &api.ServersearchOpenParams{Handle: out.Hits[0].Handle}
	other := p.srv.Dial(t)
	assertOpen(t, other, hit, api.ServerSearchStatusStale, "")
	assertOpen(t, p.c, hit, api.ServerSearchStatusOk, "archive needle in old")
	after := p.observe(observer)
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("search or open changed state: before=%+v after=%+v", before, after)
	}
	if !strings.Contains(strings.Join(px.commands(), "\n"), "BODY.PEEK") {
		t.Fatal("the archive open did not use PEEK")
	}
	for _, line := range px.commands() {
		if strings.Contains(line, "X-GM-") || strings.Contains(line, " BODY[") || strings.Contains(line, " STORE ") {
			t.Fatal("archive traffic included a provider extension or non-PEEK command")
		}
	}
	t.Logf("%s cutoff %v: one old hit read; server messages=%d local messages=%d notifications=%d durable seq=%d, flags and files unchanged",
		fold, cutoff, before.selected.Messages, len(before.mail), before.ann, before.seq)

	unknown := p.query
	unknown.Query += " filename:sample.pdf"
	if _, err := p.c.Serversearch().Search(ctx, &unknown); !strings.Contains(fmt.Sprint(err), "filename: works only in mail on this computer") {
		t.Fatalf("unsupported filter not named: %v", err)
	}
	assertOpen(t, p.c, hit, api.ServerSearchStatusStale, "") // even invalid replacements discard
	missing := p.query
	missing.Query = `subject:"absent from the folder"`
	empty, err := p.c.Serversearch().Search(ctx, &missing)
	if empty = must(t, empty, err); empty.Status != api.ServerSearchStatusEmpty {
		t.Fatalf("empty search reported %s", empty.Status)
	}
	p.proveIndependence(px, other)
	out, err = p.c.Serversearch().Search(ctx, &p.query)
	out = must(t, out, err)
	if len(out.Hits) != 1 || out.Status != api.ServerSearchStatusOk {
		t.Fatalf("search after cancel: %+v", out)
	}
	hit.Handle = out.Hits[0].Handle
	if reset {
		prior, err := observer.Select(ctx, fold)
		check(t, err)
		check(t, writer.Rename(ctx, fold, fold+"Previous"))
		check(t, writer.Create(ctx, fold))
		newUID := imapxtest.AppendAt(t, upstream, fold, message("sender", "replacement", false), cutoff.Add(-72*time.Hour))
		next, err := observer.Select(ctx, fold)
		check(t, err)
		if prior.UIDValidity == next.UIDValidity || oldUID == 0 || newUID != oldUID {
			t.Fatalf("need a new generation with a reused UID, got %d/%d and %d/%d", prior.UIDValidity, oldUID, next.UIDValidity, newUID)
		}
		assertOpen(t, p.c, hit, api.ServerSearchStatusStale, "")
		t.Logf("stale handle refused after UIDVALIDITY %d → %d with UID %d reused", prior.UIDValidity, next.UIDValidity, oldUID)
	} else if oldUID != 0 && writer.Caps.UIDPlus {
		_, err := writer.Select(ctx, fold)
		check(t, err)
		check(t, writer.StoreFlags(ctx, []uint32{oldUID}, []string{`\Deleted`}, nil))
		check(t, writer.Expunge(ctx, []uint32{oldUID}))
		assertOpen(t, p.c, hit, api.ServerSearchStatusStale, "")
	}
	if strings.Contains(logs.String(), queryPhrase) || strings.Contains(logs.String(), "absent from the folder") {
		t.Fatal("server search terms were logged, despite use of an untraced session")
	}
}

func assertOpen(t *testing.T, c *api.Client, p *api.ServersearchOpenParams, status api.ServerSearchStatus, text string) {
	t.Helper()
	out, err := c.Serversearch().Open(t.Context(), p)
	if out = must(t, out, err); out.Status != status || out.Text != text {
		t.Fatalf("open = %+v, want %s with %q", out, status, text)
	}
}

func (p proof) proveIndependence(px *imapProxy, other *api.Client) {
	p.t.Helper()
	ctx := p.t.Context()
	syncHeld := px.hold(p.t, "LIST")
	check(p.t, p.c.Sync().Now(ctx, &api.SyncNowParams{AccountID: p.query.AccountID}))
	await(p.t, "sync LIST", syncHeld.reached)
	// Since LIST is gated, the next UID SEARCH can only be the archive job.
	searchHeld := px.hold(p.t, "UID SEARCH")
	status := p.startSearch()
	await(p.t, "server search", searchHeld.reached)
	if _, err := other.Serversearch().Search(ctx, &p.query); !errors.Is(err, &api.Error{Code: api.CodeConflict}) {
		p.t.Fatalf("second job for same account: %v", err)
	}
	check(p.t, p.c.Serversearch().Cancel(ctx, nil))
	p.wantStatus(status, api.ServerSearchStatusCancelled)
	searchHeld.release()
	p.t.Log("cancel returned cancelled with the sync LIST still held")

	slow := px.hold(p.t, "UID SEARCH")
	status = p.startSearch()
	await(p.t, "second server search", slow.reached)
	syncHeld.release()
	p.waitIdle()
	select {
	case got := <-status:
		p.t.Fatalf("search finished while held: %s", got)
	default:
	}
	p.t.Log("sync reached idle with the second SEARCH still held")
	check(p.t, p.c.Serversearch().Cancel(ctx, nil))
	p.wantStatus(status, api.ServerSearchStatusCancelled)
	slow.release()
}

func (p proof) startSearch() <-chan api.ServerSearchStatus {
	ch := make(chan api.ServerSearchStatus, 1)
	go func() {
		result, err := p.c.Serversearch().Search(p.t.Context(), &p.query)
		if err != nil {
			ch <- api.ServerSearchStatusFailed
			return
		}
		ch <- result.Status
	}()
	return ch
}

func (p proof) wantStatus(ch <-chan api.ServerSearchStatus, want api.ServerSearchStatus) {
	p.t.Helper()
	selectFor(p.t, "search status", func(ctx context.Context) bool {
		select {
		case got := <-ch:
			if got != want {
				p.t.Fatalf("search status = %s, want %s", got, want)
			}
			return true
		case <-ctx.Done():
			return false
		}
	})
}

func message(from, id string, multipart bool) string {
	head := "Subject: " + subject + "\r\nFrom: " + from + "@mailtest.test\r\nDate: Sun, 01 Oct 2023 04:00:00 +0000\r\n" +
		"Message-ID: <" + id + "@mailtest.test>\r\n"
	text := phrase + " in " + id + "\r\n"
	if !multipart {
		return head + "\r\n" + text
	}
	return head + "MIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=test-boundary\r\n\r\n" +
		"--test-boundary\r\nContent-Type: text/html\r\n\r\n<p>" + strings.TrimSpace(text) + "</p>\r\n" +
		"--test-boundary\r\nContent-Type: application/octet-stream\r\nContent-Disposition: attachment; filename=sample.bin\r\n\r\n" +
		strings.Repeat(strings.Repeat("x", 128)+"\r\n", 17000) + "--test-boundary--\r\n"
}

type proofLog struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *proofLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}
func (l *proofLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}
