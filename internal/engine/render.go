package engine

import (
	"context"
	"errors"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/authres"
	"github.com/frostyard/frostmail/internal/render"
	"github.com/frostyard/frostmail/internal/store"
)

// Render implements message.render (docs/design/rendering.md).
func (m messages) Render(ctx context.Context, p *api.MessageRenderParams) (*api.Rendering, error) {
	if m.Deps.Render == nil {
		return nil, api.Unavailable("rendering is not running")
	}
	raw, err := m.display(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	address, authResults, err := m.remoteImageSender(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	policy, blocked := api.RemoteImagePolicyDefault, false
	if address != "" {
		policy, blocked, err = m.DB.RemoteImagePolicy(ctx, address)
		if err != nil {
			return nil, err
		}
	}
	// A remembered choice must not silently load content for a message
	// that the reader warns about. Keep the existing explicit load for
	// such messages, unless the sender is set to Never load.
	remote := false
	if policy != api.RemoteImagePolicyNever {
		if p.Remote != nil {
			remote = *p.Remote
		} else if policy == api.RemoteImagePolicyAlways {
			remote = !blocked && authres.SenderCheck(authResults) != authres.Fail
		}
	}
	r, err := m.Deps.Render.Render(ctx, p.ID, raw, remote)
	if err != nil {
		return nil, err
	}
	out := &api.Rendering{HTML: r.HTML, Text: r.Text, Remote: int64(r.Remote), Trackers: int64(r.Trackers)}
	if r.HasRemoteImages && address != "" {
		out.RemoteImagePolicy = &policy
	}
	if p.Content != nil && *p.Content && m.Content != nil && r.HTML != "" {
		if path := m.Content.KeepPage(render.Page(r.HTML)); path != "" {
			out.ContentPath = &path
		}
	}
	return out, nil
}

func (m messages) remoteImageSender(ctx context.Context, id int64) (string, string, error) {
	address, authResults, err := m.DB.RemoteImageSender(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return "", "", api.NotFound("message %d does not exist", id)
	}
	return address, authResults, err
}

// SetRemoteImagePolicy implements message.setRemoteImagePolicy.
func (m messages) SetRemoteImagePolicy(ctx context.Context, p *api.MessageSetRemoteImagePolicyParams) error {
	switch p.Policy {
	case api.RemoteImagePolicyDefault, api.RemoteImagePolicyAlways, api.RemoteImagePolicyNever:
	default:
		return api.InvalidParams("unknown remote image policy %q", p.Policy)
	}
	address, _, err := m.remoteImageSender(ctx, p.ID)
	if err != nil {
		return err
	}
	if address == "" {
		return api.InvalidParams("message %d has no sender address", p.ID)
	}
	return m.DB.Tx(ctx, func(tx *store.Tx) error {
		return tx.SetRemoteImagePolicy(ctx, address, p.Policy)
	})
}

// Part implements message.part.
func (m messages) Part(ctx context.Context, p *api.MessagePartParams) (*api.PartFile, error) {
	if m.Deps.Render == nil {
		return nil, api.Unavailable("rendering is not running")
	}
	raw, err := m.display(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	f, err := m.Deps.Render.Part(p.ID, raw, p.Path)
	if errors.Is(err, render.ErrOmitted) {
		// An attachment the display copy left out: fetch the whole message.
		if raw, err = m.raw(ctx, p.ID); err != nil {
			return nil, err
		}
		f, err = m.Deps.Render.Part(p.ID, raw, p.Path)
	}
	if errors.Is(err, render.ErrNoPart) {
		return nil, api.NotFound("message %d has no part %q", p.ID, p.Path)
	}
	if err != nil {
		return nil, err
	}
	out := &api.PartFile{Path: f.Path, ContentType: f.ContentType, Filename: f.Filename, Size: f.Size}
	if m.Content != nil {
		path := m.Content.PartPath(f.Path)
		out.ContentPath = &path
	}
	return out, nil
}
