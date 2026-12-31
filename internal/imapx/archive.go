package imapx

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/frostyard/frostmail/internal/mimex"
)

const (
	archiveReadBudget    = 2 << 20
	archiveSearchBudget  = 64 << 10 // login, EXAMINE and the SEARCH reply, before FETCH
	archiveMaxCandidates = 4096
	archiveMaxHits       = 50
)

var (
	ErrArchiveReadLimit = errors.New("imap: archive read budget reached")
	ErrSearchTooBroad   = errors.New("imap: too many search matches")
)

// OpenArchive opens a disposable read-only session with a response byte
// budget, no trace and no logger. For search, restrict the bytes go-imap can
// parse even before it sees the end of a SEARCH reply.
func OpenArchive(ctx context.Context, opts DialOptions, search bool) (*Session, error) {
	opts.ReadOnly, opts.Trace, opts.Log, opts.OnUpdate = true, nil, nil, nil
	opts.readBudget = archiveReadBudget
	if search {
		opts.readBudget = archiveSearchBudget
	}
	return Open(ctx, opts)
}

// Disconnect closes a disposable session immediately: do not wait for a
// LOGOUT reply outside the request's time and read budgets.
func (s *Session) Disconnect() { _ = s.c.Close() }

// ArchiveTerm is a plain IMAP substring predicate. Field is "", "from" or
// "subject"; text always goes through the IMAP string encoder.
type ArchiveTerm struct{ Field, Text string }

// ArchiveHit is only the small metadata needed to list a remote message.
type ArchiveHit struct {
	UID           uint32
	From, Subject string
	Date          time.Time
}

// SearchOlder gives the newest UIDs first, not a page of a complete list.
// BEFORE uses the same INTERNALDATE day as sync's inclusive SINCE.
func (s *Session) SearchOlder(ctx context.Context, before time.Time, terms []ArchiveTerm) ([]ArchiveHit, bool, error) {
	if !s.readOnly || before.IsZero() || len(terms) == 0 {
		return nil, false, errors.New("imap: archive search requires a read-only session, cutoff and terms")
	}
	criteria := &imap.SearchCriteria{Before: before}
	for _, term := range terms {
		switch term.Field {
		case "from", "subject":
			criteria.Header = append(criteria.Header, imap.SearchCriteriaHeaderField{Key: term.Field, Value: term.Text})
		case "":
			criteria.Text = append(criteria.Text, term.Text)
		default:
			return nil, false, errors.New("imap: unsupported archive predicate")
		}
	}
	var data *imap.SearchData
	err := s.read(ctx, func() error {
		var opts *imap.SearchOptions
		if s.Caps.ESearch {
			opts = &imap.SearchOptions{ReturnAll: true}
		}
		var err error
		data, err = s.c.UIDSearch(criteria, opts).Wait()
		return err
	})
	if err != nil && s.wire.budgetExceeded() {
		return nil, false, ErrSearchTooBroad
	}
	if err != nil {
		return nil, false, err
	}
	uids, limited, err := archiveUIDs(data)
	if err != nil || len(uids) == 0 {
		return nil, limited, err
	}
	s.wire.extendBudget(archiveReadBudget) // includes bytes already read
	var msgs []*imapclient.FetchMessageBuffer
	err = s.read(ctx, func() error {
		var err error
		msgs, err = s.c.Fetch(uidSet(uids), &imap.FetchOptions{UID: true, Envelope: true, InternalDate: true}).Collect()
		return err
	})
	if err != nil {
		if s.wire.budgetExceeded() {
			err = ErrArchiveReadLimit
		}
		return nil, false, err
	}
	byUID := make(map[uint32]*imapclient.FetchMessageBuffer, len(uids))
	for _, msg := range msgs {
		if slices.Contains(uids, uint32(msg.UID)) {
			byUID[uint32(msg.UID)] = msg
		}
	}
	var hits []ArchiveHit
	for _, uid := range uids {
		if msg := byUID[uid]; msg != nil {
			hits = append(hits, archiveHit(uid, msg))
		}
	}
	return hits, limited, nil
}

