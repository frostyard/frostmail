package engine_test

import (
	"testing"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/rpctest"
)

func TestSettingsPlainTextFixedWidth(t *testing.T) {
	options := rpctest.Options{DataDir: t.TempDir()}
	srv := rpctest.StartWith(t, options)
	c := srv.Dial(t)
	ctx := t.Context()
	get := &api.SettingsGetParams{}
	check := func(step string, want bool, s *api.Settings, err error) {
		t.Helper()
		if err != nil || s == nil || s.PlainTextFixedWidth == nil || *s.PlainTextFixedWidth != want {
			t.Fatalf("%s: settings = %+v, %v; want plainTextFixedWidth %t", step, s, err, want)
		}
	}
	s, err := c.Settings().Get(ctx, get)
	check("new store", false, s, err)
	s, err = c.Settings().Set(ctx, &api.SettingsSetParams{PlainTextFixedWidth: ptr(true)})
	check("enable", true, s, err)
	s, err = c.Settings().Set(ctx, &api.SettingsSetParams{TextSize: ptr(api.TextSizeLarger)})
	check("change only textSize", true, s, err)
	srv.Stop()

	c = rpctest.StartWith(t, options).Dial(t)
	s, err = c.Settings().Get(ctx, get)
	check("after restart", true, s, err)
	s, err = c.Settings().Set(ctx, &api.SettingsSetParams{PlainTextFixedWidth: ptr(false)})
	check("disable", false, s, err)
	if s.TextSize == nil || *s.TextSize != api.TextSizeLarger {
		t.Fatalf("disabling changed textSize: %+v", s)
	}
	s, err = c.Settings().Get(ctx, get)
	check("after disabling", false, s, err)
}
