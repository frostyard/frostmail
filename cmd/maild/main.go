// Command maild is the frostmail engine: a per-user daemon that owns mail
// sync, the local store and the RPC socket the app and mailctl use
// (docs/design/overview.md).
package main

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"
	_ "time/tzdata" // calendars need every zone, whatever the sandbox ships (ADR-0018)

	"github.com/frostyard/std/problems"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/activity"
	"github.com/frostyard/frostmail/internal/blob"
	"github.com/frostyard/frostmail/internal/calendar"
	"github.com/frostyard/frostmail/internal/config"
	"github.com/frostyard/frostmail/internal/datalock"
	"github.com/frostyard/frostmail/internal/engine"
	"github.com/frostyard/frostmail/internal/events"
	"github.com/frostyard/frostmail/internal/httprec"
	"github.com/frostyard/frostmail/internal/jsonrpc"
	"github.com/frostyard/frostmail/internal/mailsync"
	"github.com/frostyard/frostmail/internal/notify"
	"github.com/frostyard/frostmail/internal/oauth"
	"github.com/frostyard/frostmail/internal/pimsync"
	"github.com/frostyard/frostmail/internal/problemrec"
	"github.com/frostyard/frostmail/internal/reminders"
	"github.com/frostyard/frostmail/internal/render"
	"github.com/frostyard/frostmail/internal/rpcserver"
	"github.com/frostyard/frostmail/internal/secrets"
	"github.com/frostyard/frostmail/internal/serversearch"
	"github.com/frostyard/frostmail/internal/store"
	"github.com/frostyard/frostmail/internal/unsubscribe"
	"github.com/frostyard/frostmail/internal/view"
)

// Set via ldflags at build time.
var (
	version = "dev"
	commit  = "none"
)

// The problem codes maild records itself (ADR-0049); mailsync and render
// record their own.
const (
	codeMigrateFailed = "store.migrate_failed"
	codeUnsealFailed  = "secrets.unseal_failed"
)

func main() {
	// Problem records (ADR-0049): a panic of the main goroutine here, a
	// crash of any goroutine at the next start (CrashOutput in runWith).
	rec := problemrec.New(version, problems.ComponentDaemon)
	defer rec.RecoverPanic()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := runWith(ctx, os.Args[1:], runOptions{problems: rec}); err != nil {
		fmt.Fprintln(os.Stderr, "maild:", err)
		os.Exit(1)
	}
}

// runOptions are what main and tests give runWith.
type runOptions struct {
	// serving, when set, is called once the socket is open and just before
	// maild accepts on it, for tests.
	serving func()
	// problems records maild's problems in the local journal; nil records
	// nothing.
	problems *problems.Recorder
	// bgStart and bgEnd, when set, are called with a background goroutine's
	// name when it starts and when it returns, for tests.
	bgStart func(name string)
	bgEnd   func(name string)
	// closing, when set, is called just before maild closes the database,
	// for tests.
	closing func()
	// listener, when set, is called with the RPC socket's listener once it
	// is open, for tests.
	listener func(net.Listener)
	// services, when set, may replace the engine's domains with fakes just
	// before the router is built, for tests.
	services func(*api.Services)
}

