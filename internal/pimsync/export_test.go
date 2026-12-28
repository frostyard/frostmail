package pimsync

import "context"

// ErrSignIn is an account whose sign-in is to be done again.
var ErrSignIn = errSignIn

// Replay writes an account's due changes as a pass does and reads nothing
// after it, so that a test sees what the writes' answers alone left.
func (m *Manager) Replay(ctx context.Context, accountID int64) error {
	acct, err := m.db.GetAccount(ctx, accountID)
	if err != nil {
		return err
	}
	services, err := m.db.Services(ctx, accountID)
	if err != nil {
		return err
	}
	p := &pass{m: m, acct: acct}
	if err := p.prepareCalendar(ctx); err != nil {
		return err
	}
	return p.replay(ctx, services)
}

// TellLate looks once for late changes, as watchLate does.
func (m *Manager) TellLate(ctx context.Context) error { return m.tellLate(ctx) }
