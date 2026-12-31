package engine_test

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/rpctest"
	"github.com/frostyard/frostmail/internal/store"
)

func setAccountSize(t *testing.T, srv *rpctest.Server, id, size int64) {
	t.Helper()
	if err := srv.DB.Tx(t.Context(), func(tx *store.Tx) error {
		return setSizeForCurrentSMTP(t, tx, id, size)
	}); err != nil {
		t.Fatal(err)
	}
}

func draftWithLimit(t *testing.T, c *api.Client, id, limit int64) *api.Draft {
	t.Helper()
	dr, err := c.Draft().Get(t.Context(), &api.DraftGetParams{ID: id})
	if err != nil {
		t.Fatal(err)
	}
	if dr.AttachmentLimitBytes == nil || *dr.AttachmentLimitBytes != limit {
		t.Fatalf("draft.get attachmentLimitBytes = %v, want %d", dr.AttachmentLimitBytes, limit)
	}
	return dr
}

func fileOfSize(t *testing.T, size int64) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "data.bin")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path, size); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestDraftAttachmentBudget(t *testing.T) {
	for _, tc := range []struct {
		name      string
		smtpSize  int64
		wantLimit int64
		limitText string
	}{
		{"unknown", 0, 25_000_000, "25 MB"},
		{"larger", 42_100_000, 30_000_000, "30 MB"},
		{"fractional", 35_882_577, 25_461_735, "25.4 MB"},
		{"smaller", 1_002_057, 1_501, "1 KB"},
		{"one byte", 1_000_002, 1, "1 byte"},
		{"capped", math.MaxInt64, 49_999_999, "49.9 MB"},
		{"no room", 1_000, 0, "0 bytes"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := rpctest.Start(t)
			c := srv.Dial(t)
			dr := newDraft(t, c)
			setAccountSize(t, srv, dr.AccountID, tc.smtpSize)
			draftWithLimit(t, c, dr.ID, tc.wantLimit)
			if tc.name == "larger" {
				// The chunks path admits files above the old fixed limit too.
				up, err := c.Draft().AttachData(t.Context(), chunk(dr.ID, "big.bin", tc.wantLimit, 0, []byte("a"), nil))
				if err != nil || up.Received != 1 || up.Attachment != nil {
					t.Fatalf("starting larger upload = %+v, %v", up, err)
				}
			}
			if tc.wantLimit > 0 {
				a, err := c.Draft().Attach(t.Context(), &api.DraftAttachParams{ID: dr.ID, Path: fileOfSize(t, tc.wantLimit)})
				if err != nil || a.Size != tc.wantLimit {
					t.Fatalf("attach at limit = %+v, %v", a, err)
				}
			}
			_, pathErr := c.Draft().Attach(t.Context(), &api.DraftAttachParams{ID: dr.ID, Path: fileOfSize(t, 1)})
			_, chunkErr := c.Draft().AttachData(t.Context(), chunk(dr.ID, "extra.bin", 1, 0, []byte("a"), nil))
			for _, err := range []error{pathErr, chunkErr} {
				if !errors.Is(err, api.ErrInvalidParams) || !strings.Contains(err.Error(), tc.limitText+" limit") {
					t.Errorf("attaching beyond budget = %v, want %s limit", err, tc.limitText)
				}
			}
		})
	}
}

func TestPathAndChunkAttachesShareBudget(t *testing.T) {
	srv := rpctest.Start(t)
	c, other := srv.Dial(t), srv.Dial(t)
	dr := newDraft(t, c)
	setAccountSize(t, srv, dr.AccountID, 1_001_370) // 1000 bytes of attachments fit.
	file := []byte(strings.Repeat("a", 600))
	up, err := c.Draft().AttachData(t.Context(), chunk(dr.ID, "upload.bin", 600, 0, file[:1], nil))
	if err != nil {
		t.Fatal(err)
	}
	path := fileOfSize(t, 600)
	start := make(chan struct{})
	var wg sync.WaitGroup
	var pathErr, chunkErr error
	wg.Go(func() {
		<-start
		_, pathErr = other.Draft().Attach(t.Context(), &api.DraftAttachParams{ID: dr.ID, Path: path})
	})
	wg.Go(func() {
		<-start
		_, chunkErr = c.Draft().AttachData(t.Context(), chunk(dr.ID, "upload.bin", 600, 1, file[1:], &up.UploadID))
	})
	close(start)
	wg.Wait()
	if pathErr != nil || !errors.Is(chunkErr, api.ErrInvalidParams) {
		if chunkErr != nil || !errors.Is(pathErr, api.ErrInvalidParams) {
			t.Fatalf("path = %v, chunk = %v; want one success and one limit refusal", pathErr, chunkErr)
		}
	}
	got := draftWithLimit(t, c, dr.ID, 1_000)
	if len(got.Attachments) != 1 || got.Attachments[0].Size != 600 {
		t.Fatalf("attachments = %+v; want just one 600 byte file", got.Attachments)
	}
}

func TestCopyToSmallerAttachmentBudget(t *testing.T) {
	srv, c, dr := newSizeDraft(t, t.TempDir(), 2048)
	acct, err := c.Account().Create(t.Context(), createParams("other@mailtest.test"))
	if err != nil {
		t.Fatal(err)
	}
	dst, err := c.Draft().Create(t.Context(), &api.DraftCreateParams{Kind: api.DraftKindNew, AccountID: &acct.ID})
	if err != nil {
		t.Fatal(err)
	}
	setAccountSize(t, srv, acct.ID, 1_001_370)
	const size = 2_000
	if _, err := c.Draft().Attach(t.Context(), &api.DraftAttachParams{ID: dr.ID, Path: fileOfSize(t, size)}); err != nil {
		t.Fatal(err)
	}
	dr = draftWithLimit(t, c, dr.ID, 25_000_000)
	copy, err := c.Draft().CopyToAccount(t.Context(), &api.DraftCopyToAccountParams{
		ID: dr.ID, UpdatedAt: dr.UpdatedAt, IdentityID: dst.Content.IdentityID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if copy.AttachmentLimitBytes == nil || *copy.AttachmentLimitBytes != 1_000 || copy.AccountID != acct.ID {
		t.Fatalf("copy = %+v, want the destination account and budget", copy)
	}
	for _, d := range []*api.Draft{draftWithLimit(t, c, dr.ID, 25_000_000), draftWithLimit(t, c, copy.ID, 1_000)} {
		if len(d.Attachments) != 1 || d.Attachments[0].Size != size || d.Attachments[0].Filename != "data.bin" {
			t.Fatalf("draft %d files = %+v, want the original file", d.ID, d.Attachments)
		}
	}
	for _, tc := range []struct {
		size int64
		want string
	}{
		{1_001_370, "the attachments are larger than the 1 KB limit"},
		{1_000, "larger than the server's 1000 B limit"},
	} {
		t.Run(fmt.Sprint(tc.size), func(t *testing.T) {
			setAccountSize(t, srv, acct.ID, tc.size)
			_, err := c.Draft().Send(t.Context(), &api.DraftSendParams{ID: copy.ID})
			if !errors.Is(err, api.ErrInvalidParams) || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("draft.send = %v, want %q", err, tc.want)
			}
		})
	}
}
