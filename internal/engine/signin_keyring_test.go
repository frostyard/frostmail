package engine_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/oauth"
	"github.com/frostyard/frostmail/internal/rpctest"
	"github.com/frostyard/frostmail/internal/secrets"
	"github.com/godbus/dbus/v5"
)

// failCredentialWrite lets the account's probe succeed before the actual
// credential write runs into a keyring error.
type failCredentialWrite struct {
	secrets.Store
	keySuffix string
	err       error
}

func (s failCredentialWrite) Set(ctx context.Context, key, value string) error {
	if strings.HasSuffix(key, s.keySuffix) {
		return s.err
	}
	return s.Store.Set(ctx, key, value)
}

func assertUnavailableMessage(t *testing.T, err error, want string) {
	t.Helper()
	var e *api.Error
	if !errors.As(err, &e) || e.Code != api.CodeUnavailable || e.Message != want {
		t.Fatalf("error = %v, want unavailable: %s", err, want)
	}
}

func TestAccountPasswordSaveExplainsLockedKeyring(t *testing.T) {
	sec := secrets.NewFile(filepath.Join(t.TempDir(), "secrets.json"))
	c := rpctest.StartWith(t, rpctest.Options{Secrets: failCredentialWrite{
		Store: sec, keySuffix: "/password",
		err: dbus.NewError("org.freedesktop.Secret.Error.IsLocked", []any{"locked collection path"}),
	}}).Dial(t)
	ctx := t.Context()
	a, err := c.Account().Create(ctx, createParams("locked@mailtest.test"))
	if err != nil {
		t.Fatal(err)
	}
	err = c.Account().SetPassword(ctx, &api.AccountSetPasswordParams{ID: a.ID, Password: "test-password"})
	assertUnavailableMessage(t, err, "Could not save your password. Your desktop keyring is locked. Unlock it. Try again.")
	a, err = c.Account().Get(ctx, &api.AccountGetParams{ID: a.ID})
	if err != nil || a.SignedIn {
		t.Fatalf("account = %+v, %v; want not signed in", a, err)
	}
}

func TestFinishSignInExplainsDismissedKeyringPrompt(t *testing.T) {
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil || r.Form.Get("code") != "test-code" {
			http.Error(w, "wrong token request", http.StatusBadRequest)
			return
		}
		_, _ = io.WriteString(w, `{"access_token":"test-access","refresh_token":"test-refresh","expires_in":3600}`)
	}))
	t.Cleanup(provider.Close)
	sec := secrets.NewFile(filepath.Join(t.TempDir(), "secrets.json"))
	c := rpctest.StartWith(t, rpctest.Options{
		Secrets: failCredentialWrite{Store: sec, keySuffix: "/refresh-token", err: secrets.ErrDismissed},
		OAuthEndpoints: map[string]oauth.Endpoint{
			"google": {ClientID: "test-client", AuthURL: "https://auth.test/authorize", TokenURL: provider.URL},
		},
	}).Dial(t)
	ctx := t.Context()
	a, err := c.Account().Create(ctx, &api.AccountCreateParams{
		Kind: api.AccountKindGmail, Email: "dismissed@gmail.test", Auth: api.AuthKindOAuth2,
	})
	if err != nil {
		t.Fatal(err)
	}
	started, err := c.Account().Authorize(ctx, &api.AccountAuthorizeParams{ID: a.ID})
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(started.URL)
	if err != nil {
		t.Fatal(err)
	}
	q := url.Values{"state": {u.Query().Get("state")}, "code": {"test-code"}}
	_, err = c.Account().FinishSignIn(ctx, &api.AccountFinishSignInParams{
		URL: u.Query().Get("redirect_uri") + "?" + q.Encode(),
	})
	assertUnavailableMessage(t, err, "Could not save your sign-in. The desktop keyring prompt was dismissed. Unlock or set up your keyring. Start sign-in again.")
	a, err = c.Account().Get(ctx, &api.AccountGetParams{ID: a.ID})
	if err != nil || a.SignedIn {
		t.Fatalf("account = %+v, %v; want not signed in", a, err)
	}
}

func TestOAuthClientSaveExplainsUnavailableKeyring(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
	}{
		{"service left during a prompt", secrets.ErrUnavailable},
		{"service unknown", dbus.NewError("org.freedesktop.DBus.Error.ServiceUnknown", []any{"The name is not provided"})},
		{"service has no owner", dbus.NewError("org.freedesktop.DBus.Error.NameHasNoOwner", []any{"The name has no owner"})},
		{"service rejected the old session", dbus.Error{Name: "org.freedesktop.Secret.Error.NoSession", Body: []any{"The session does not exist"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sec := secrets.NewFile(filepath.Join(t.TempDir(), "secrets.json"))
			c := rpctest.StartWith(t, rpctest.Options{Secrets: failCredentialWrite{
				Store: sec, keySuffix: secrets.OAuthClientSecret("google"), err: tc.err,
			}}).Dial(t)
			ctx := t.Context()
			_, err := c.Oauth().SetClient(ctx, &api.OauthSetClientParams{
				Provider: api.OAuthProviderGoogle, ClientID: "test-client", ClientSecret: ptr("test-secret"),
			})
			assertUnavailableMessage(t, err, "Could not save your OAuth client secret. The desktop keyring is unavailable. Log out of your desktop session and log back in, then make sure your keyring is running before opening Frostmail. Try again.")
			_, err = c.Oauth().GetClient(ctx, &api.OauthGetClientParams{Provider: api.OAuthProviderGoogle})
			if !errors.Is(err, api.ErrNotFound) {
				t.Fatalf("GetClient = %v, want not found", err)
			}
		})
	}
}
