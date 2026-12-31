//go:build linux

package notify

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
)

// The D-Bus sender (docs/design/desktop.md, Notifications): new mail goes
// to org.freedesktop.Notifications. With a launcher, clicking a notification
// opens its message in the app.

const (
	busName   = "org.freedesktop.Notifications"
	busPath   = dbus.ObjectPath("/org/freedesktop/Notifications")
	busIface  = "org.freedesktop.Notifications"
	callLimit = 5 * time.Second
)

// Desktop sends notifications over a session bus and runs open with the
// message of a clicked one (0 for a group note). A nil open omits the
// desktop-entry hint and actions that launch the app.
type Desktop struct {
	conn    *dbus.Conn
	log     *slog.Logger
	open    func(messageID int64)
	appName string
	appID   string // desktop entry and icon name

	mu     sync.Mutex
	groups map[int64]uint32 // account → its last group note, which the next replaces
	opens  map[uint32]int64 // notification → the message it opens
	onMail func(messageID int64, action string)

	reminders     map[uint32]string // notification → its reminder
	reminderNotes map[string]uint32 // reminder → its notification
	onReminder    func(id, action string)
}

// NewDesktop sends over conn and watches it for clicks until ctx ends.
func NewDesktop(ctx context.Context, conn *dbus.Conn, log *slog.Logger, appID string, open func(messageID int64)) (*Desktop, error) {
	name := "Frostmail"
	if appID == "org.frostyard.FrostmailDev" {
		name = "Frostmail Dev"
	} else {
		appID = "org.frostyard.Frostmail"
	}
	d := &Desktop{conn: conn, log: log, open: open, appName: name, appID: appID, groups: map[int64]uint32{}, opens: map[uint32]int64{},
		reminders: map[uint32]string{}, reminderNotes: map[string]uint32{}}
	for _, member := range []string{"ActionInvoked", "NotificationClosed"} {
		if err := conn.AddMatchSignalContext(ctx, dbus.WithMatchSender(busName), dbus.WithMatchObjectPath(busPath),
			dbus.WithMatchInterface(busIface), dbus.WithMatchMember(member)); err != nil {
			return nil, fmt.Errorf("watch notifications: %w", err)
		}
	}
	signals := make(chan *dbus.Signal, 16)
	conn.Signal(signals)
	go d.watch(ctx, signals)
	return d, nil
}

// OpenDesktop connects to the session bus.
func OpenDesktop(ctx context.Context, log *slog.Logger, appID string, open func(messageID int64)) (*Desktop, error) {
	conn, err := dbus.ConnectSessionBus(dbus.WithContext(ctx))
	if err != nil {
		return nil, fmt.Errorf("session bus: %w", err)
	}
	d, err := NewDesktop(ctx, conn, log, appID, open)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	return d, nil
}

// Close disconnects from the bus.
func (d *Desktop) Close() error { return d.conn.Close() }

// OnMail sets what a button of a message's notification does: action is
// ActionReply, ActionArchive or ActionTrash. Without it the notes have no
// Reply, Archive or Trash buttons.
func (d *Desktop) OnMail(f func(messageID int64, action string)) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.onMail = f
}

// mailLabels are the buttons' texts.
var mailLabels = map[string]string{ActionReply: "Reply", ActionArchive: "Archive", ActionTrash: "Trash"}

// Announce shows the notes of one account's new mail (Notes). A group note
// replaces the account's previous group note.
func (d *Desktop) Announce(ctx context.Context, accountID int64, mail []Mail) error {
	buttons := map[int64][]string{}
	for _, m := range mail {
		buttons[m.ID] = Buttons(m)
	}
	for _, n := range Notes(mail) {
		var replaces uint32
		if n.MessageID == 0 {
			d.mu.Lock()
			replaces = d.groups[accountID]
			d.mu.Unlock()
		}
		id, err := d.send(ctx, replaces, n, buttons[n.MessageID])
		if err != nil {
			return err
		}
		d.mu.Lock()
		if n.MessageID == 0 {
			d.groups[accountID] = id
		}
		d.opens[id] = n.MessageID
		d.mu.Unlock()
	}
	return nil
}

func (d *Desktop) send(ctx context.Context, replaces uint32, n Note, buttons []string) (uint32, error) {
	ctx, cancel := context.WithTimeout(ctx, callLimit)
	defer cancel()
	hints := d.notificationHints("email.arrived")
	actions := d.openActions()
	d.mu.Lock()
	offer := d.onMail != nil && n.MessageID != 0
	d.mu.Unlock()
	if offer {
		for _, key := range buttons {
			if label := mailLabels[key]; label != "" && (key != ActionReply || d.open != nil) {
				actions = append(actions, key, label)
			}
		}
	}
	var id uint32
	err := d.conn.Object(busName, busPath).CallWithContext(ctx, busIface+".Notify", 0,
		d.appName, replaces, d.appID, n.Summary, n.Body, actions, hints, int32(-1)).Store(&id)
	if err != nil {
		return 0, fmt.Errorf("notify: %w", err)
	}
	return id, nil
}

func (d *Desktop) notificationHints(category string) map[string]dbus.Variant {
	hints := map[string]dbus.Variant{"category": dbus.MakeVariant(category)}
	// GNOME can activate the desktop entry on a body click without an Open action.
	if d.open != nil {
		hints["desktop-entry"] = dbus.MakeVariant(d.appID)
	}
	return hints
}

func (d *Desktop) openActions() []string {
	if d.open == nil {
		return nil
	}
	return []string{"default", "Open"}
}

// watch runs open for clicked notifications and forgets closed ones.
func (d *Desktop) watch(ctx context.Context, signals <-chan *dbus.Signal) {
	for {
		select {
		case <-ctx.Done():
			return
		case s, ok := <-signals:
			if !ok {
				return
			}
			d.handle(s)
		}
	}
}

func (d *Desktop) handle(s *dbus.Signal) {
	if s.Path != busPath || len(s.Body) < 2 {
		return
	}
	id, ok := s.Body[0].(uint32)
	if !ok {
		return
	}
	action, _ := s.Body[1].(string)
	if d.reminderAction(id, action, s.Name == busIface+".NotificationClosed") {
		return
	}
	d.mu.Lock()
	msg, known := d.opens[id]
	if s.Name == busIface+".NotificationClosed" {
		delete(d.opens, id)
	}
	onMail := d.onMail
	d.mu.Unlock()
	if s.Name != busIface+".ActionInvoked" || !known {
		return
	}
	switch {
	case action == "default" && d.open != nil:
		d.log.Debug("notification clicked", "message", msg)
		d.open(msg)
	case mailLabels[action] != "" && msg != 0 && onMail != nil && (action != ActionReply || d.open != nil):
		// A group note has no buttons, so msg is a message's.
		d.log.Debug("notification button", "message", msg, "action", action)
		onMail(msg, action)
	}
}
