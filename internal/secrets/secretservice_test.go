package secrets

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/frostyard/frostmail/internal/dbustest"
	"github.com/godbus/dbus/v5"
)

func privateBus(t *testing.T) string { return dbustest.Bus(t) }

func connect(t *testing.T, addr string) *dbus.Conn { return dbustest.Connect(t, addr) }

// fakeCollectionPath is where the fake keeps the collection its default
// alias names, as GNOME Keyring keeps one under collection/.
const fakeCollectionPath = dbus.ObjectPath("/org/freedesktop/secrets/collection/fake")

// fakeCreatedPath is the collection a fake CreateCollection makes.
const fakeCreatedPath = dbus.ObjectPath("/org/freedesktop/secrets/collection/default")

// fakeSecrets is a Secret Service with one collection, enough for maild.
type fakeSecrets struct {
	conn *dbus.Conn

	mu       sync.Mutex
	items    map[dbus.ObjectPath]*fakeItem
	next     int
	locked   bool
	dismiss  bool
	prompts  int
	sessions int
	// alias is ReadAlias's answer: the default collection, or noPrompt for
	// a service that has none.
	alias dbus.ObjectPath
	// noAlias makes ReadAlias answer UnknownMethod.
	noAlias bool
	// refuseCreate makes CreateCollection fail, as a service that cannot
	// make a keyring does.
	refuseCreate bool
	// collections counts the collections CreateCollection made.
	collections int
	// silent makes a prompt never complete, as a service that crashes while
	// it shows one; prompted then gets a value for each prompt shown.
	silent   bool
	prompted chan struct{}
}

type fakeItem struct {
	attrs  map[string]string
	label  string
	value  []byte
	locked bool
}

func startFake(t *testing.T, addr string) *fakeSecrets {
	t.Helper()
	conn := connect(t, addr)
	f := &fakeSecrets{conn: conn, items: map[dbus.ObjectPath]*fakeItem{}, alias: fakeCollectionPath}
	if err := conn.Export(fakeService{f}, ssPath, ssService); err != nil {
		t.Fatal(err)
	}
	if err := f.exportCollection(fakeCollectionPath); err != nil {
		t.Fatal(err)
	}
	reply, err := conn.RequestName(ssName, dbus.NameFlagDoNotQueue)
	if err != nil || reply != dbus.RequestNameReplyPrimaryOwner {
		t.Fatalf("own %s: %v %v", ssName, reply, err)
	}
	return f
}

// exportCollection publishes the fake's collection at p.
func (f *fakeSecrets) exportCollection(p dbus.ObjectPath) error {
	return f.conn.Export(fakeCollection{f}, p, ssCollection)
}

// addPrompt exports a prompt that completes with result, or that the fake's
// dismiss setting dismisses. A non-empty create is the collection the
// prompt makes.
func (f *fakeSecrets) addPrompt(result any, create dbus.ObjectPath) dbus.ObjectPath {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.prompts++
	path := dbus.ObjectPath(fmt.Sprintf("/org/freedesktop/secrets/prompt/%d", f.prompts))
	if err := f.conn.Export(fakePrompt{f, path, result, create}, path, ssPrompt); err != nil {
		return noPrompt
	}
	return path
}

// lockAll locks the collection and every item.
func (f *fakeSecrets) lockAll() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.locked = true
	for _, it := range f.items {
		it.locked = true
	}
}

func (f *fakeSecrets) snapshot() map[string]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string]string{}
	for _, it := range f.items {
		out[it.attrs["key"]] = string(it.value)
	}
	return out
}

// sessionPath differs for every service connection. The fake rejects a
// path issued by a previous owner of the well-known name.
func (f *fakeSecrets) sessionPath() dbus.ObjectPath {
	id := strings.ReplaceAll(strings.TrimPrefix(f.conn.Names()[0], ":"), ".", "_")
	return dbus.ObjectPath("/org/freedesktop/secrets/session/" + id)
}

type fakeService struct{ f *fakeSecrets }

