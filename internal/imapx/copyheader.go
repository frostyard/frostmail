package imapx

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"net/textproto"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
)

// CopyHeader is the identity fields of a message's Drafts copy: its UID, every
// Message-ID value and every X-Frostmail-Copy value, in the order the server
// sent them. A field appears once per header field, unfolded and not merged,
// so a duplicate is visible.
type CopyHeader struct {
	UID        uint32
	MessageIDs []string
	Tags       []string
}

// FetchCopyHeaders fetches only Message-ID and X-Frostmail-Copy for uids in the
// selected mailbox. UIDs the server no longer has are missing from the result.
func (s *Session) FetchCopyHeaders(ctx context.Context, uids []uint32) ([]CopyHeader, error) {
	if len(uids) == 0 {
		return nil, nil
	}
	section := &imap.FetchItemBodySection{
		Specifier:    imap.PartSpecifierHeader,
		HeaderFields: []string{"Message-ID", "X-Frostmail-Copy"},
		Peek:         true,
	}
	var msgs []*imapclient.FetchMessageBuffer
	err := s.run(ctx, func() error {
		var err error
		msgs, err = s.c.Fetch(uidSet(uids), &imap.FetchOptions{
			UID:         true,
			BodySection: []*imap.FetchItemBodySection{section},
		}).Collect()
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("fetch copy headers: %w", err)
	}
	out := make([]CopyHeader, 0, len(msgs))
	for _, m := range msgs {
		body := m.FindBodySection(section)
		if len(body) == 0 {
			out = append(out, CopyHeader{UID: uint32(m.UID)})
			continue
		}
		header, err := textproto.NewReader(bufio.NewReader(bytes.NewReader(body))).ReadMIMEHeader()
		if err != nil {
			return nil, fmt.Errorf("parse copy headers of uid %d: %w", m.UID, err)
		}
		out = append(out, CopyHeader{
			UID:        uint32(m.UID),
			MessageIDs: header.Values("Message-Id"),
			Tags:       header.Values("X-Frostmail-Copy"),
		})
	}
	return out, nil
}