// runWith runs maild with args: main gives opts its problem recorder, and
// tests their hooks.
func runWith(ctx context.Context, args []string, opts runOptions) error {
	fs := flag.NewFlagSet("maild", flag.ContinueOnError)
	showVersion := fs.Bool("version", false, "print the version and exit")
	debug := fs.Bool("debug", false, "log at debug level")
	checkConfig := fs.Bool("check-desktop-config", false, "check that the desktop has no legacy server selection and exit")
	showBuild := fs.Bool("build", false, "print the Flatpak build of this instance (app-commit in /.flatpak-info) and exit")
	logPath := fs.String("log", "", "Linux: after maild takes the data directory's lock, move FILE to FILE.1 when it is larger "+
		"than 1 MiB, and append maild's output (stdout and stderr) to FILE")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *showVersion {
		fmt.Printf("maild %s (%s)\n", version, commit)
		return nil
	}
	if *checkConfig {
		return config.CheckLocalDesktop(os.Getenv)
	}
	if *showBuild {
		return printBuild(os.Stdout)
	}
	paths, err := config.Resolve(os.Getenv)
	if err != nil {
		return err
	}
	for _, dir := range []string{paths.DataDir, paths.Blobs, paths.CacheDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	// One maild per data directory, whatever its socket: the database, the
	// blobs and the sync state have one owner.
	release, err := datalock.Acquire(paths.DataDir)
	if err != nil {
		return err
	}
	defer release()
	marker := config.StoreTooNewMarker(paths.Socket)
	markerDirErr := jsonrpc.PrepareSocketDir(paths.Socket)
	if markerDirErr == nil {
		if err := os.Remove(marker); err != nil && !errors.Is(err, os.ErrNotExist) {
			slog.Warn("clear the store startup marker", "err", err)
		}
	}
	// -log keeps maild's output in a file. It runs here, after the lock: only
	// the maild that holds the data directory rotates that log.
	if *logPath != "" {
		if err := logTo(*logPath); err != nil {
			return fmt.Errorf("-log %s: %w", *logPath, err)
		}
	}
	level := slog.LevelInfo
	if *debug {
		level = slog.LevelDebug
	}
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))
	crashOutput(opts.problems, logger)
	// Check under the lock, before opening the Flatpak’s database.
	if config.InFlatpak(os.Getenv) {
		if err := config.CheckLocalDesktop(os.Getenv); err != nil {
			return err
		}
	}
	// rpc.shutdown, like SIGTERM, ends ctx: everything below stops in order.
	ctx, shutdown := context.WithCancel(ctx)
	defer shutdown()
	db, err := store.Open(ctx, paths.DB)
	if err != nil {
		if errors.Is(err, store.ErrMigrate) && ctx.Err() == nil {
			opts.problems.Error(codeMigrateFailed, err)
			var newer *store.SchemaTooNewError
			if errors.As(err, &newer) {
				// There is no RPC socket yet. Signal just the reason, not
				// the log or database contents. O_EXCL refuses symlinks.
				if err := markStoreTooNew(marker, markerDirErr); err != nil {
					logger.Warn("mark the newer mail store", "err", err)
				}
			}
		}
		return err
	}
	defer func() {
		if opts.closing != nil {
			opts.closing()
		}
		_ = db.Close()
	}()
	broker := events.NewBroker(db)
	views := view.NewManager(db, logger)
	db.OnCommit = func(evs []api.EventEnvelope) {
		broker.Publish(evs)
		views.OnCommit(evs)
	}
	// The Secret Service when the desktop has one; FROSTMAIL_SECRETS=file
	// keeps a development or test maild out of the user's keyring, and
	// FROSTMAIL_SECRETS=sealed (a server) seals the file with a systemd
	// credential's key. An Open error stops maild: it never falls back to
	// a plain file (ADR-0044). In the Flatpak the Secret Service items have
	// the namespace of this database's store id, and with no Secret Service
	// maild keeps no plain file (ADR-0046).
	storeID, err := db.StoreID(ctx)
	if err != nil {
		return err
	}
	sec, err := secrets.Open(ctx, filepath.Join(paths.DataDir, "secrets.json"), logger,
		secrets.OptionsFor(config.InFlatpak(os.Getenv), storeID))
	if err != nil {
		if errors.Is(err, secrets.ErrUnseal) {
			opts.problems.Error(codeUnsealFailed, err)
		}
		return err
	}
	blobs := blob.New(paths.Blobs)
	parts := &render.PartsCache{Root: filepath.Join(paths.CacheDir, "parts")}
	renderer := &render.Renderer{Parts: parts, Fetcher: render.NewFetcher(parts, nil), Problems: opts.problems}
	hub := activity.New(nil) // what maild does in the background (ADR-0055)
	tokens := &oauth.Manager{DB: db, Secrets: sec, Log: logger,
		Refreshed: func(id int64, err error) { hub.Record(activity.Refreshed(id, err)) }}
	syncCfg := mailsync.Config{
		Activity:           hub,
		InsecureSkipVerify: os.Getenv("FROSTMAIL_INSECURE_TLS") == "1",
		Parts:              parts,
		Tokens:             tokens,
		Problems:           opts.problems,
	}
	if dir := os.Getenv("MAILD_IMAP_TRACE"); dir != "" {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("trace directory: %w", err)
		}
		logger.Warn("tracing IMAP sessions; the traces hold mail", "dir", dir)
		syncCfg.Trace = traceFiles(dir, logger)
	}
	var davTrace io.Writer
	if dir := os.Getenv("MAILD_DAV_TRACE"); dir != "" {
		f, err := davTraceFile(dir)
		if err != nil {
			return err
		}
		defer func() { _ = f.Close() }()
		logger.Warn("tracing DAV and Tasks sessions; the trace holds contacts, calendars and tasks", "file", f.Name())
		davTrace = f
	}
	app := notificationLauncher()
	open := openInApp(logger, app)
	desktop, err := notify.OpenDesktop(ctx, logger, os.Getenv("FROSTMAIL_NOTIFICATION_APP_ID"), open)
	if err != nil {
		// With no session bus: each connected client shows
		// new mail itself (message.announced).
		logger.Info("no desktop notifications; announcing new mail to connected clients", "err", err)
		desktop = nil
		syncCfg.Announce = notify.Broadcast(broker.Publish)
	} else {
		defer func() { _ = desktop.Close() }()
		syncCfg.Announce = desktop.Announce
	}
	syncer := mailsync.New(db, sec, blobs, logger, syncCfg, broker.Publish)
	if desktop != nil {
		desktop.OnMail(mailActions(ctx, syncer.ActOnAnnounced, replyInApp(logger, app), logger))
	}
	pimCfg := pimConfig(syncCfg.InsecureSkipVerify, tokens, davTrace, logger)
	pimCfg.Activity = hub
	pim := pimsync.New(db, sec, logger, pimCfg)
	tokens.SignedIn = func(id int64) {
		if err := syncer.Restart(ctx, id); err != nil {
			logger.Warn("restart a signed-in account", "account", id, "err", err)
		}
		if err := pim.Reload(ctx); err != nil {
			logger.Warn("restart a signed-in account's services", "account", id, "err", err)
		}
		pim.Poll(id, true)
	}
	var undo time.Duration // the undoDelay setting, unless FROSTMAIL_UNDO_DELAY overrides it
	if v := os.Getenv("FROSTMAIL_UNDO_DELAY"); v != "" {
		if undo, err = time.ParseDuration(v); err != nil {
			return fmt.Errorf("FROSTMAIL_UNDO_DELAY: %w", err)
		}
	}

	ln, err := rpcserver.Listen(paths.Socket, logger)
	if err != nil {
		return err
	}
	if opts.listener != nil {
		opts.listener(ln)
	}
	var sched *reminders.Scheduler // the app coming or going checks reminders
	srv := rpcserver.New(rpcserver.Options{Name: "maild " + version, Broker: broker, Activity: hub, Logger: logger,
		ServerSearch: serversearch.New(db, sec, tokens, syncCfg.InsecureSkipVerify),
		OnAttended:   func(bool) { sched.Kick() }, Build: serverBuild(logger), Shutdown: shutdown})
	eng := engine.New(engine.Deps{
		DB: db, Secrets: sec, Log: logger, Sync: syncer, Blobs: blobs, Views: views, Render: renderer, UndoDelay: undo, Activity: hub,
		OAuth: tokens, PIM: pim, Unsubscriber: unsubscribe.New(),
	})
	sched = newReminders(ctx, db, eng.Calendar(), srv, desktop, open, syncer.FireReminders, syncer.EraseOld, logger)
	services := api.Services{
		RPC: srv, Events: srv, Account: eng.Accounts(), Mailbox: eng.Mailboxes(),
		Message: eng.Messages(), Sync: eng.Sync(), Thread: eng.Threads(), View: eng.Views(),
		Draft: eng.Drafts(), Outbox: eng.Outbox(), Address: eng.Addresses(), Identity: eng.Identities(),
		Oauth: eng.Oauth(), People: eng.People(), Calendar: eng.Calendar(), Tasks: eng.Tasks(),
		Settings: eng.Settings(), Vip: eng.Vips(), Block: eng.Blocks(), Smart: eng.Smart(), Rule: eng.Rules(), Snippet: eng.Snippets(), Kept: eng.Kept(),
		Activity: srv.Activity(), Serversearch: srv.ServerSearch(),
	}
	if opts.services != nil {
		opts.services(&services)
	}
	router, err := api.NewRouter(services)
	if err != nil {
		return err
	}
	// Background work: a view recompute and a reminder pass
	// read the store, and the shutdown defer below joins them.
	var bg sync.WaitGroup
	background := func(name string, run func()) {
		bg.Go(func() {
			if opts.bgStart != nil {
				opts.bgStart(name)
			}
			defer func() {
				if opts.bgEnd != nil {
					opts.bgEnd(name)
				}
			}()
			run()
		})
	}
	// Stop the workers, then wait for every one of them, before the store
	// closes. An error return can come while ctx is live, so cancel it here,
	// before any Wait.
	defer func() {
		shutdown()
		syncer.Wait()
		pim.Wait()
		bg.Wait()
	}()
	background("views", func() { views.Run(ctx) })
	background("reminders", func() { sched.Run(ctx) })
	// FROSTMAIL_SYNC=off serves the store without connecting to any server,
	// for the README's screenshots, whose accounts have none
	// (docs/design/testing.md). Mail already stored still reads.
	if os.Getenv("FROSTMAIL_SYNC") == "off" {
		logger.Warn("sync is off (FROSTMAIL_SYNC=off)")
	} else {
		if err := syncer.Start(ctx); err != nil {
			return err
		}
		if err := pim.Start(ctx); err != nil {
			return err
		}
	}
	logger.Info("maild started", "version", version, "socket", paths.Socket, "db", paths.DB)
	if opts.serving != nil {
		opts.serving()
	}
	err = srv.Serve(ctx, ln, router)
	logger.Info("maild stopped")
	return err
}

