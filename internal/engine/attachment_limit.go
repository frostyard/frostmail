package engine

import (
	"context"
	"fmt"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/store"
)

const (
	megabyte = 1_000_000
	// AttachmentLimit is the raw attachment budget when SMTP SIZE is unknown.
	AttachmentLimit = 25 * megabyte
	// Reserve space for the body and MIME headers; encoded attachments need
	// approximately 137 bytes per 100 raw bytes, including line wrapping.
	attachmentHeadroom = megabyte
	maxAttachmentLimit = 50*megabyte - 1
)

func attachmentLimit(smtpSize int64) int64 {
	if smtpSize <= 0 {
		return AttachmentLimit
	}
	// Clamp before multiplying so even an arbitrarily large SIZE cannot overflow.
	available := min(max(0, smtpSize-attachmentHeadroom), 50*megabyte*137/100)
	return min(available*100/137, maxAttachmentLimit)
}

// attachmentRoom returns -1 if the existing attachments already exceed the
// budget. Subtract rather than add so large sizes cannot overflow the check.
func attachmentRoom(dr store.Draft, limit int64) int64 {
	for _, a := range dr.Attachments {
		if a.Size > limit {
			return -1
		}
		limit -= a.Size
	}
	return limit
}

// attachmentLimitText rounds down like the compose strip, without changing
// the exact byte budget used for enforcement.
func attachmentLimitText(limit int64) string {
	switch {
	case limit == 1:
		return "1 byte"
	case limit < 1_000:
		return fmt.Sprintf("%d bytes", limit)
	case limit < megabyte:
		return fmt.Sprintf("%d KB", limit/1_000)
	default:
		tenths := limit / (megabyte / 10)
		if tenths%10 == 0 {
			return fmt.Sprintf("%d MB", tenths/10)
		}
		return fmt.Sprintf("%d.%d MB", tenths/10, tenths%10)
	}
}

func attachTooLarge(name string, limit int64) error {
	return api.InvalidParams("%s would take the draft's attachments past the %s limit", name, attachmentLimitText(limit))
}

// addAttachment checks the current draft and account in the same transaction
// as the insert. A path attach and a completed upload compete for the same
// budget, even if both passed their checks before copying the bytes.
func (d drafts) addAttachment(ctx context.Context, id int64, a store.DraftAttachment) (api.DraftAttachment, error) {
	var accountID int64
	err := d.DB.Tx(ctx, func(tx *store.Tx) error {
		dr, err := tx.GetDraft(ctx, id)
		if err != nil {
			return err
		}
		acct, err := tx.GetAccount(ctx, dr.AccountID)
		if err != nil {
			return err
		}
		accountID = acct.ID
		limit := attachmentLimit(acct.SMTPMaxSize)
		if a.Size > attachmentRoom(dr, limit) {
			return attachTooLarge(a.Filename, limit)
		}
		if a, err = tx.AddDraftAttachment(ctx, id, a); err != nil {
			return err
		}
		if err := tx.TouchDraft(ctx, id); err != nil {
			return err
		}
		return tx.Emit(ctx, api.DraftChanged{ID: id, AccountID: accountID})
	})
	if err != nil {
		return api.DraftAttachment{}, apiError(err, fmt.Sprintf("draft %d", id))
	}
	d.draftsChanged(accountID)
	return toAPIAttachment(a), nil
}
