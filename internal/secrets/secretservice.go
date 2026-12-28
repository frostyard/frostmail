package secrets

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/godbus/dbus/v5"
)

// The Secret Service (org.freedesktop.secrets) on the session bus: GNOME
// Keyring, KWallet, KeePassXC (docs/design/accounts.md, Secrets; ADR-0011).
// Items live in the default collection, which the service names with
// ReadAlias; when it has none, the store makes one, as libsecret does. Items
// are labeled "Frostmail: <key>" with the attributes of the store's
// Namespace (application=frostmail on the host; the Flatpak's own
// application and store, ADR-0046) and key=<key>; secrets travel in a plain
// session, since the bus is local.

const (
	ssName            = "org.freedesktop.secrets"
	ssPath            = dbus.ObjectPath("/org/freedesktop/secrets")
	ssService         = "org.freedesktop.Secret.Service"
	ssCollection      = "org.freedesktop.Secret.Collection"
	ssItem            = "org.freedesktop.Secret.Item"
	ssPrompt          = "org.freedesktop.Secret.Prompt"
	defaultCollection = dbus.ObjectPath("/org/freedesktop/secrets/aliases/default")
	noPrompt          = dbus.ObjectPath("/")
	busName           = "org.freedesktop.DBus"
	busPath           = dbus.ObjectPath("/org/freedesktop/DBus")
)

// ErrUnavailable means no Secret Service answered on the bus.
var ErrUnavailable = errors.New("secrets: no Secret Service")

// ErrDismissed means the user dismissed one of the service's prompts: to
// unlock a collection, or to make the default one.
var ErrDismissed = errors.New("secrets: the Secret Service's prompt was dismissed")

// ErrNoKeyring means no keyring can keep a secret: the Secret Service has no
// default collection and cannot make one, or no Secret Service answers and
// the store may not fall back to a file. Every error that wraps it says the
// cause and ends with the hint of the store's Options.
var ErrNoKeyring = errors.New("secrets: no keyring can keep the secret")

// errNoKeyring wraps ErrNoKeyring with its cause and the hint.
func errNoKeyring(cause, hint string) error {
	if cause != "" {
		cause += ": "
	}
	if hint == "" {
		return fmt.Errorf("%s%w", cause, ErrNoKeyring)
	}
	return fmt.Errorf("%s%w: %s", cause, ErrNoKeyring, hint)
}

// staleObjects are the D-Bus errors that say an object path is not there,
// which a session with no login keyring gives for the collection its
// default alias names.
var staleObjects = map[string]bool{
	"org.freedesktop.Secret.Error.NoSuchObject":   true,
	"org.freedesktop.DBus.Error.NoSuchObject":     true,
	"org.freedesktop.DBus.Error.UnknownObject":    true,
	"org.freedesktop.DBus.Error.UnknownMethod":    true,
	"org.freedesktop.DBus.Error.UnknownInterface": true,
}

// dbusErrorName returns the name of a wrapped D-Bus error, if any.
func dbusErrorName(err error) string {
	if de, ok := errors.AsType[dbus.Error](err); ok {
		return de.Name
	}
	if de, ok := errors.AsType[*dbus.Error](err); ok {
		return de.Name
	}
	return ""
}

// secretStruct is the Secret Service's Secret type (oayays).
type secretStruct struct {
	Session     dbus.ObjectPath
	Parameters  []byte
	Value       []byte
	ContentType string
}

// SecretService is a Store in the desktop's Secret Service.
type SecretService struct {
	conn *dbus.Conn
	ns   Namespace
	hint string // the end of ErrNoKeyring's message

	sessionMu sync.Mutex // serializes opening a session
	session   serviceSession
	promptMu  sync.Mutex // one prompt at a time
}

// A session and all the object paths used in an operation belong to one
// unique bus owner, not to whichever process currently has ssName.
// An operation keeps its own immutable copy even if a new one opens a session.
type serviceSession struct {
	*SecretService
	owner string
	path  dbus.ObjectPath
}

var _ Store = (*SecretService)(nil)

