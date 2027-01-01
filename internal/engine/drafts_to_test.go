package engine_test

import (
	"slices"
	"testing"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/rpctest"
)

// TestDraftTo: a new message can start with recipients, as the People
// module's Message button and contact cards do.
func TestDraftTo(t *testing.T) {
	c := rpctest.Start(t).Dial(t)
	ctx := t.Context()
	if _, err := c.Account().Create(ctx, createParams("me@mailtest.test")); err != nil {
		t.Fatal(err)
	}
	d, err := c.Draft().Create(ctx, &api.DraftCreateParams{Kind: api.DraftKindNew,
		To: []api.Address{{Name: " Ada ", Address: "ada@example.com"}, {Address: "  "}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Content.To) != 1 || d.Content.To[0] != (api.Address{Name: "Ada", Address: "ada@example.com"}) {
		t.Errorf("to = %+v", d.Content.To)
	}
}

func TestCreateDraftWithPlainTextPrefill(t *testing.T) {
	c := rpctest.Start(t).Dial(t)
	ctx := t.Context()
	if _, err := c.Account().Create(ctx, createParams("me@mailtest.test")); err != nil {
		t.Fatal(err)
	}
	p := &api.DraftCreateParams{
		Kind:    api.DraftKindNew,
		To:      []api.Address{{Address: "a@example.test"}},
		Cc:      []api.Address{{Address: "b@example.test"}},
		Bcc:     []api.Address{{Address: "c@example.test"}},
		Subject: new("Café"), Body: new("Café\r\n<img src=https://x.test>\rNext & last"),
	}
	d, err := c.Draft().Create(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := c.Draft().Get(ctx, &api.DraftGetParams{ID: d.ID})
	if err != nil {
		t.Fatal(err)
	}
	content := stored.Content
	if !slices.Equal(content.To, p.To) || !slices.Equal(content.Cc, p.Cc) || !slices.Equal(content.Bcc, p.Bcc) ||
		content.Subject != "Café" || content.HTML != "<p>Café<br>&lt;img src=https://x.test&gt;<br>Next &amp; last</p>" ||
		len(stored.Attachments) != 0 {
		t.Errorf("stored draft = %+v", stored)
	}
	if out, err := c.Outbox().List(ctx, &api.OutboxListParams{}); err != nil || len(out) != 0 {
		t.Fatalf("outbox = %v, error %v", out, err)
	}
	p.Subject = new("Hi\r\nBcc: c@example.test")
	if _, err := c.Draft().Create(ctx, p); err == nil {
		t.Error("draft.create accepted a subject with a line break")
	}
	p.Subject = nil
	p.Cc[0].Address = "b@example.test\r\nBcc: c@example.test"
	if _, err := c.Draft().Create(ctx, p); err == nil {
		t.Error("draft.create accepted a Cc with a line break")
	}
	if drafts, err := c.Draft().List(ctx, &api.DraftListParams{}); err != nil || len(drafts) != 1 {
		t.Fatalf("drafts = %v, error %v; wanted only the first draft", drafts, err)
	}
}