func (s fakeService) OpenSession(algorithm string, _ dbus.Variant) (dbus.Variant, dbus.ObjectPath, *dbus.Error) {
	if algorithm != "plain" {
		return dbus.Variant{}, "", dbus.MakeFailedError(errors.New("unsupported algorithm"))
	}
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	s.f.sessions++
	return dbus.MakeVariant(""), s.f.sessionPath(), nil
}

func (s fakeService) SearchItems(attrs map[string]string) ([]dbus.ObjectPath, []dbus.ObjectPath, *dbus.Error) {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	unlocked, locked := []dbus.ObjectPath{}, []dbus.ObjectPath{}
	for p, it := range s.f.items {
		match := true
		for k, v := range attrs {
			if it.attrs[k] != v {
				match = false
			}
		}
		switch {
		case !match:
		case it.locked:
			locked = append(locked, p)
		default:
			unlocked = append(unlocked, p)
		}
	}
	return unlocked, locked, nil
}

func (s fakeService) ReadAlias(name string) (dbus.ObjectPath, *dbus.Error) {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	if s.f.noAlias {
		return "", &dbus.Error{Name: "org.freedesktop.DBus.Error.UnknownMethod"}
	}
	if name != "default" {
		return noPrompt, nil
	}
	return s.f.alias, nil
}

func (s fakeService) CreateCollection(props map[string]dbus.Variant, alias string) (dbus.ObjectPath, dbus.ObjectPath, *dbus.Error) {
	label, _ := props[ssCollection+".Label"].Value().(string)
	if alias != "default" || label != "Default keyring" {
		return "", "", dbus.MakeFailedError(errors.New("a collection needs the default alias and its label"))
	}
	s.f.mu.Lock()
	refuse := s.f.refuseCreate
	s.f.mu.Unlock()
	if refuse {
		return "", "", dbus.MakeFailedError(errors.New("no keyring for this session"))
	}
	return noPrompt, s.f.addPrompt(fakeCreatedPath, fakeCreatedPath), nil
}

func (s fakeService) Unlock(objects []dbus.ObjectPath) ([]dbus.ObjectPath, dbus.ObjectPath, *dbus.Error) {
	s.f.mu.Lock()
	needs := s.f.locked
	for _, o := range objects {
		if it := s.f.items[o]; it != nil && it.locked {
			needs = true
		}
	}
	s.f.mu.Unlock()
	if !needs {
		return objects, noPrompt, nil
	}
	return []dbus.ObjectPath{}, s.f.addPrompt("", ""), nil
}

type fakePrompt struct {
	f      *fakeSecrets
	path   dbus.ObjectPath
	result any
	create dbus.ObjectPath // the collection this prompt makes; "" for an unlock
}

func (p fakePrompt) Prompt(string) *dbus.Error {
	p.f.mu.Lock()
	if p.f.silent {
		p.f.mu.Unlock()
		p.f.prompted <- struct{}{}
		return nil
	}
	dismiss := p.f.dismiss
	switch {
	case p.create != "":
		if !dismiss {
			p.f.alias = p.create
			p.f.collections++
			if err := p.f.exportCollection(p.create); err != nil {
				p.f.mu.Unlock()
				return dbus.MakeFailedError(err)
			}
		}
	case !dismiss:
		p.f.locked = false
		for _, it := range p.f.items {
			it.locked = false
		}
	}
	p.f.mu.Unlock()
	go func() {
		_ = p.f.conn.Emit(p.path, ssPrompt+".Completed", dismiss, dbus.MakeVariant(p.result))
	}()
	return nil
}

type fakeCollection struct{ f *fakeSecrets }

func (c fakeCollection) CreateItem(props map[string]dbus.Variant, secret secretStruct, replace bool) (dbus.ObjectPath, dbus.ObjectPath, *dbus.Error) {
	c.f.mu.Lock()
	defer c.f.mu.Unlock()
	if secret.Session != c.f.sessionPath() || c.f.sessions == 0 {
		return "", "", &dbus.Error{Name: "org.freedesktop.Secret.Error.NoSession"}
	}
	if c.f.locked {
		return "", "", &dbus.Error{Name: "org.freedesktop.Secret.Error.IsLocked"}
	}
	attrs, _ := props[ssItem+".Attributes"].Value().(map[string]string)
	label, _ := props[ssItem+".Label"].Value().(string)
	if replace {
		for p, it := range c.f.items {
			if maps.Equal(it.attrs, attrs) {
				it.value, it.label = secret.Value, label
				return p, noPrompt, nil
			}
		}
	}
	c.f.next++
	path := dbus.ObjectPath(fmt.Sprintf("/org/freedesktop/secrets/collection/fake/%d", c.f.next))
	c.f.items[path] = &fakeItem{attrs: attrs, label: label, value: secret.Value}
	if err := c.f.conn.Export(fakeItemObject{c.f, path}, path, ssItem); err != nil {
		return "", "", dbus.MakeFailedError(err)
	}
	return path, noPrompt, nil
}

