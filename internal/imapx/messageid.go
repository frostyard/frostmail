package imapx

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"net/textproto"
	"strings"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
)

// HasHeaderMessageID checks for an exact ID in field in the selected
// mailbox. IMAP HEADER searches match substrings, so verify the header
// rather than treating a search hit as proof.
func (s *Session) HasHeaderMessageID(ctx context.Context, field, msgid string) (bool, error) {
	if msgid == "" {
		return false, nil
	}
	uids, err := s.SearchHeader(ctx, field, msgid)
	if err != nil || len(uids) == 0 {
		return false, err
	}
	section := &imap.FetchItemBodySection{Specifier: imap.PartSpecifierHeader, HeaderFields: []string{field}, Peek: true}
	var msgs []*imapclient.FetchMessageBuffer
	if err := s.run(ctx, func() error {
		var err error
		msgs, err = s.c.Fetch(uidSet(uids), &imap.FetchOptions{BodySection: []*imap.FetchItemBodySection{section}}).Collect()
		return err
	}); err != nil {
		return false, fmt.Errorf("fetch %s: %w", field, err)
	}
	for _, msg := range msgs {
		r := bufio.NewReader(bytes.NewReader(msg.FindBodySection(section)))
		h, err := textproto.NewReader(r).ReadMIMEHeader()
		if err != nil {
			continue
		}
		for _, v := range h.Values(field) {
			if v = strings.TrimSpace(v); v == msgid || v == "<"+msgid+">" {
				return true, nil
			}
		}
	}
	return false, nil
}
