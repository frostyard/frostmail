package entry

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/frostyard/frostmail/api"
)

// Names gives a client's names for the IDs in an entry: the account's name
// and the mailbox's, as the client already shows them; "" when unknown.
// MailboxByPath resolves a draftcopykept entry's server path to that display
// name, or "" when the client does not know the mailbox.
type Names interface {
	Account(id int64) string
	Mailbox(id int64) string
	MailboxByPath(path string) string
}

// Line writes an entry as a client's console shows it: its source (the
// account's name, "maild" for an entry of no account) and its text. Every
// word comes from this function or from names, except a draftcopykept
// entry's mailbox path, which the entry holds (ADR-0065).
func Line(e api.ActivityEntry, names Names) (source, text string) {
	source = "maild"
	if e.AccountID != nil {
		source = name(names.Account(*e.AccountID), "Account %d", *e.AccountID)
	}
	mailbox := "a mailbox"
	if e.MailboxID != nil {
		mailbox = name(names.Mailbox(*e.MailboxID), "mailbox %d", *e.MailboxID)
	}
	srv := "the server"
	if e.Service != nil {
		srv = serverName(*e.Service)
	}
	switch e.Kind {
	case api.ActivityKindConnect:
		text = "connected to " + srv + took(e)
	case api.ActivityKindList:
		text = fmt.Sprintf("listed %s", plural(val(e.N), "mailbox", "mailboxes")) + took(e)
	case api.ActivityKindMailboxsynced:
		var parts []string
		if n := val(e.Added); n > 0 {
			parts = append(parts, fmt.Sprintf("%d new", n))
		}
		if n := val(e.Changed); n > 0 {
			parts = append(parts, fmt.Sprintf("%d changed", n))
		}
		if n := val(e.Removed); n > 0 {
			parts = append(parts, fmt.Sprintf("%d removed", n))
		}
		if len(parts) == 0 {
			text = mailbox + " synced, no changes" + took(e)
		} else {
			text = mailbox + " synced: " + strings.Join(parts, ", ") + took(e)
		}
	case api.ActivityKindIdle:
		text = mailbox + ": the server reported changes (IDLE)"
	case api.ActivityKindPollcaught:
		text = mailbox + ": the poll caught " + plural(val(e.N), "new message", "new messages") + " before IDLE did"
	case api.ActivityKindFetched:
		text = "fetched " + plural(val(e.N), "message body", "message bodies") + size(e.Bytes) + took(e)
	case api.ActivityKindOfflinechangedropped:
		text = "A mail change could not be safely applied or confirmed."
	case api.ActivityKindPushed:
		text = "sent " + plural(val(e.N), "offline change", "offline changes") + " to the server"
	case api.ActivityKindDraftsaved:
		text = "saved " + plural(val(e.N), "draft", "drafts") + " on the server"
	case api.ActivityKindDraftcopykept:
		text = keptCopyPath(e.Path, names) + ": kept a draft's server copy (" + keptReason(e.Reason) + ")"
	case api.ActivityKindSent:
		text = "sent a message" + took(e)
	case api.ActivityKindSendfailed:
		text = "send failed: " + why(e)
		if e.Level == api.ActivityLevelWarn {
			text += "; retrying"
		}
	case api.ActivityKindSendunconfirmed:
		text = "message may have been sent; check Sent before retrying"
	case api.ActivityKindSendlater:
		text = "scheduled " + plural(val(e.N), "message", "messages") + " to send later"
	case api.ActivityKindRulesapplied:
		text = "rules acted on " + plural(val(e.N), "message", "messages")
	case api.ActivityKindRemindfired:
		text = "Remind Me brought back " + plural(val(e.N), "message", "messages")
	case api.ActivityKindAnnounced:
		text = "announced " + plural(val(e.N), "new message", "new messages")
	case api.ActivityKindErased:
		text = mailbox + ": erased " + plural(val(e.N), "old message", "old messages")
	case api.ActivityKindPimsynced:
		if n := val(e.Changed); n > 0 {
			text = srv + " pass: changes in " + plural(n, "collection", "collections") + took(e)
		} else {
			text = srv + " pass, no changes" + took(e)
		}
	case api.ActivityKindPimrefused:
		text = srv + " refused a change: " + why(e)
	case api.ActivityKindTokenrefreshed:
		text = "refreshed the sign-in token"
	case api.ActivityKindSigninneeded:
		text = srv + " refused the sign-in (" + why(e) + "); sign in again"
	case api.ActivityKindOffline:
		text = srv + " cannot be reached (" + why(e) + "); retrying"
	case api.ActivityKindFailed:
		text = srv + " failed (" + why(e) + "); retrying"
	case api.ActivityKindDropped:
		text = plural(val(e.N), "entry", "entries") + " not shown, past the limit"
	default:
		text = string(e.Kind)
	}
	return source, text
}

