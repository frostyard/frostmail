package main

import (
	"context"
	"strings"
	"time"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/desktop/mail"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"
)

// getMailShortcut is the shortcut the palette gives Sync accounts.
const getMailShortcut = "Ctrl+Shift+N"

// mailSync is what Get Mail shows: a spinner while any account works, an
// alert while one reports a problem, and the oldest successful sync for its
// tooltip.
type mailSync struct {
	syncing  bool
	problems []string
	last     time.Time
	hasLast  bool
}

// getMailSync reads the accounts and their sync states as Activity does.
func getMailSync(accounts []api.Account, sync map[int64]api.SyncStatus) mailSync {
	var out mailSync
	for _, a := range accounts {
		s := sync[a.ID]
		switch s.Phase {
		case api.SyncPhaseConnecting, api.SyncPhaseListing, api.SyncPhaseSyncing:
			out.syncing = true
		case api.SyncPhaseOffline, api.SyncPhaseUnauthorized, api.SyncPhaseFailed:
			reason := string(s.Phase)
			if s.Error != nil && *s.Error != "" {
				reason = *s.Error
			}
			out.problems = append(out.problems, a.Email+": "+reason)
		}
		if s.LastSyncAt != nil && !s.LastSyncAt.IsZero() && (!out.hasLast || s.LastSyncAt.Before(out.last)) {
			out.last, out.hasLast = *s.LastSyncAt, true
		}
	}
	return out
}

// hasProblem reports whether an account reports a problem.
func (m mailSync) hasProblem() bool { return len(m.problems) > 0 }

// tooltip is Get Mail's tooltip: the shortcut, and the problem, the work in
// progress or the last successful sync; a problem stays in it while a spin
// is shown.
func (m mailSync) tooltip(now time.Time) string {
	text := "Get Mail (" + getMailShortcut + ")"
	switch {
	case m.hasProblem():
		text += " · " + strings.Join(m.problems, "; ")
	case m.syncing:
		text += " · Syncing…"
	case m.hasLast:
		text += " · Last synced " + mail.WhenText(m.last, now)
	}
	return text
}

// accountSyncError is one account's attempt: err is nil when sync.now
// accepted it.
type accountSyncError struct {
	email string
	err   error
}

// syncEach asks every account to sync once, in order, and keeps going after
// a failure: a broken account must not keep the others from trying.
func syncEach(ctx context.Context, c *api.Client, accounts []api.Account) []accountSyncError {
	out := make([]accountSyncError, 0, len(accounts))
	for _, a := range accounts {
		err := c.Sync().Now(ctx, &api.SyncNowParams{AccountID: a.ID})
		out = append(out, accountSyncError{email: a.Email, err: err})
	}
	return out
}

// syncAll refreshes every account, through the same change path as the
// palette's Sync accounts.
func (w *workspace) syncAll() {
	accounts := w.store.State().Accounts
	run := w.syncAccounts
	if run == nil {
		run = syncEach
	}
	perform(w, func(ctx context.Context, c *api.Client) ([]accountSyncError, error) {
		return run(ctx, c, accounts), nil
	}, func(failed []accountSyncError, err error) {
		if err != nil {
			w.problem.Set(err.Error())
			return
		}
		if len(failed) == 0 {
			return
		}
		parts := make([]string, 0, len(failed))
		for _, f := range failed {
			if f.err != nil {
				parts = append(parts, f.email+": "+f.err.Error())
			}
		}
		w.problem.Set(strings.Join(parts, "; "))
	})
}

// getMailButton is the toolbar's Get Mail: an icon button whose slot shows
// the work, or an account's problem, and that stays pressable throughout.
func getMailButton(preview mailSync, onPress func(), tint func() core.Color, focus *core.Style) base.Button {
	var slot core.Node = ui.Icon(lucide.RefreshCw, 16, tint)
	switch {
	case preview.syncing:
		slot = ui.Spinner{Size: 16, Label: "Get Mail: syncing"}
	case preview.hasProblem():
		slot = ui.Icon(lucide.CircleAlert, 16, tint)
	}
	return base.Button{Label: "Get Mail", TestID: "get-mail", OnPress: func(core.PressEvent) { onPress() },
		Desktop: core.DesktopViewProps{WindowDrag: core.WindowDragOff},
		Style:   core.Style{Width: core.Pt(28), Height: core.Pt(28), AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter, CornerRadius: ui.RadiusControl},
		StyleFunc: func() core.Style {
			return core.Style{Hover: &core.Style{Background: ui.Alpha(tint(), 0.08)}, Active: &core.Style{Background: ui.Alpha(tint(), 0.14)}, FocusVisible: focus}
		},
		Children: []core.Node{slot}}
}

// getMailNode is getMailButton in the toolbar, with the tooltip it reads.
func (w *workspace) getMailNode(cx *core.Scope) core.Node {
	st := w.store.State()
	preview := getMailSync(st.Accounts, st.Sync)
	colors := ui.ColorsOf(cx)
	return ui.Tooltip{TextFunc: func() string { return preview.tooltip(time.Now()) }, Trigger: getMailButton(preview, w.syncAll,
		func() core.Color { return colors.Text() }, ui.FocusRing(cx, -2))}
}

// getMailButtonNode is the toolbar's Get Mail, reactive to the live state.
func (w *workspace) getMailButtonNode() core.Node {
	return core.Dynamic(func(cx *core.Scope) core.Node {
		w.state.Get()
		return w.getMailNode(cx)
	})
}
