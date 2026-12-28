package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/discover"
	"github.com/frostyard/frostmail/internal/mailsync"
	"github.com/frostyard/frostmail/internal/oauth"
	"github.com/frostyard/frostmail/internal/secrets"
	"github.com/frostyard/frostmail/internal/store"
)

// Sign-in, discovery and the safety check (docs/design/accounts.md).

func (a accounts) Discover(ctx context.Context, p *api.AccountDiscoverParams) (*api.Discovery, error) {
	r, err := discover.Discover(ctx, strings.TrimSpace(p.Email), a.Discovery)
	if err != nil {
		return nil, api.InvalidParams("%v", err)
	}
	out := &api.Discovery{Kind: r.Kind, Source: r.Source, Auth: r.Auth}
	conv := func(s *discover.Server) *api.ServerConfig {
		if s == nil {
			return nil
		}
		return &api.ServerConfig{Host: s.Host, Port: int64(s.Port), TLS: s.TLS, Username: s.Username}
	}
	out.IMAP, out.SMTP = conv(r.IMAP), conv(r.SMTP)
	return out, nil
}

func (a accounts) Authorize(ctx context.Context, p *api.AccountAuthorizeParams) (*api.AuthorizeResult, error) {
	if a.OAuth == nil {
		return nil, api.Unavailable("OAuth sign-in is not running")
	}
	u, err := a.OAuth.Authorize(ctx, p.ID)
	switch {
	case errors.Is(err, store.ErrNotFound):
		return nil, api.NotFound("account %d does not exist", p.ID)
	case errors.Is(err, oauth.ErrNotOAuth):
		return nil, api.InvalidParams("account %d does not sign in with OAuth", p.ID)
	case errors.Is(err, oauth.ErrNoClient):
		return nil, api.Unavailable("no OAuth client is set for this provider: add one in Settings or with mailctl oauth set-client")
	case err != nil:
		return nil, err
	}
	return &api.AuthorizeResult{URL: u}, nil
}

// FinishSignIn finishes a waiting OAuth sign-in with the address that the
// browser could not open (ADR-0043).
func (a accounts) FinishSignIn(ctx context.Context, p *api.AccountFinishSignInParams) (*api.Account, error) {
	if a.OAuth == nil {
		return nil, api.Unavailable("OAuth sign-in is not running")
	}
	id, err := a.OAuth.Finish(ctx, p.URL)
	var te *oauth.TokenError
	switch {
	case errors.Is(err, oauth.ErrNoSignIn):
		return nil, api.InvalidParams("no sign-in waits for this address: start the sign-in again")
	case errors.Is(err, oauth.ErrRefused):
		return nil, api.InvalidParams("%v", err)
	case errors.Is(err, oauth.ErrNoCode), errors.As(err, &te):
		return nil, api.InvalidParams("%v", err)
	case err != nil:
		return nil, a.signInSaveError(err, "Could not save your sign-in.", "Start sign-in again.")
	}
	acct, err := a.DB.GetAccount(ctx, id)
	if err != nil {
		return nil, apiError(err, fmt.Sprintf("account %d", id))
	}
	r := a.toAPI(ctx, acct)
	return &r, nil
}

func (a accounts) Verify(ctx context.Context, p *api.AccountVerifyParams) (*api.VerifyReport, error) {
	if a.Sync == nil {
		return nil, api.Unavailable("sync is not running")
	}
	checks, err := a.Sync.Verify(ctx, p.ID)
	switch {
	case errors.Is(err, store.ErrNotFound):
		return nil, api.NotFound("account %d does not exist", p.ID)
	case errors.Is(err, mailsync.ErrNotSynced):
		return nil, api.Unavailable("account %d has not synced yet", p.ID)
	case err != nil:
		return nil, api.Unavailable("cannot check account %d: %v", p.ID, err)
	}
	r := &api.VerifyReport{AccountID: p.ID, Ok: true, Mailboxes: []api.MailboxCheck{}, Collections: []api.CollectionCheck{},
		CheckedAt: time.Now().UTC()}
	if a.PIM != nil {
		cols, err := a.PIM.Verify(ctx, p.ID)
		if err != nil {
			return nil, api.Unavailable("cannot check account %d's contacts and calendars: %v", p.ID, err)
		}
		for _, c := range cols {
			r.Ok = r.Ok && len(c.MissingLocally) == 0 && len(c.MissingOnServer) == 0 && c.EtagDiffs == 0
		}
		r.Collections = cols
	}
	for _, c := range checks {
		r.Ok = r.Ok && c.OK()
		r.Mailboxes = append(r.Mailboxes, api.MailboxCheck{
			MailboxID: c.MailboxID, Path: c.Path, Server: int64(c.Server), Local: int64(c.Local),
			MissingLocally: uids(c.MissingLocally), MissingOnServer: uids(c.MissingOnServer),
			FlagDiffs: int64(c.FlagDiffs), LabelDiffs: int64(c.LabelDiffs),
		})
	}
	return r, nil
}

func uids(in []uint32) []int64 {
	out := make([]int64, len(in))
	for i, u := range in {
		out[i] = int64(u)
	}
	return out
}

// Oauth implements the oauth domain.
func (e *Engine) Oauth() api.OauthService { return oauthClients{e.d} }

type oauthClients struct{ Deps }

func (o oauthClients) SetClient(ctx context.Context, p *api.OauthSetClientParams) (*api.OAuthClient, error) {
	if !p.Provider.Valid() {
		return nil, api.InvalidParams("unknown provider %q", p.Provider)
	}
	id := strings.TrimSpace(p.ClientID)
	if id == "" || strings.ContainsAny(id, " \t\r\n") {
		return nil, api.InvalidParams("clientId %q is not a client ID", p.ClientID)
	}
	if p.ClientSecret != nil {
		if err := o.Secrets.Set(ctx, secrets.OAuthClientSecret(string(p.Provider)), *p.ClientSecret); err != nil {
			return nil, o.signInSaveError(err, "Could not save your OAuth client secret.", "Try again.")
		}
	}
	if err := o.DB.Tx(ctx, func(tx *store.Tx) error { return tx.SetOAuthClientID(ctx, string(p.Provider), id) }); err != nil {
		return nil, err
	}
	return o.client(ctx, p.Provider)
}

// signInSaveError gives Settings a user-facing message for known keyring
// failures. Other failures keep their existing RPC error and message.
func (d Deps) signInSaveError(err error, failure, retry string) error {
	if advice := secrets.KeyringAdvice(err); advice != "" {
		d.Log.Warn("could not save sign-in details", "err", err)
		return api.Unavailable("%s %s %s", failure, advice, retry)
	}
	return err
}

func (o oauthClients) GetClient(ctx context.Context, p *api.OauthGetClientParams) (*api.OAuthClient, error) {
	if !p.Provider.Valid() {
		return nil, api.InvalidParams("unknown provider %q", p.Provider)
	}
	return o.client(ctx, p.Provider)
}

func (o oauthClients) client(ctx context.Context, provider api.OAuthProvider) (*api.OAuthClient, error) {
	id, err := o.DB.OAuthClientID(ctx, string(provider))
	if errors.Is(err, store.ErrNotFound) {
		return nil, api.NotFound("no %s client is set", provider)
	}
	if err != nil {
		return nil, fmt.Errorf("oauth client: %w", err)
	}
	_, err = o.Secrets.Get(ctx, secrets.OAuthClientSecret(string(provider)))
	return &api.OAuthClient{Provider: provider, ClientID: id, HasSecret: err == nil}, nil
}