type fakeItemObject struct {
	f    *fakeSecrets
	path dbus.ObjectPath
}

func (o fakeItemObject) GetSecret(session dbus.ObjectPath) (secretStruct, *dbus.Error) {
	o.f.mu.Lock()
	defer o.f.mu.Unlock()
	it := o.f.items[o.path]
	switch {
	case session != o.f.sessionPath() || o.f.sessions == 0:
		return secretStruct{}, &dbus.Error{Name: "org.freedesktop.Secret.Error.NoSession"}
	case it == nil:
		return secretStruct{}, &dbus.Error{Name: "org.freedesktop.Secret.Error.NoSuchObject"}
	case it.locked:
		return secretStruct{}, &dbus.Error{Name: "org.freedesktop.Secret.Error.IsLocked"}
	}
	return secretStruct{Session: session, Value: it.value, ContentType: "text/plain"}, nil
}

func (o fakeItemObject) Delete() (dbus.ObjectPath, *dbus.Error) {
	o.f.mu.Lock()
	defer o.f.mu.Unlock()
	delete(o.f.items, o.path)
	return noPrompt, nil
}

func openFake(t *testing.T) (*SecretService, *fakeSecrets) {
	t.Helper()
	addr := privateBus(t)
	f := startFake(t, addr)
	ss, err := OpenSecretService(t.Context(), connect(t, addr), Namespace{}, HostOptions().Hint)
	if err != nil {
		t.Fatal(err)
	}
	return ss, f
}

func TestSecretServiceStore(t *testing.T) {
	ss, f := openFake(t)
	ctx := t.Context()
	if _, err := ss.Get(ctx, "account/1/password"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("get missing = %v", err)
	}
	if err := ss.Set(ctx, "account/1/password", "first"); err != nil {
		t.Fatal(err)
	}
	if err := ss.Set(ctx, "account/1/password", "second"); err != nil {
		t.Fatal(err)
	}
	if err := ss.Set(ctx, "account/2/password", "other"); err != nil {
		t.Fatal(err)
	}
	if got, err := ss.Get(ctx, "account/1/password"); err != nil || got != "second" {
		t.Fatalf("get = %q, %v", got, err)
	}
	if got := f.snapshot(); len(got) != 2 {
		t.Fatalf("items = %v; replacing must not add one", got)
	}
	f.mu.Lock() // the bus's goroutines change items
	for _, it := range f.items {
		if !strings.HasPrefix(it.label, "Frostmail: account/") || it.attrs["application"] != "frostmail" {
			t.Errorf("item %+v", it)
		}
	}
	f.mu.Unlock()
	if err := ss.Delete(ctx, "account/1/password"); err != nil {
		t.Fatal(err)
	}
	if err := ss.Delete(ctx, "account/1/password"); err != nil {
		t.Fatalf("deleting a missing key: %v", err)
	}
	if _, err := ss.Get(ctx, "account/1/password"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("get deleted = %v", err)
	}
}

