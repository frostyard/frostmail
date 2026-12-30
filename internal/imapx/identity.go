package imapx

import (
	"context"
	"fmt"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/frostyard/frostmail/internal/store"
)

// FetchIdentity reads the envelope, size, arrival date and (on Gmail) the
// stable message ID. It never
// fetches a body or changes \Seen. Missing UIDs are omitted.
func (s *Session) FetchIdentity(ctx context.Context, uids []uint32) ([]store.MessageHeader, error) {
	if len(uids) == 0 {
		return nil, nil
	}
	var msgs []*imapclient.FetchMessageBuffer
	err := s.read(ctx, func() error {
		var err error
		msgs, err = s.c.Fetch(uidSet(uids), &imap.FetchOptions{
			UID: true, Envelope: true, RFC822Size: true, InternalDate: true, GmailMsgID: s.Caps.Gmail,
		}).Collect()
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("fetch message identity: %w", err)
	}
	out := make([]store.MessageHeader, 0, len(msgs))
	for _, msg := range msgs {
		h, _ := convertHeader(msg, nil)
		h.GmMsgID = msg.GmailMsgID
		out = append(out, h)
	}
	return out, nil
}