// markStoreTooNew only writes into a socket directory that passed its check.
func markStoreTooNew(marker string, dirErr error) error {
	if dirErr != nil {
		return dirErr
	}
	f, err := os.OpenFile(marker, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	return f.Close()
}

// crashOutput has the Go runtime keep a crash report of this maild, which
// the next start turns into a problem record, and records the reports that
// earlier maild processes left (problems.Recorder.CrashOutput). It runs once
// the data directory's lock is held, so one maild at a time reads them. A
// build that is no release keeps no report.
func crashOutput(rec *problems.Recorder, logger *slog.Logger) {
	if err := rec.Err(); err != nil {
		logger.Debug("problem records are off", "reason", err)
		return
	}
	if err := rec.CrashOutput(); err != nil {
		logger.Warn("keep crash reports for problem records", "err", err)
	}
}

// newReminders fires calendar reminders (docs/design/pim.md, Reminders):
// to the app while it is connected, else as desktop notifications, whose
// Snooze (10 minutes) and Dismiss act here and whose click opens the app if configured.
// Each check also fires the messages' Remind Me reminders, and once an hour
// erases the Trash and Junk mail the accounts' settings let it erase
// (ADR-0051).
func newReminders(ctx context.Context, db *store.DB, cal api.CalendarService, srv *rpcserver.Server,
	desktop *notify.Desktop, open func(int64), messages, erase func(context.Context, time.Time) error, log *slog.Logger,
) *reminders.Scheduler {
	cfg := reminders.Config{
		DB:       db,
		Messages: messages,
		Erase:    erase,
		List: func(ctx context.Context) ([]api.Reminder, error) {
			return cal.Reminders(ctx, &api.CalendarRemindersParams{})
		},
		Attended: srv.Attended,
		Log:      log,
	}
	if desktop != nil {
		cfg.Notifier = desktop
	}
	sched := reminders.New(cfg)
	if desktop != nil {
		desktop.OnReminder(func(id, action string) {
			var err error
			switch action {
			case notify.ActionSnooze:
				until := time.Now().Add(10 * time.Minute).Truncate(time.Minute)
				err = cal.Snooze(ctx, &api.CalendarSnoozeParams{IDs: []string{id}, Until: until})
			case notify.ActionDismiss:
				err = cal.Dismiss(ctx, &api.CalendarDismissParams{IDs: []string{id}})
			case "default":
				if open != nil {
					open(0) // the app raises its reminder window
				}
			}
			if err != nil {
				log.Warn("reminder action", "action", action, "err", err)
			}
			sched.Kick()
		})
	}
	return sched
}

// pimConfig configures contacts, calendar and tasks sync: test servers'
// certificates and plain HTTP only with FROSTMAIL_INSECURE_TLS=1, and every
// exchange recorded to trace when it is set (MAILD_DAV_TRACE).
func pimConfig(insecure bool, tokens pimsync.TokenSource, trace io.Writer, logger *slog.Logger) pimsync.Config {
	cfg := pimsync.Config{Tokens: tokens, UserAgent: "Frostmail/" + version, AllowHTTP: insecure, Local: calendar.LocalZone()}
	var transport http.RoundTripper
	if insecure {
		transport = &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec // test servers only
		}
	}
	if trace != nil {
		transport = &httprec.Transport{Base: transport, W: trace, OnError: func(err error) {
			logger.Warn("dav trace", "err", err)
		}}
	}
	if transport != nil {
		cfg.HTTP = &http.Client{Timeout: time.Minute, Transport: transport}
	}
	return cfg
}

