package secrets

import (
	"errors"
	"strings"

	"github.com/godbus/dbus/v5"
)

type noKeyringError struct{ cause, hint string }

func errNoKeyring(cause, hint string) error { return &noKeyringError{cause: cause, hint: hint} }

func (e *noKeyringError) Unwrap() error { return ErrNoKeyring }

func (e *noKeyringError) Error() string {
	text := ErrNoKeyring.Error()
	if e.cause != "" {
		text = e.cause + ": " + text
	}
	if e.hint != "" {
		text += ": " + e.hint
	}
	return text
}

// KeyringAdvice explains known keyring failures without including the
// store's diagnostic details. Other store failures return an empty string.
func KeyringAdvice(err error) string {
	// maild opens its Secret Service session at startup. If the keyring
	// went away, bringing it back does not restore that session.
	const unavailable = "The desktop keyring is unavailable. Log out of your desktop session and log back in, then make sure your keyring is running before opening Frostmail."
	switch {
	case errors.Is(err, ErrNoKeyring):
		advice := "No desktop keyring is available. First, make sure your keyring is running and set up."
		if e, ok := errors.AsType[*noKeyringError](err); ok && e.hint != "" {
			advice += " Alternatively, " + strings.TrimSuffix(e.hint, ".") + "."
		}
		return advice + " Then log out of your desktop session and log back in."
	case errors.Is(err, ErrDismissed):
		return "The desktop keyring prompt was dismissed. Unlock or set up your keyring."
	case errors.Is(err, ErrUnavailable):
		return unavailable
	}

	// godbus errors can arrive as values or pointers.
	var name string
	if e, ok := errors.AsType[dbus.Error](err); ok {
		name = e.Name
	} else if e, ok := errors.AsType[*dbus.Error](err); ok {
		name = e.Name
	}
	switch name {
	case "org.freedesktop.Secret.Error.IsLocked":
		return "Your desktop keyring is locked. Unlock it."
	case "org.freedesktop.DBus.Error.ServiceUnknown", "org.freedesktop.DBus.Error.NameHasNoOwner",
		"org.freedesktop.Secret.Error.NoSession":
		return unavailable
	default:
		return ""
	}
}
