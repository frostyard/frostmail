package engine

import (
	"context"
	"errors"
	"testing"

	"github.com/frostyard/frostmail/api"
)

type deleteProbe struct {
	Syncer
	calls int
}

func (d *deleteProbe) Delete(context.Context, []int64) error {
	d.calls++
	return nil
}

func TestDeleteRequiresBothGuardFields(t *testing.T) {
	probe := &deleteProbe{}
	m := messages{Deps{Sync: probe}}
	for _, p := range []api.MessageDeleteParams{
		{IDs: []int64{1}, FromMailboxID: new(int64(2))},
		{IDs: []int64{1}, ExpectedTrashID: new(int64(0))},
	} {
		err := m.Delete(t.Context(), &p)
		var rpcErr *api.Error
		if !errors.As(err, &rpcErr) || rpcErr.Code != api.CodeInvalidParams || probe.calls != 0 {
			t.Fatalf("incomplete Delete guard = %v, legacy calls = %d; want invalidParams and no delete", err, probe.calls)
		}
	}
	if err := m.Delete(t.Context(), &api.MessageDeleteParams{IDs: []int64{1}}); err != nil || probe.calls != 1 {
		t.Fatalf("unguarded Delete = %v, legacy calls = %d; want one legacy delete", err, probe.calls)
	}
}