// The client connection and store survive, while the service gets a new
// bus owner and no longer recognizes the old owner's session path.
func TestSecretServiceReopensSessionAfterRestart(t *testing.T) {
	addr := privateBus(t)
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", addr)
	t.Setenv("FROSTMAIL_SECRETS", "")
	first := startFake(t, addr)
	ctx := t.Context()
	file := filepath.Join(t.TempDir(), "secrets.json")
	st, err := Open(ctx, file, slog.New(slog.DiscardHandler), FlatpakOptions("restart-test"))
	if err != nil {
		t.Fatal(err)
	}
	const key = "account/1/password"
	if err := st.Set(ctx, key, "before"); err != nil {
		t.Fatalf("set before restart: %v", err)
	}
	if reply, err := first.conn.ReleaseName(ssName); err != nil || reply != dbus.ReleaseNameReplyReleased {
		t.Fatalf("release %s: %v %v", ssName, reply, err)
	}
	if err := first.conn.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Get(ctx, key); err == nil || errors.Is(err, ErrNotFound) {
		t.Fatalf("get while the service is down = %v; want a service error, not a missing secret", err)
	}
	second := startFake(t, addr)
	if err := st.Set(ctx, key, "after"); err != nil {
		t.Fatalf("set after restart with the same store: %v", err)
	}
	if got, err := st.Get(ctx, key); err != nil || got != "after" {
		t.Fatalf("get after restart = %q, %v", got, err)
	}
	if err := st.Delete(ctx, key); err != nil {
		t.Fatalf("delete after restart: %v", err)
	}
	if _, err := st.Get(ctx, key); !errors.Is(err, ErrNotFound) {
		t.Fatalf("get after delete = %v; want ErrNotFound", err)
	}
	second.mu.Lock()
	sessions := second.sessions
	second.mu.Unlock()
	if sessions != 1 {
		t.Errorf("replacement service opened %d sessions; want one", sessions)
	}
	if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("stat plain file = %v; want no plain file", err)
	}
}

func TestSecretServiceUnlocksThroughThePrompt(t *testing.T) {
	ss, f := openFake(t)
	ctx := t.Context()
	if err := ss.Set(ctx, "k", "v"); err != nil {
		t.Fatal(err)
	}
	f.lockAll()
	if got, err := ss.Get(ctx, "k"); err != nil || got != "v" {
		t.Fatalf("get locked = %q, %v", got, err)
	}
	f.lockAll()
	if err := ss.Set(ctx, "k2", "v2"); err != nil {
		t.Fatalf("set in a locked collection: %v", err)
	}
	f.lockAll()
	f.mu.Lock()
	f.dismiss = true
	f.mu.Unlock()
	if _, err := ss.Get(ctx, "k"); !errors.Is(err, ErrDismissed) {
		t.Fatalf("dismissed = %v", err)
	}
}

func TestOpenPicksAndMigrates(t *testing.T) {
	addr := privateBus(t)
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", addr)
	t.Setenv("FROSTMAIL_SECRETS", "")
	log := slog.New(slog.DiscardHandler)
	file := filepath.Join(t.TempDir(), "secrets.json")
	old := NewFile(file)
	if err := old.Set(t.Context(), "account/1/password", "pw"); err != nil {
		t.Fatal(err)
	}

	// No service on the bus: the file store, untouched.
	st, err := Open(t.Context(), file, log, HostOptions())
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := st.(*File); !ok {
		t.Fatalf("store = %T, want *File", st)
	}

	f := startFake(t, addr)
	st, err = Open(t.Context(), file, log, HostOptions())
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := st.(*SecretService); !ok {
		t.Fatalf("store = %T, want *SecretService", st)
	}
	if got := f.snapshot(); got["account/1/password"] != "pw" {
		t.Errorf("migrated = %v", got)
	}
	if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the file store is still there: %v", err)
	}
	if v, err := st.Get(t.Context(), "account/1/password"); err != nil || v != "pw" {
		t.Errorf("get after migration = %q, %v", v, err)
	}

	t.Setenv("FROSTMAIL_SECRETS", "file")
	st, err = Open(t.Context(), file, log, HostOptions())
	if _, ok := st.(*File); err != nil || !ok {
		t.Errorf("FROSTMAIL_SECRETS=file gave %T, %v", st, err)
	}
}

