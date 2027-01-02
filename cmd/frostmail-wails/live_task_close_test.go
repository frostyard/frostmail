//go:build integration && linux

package main

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/store"
)

func serveLiveTask(t *testing.T) (liveContactFixture, int64) {
	t.Helper()
	fixture := serveLiveContact(t)
	ctx := t.Context()
	var listID int64
	if err := fixture.db.Tx(ctx, func(tx *store.Tx) error {
		if err := tx.SetService(ctx, fixture.accountID, api.ServiceKindTasks, true, "https://tasks.example/"); err != nil {
			return err
		}
		lists, err := tx.ReplaceCollections(ctx, fixture.accountID, api.CollectionKindTasklist, []store.RemoteCollection{
			{Href: "/tasks/", Name: "Home"},
		})
		if err != nil {
			return err
		}
		listID = lists[0].ID
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	task, err := fixture.client.Tasks().Create(ctx, &api.TasksCreateParams{ListID: &listID, Title: "Saved task"})
	if err != nil {
		t.Fatal(err)
	}
	return fixture, task.ID
}

func openLiveTask(t *testing.T, id int64) application.Window {
	t.Helper()
	waitFor(t, "the Tasks module button", func() bool {
		return ask(t, `return !!document.querySelector('button[aria-label="Tasks"]')`) == "true"
	})
	ask(t, `document.querySelector('button[aria-label="Tasks"]').click(); return true`)
	const all = `document.querySelector('[role="treeitem"][data-key="all"]')`
	waitFor(t, "All Tasks", func() bool { return ask(t, `return !!`+all) == "true" })
	ask(t, all+`.click(); return true`)
	row := fmt.Sprintf(`document.querySelector('[role="option"][data-id="%d"]')`, id)
	waitFor(t, "the saved task row", func() bool { return ask(t, `return !!`+row) == "true" })
	ask(t, row+`.click(); return true`)
	waitFor(t, "the task details", func() bool { return ask(t, `return !!document.querySelector('input[aria-label="Title"]')`) == "true" })
	w, open := live.host.window(mainWindow)
	if !open {
		t.Fatal("no main window")
	}
	return w
}

func editLiveTask(t *testing.T, name, value string) {
	t.Helper()
	got := ask(t, fmt.Sprintf(`const field = document.querySelector('input[aria-label="%s"], textarea[aria-label="%s"]');
		field.focus(); field.select(); return document.execCommand('insertText', false, %q)`, name, name, value))
	if got != "true" {
		t.Fatalf("could not type into %s: %s", name, got)
	}
}

func expectTaskCloseDialog(t *testing.T, count int) {
	t.Helper()
	waitFor(t, "the task discard question", func() bool {
		return ask(t, fmt.Sprintf(`return window.liveContactDialogs.length === %d`, count)) == "true"
	})
	got := ask(t, `const dialog = window.liveContactDialogs.at(-1);
		return [dialog.Title, ...dialog.Buttons.map(button => button.Label)]`)
	if got != `["Discard Task Changes?","Keep editing","Discard"]` {
		t.Fatalf("the task close question = %s", got)
	}
}

// The desktop keystrokes, window close and Quit flow are real. The dialog
// seam records the native question and supplies the clicked button's label.
func TestDesktopCloseAndQuitWithTypedTask(t *testing.T) {
	fixture, id := serveLiveTask(t)
	keepLiveMainAlive(t)
	w := openLiveTask(t, id)
	answerLiveContactDialog(t, "Keep editing")
	t.Cleanup(func() {
		if current, open := live.host.window(mainWindow); open {
			askIn(t, current, `window.restoreLiveContactDialog?.(); return true`)
		}
	})

	editLiveTask(t, "Title", "Typing in Title")
	kept := make(chan struct{}, 1)
	off := live.app.Event.On(eventMainCloseState, func(e *application.CustomEvent) {
		if e.Sender == mainWindow && e.Data == "keep" {
			select {
			case kept <- struct{}{}:
			default:
			}
		}
	})
	t.Cleanup(off)
	eventDesktopKey(t, w, "alt+F4")
	expectTaskCloseDialog(t, 1)
	select {
	case <-kept:
	case <-time.After(8 * time.Second):
		t.Fatal("Keep editing did not answer desktop Close")
	}
	if got := ask(t, `return document.querySelector('input[aria-label="Title"]').value`); got != `"Typing in Title"` {
		t.Errorf("Keep editing changed Title to %s", got)
	}
	answerLiveContactDialog(t, "Discard")
	eventDesktopKey(t, w, "alt+F4")
	waitFor(t, "Discard to close the main window", func() bool { _, open := live.host.window(mainWindow); return !open })
	task, err := fixture.client.Tasks().Get(t.Context(), &api.TasksGetParams{ID: id})
	if err != nil || task.Title != "Saved task" {
		t.Fatalf("Discard wrote the focused title: %+v, %v", task, err)
	}

	reopenLiveMain(t)
	w = openLiveTask(t, id)
	editLiveTask(t, "New Subtask", "Unadded subtask")
	ask(t, `document.querySelector('button[aria-label="Mail"]').click(); return true`)
	liveQuitBindings(t, w)
	answerLiveContactDialog(t, "Keep editing")
	requests := make(chan struct{}, 1)
	live.quitRequests.Store(&requests)
	t.Cleanup(func() {
		live.quitRequests.Store(nil)
		live.host.stopped.Store(false)
		if _, open := live.host.window(mainWindow); open {
			ask(t, `window.restoreLiveQuitBindings?.();
				document.querySelector('button[aria-label="Mail"]')?.click(); return true`)
		}
	})
	eventDesktopKey(t, w, "ctrl+q")
	expectTaskCloseDialog(t, 1)
	waitFor(t, "Keep editing to call off Quit", func() bool {
		live.host.mu.Lock()
		defer live.host.mu.Unlock()
		return live.host.quitting == nil
	})
	if live.host.stopped.Load() {
		t.Fatal("Keep editing approved Quit")
	}
	openLiveTask(t, id)
	if got := ask(t, `return document.querySelector('[aria-label="New Subtask"]').value`); got != `"Unadded subtask"` {
		t.Errorf("Keep editing lost the subtask: %s", got)
	}
	answerLiveContactDialog(t, "Discard")
	eventDesktopKey(t, w, "ctrl+q")
	expectTaskCloseDialog(t, 2)
	select {
	case <-requests:
	case <-time.After(8 * time.Second):
		t.Fatal("Discard did not approve the later desktop Quit")
	}
	// ShouldQuit kept the test app alive. Remove the approved window as Quit would.
	eventDesktopKey(t, w, "alt+F4")
	waitFor(t, "the approved main window to close", func() bool { _, open := live.host.window(mainWindow); return !open })
}

func TestTaskCreateFinishesAfterDesktopClose(t *testing.T) {
	fixture, id := serveLiveTask(t)
	w := openLiveTask(t, id)
	live.host.mu.Lock()
	mainConnection := live.host.nextID
	live.host.mu.Unlock()
	keepLiveMainAlive(t)
	waitFor(t, "the clean main page to watch for Close", live.host.mainCloseWatching.Load)
	answerLiveContactDialog(t, "Keep editing")
	t.Cleanup(func() {
		if current, open := live.host.window(mainWindow); open {
			askIn(t, current, `window.restoreLiveContactDialog?.(); return true`)
		}
	})

	// Hold the store writer until after the main window and its stream go away.
	locked, release, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	var once sync.Once
	unlock := func() { once.Do(func() { close(release) }) }
	t.Cleanup(unlock)
	go func() {
		done <- fixture.db.Tx(t.Context(), func(*store.Tx) error {
			close(locked)
			<-release
			return nil
		})
	}()
	select {
	case <-locked:
	case err := <-done:
		t.Fatalf("could not hold the writer: %v", err)
	case <-time.After(8 * time.Second):
		t.Fatal("the writer was not held")
	}
	editLiveTask(t, "New Task", "One background create")
	ask(t, `document.activeElement.dispatchEvent(new KeyboardEvent('keydown', {key:'Enter', bubbles:true})); return true`)
	if got := ask(t, `return document.querySelector('input[aria-label="New Task"]').getAttribute('aria-busy')`); got != `"true"` {
		t.Fatalf("the create did not remain in flight: %s", got)
	}
	finished := make(chan struct{}, 1)
	off := live.app.Event.On(eventMainCloseState, func(e *application.CustomEvent) {
		if e.Sender == mainWindow && e.Data == "finish" {
			select {
			case finished <- struct{}{}:
			default:
			}
		}
	})
	t.Cleanup(off)
	eventDesktopKey(t, w, "alt+F4")
	select {
	case <-finished:
	case <-time.After(8 * time.Second):
		t.Fatal("the page did not approve Close with only a handed-off create")
	}
	waitFor(t, "desktop Close without a create reply", func() bool { _, open := live.host.window(mainWindow); return !open })
	waitFor(t, "the closed window's bridge to disconnect", func() bool {
		return live.host.ended(mainConnection)
	})
	unlock()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the background create to write the task", func() bool {
		tasks, err := fixture.client.Tasks().List(t.Context(), &api.TasksListParams{})
		if err != nil {
			t.Fatal(err)
		}
		count := 0
		for _, task := range tasks {
			if task.Title == "One background create" {
				count++
			}
		}
		if count > 1 {
			t.Fatalf("Close wrote the new task %d times", count)
		}
		return count == 1
	})
}