// OpenSecretService opens a plain session with the Secret Service on conn,
// or returns an error wrapping ErrUnavailable. The store's items are the
// ones of namespace ns (the zero value is the host's); hint ends the message
// of the ErrNoKeyring errors it returns.
func OpenSecretService(ctx context.Context, conn *dbus.Conn, ns Namespace, hint string) (*SecretService, error) {
	s := &SecretService{conn: conn, ns: ns, hint: hint}
	if _, err := s.currentSession(ctx); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *SecretService) nameOwner(ctx context.Context) (string, error) {
	var owner string
	err := s.conn.BusObject().CallWithContext(ctx, busName+".GetNameOwner", 0, ssName).Store(&owner)
	return owner, err
}

// currentSession reuses a session only while the same owner holds ssName.
// When the service restarts, the next operation opens a fresh session;
// an operation interrupted by the restart is not replayed.
func (s *SecretService) currentSession(ctx context.Context) (serviceSession, error) {
	s.sessionMu.Lock()
	defer s.sessionMu.Unlock()
	owner, err := s.nameOwner(ctx)
	if dbusErrorName(err) == "org.freedesktop.DBus.Error.NameHasNoOwner" {
		// Match the activation behavior of opening against the well-known
		// name, but resolve the resulting unique owner before opening.
		err = s.conn.BusObject().CallWithContext(ctx, busName+".StartServiceByName", 0, ssName, uint32(0)).Err
		if err == nil {
			owner, err = s.nameOwner(ctx)
		}
	}
	if err != nil {
		return serviceSession{}, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	if owner == s.session.owner {
		return s.session, nil
	}
	var out dbus.Variant
	var path dbus.ObjectPath
	err = s.conn.Object(owner, ssPath).CallWithContext(ctx, ssService+".OpenSession", 0, "plain", dbus.MakeVariant("")).
		Store(&out, &path)
	if err != nil {
		return serviceSession{}, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	s.session = serviceSession{SecretService: s, owner: owner, path: path}
	return s.session, nil
}

func (s serviceSession) object(path dbus.ObjectPath) dbus.BusObject {
	return s.conn.Object(s.owner, path)
}

// attributes are the attributes of key's item: the namespace's application,
// its store when it has one, and the key. Every search, write and delete
// uses all of them.
func (s *SecretService) attributes(key string) map[string]string {
	attrs := map[string]string{"application": s.ns.application(), "key": key}
	if s.ns.Store != "" {
		attrs["store"] = s.ns.Store
	}
	return attrs
}

// Get returns the secret stored under key, or ErrNotFound.
func (s *SecretService) Get(ctx context.Context, key string) (string, error) {
	sess, err := s.currentSession(ctx)
	if err != nil {
		return "", fmt.Errorf("secrets: get %s: %w", key, err)
	}
	item, err := sess.find(ctx, key)
	if err != nil {
		return "", err
	}
	var sec secretStruct
	if err := sess.object(item).CallWithContext(ctx, ssItem+".GetSecret", 0, sess.path).Store(&sec); err != nil {
		return "", fmt.Errorf("secrets: get %s: %w", key, err)
	}
	return string(sec.Value), nil
}

// Set stores value under key, replacing any previous item.
func (s *SecretService) Set(ctx context.Context, key, value string) error {
	sess, err := s.currentSession(ctx)
	if err != nil {
		return fmt.Errorf("secrets: set %s: %w", key, err)
	}
	coll, err := sess.collection(ctx)
	if err != nil {
		return fmt.Errorf("secrets: set %s: %w", key, err)
	}
	err = sess.setIn(ctx, coll, key, value)
	if err != nil && staleObjects[dbusErrorName(err)] {
		// The collection the service named is not there: make the default
		// collection, as libsecret does, and try once more in it.
		made, cerr := sess.createDefault(ctx)
		if cerr != nil {
			return fmt.Errorf("secrets: set %s: %w", key, cerr)
		}
		err = sess.setIn(ctx, made, key, value)
	}
	if err != nil {
		return fmt.Errorf("secrets: set %s: %w", key, err)
	}
	return nil
}

// setIn unlocks the collection at coll and creates or replaces key's item
// in it, through the service's prompt when it asks for one.
func (s serviceSession) setIn(ctx context.Context, coll dbus.ObjectPath, key, value string) error {
	if err := s.unlock(ctx, []dbus.ObjectPath{coll}); err != nil {
		return err
	}
	props := map[string]dbus.Variant{
		ssItem + ".Label":      dbus.MakeVariant("Frostmail: " + key),
		ssItem + ".Attributes": dbus.MakeVariant(s.attributes(key)),
	}
	sec := secretStruct{Session: s.path, Value: []byte(value), ContentType: "text/plain; charset=utf8"}
	var item, prompt dbus.ObjectPath
	err := s.object(coll).CallWithContext(ctx, ssCollection+".CreateItem", 0, props, sec, true).
		Store(&item, &prompt)
	if err != nil {
		return err
	}
	if prompt != noPrompt {
		_, err := s.prompt(ctx, prompt)
		return err
	}
	return nil
}

// collection returns the path of the default collection, making the
// default collection when the service has none. A service without
// ReadAlias keeps its collection at the alias path.
func (s serviceSession) collection(ctx context.Context) (dbus.ObjectPath, error) {
	var path dbus.ObjectPath
	err := s.object(ssPath).CallWithContext(ctx, ssService+".ReadAlias", 0, "default").Store(&path)
	if err != nil {
		return defaultCollection, nil
	}
	if path == noPrompt { // "/": no default collection
		return s.createDefault(ctx)
	}
	return path, nil
}

// createDefault makes the default collection, through the service's prompt
// when it asks for one, and returns its path.
func (s serviceSession) createDefault(ctx context.Context) (dbus.ObjectPath, error) {
	props := map[string]dbus.Variant{ssCollection + ".Label": dbus.MakeVariant("Default keyring")}
	var path, prompt dbus.ObjectPath
	err := s.object(ssPath).CallWithContext(ctx, ssService+".CreateCollection", 0, props, "default").
		Store(&path, &prompt)
	if err != nil {
		return "", errNoKeyring(fmt.Sprintf("make the default collection: %v", err), s.hint)
	}
	if prompt != noPrompt {
		result, err := s.prompt(ctx, prompt)
		if err != nil {
			return "", err
		}
		made, ok := result.Value().(dbus.ObjectPath)
		if !ok || made == noPrompt {
			return "", errNoKeyring("make the default collection: the prompt named no collection", s.hint)
		}
		return made, nil
	}
	if path == noPrompt {
		return "", errNoKeyring("make the default collection: the service named no collection", s.hint)
	}
	return path, nil
}

// Delete removes key; a missing key is not an error.
func (s *SecretService) Delete(ctx context.Context, key string) error {
	sess, err := s.currentSession(ctx)
	if err != nil {
		return fmt.Errorf("secrets: delete %s: %w", key, err)
	}
	item, err := sess.find(ctx, key)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	var prompt dbus.ObjectPath
	if err := sess.object(item).CallWithContext(ctx, ssItem+".Delete", 0).Store(&prompt); err != nil {
		return fmt.Errorf("secrets: delete %s: %w", key, err)
	}
	if prompt != noPrompt {
		if _, err := sess.prompt(ctx, prompt); err != nil {
			return fmt.Errorf("secrets: delete %s: %w", key, err)
		}
	}
	return nil
}

// find returns the item holding key, unlocking it when needed.
func (s serviceSession) find(ctx context.Context, key string) (dbus.ObjectPath, error) {
	var unlocked, locked []dbus.ObjectPath
	err := s.object(ssPath).CallWithContext(ctx, ssService+".SearchItems", 0, s.attributes(key)).
		Store(&unlocked, &locked)
	if err != nil {
		return "", fmt.Errorf("secrets: search %s: %w", key, err)
	}
	if len(unlocked) > 0 {
		return unlocked[0], nil
	}
	if len(locked) == 0 {
		return "", fmt.Errorf("secrets: get %s: %w", key, ErrNotFound)
	}
	if err := s.unlock(ctx, locked[:1]); err != nil {
		return "", fmt.Errorf("secrets: get %s: %w", key, err)
	}
	return locked[0], nil
}

// unlock unlocks objects, through the service's prompt when it asks for one.
func (s serviceSession) unlock(ctx context.Context, objects []dbus.ObjectPath) error {
	var unlocked []dbus.ObjectPath
	var prompt dbus.ObjectPath
	err := s.object(ssPath).CallWithContext(ctx, ssService+".Unlock", 0, objects).Store(&unlocked, &prompt)
	if err != nil {
		return fmt.Errorf("unlock: %w", err)
	}
	if prompt == noPrompt {
		return nil
	}
	_, err = s.prompt(ctx, prompt)
	return err
}

// prompt shows a service prompt and waits for its Completed signal,
// returning the signal's result variant.
func (s serviceSession) prompt(ctx context.Context, path dbus.ObjectPath) (dbus.Variant, error) {
	s.promptMu.Lock()
	defer s.promptMu.Unlock()
	// The prompt's Completed signal, and the service leaving the bus: a
	// service that crashes while it shows a prompt never completes it.
	match := []dbus.MatchOption{dbus.WithMatchSender(s.owner), dbus.WithMatchObjectPath(path),
		dbus.WithMatchInterface(ssPrompt), dbus.WithMatchMember("Completed")}
	gone := []dbus.MatchOption{dbus.WithMatchSender(busName), dbus.WithMatchObjectPath(busPath),
		dbus.WithMatchInterface(busName), dbus.WithMatchMember("NameOwnerChanged"),
		dbus.WithMatchArg(0, ssName), dbus.WithMatchArg(1, s.owner)}
	for _, m := range [][]dbus.MatchOption{match, gone} {
		if err := s.conn.AddMatchSignalContext(ctx, m...); err != nil {
			return dbus.Variant{}, fmt.Errorf("prompt: %w", err)
		}
		defer func() { _ = s.conn.RemoveMatchSignalContext(context.WithoutCancel(ctx), m...) }()
	}
	signals := make(chan *dbus.Signal, 4)
	s.conn.Signal(signals)
	defer s.conn.RemoveSignal(signals)
	// A service that left before the match took effect sends no signal.
	owner, err := s.nameOwner(ctx)
	if err != nil {
		return dbus.Variant{}, fmt.Errorf("prompt: %w: %w", ErrUnavailable, err)
	}
	if owner != s.owner {
		return dbus.Variant{}, fmt.Errorf("prompt: %w: the service left the bus", ErrUnavailable)
	}
	if err := s.object(path).CallWithContext(ctx, ssPrompt+".Prompt", 0, "").Err; err != nil {
		return dbus.Variant{}, fmt.Errorf("prompt: %w", err)
	}
	return awaitCompleted(ctx, s.owner, path, signals)
}

// awaitCompleted waits for prompt path's Completed signal on signals and
// returns its result. The service leaving the bus, or the channel closing
// (godbus closes it with the connection), ends the wait with ErrUnavailable.
func awaitCompleted(ctx context.Context, owner string, path dbus.ObjectPath, signals <-chan *dbus.Signal) (dbus.Variant, error) {
	for {
		select {
		case <-ctx.Done():
			return dbus.Variant{}, ctx.Err()
		case sig, ok := <-signals:
			if !ok {
				return dbus.Variant{}, fmt.Errorf("prompt: %w: the session bus closed", ErrUnavailable)
			}
			if sig.Name == busName+".NameOwnerChanged" {
				if left(sig, owner) {
					return dbus.Variant{}, fmt.Errorf("prompt: %w: the service left the bus", ErrUnavailable)
				}
				continue
			}
			if sig.Sender != owner || sig.Path != path || sig.Name != ssPrompt+".Completed" || len(sig.Body) < 1 {
				continue
			}
			if dismissed, _ := sig.Body[0].(bool); dismissed {
				return dbus.Variant{}, ErrDismissed
			}
			if len(sig.Body) < 2 {
				return dbus.Variant{}, nil
			}
			result, _ := sig.Body[1].(dbus.Variant)
			return result, nil
		}
	}
}

// left reports whether a NameOwnerChanged signal says the prompt's
// owner no longer holds the Secret Service's name.
func left(sig *dbus.Signal, owner string) bool {
	if sig.Sender != busName || len(sig.Body) != 3 {
		return false
	}
	name, _ := sig.Body[0].(string)
	old, _ := sig.Body[1].(string)
	return name == ssName && old == owner
}