func archiveUIDs(data *imap.SearchData) ([]uint32, bool, error) {
	if data.All == nil && data.Count == 0 {
		return nil, false, nil
	}
	set, ok := data.All.(imap.UIDSet)
	if !ok || set.Dynamic() {
		return nil, false, errors.New("imap: expected a static search UID set")
	}
	// ESEARCH can compress billions of UIDs into a few bytes. Check the
	// cardinality before expanding ranges (including classic SEARCH).
	var n uint64
	for _, r := range set {
		if r.Start == 0 || r.Stop < r.Start {
			return nil, false, errors.New("imap: invalid search UID range")
		}
		n += uint64(r.Stop) - uint64(r.Start) + 1
		if n > archiveMaxCandidates {
			return nil, false, ErrSearchTooBroad
		}
	}
	uids := make([]uint32, 0, n)
	for _, r := range set {
		for uid := uint64(r.Start); uid <= uint64(r.Stop); uid++ {
			uids = append(uids, uint32(uid))
		}
	}
	slices.Sort(uids)
	slices.Reverse(uids)
	uids = slices.Compact(uids)
	out := make([]uint32, min(len(uids), archiveMaxHits))
	for i := range out {
		out[i] = uint32(uids[i])
	}
	return out, len(uids) > archiveMaxHits, nil
}

func archiveHit(uid uint32, msg *imapclient.FetchMessageBuffer) ArchiveHit {
	h := ArchiveHit{UID: uid, Date: msg.InternalDate}
	if e := msg.Envelope; e != nil {
		h.Subject = boundedUTF8(e.Subject, 1024)
		var from []string
		for _, a := range e.From[:min(len(e.From), 8)] {
			if addr := a.Addr(); addr != "" {
				display := boundedUTF8(addr, 320)
				// IMAP already decoded the name. This is display text,
				// not a wire header that needs RFC 2047 encoding again.
				if name := boundedUTF8(a.Name, 256); name != "" {
					display = name + " <" + display + ">"
				}
				from = append(from, display)
			}
		}
		h.From = boundedUTF8(strings.Join(from, ", "), 1024)
		if !e.Date.IsZero() && e.Date.Year() >= 0 && e.Date.Year() <= 9999 {
			h.Date = e.Date
		}
	}
	// Send a stable timestamp even for dates with an invalid JSON offset.
	h.Date = h.Date.UTC()
	if h.Date.Year() < 0 || h.Date.Year() > 9999 {
		h.Date = time.Time{}
	}
	return h
}

func boundedUTF8(s string, n int) string {
	s = strings.ToValidUTF8(s, "\uFFFD")
	if len(s) <= n {
		return s
	}
	for !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// ArchiveText reads only displayable plain/HTML MIME parts using PEEK. The
// caller checks UIDVALIDITY on this same EXAMINEd session before calling;
// the fetch must find the very UID, not another message's text.
func (s *Session) ArchiveText(ctx context.Context, uid uint32) (string, error) {
	if !s.readOnly || uid == 0 {
		return "", errors.New("imap: archive text requires a read-only session and UID")
	}
	raw, err := s.fetchDisplay(ctx, uid, func(p *imap.BodyStructureSinglePart) bool {
		typ := strings.ToLower(p.Type + "/" + p.Subtype)
		disp := ""
		if p.Extended != nil && p.Extended.Disposition != nil {
			disp = strings.ToLower(p.Extended.Disposition.Value)
		}
		return (typ == "text/plain" || typ == "text/html") && disp != "attachment" && (disp == "inline" || p.Filename() == "")
	})
	if err != nil {
		if s.wire.budgetExceeded() {
			err = ErrArchiveReadLimit
		}
		return "", err
	}
	text, _, err := mimex.BodyText(raw)
	if err != nil {
		return "", err
	}
	text = strings.ToValidUTF8(text, "\uFFFD")
	if len(text) > archiveReadBudget {
		return "", ErrArchiveReadLimit
	}
	return text, nil
}
