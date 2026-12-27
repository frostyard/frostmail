package pimsync

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/gtasks"
	"github.com/frostyard/frostmail/internal/store"
)

// googleTasksClient is the Tasks API client of a pass's account.
func (p *pass) googleTasksClient(s store.Service) *gtasks.Client {
	return gtasks.New(s.URL, gtasks.Options{HTTP: p.m.cfg.HTTP, UserAgent: p.m.cfg.UserAgent,
		Token: func(ctx context.Context) (string, error) {
			if p.m.cfg.Tokens == nil {
				return "", fmt.Errorf("%w: maild has no OAuth sign-in", errSignIn)
			}
			return p.m.cfg.Tokens.AccessToken(ctx, p.acct.ID)
		}})
}

// sendGoogleTask writes one tasks.insert, tasks.patch or tasks.delete
// (docs/design/pim.md, Tasks: Writes). Changes made to a task before Google
// had it name its object, whose href is its Google ID by the time they run.
// Its error ends the pass.
func (p *pass) sendGoogleTask(ctx context.Context, op store.PIMOp, col store.Collection, services []store.Service) (result, error) {
	svc, ok := enabledService(services, api.ServiceKindTasks)
	if !ok || p.scope(api.ServiceKindTasks) != nil {
		return result{}, nil // waits until the service is on and signed in
	}
	c := p.googleTasksClient(svc)
	if op.Kind == "tasks.delete" {
		err := c.Delete(ctx, col.Href, op.Href)
		if err != nil && !errors.Is(err, gtasks.ErrNotFound) {
			return notWritten(err), nil
		}
		return result{verdict: confirmed}, nil
	}
	if op.ObjectID == nil {
		return result{verdict: confirmed}, nil
	}
	obj, err := p.m.db.GetObject(ctx, *op.ObjectID)
	if errors.Is(err, store.ErrNotFound) {
		return result{verdict: confirmed}, nil
	}
	if err != nil {
		return result{}, err
	}
	var change store.TaskChange
	if err := json.Unmarshal([]byte(op.Payload), &change); err != nil {
		return notRead(fmt.Errorf("pimsync: task change: %w", err)), nil
	}
	fields := gtasks.Fields{Title: change.Title, Notes: change.Notes, Due: change.Due, Completed: change.Completed}
	var task gtasks.Task
	switch op.Kind {
	case "tasks.insert":
		var parent string
		if parent, err = p.parentHref(ctx, change.Parent); err != nil {
			return result{}, err
		}
		task, err = c.Insert(ctx, col.Href, fields, parent, "")
	case "tasks.patch":
		task, err = c.Patch(ctx, col.Href, obj.Href, fields)
		if errors.Is(err, gtasks.ErrNotFound) {
			// Deleted on the server: so it is here.
			return result{verdict: confirmed, sent: &obj, gone: true}, nil
		}
	default:
		return notRead(fmt.Errorf("pimsync: no replay for %q", op.Kind)), nil
	}
	if err != nil {
		return notWritten(err), nil
	}
	return result{verdict: confirmed, sent: &obj, task: &task}, nil
}

// parentHref is the Google ID of a new subtask's parent, or "" when it has
// none or the parent is gone.
func (p *pass) parentHref(ctx context.Context, parent int64) (string, error) {
	if parent == 0 {
		return "", nil
	}
	obj, err := p.m.db.GetObject(ctx, parent)
	if errors.Is(err, store.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return obj.Href, nil
}