func TestOpenReaderReadsTheServiceThenTheLeftoverFileAndWritesNothing(t *testing.T) {
	addr := privateBus(t)
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", addr)
	t.Setenv("FROSTMAIL_SECRETS", "")
	ctx := t.Context()
	file := filepath.Join(t.TempDir(), "secrets.json")
	leftover := NewFile(file)
	for k, v := range map[string]string{"account/2/password": "from-file", "account/1/password": "old-file"} {
		if err := leftover.Set(ctx, k, v); err != nil {
			t.Fatal(err)
		}
	}
	rawBefore, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}

	// No service on the bus: the file alone.
	st, err := OpenReader(ctx, file, HostOptions())
	if err != nil {
		t.Fatal(err)
	}
	if got, err := st.Get(ctx, "account/2/password"); err != nil || got != "from-file" {
		t.Fatalf("file only: get = %q, %v", got, err)
	}
	if _, err := st.Get(ctx, "account/9/password"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("file only: get missing = %v", err)
	}

	f := startFake(t, addr)
	ss, err := OpenSecretService(ctx, connect(t, addr), Namespace{}, HostOptions().Hint)
	if err != nil {
		t.Fatal(err)
	}
	if err := ss.Set(ctx, "account/1/password", "from-service"); err != nil {
		t.Fatal(err)
	}
	serviceBefore := f.snapshot()

	st, err = OpenReader(ctx, file, HostOptions())
	if err != nil {
		t.Fatal(err)
	}
	// The service wins for a key in both; a key only in the file is read from it.
	if got, err := st.Get(ctx, "account/1/password"); err != nil || got != "from-service" {
		t.Errorf("a key in the service = %q, %v", got, err)
	}
	if got, err := st.Get(ctx, "account/2/password"); err != nil || got != "from-file" {
		t.Errorf("a key only in the leftover file = %q, %v", got, err)
	}
	if _, err := st.Get(ctx, "account/9/password"); !errors.Is(err, ErrNotFound) {
		t.Errorf("a key in neither = %v", err)
	}
	if err := st.Set(ctx, "account/3/password", "x"); !errors.Is(err, ErrReadOnly) {
		t.Errorf("set = %v, want ErrReadOnly", err)
	}
	if err := st.Delete(ctx, "account/1/password"); !errors.Is(err, ErrReadOnly) {
		t.Errorf("delete = %v, want ErrReadOnly", err)
	}

	// Neither store changed: the file is still there, byte for byte, and
	// the service holds what it held.
	if rawAfter, err := os.ReadFile(file); err != nil || string(rawAfter) != string(rawBefore) {
		t.Errorf("the leftover file changed: %v", err)
	}
	if got := f.snapshot(); !maps.Equal(got, serviceBefore) {
		t.Errorf("the service changed: %v, was %v", got, serviceBefore)
	}

	// FROSTMAIL_SECRETS=file leaves the service alone.
	t.Setenv("FROSTMAIL_SECRETS", "file")
	st, err = OpenReader(ctx, file, HostOptions())
	if err != nil {
		t.Fatal(err)
	}
	if got, err := st.Get(ctx, "account/1/password"); err != nil || got != "old-file" {
		t.Errorf("FROSTMAIL_SECRETS=file: get = %q, %v", got, err)
	}
}

// A session with no login keyring names no default collection: the store
// makes one through the service's prompt, keeps the item in it, and makes
// no second collection the next time.
func TestSecretServiceMakesADefaultCollection(t *testing.T) {
	ss, f := openFake(t)
	ctx := t.Context()
	f.mu.Lock()
	f.alias = noPrompt
	f.mu.Unlock()
	if err := ss.Set(ctx, "account/1/password", "first"); err != nil {
		t.Fatalf("set with no default collection: %v", err)
	}
	if got, err := ss.Get(ctx, "account/1/password"); err != nil || got != "first" {
		t.Fatalf("get after making the collection = %q, %v", got, err)
	}
	if err := ss.Set(ctx, "account/2/password", "second"); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	collections := f.collections
	f.mu.Unlock()
	if collections != 1 {
		t.Fatalf("CreateCollection ran %d times; want once", collections)
	}
}

// The prompt that makes the default collection can be dismissed.
func TestSecretServiceCreateDismissed(t *testing.T) {
	ss, f := openFake(t)
	f.mu.Lock()
	f.alias = noPrompt
	f.dismiss = true
	f.mu.Unlock()
	if err := ss.Set(t.Context(), "account/1/password", "first"); !errors.Is(err, ErrDismissed) {
		t.Fatalf("set with the create prompt dismissed = %v", err)
	}
}