// davTraceFile creates this run's DAV and Tasks trace in dir
// (MAILD_DAV_TRACE, docs/design/testing.md), readable only by the user.
func davTraceFile(dir string) (*os.File, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("trace directory: %w", err)
	}
	name := fmt.Sprintf("dav-%s.trace", time.Now().UTC().Format("20060102T150405.000000"))
	f, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, fmt.Errorf("trace file: %w", err)
	}
	return f, nil
}

// notificationLauncher returns no launcher if this daemon has no matching app.
func notificationLauncher() string {
	switch app := os.Getenv("FROSTMAIL_APP"); app {
	case "off":
		return ""
	case "":
		return "frostmail"
	default:
		return app
	}
}

// openInApp runs the app on a clicked notification's message (or just the
// app, for a group): frostmail --open-message <id>, or $FROSTMAIL_APP.
func openInApp(logger *slog.Logger, app string) func(messageID int64) {
	if app == "" {
		return nil
	}
	return func(messageID int64) {
		var args []string
		if messageID != 0 {
			args = []string{"--open-message", strconv.FormatInt(messageID, 10)}
		}
		runApp(logger, app, args)
	}
}

// replyInApp returns what a notification's Reply does: it runs the app
// with --reply-message, which starts a reply to the message in a compose
// window (docs/design/desktop.md, Notifications).
func replyInApp(logger *slog.Logger, app string) func(messageID int64) {
	if app == "" {
		return nil
	}
	return func(messageID int64) {
		runApp(logger, app, []string{"--reply-message", strconv.FormatInt(messageID, 10)})
	}
}

