package engine_test

import (
	"testing"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/rpctest"
)

func TestSettingsReadingFont(t *testing.T) {
	options := rpctest.Options{DataDir: t.TempDir()}
	srv := rpctest.StartWith(t, options)
	c := srv.Dial(t)
	ctx := t.Context()
	get := &api.SettingsGetParams{}
	check := func(step string, want api.ReadingFont, s *api.Settings, err error) {
		t.Helper()
		if err != nil || s == nil || s.ReadingFont == nil || *s.ReadingFont != want {
			t.Fatalf("%s: settings = %+v, %v; want readingFont %q", step, s, err, want)
		}
	}

	s, err := c.Settings().Get(ctx, get)
	check("new store", api.ReadingFontDefault, s, err)
	for _, font := range []api.ReadingFont{api.ReadingFontSerif, api.ReadingFontSystem, api.ReadingFontDefault} {
		s, err = c.Settings().Set(ctx, &api.SettingsSetParams{ReadingFont: &font})
		check(string(font), font, s, err)
		got, err := c.Settings().Get(ctx, get)
		check("get after "+string(font), font, got, err)
	}

	serif := api.ReadingFontSerif
	s, err = c.Settings().Set(ctx, &api.SettingsSetParams{ReadingFont: &serif, TextSize: ptr(api.TextSizeLarger)})
	check("set with text size", api.ReadingFontSerif, s, err)
	srv.Stop()

	srv = rpctest.StartWith(t, options)
	c = srv.Dial(t)
	s, err = c.Settings().Get(ctx, get)
	check("after restart", api.ReadingFontSerif, s, err)
	if s.TextSize == nil || *s.TextSize != api.TextSizeLarger {
		t.Fatalf("restart changed textSize: %+v", s)
	}

	for _, bad := range []api.ReadingFont{"sans", ""} {
		if _, err := c.Settings().Set(ctx, &api.SettingsSetParams{ReadingFont: &bad}); code(err) != api.CodeInvalidParams {
			t.Errorf("readingFont %q: %v", bad, err)
		}
	}
	got, err := c.Settings().Get(ctx, get)
	check("after refusals", api.ReadingFontSerif, got, err)
}
