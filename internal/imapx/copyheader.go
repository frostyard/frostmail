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
	// Malformed is set when the header block did not parse. The UID is not a
	// proof candidate; a command or transport failure still returns an error.
	Malformed bool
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
	err := s.read(ctx, func() error {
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
		out = append(out, parseCopyHeader(uint32(m.UID), m.FindBodySection(section)))
	}
	return out, nil
}

// parseCopyHeader parses one header block. A block that does not parse marks
// the UID malformed instead of failing the whole fetch: the copy is unproven,
// while a transport or command failure still returns an error from the fetch.
func parseCopyHeader(uid uint32, body []byte) CopyHeader {
	if len(body) == 0 {
		return CopyHeader{UID: uid}
	}
	header, err := textproto.NewReader(bufio.NewReader(bytes.NewReader(body))).ReadMIMEHeader()
	if err != nil {
		return CopyHeader{UID: uid, Malformed: true}
	}
	return CopyHeader{
		UID:        uid,
		MessageIDs: header.Values("Message-Id"),
		Tags:       header.Values("X-Frostmail-Copy"),
	}
}