// A default alias that names a collection the service does not have, as a
// session with no login keyring does, ends in the collection the store
// makes.
func TestSecretServiceReplacesACollectionThatIsGone(t *testing.T) {
	ss, f := openFake(t)
	ctx := t.Context()
	f.mu.Lock()
	f.alias = "/org/freedesktop/secrets/collection/login"
	f.mu.Unlock()
	if err := ss.Set(ctx, "account/1/password", "first"); err != nil {
		t.Fatalf("set through a collection that is gone: %v", err)
	}
	if got, err := ss.Get(ctx, "account/1/password"); err != nil || got != "first" {
		t.Fatalf("get = %q, %v", got, err)
	}
}

// A service that cannot make a collection says how to keep tokens instead.
func TestSecretServiceNoKeyring(t *testing.T) {
	ss, f := openFake(t)
	f.mu.Lock()
	f.alias = noPrompt
	f.refuseCreate = true
	f.mu.Unlock()
	err := ss.Set(t.Context(), "account/1/password", "first")
	if !errors.Is(err, ErrNoKeyring) {
		t.Fatalf("set on a service that cannot make a keyring = %v", err)
	}
	if !strings.Contains(err.Error(), "FROSTMAIL_SECRETS=file") {
		t.Fatalf("the error does not say how to keep tokens in a file: %v", err)
	}
}

// A service that leaves the bus while it shows a prompt never completes it:
// Set ends with ErrUnavailable and does not wait for ever.
func TestSecretServicePromptEndsWhenTheServiceLeaves(t *testing.T) {
	ss, f := openFake(t)
	f.lockAll()
	f.mu.Lock()
	f.silent, f.prompted = true, make(chan struct{}, 1)
	f.mu.Unlock()
	// A bounded context: a wait that does not end fails the test, with
	// Set's error, instead of holding it until the package's timeout.
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- ss.Set(ctx, "k", "v") }()
	select {
	case <-f.prompted:
	case err := <-done:
		t.Fatalf("Set ended before the service showed its prompt: %v", err)
	}
	if _, err := f.conn.ReleaseName(ssName); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Set = %v; want ErrUnavailable", err)
	}
}

// The wait for a prompt ends without a panic when godbus closes the signal
// channel (the connection closed) or the service leaves the bus, and returns
// the result of the prompt's own Completed signal.
func TestAwaitCompleted(t *testing.T) {
	const (
		path  = dbus.ObjectPath("/org/freedesktop/secrets/prompt/1")
		owner = ":1.3"
	)
	// A bounded context: a wait that does not end fails the test.
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	closed := make(chan *dbus.Signal)
	close(closed)
	if _, err := awaitCompleted(ctx, owner, path, closed); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("a closed channel: %v; want ErrUnavailable", err)
	}
	signals := make(chan *dbus.Signal, 4)
	signals <- &dbus.Signal{Sender: busName, Name: busName + ".NameOwnerChanged", Body: []any{"org.example.other", owner, ""}}
	signals <- &dbus.Signal{Sender: busName, Name: busName + ".NameOwnerChanged", Body: []any{ssName, owner, ":1.4"}}
	if _, err := awaitCompleted(ctx, owner, path, signals); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("the service changed owners: %v; want ErrUnavailable", err)
	}
	made := dbus.ObjectPath("/org/freedesktop/secrets/collection/made")
	signals <- &dbus.Signal{Sender: ":1.4", Path: path, Name: ssPrompt + ".Completed", Body: []any{true, dbus.MakeVariant("")}}
	signals <- &dbus.Signal{Sender: owner, Path: "/org/freedesktop/secrets/prompt/2", Name: ssPrompt + ".Completed", Body: []any{true, dbus.MakeVariant("")}}
	signals <- &dbus.Signal{Sender: owner, Path: path, Name: ssPrompt + ".Completed", Body: []any{false, dbus.MakeVariant(made)}}
	got, err := awaitCompleted(ctx, owner, path, signals)
	if err != nil || got.Value() != made {
		t.Fatalf("Completed: %v, %v; want %s", got, err, made)
	}
}
