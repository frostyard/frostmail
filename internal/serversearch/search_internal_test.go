package serversearch

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/imapx"
)

func TestQuery(t *testing.T) {
	got, err := parseQuery(`lunch "from:bob" FROM:ann subject:"q3 plan"`)
	want := []imapx.ArchiveTerm{{Text: "lunch"}, {Text: "from:bob"}, {Field: "from", Text: "ann"}, {Field: "subject", Text: "q3 plan"}}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("parsed %+v, %v; want %+v", got, err, want)
	}
	for in, want := range map[string]string{
		"report filename:a.pdf": "filename: works only in mail on this computer", "to:x": "to:", "cc:x": "cc:",
		"has:attachment": "has:", "before:2026-08-07": "before:", "in:all": "in:", "size:20": "size:", "subject:": "subject:",
		`from:"open`: "from:", `subject:"good"bad`: "subject:", "-subject:x": "-subject:", "-term": "negation",
		`""`: "quoted phrase", "foo\x00bar": "word", "   ": "at least one", strings.Repeat("term ", 33): "32 terms",
	} {
		if got, err := parseQuery(in); got != nil || err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("parse %q: %+v, %v; want refusal naming %q", in, got, err, want)
		}
	}
}

func TestScopeExpiryAndDisconnect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		conn, disconnect := context.WithCancel(t.Context())
		defer disconnect()
		var sc Scope
		s := sc.start(conn, handleTTL)
		r := &result{uids: map[string]uint32{"opaque": 42}}
		if !sc.publish(s, r) {
			t.Fatal("could not publish live search")
		}
		if _, _, uid := sc.lookup("opaque"); uid != 42 {
			t.Fatalf("live hit UID = %d", uid)
		}
		<-s.ctx.Done()
		synctest.Wait()
		if sc.current != nil {
			t.Fatal("expired scope kept its results")
		}
		s = sc.start(conn, handleTTL)
		if !sc.publish(s, r) {
			t.Fatal("could not publish second search")
		}
		disconnect()
		synctest.Wait()
		if sc.current != nil {
			t.Fatal("disconnected scope kept its results")
		}
	})
}

func TestStatusOfTimedOutRequest(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), -time.Second)
	defer cancel()
	if got := status(ctx, context.Canceled); got != api.ServerSearchStatusTimeout {
		t.Fatalf("request deadline classified as %s", got)
	}
	for err, want := range map[error]api.ServerSearchStatus{
		io.EOF:                              api.ServerSearchStatusOffline,
		errors.New("server refused search"): api.ServerSearchStatusFailed,
		imapx.ErrSearchTooBroad:             api.ServerSearchStatusToobroad,
		imapx.ErrArchiveReadLimit:           api.ServerSearchStatusLimited,
	} {
		if got := status(t.Context(), err); got != want {
			t.Fatalf("status of %v = %s, want %s", err, got, want)
		}
	}
}