func runApp(logger *slog.Logger, app string, args []string) {
	cmd := exec.Command(app, args...)
	if err := cmd.Start(); err != nil {
		logger.Warn("open the app", "app", app, "err", err)
		return
	}
	go func() { _ = cmd.Wait() }()
}

// mailActions returns what the buttons of a new-mail notification do
// (parity P-805): Reply runs the app, and Archive and Trash move the
// message through act, mailsync's ActOnAnnounced.
func mailActions(ctx context.Context, act func(context.Context, int64, string) error, reply func(int64),
	logger *slog.Logger) func(messageID int64, action string) {
	return func(messageID int64, action string) {
		if action == notify.ActionReply {
			if reply != nil {
				reply(messageID)
			}
			return
		}
		if err := act(ctx, messageID, action); err != nil {
			logger.Warn("notification action", "action", action, "message", messageID, "err", err)
		}
	}
}

// traceFiles gives each IMAP connection its own trace file in dir
// (MAILD_IMAP_TRACE, docs/design/testing.md), readable only by the user.
func traceFiles(dir string, logger *slog.Logger) func(accountID int64) io.Writer {
	return func(accountID int64) io.Writer {
		name := fmt.Sprintf("account-%d-%s.trace", accountID, time.Now().UTC().Format("20060102T150405.000000"))
		f, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			logger.Warn("trace", "account", accountID, "err", err)
			return nil
		}
		return f
	}
}
