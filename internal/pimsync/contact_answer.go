package pimsync

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"

	"github.com/frostyard/frostmail/internal/davx"
	"github.com/frostyard/frostmail/internal/graph"
	"github.com/frostyard/frostmail/internal/store"
)

// contactCreateAnswer marks the POST as already done. Source is what it
// sent, not a later edit that may now be in the object.
type contactCreateAnswer struct {
	graph.ContactCreated
	Source []byte `json:"source"`
}

func (g graphObjects) resumeContactCreate(ctx context.Context, obj store.Object) error {
	var a contactCreateAnswer
	if err := json.Unmarshal([]byte(g.op.Answer), &a); err != nil {
		return fmt.Errorf("read contact create answer: %w", err)
	}
	return g.readCreatedContact(ctx, obj, a)
}

// keepContactAnswer records a confirmed photo-free create before reading it.
func (g graphObjects) keepContactAnswer(ctx context.Context, obj store.Object, created graph.ContactCreated) error {
	a := contactCreateAnswer{ContactCreated: created, Source: obj.Raw}
	encoded, err := json.Marshal(a)
	if err != nil {
		return fmt.Errorf("encode contact create answer: %w", err)
	}
	// A canceled pass still has an answer. Keep it before any follow-up
	// request, without using the canceled request's context for the commit.
	save := context.WithoutCancel(ctx)
	var kept bool
	if err := g.p.m.db.TxDurable(save, func(tx *store.Tx) error {
		var err error
		kept, err = tx.SavePIMOpAnswer(save, g.op, string(encoded))
		return err
	}); err != nil || !kept {
		return err
	}
	if a.ID == "" {
		g.p.m.log.Warn("created graph contact not linked", "account", g.p.acct.ID, "status", a.Status)
	}
	return g.readCreatedContact(ctx, obj, a)
}

func (g graphObjects) readCreatedContact(ctx context.Context, obj store.Object, a contactCreateAnswer) error {
	if a.ID == "" {
		return nil // saved but not linked; a listing by content proves nothing
	}
	got, err := g.Get(ctx, a.ID)
	if errors.Is(err, davx.ErrNotFound) {
		return g.p.finish(ctx, g.col, g.op, result{verdict: confirmed, sent: &obj, gone: true})
	}
	if err != nil {
		if endsPass(err) || ctx.Err() != nil {
			return err
		}
		g.p.m.log.Warn("created graph contact not read", "account", g.p.acct.ID, "href", a.ID, "err", err)
		return nil
	}
	if got.ETag == "" {
		return nil // the next edit needs a version to write on
	}
	obj.Raw = a.Source
	return g.p.finishing(ctx, g.op, func(tx *finishTx) error {
		_, err := tx.GetObject(ctx, obj.ID)
		if errors.Is(err, store.ErrNotFound) {
			return tx.DonePIMOp(ctx, g.op.ID)
		}
		if err != nil {
			return err
		}
		r := result{sent: &obj, left: davx.Written{Href: a.ID}, server: &got}
		if a.ID != obj.Href {
			_, err = tx.ObjectByHref(ctx, g.col.ID, a.ID)
			if err != nil && !errors.Is(err, store.ErrNotFound) {
				return err
			}
			r.there = err == nil
		}
		done, err := g.p.keep(ctx, tx, g.col, g.op, r)
		if err != nil {
			return err
		}
		if done {
			return tx.DonePIMOp(ctx, g.op.ID)
		}
		// keep rebased the row to the new ID and ETag. It now represents
		// just the later edit, not the completed create.
		return tx.ClearPIMOpAnswer(ctx, g.op.ID)
	})
}