// keptCopyPath names the mailbox a draftcopykept entry kept a copy in. It
// prefers the client's display name for the entry's server path. An unknown
// path is shown without control characters. A missing path says only "a
// mailbox"; the stronger wording is for an explicitly empty path, which
// records that its mailbox ID no longer exists.
func keptCopyPath(path *string, names Names) string {
	if path == nil {
		return "a mailbox"
	}
	if *path == "" {
		return "a mailbox that no longer exists"
	}
	if names != nil {
		if name := names.MailboxByPath(*path); name != "" {
			return name
		}
	}
	clean := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, *path)
	if clean == "" {
		return "a mailbox"
	}
	return clean
}

// keptReason writes why a draft copy was kept, with a display label naming
// the reason. The labels are display text, not the JSON values: the wire
// values in schema/rpc/activity.yaml are lowercase (notproven, untagged,
// legacyop), while the line shows notProven and legacyOp (untagged reads the
// same either way). An entry with no reason, or one this build does not know,
// says only that: it never invents a reason.
func keptReason(reason *api.DraftCopyKeptReason) string {
	if reason == nil {
		return "no reason recorded"
	}
	switch *reason {
	case api.DraftCopyKeptReasonNotproven:
		return "notProven: not proven to be that copy"
	case api.DraftCopyKeptReasonUntagged:
		return "untagged: the copy has no tag to match"
	case api.DraftCopyKeptReasonLegacyop:
		return "legacyOp: an older deletion request that proves nothing"
	}
	if s := string(*reason); s != "" {
		return s + ": reason not recognized"
	}
	return "no reason recorded"
}

func name(s, format string, id int64) string {
	if s != "" {
		return s
	}
	return fmt.Sprintf(format, id)
}

func serverName(s api.ActivityServer) string {
	switch s {
	case api.ActivityServerIMAP:
		return "IMAP"
	case api.ActivityServerSMTP:
		return "SMTP"
	case api.ActivityServerCaldav:
		return "CalDAV"
	case api.ActivityServerCarddav:
		return "CardDAV"
	case api.ActivityServerGraph:
		return "Microsoft Graph"
	case api.ActivityServerGtasks:
		return "Google Tasks"
	case api.ActivityServerOauth:
		return "the sign-in service"
	}
	return string(s)
}

// why is a failure's class and code, as "refused (550)".
func why(e api.ActivityEntry) string {
	s := "unknown"
	if e.ErrorClass != nil {
		s = string(*e.ErrorClass)
	}
	switch {
	case e.Code != nil:
		s += fmt.Sprintf(" (%d)", *e.Code)
	case e.IMAPCode != nil:
		s += " (" + strings.ToUpper(string(*e.IMAPCode)) + ")"
	}
	return s
}

func took(e api.ActivityEntry) string {
	if e.Ms == nil || *e.Ms <= 0 {
		return ""
	}
	return fmt.Sprintf(" (%.1f s)", float64(*e.Ms)/1000)
}

func size(b *int64) string {
	if b == nil || *b <= 0 {
		return ""
	}
	switch n := float64(*b); {
	case n >= 1<<20:
		return fmt.Sprintf(", %.1f MB", n/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf(", %.0f KB", n/(1<<10))
	default:
		return fmt.Sprintf(", %d bytes", *b)
	}
}

func plural(n int64, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

func val(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}
