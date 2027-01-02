//go:build integration && linux

package main

import (
	"encoding/json"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/store"
)

func addLiveCalendar(t *testing.T, db *store.DB, accountID int64) int64 {
	t.Helper()
	ctx := t.Context()
	var calendarID int64
	if err := db.Tx(ctx, func(tx *store.Tx) error {
		if err := tx.SetService(ctx, accountID, api.ServiceKindCalendar, true, "https://dav.test/"); err != nil {
			return err
		}
		calendars, err := tx.ReplaceCollections(ctx, accountID, api.CollectionKindCalendar, []store.RemoteCollection{
			{Href: "/calendar/", Name: "Calendar", Components: []string{"VEVENT"}},
		})
		if err != nil {
			return err
		}
		calendarID = calendars[0].ID
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return calendarID
}

func openLiveEvent(t *testing.T, name string, target map[string]any) application.Window {
	t.Helper()
	watching := make(chan struct{}, 1)
	off := live.app.Event.On(eventEventCloseState, func(e *application.CustomEvent) {
		if e.Sender == name && e.Data == "watch" {
			select {
			case watching <- struct{}{}:
			default:
			}
		}
	})
	defer off()
	body, err := json.Marshal(target)
	if err != nil {
		t.Fatal(err)
	}
	if err := live.host.openEvent(name, body, "New Event"); err != nil {
		t.Fatal(err)
	}
	w, ok := live.host.window(name)
	if !ok {
		t.Fatal("no event window")
	}
	t.Cleanup(func() {
		if _, open := live.host.window(name); open {
			live.app.Event.EmitEvent(&application.CustomEvent{Name: eventEventCloseState, Sender: name, Data: "finish"})
		}
		waitFor(t, "the event window to close", func() bool {
			_, open := live.app.Window.GetByName(name)
			return !open
		})
	})
	select {
	case <-watching:
	case <-time.After(8 * time.Second):
		t.Fatal("the event page did not begin watching for native Close")
	}
	waitFor(t, "the event window to show", w.IsVisible)
	return w
}

func openLiveNewEvent(t *testing.T, id int64) application.Window {
	t.Helper()
	start := time.Now().UTC().Truncate(time.Hour).Add(time.Hour)
	return openLiveEvent(t, "event-new-1", map[string]any{
		"kind": "new", "calendarId": id, "start": start, "end": start.Add(time.Hour),
	})
}

func editLiveEventTitle(t *testing.T, w application.Window, title string) {
	t.Helper()
	if got := askIn(t, w, fmt.Sprintf(`const title = document.querySelector('[aria-label="Title"]');
		title.focus(); title.select(); return document.execCommand('insertText', false, %q)`, title)); got != "true" {
		t.Fatalf("could not edit the title: %s", got)
	}
}

func eventQuestion(t *testing.T, w application.Window, title string) {
	t.Helper()
	waitFor(t, "the event's close question", func() bool {
		if _, open := live.host.window(w.Name()); !open {
			t.Fatal("the event window closed without asking")
		}
		return askIn(t, w, fmt.Sprintf(`return document.querySelector('[role="dialog"] h2')?.textContent.trim() === %q`,
			`Save changes to "`+title+`"?`)) == "true"
	})
}

func answerLiveEvent(t *testing.T, w application.Window, answer string) {
	t.Helper()
	if got := askIn(t, w, fmt.Sprintf(`const button = [...document.querySelectorAll('[role="dialog"] button')]
		.find(b => b.textContent === %q);
		if (!button || button.disabled) return false;
		button.click(); return true`, answer)); got != "true" {
		t.Fatalf("could not choose %s: %s", answer, got)
	}
}

func eventDesktopKey(t *testing.T, w application.Window, key string) {
	t.Helper()
	raise(w)
	waitFor(t, "the event editor to have keyboard focus", func() bool {
		return askIn(t, w, `return document.hasFocus()`) == "true"
	})
	xdotool(t, "key", key)
}

func TestNativeCloseOfEventEditor(t *testing.T) {
	fixture := serveLiveContact(t)
	w := openLiveNewEvent(t, addLiveCalendar(t, fixture.db, fixture.accountID))
	editLiveEventTitle(t, w, "Draft appointment")
	eventDesktopKey(t, w, "alt+F4")
	eventQuestion(t, w, "Draft appointment")
	answerLiveEvent(t, w, "Cancel")
	if got := askIn(t, w, `return document.querySelector('[aria-label="Title"]').value`); got != `"Draft appointment"` {
		t.Errorf("Cancel lost the title: %s", got)
	}
	eventDesktopKey(t, w, "alt+F4")
	eventQuestion(t, w, "Draft appointment")
	closed := liveNativeClosing(t, w)
	answerLiveEvent(t, w, "Don't Save")
	select {
	case <-closed:
	case <-time.After(8 * time.Second):
		t.Fatal("Don't Save did not close the event window")
	}
}

func TestEventCloseSaveWithIncompleteStart(t *testing.T) {
	fixture := serveLiveContact(t)
	calendarID := addLiveCalendar(t, fixture.db, fixture.accountID)
	main, _ := live.host.window(mainWindow)
	liveQuitBindings(t, main)
	t.Cleanup(func() { ask(t, `window.restoreLiveQuitBindings?.(); return true`) })

	for _, trigger := range []struct{ name, key, field, message string }{
		{"Close", "alt+F4", "Start date", "Enter a start date"},
		{"Quit", "ctrl+q", "Start date", "Enter a start date"},
		{"Escape", "Escape", "Start time", "Enter a start time"},
	} {
		t.Run(trigger.name, func(t *testing.T) {
			quitSettled := func() bool {
				live.host.mu.Lock()
				defer live.host.mu.Unlock()
				return live.host.quitting == nil
			}
			if trigger.name == "Quit" {
				requests := make(chan struct{}, 1)
				live.quitRequests.Store(&requests)
				t.Cleanup(func() {
					live.quitRequests.Store(nil)
					live.host.stopped.Store(false)
				})
				t.Cleanup(func() { waitFor(t, "Quit to settle after cleanup", quitSettled) })
			}
			start := time.Date(2026, 10, 15, 17, 0, 0, 0, time.Local)
			w := openLiveEvent(t, "event-new-incomplete-start", map[string]any{
				"kind": "new", "calendarId": calendarID, "allDay": false, "start": start, "end": start.Add(time.Hour),
			})
			wid := liveMenuWindow(t, w)
			liveQuitBindings(t, w)
			const title = "Draft"
			const titleInput = `input[aria-label="Title"]`
			titleField := fmt.Sprintf(`document.querySelector(%q)`, titleInput)
			liveMenuClick(t, w, wid, titleInput, "1")
			waitFor(t, "the Title field to have focus", func() bool {
				return askIn(t, w, `return document.activeElement === `+titleField) == "true"
			})
			xdotool(t, "type", title)
			waitFor(t, "the typed title", func() bool {
				return askIn(t, w, `return `+titleField+`.value`) == fmt.Sprintf("%q", title)
			})
			field := fmt.Sprintf(`document.querySelector('input[aria-label=%q]')`, trigger.field)
			askIn(t, w, field+`.focus(); return true`)
			xdotool(t, "key", "BackSpace")
			waitFor(t, "a cleared start segment", func() bool {
				return askIn(t, w, `return `+field+`.value`) == `""`
			})
			if trigger.name == "Quit" {
				// Type a day digit while the month is still blank.
				xdotool(t, "key", "Right", "2")
			}
			const questionSave = `[role="dialog"] button:first-of-type`
			const questionGone = `!document.querySelector('[role="dialog"]')`
			if got := askIn(t, w, `return !document.querySelector('button[type="submit"]').disabled &&
				!`+field+`.getAttribute('aria-describedby')`); got != "true" {
				t.Fatalf("the editor should enable Save without showing a start error yet: %s", got)
			}
			focus := field
			if trigger.name == "Escape" {
				askIn(t, w, titleField+`.focus(); return true`)
				focus = titleField
			}
			eventDesktopKey(t, w, trigger.key)
			eventQuestion(t, w, title)
			if got := askIn(t, w, fmt.Sprintf(`const save = document.querySelector(%q); return save.textContent === 'Save' && !save.disabled`, questionSave)); got != "true" {
				t.Fatalf("the close question did not enable Save for incomplete %s", trigger.field)
			}
			liveMenuClick(t, w, wid, questionSave, "1")
			waitFor(t, "Save to close the question and show the error at the start field", func() bool {
				return askIn(t, w, fmt.Sprintf(`const field = %s;
					return %s && document.getElementById(field.getAttribute('aria-describedby'))?.textContent === %q`,
					field, questionGone, trigger.message)) == "true"
			})
			if trigger.name == "Quit" {
				waitFor(t, "Save with incomplete start to call off Quit", quitSettled)
				if live.host.stopped.Load() {
					t.Fatal("Save with incomplete start let Quit end the app")
				}
			}
			if got := askIn(t, w, fmt.Sprintf(`return %s.value === '' && document.activeElement === %s && %s.value === %q`,
				field, focus, titleField, title)); got != "true" {
				t.Fatalf("Save did not return focus to the previous field or changed the draft: %s", got)
			}
			wantTitle := title
			if trigger.name == "Escape" {
				eventDesktopKey(t, w, "Escape")
				eventQuestion(t, w, title)
				liveMenuClick(t, w, wid, `[role="dialog"] button:last-of-type`, "1")
				waitFor(t, "Cancel to return to Title", func() bool {
					return askIn(t, w, `return `+questionGone+` && document.activeElement === `+titleField) == "true"
				})
				xdotool(t, "key", "End")
				xdotool(t, "type", " more")
				wantTitle += " more"
				waitFor(t, "typing to continue in Title after Cancel", func() bool {
					return askIn(t, w, `return `+titleField+`.value`) == fmt.Sprintf("%q", wantTitle)
				})
			}
			if trigger.name == "Quit" {
				xdotool(t, "key", "9")
				waitFor(t, "the original day digit after filling in the month", func() bool {
					return askIn(t, w, `return `+field+`.value`) == `"2026-09-02"`
				})
			}
			// Take the snapshot at the first commit, not after a passive
			// focus effect has had a chance to hide a gap in keyboard ownership.
			askIn(t, w, `window.liveQuestionFocus = new Promise(resolve => {
				const observer = new MutationObserver(() => {
					const question = document.querySelector('[role="dialog"]');
					if (!question) return;
					observer.disconnect();
					const focused = document.activeElement;
					resolve(question.contains(focused) || focused?.getAttribute('aria-label') || focused?.tagName);
				});
				observer.observe(document.body, {childList: true, subtree: true});
			});`)
			eventDesktopKey(t, w, "alt+F4")
			eventQuestion(t, w, wantTitle)
			if got := askIn(t, w, `return window.liveQuestionFocus`); got != "true" {
				t.Fatalf("the question opened without taking keyboard focus from %s", got)
			}
			xdotool(t, "key", "Escape")
			waitFor(t, "Escape to return to the previous field", func() bool {
				return askIn(t, w, `return `+questionGone+` && document.activeElement === `+focus) == "true"
			})
			eventDesktopKey(t, w, "alt+F4")
			eventQuestion(t, w, wantTitle)
			const discard = `[role="dialog"] button:nth-of-type(2)`
			if got := askIn(t, w, fmt.Sprintf(`return document.querySelector(%q).textContent`, discard)); got != `"Don't Save"` {
				t.Fatalf("expected Don't Save, got %s", got)
			}
			liveMenuClick(t, w, wid, discard, "1")
			waitFor(t, "Don't Save to close the editor", func() bool {
				_, open := live.host.window(w.Name())
				return !open
			})
			events, err := fixture.client.Calendar().Range(t.Context(), &api.CalendarRangeParams{
				From: "2026-09-01", To: "2026-10-17", CalendarIDs: []int64{calendarID},
			})
			if err != nil || len(events) != 0 {
				t.Fatalf("expected no saved event, got %d: %v", len(events), err)
			}
		})
	}
}

func TestDesktopEventCloseWithSheet(t *testing.T) {
	fixture := serveLiveContact(t)
	ctx := t.Context()
	account, err := fixture.client.Account().Create(ctx, &api.AccountCreateParams{
		Kind: api.AccountKindICloud, Auth: api.AuthKindPassword, Email: "organizer@mailtest.test",
	})
	if err != nil {
		t.Fatal(err)
	}
	calendarID := addLiveCalendar(t, fixture.db, account.ID)
	main, _ := live.host.window(mainWindow)
	liveQuitBindings(t, main)
	t.Cleanup(func() { ask(t, `window.restoreLiveQuitBindings?.(); return true`) })
	requests := make(chan struct{}, 1)
	live.quitRequests.Store(&requests)
	t.Cleanup(func() {
		live.quitRequests.Store(nil)
		live.host.stopped.Store(false)
	})
	quitSettled := func() bool {
		live.host.mu.Lock()
		defer live.host.mu.Unlock()
		return live.host.quitting == nil
	}

	for _, sheet := range []struct{ name, heading, readyButton string }{
		{"Scope", "Change Repeating Event", "This Event"},
		{"Clock", "The clocks go back", "Back"},
		{"Notify", "Send Invitations?", "Send"},
	} {
		for _, command := range []struct{ name, key string }{{"Close", "alt+F4"}, {"Quit", "ctrl+q"}} {
			t.Run(sheet.name+"/"+command.name, func(t *testing.T) {
				const location = `input[aria-label="Location"]`
				title := "New Event"
				var w application.Window
				start := time.Date(2027, 10, 31, 1, 30, 0, 0, time.UTC)
				end := start.Add(time.Hour)
				if sheet.name == "Notify" {
					w = openLiveEvent(t, "event-new-notify", map[string]any{
						"kind": "new", "calendarId": calendarID, "allDay": false, "start": start, "end": end,
					})
				} else {
					zone, allDay := "Europe/Paris", false
					title = "Meeting"
					fields := api.EventFields{Summary: &title, Start: &start, End: &end, TimeZone: &zone, AllDay: &allDay}
					target := map[string]any{"kind": "edit"}
					if sheet.name == "Scope" {
						rrule := "FREQ=DAILY;COUNT=2"
						zone, fields.Rrule = "UTC", &rrule
						target["recurrenceId"] = start.Format("2006-01-02T15:04:05.000Z")
					}
					created, err := fixture.client.Calendar().Create(ctx, &api.CalendarCreateParams{CalendarID: &calendarID, Fields: fields})
					if err != nil || created.Event == nil {
						t.Fatalf("create the existing event: %v", err)
					}
					target["id"] = created.Event.ID
					w = openLiveEvent(t, fmt.Sprintf("event-%d", created.Event.ID), target)
				}
				t.Cleanup(func() {
					// A failure before Escape must not let the window cleanup approve Quit.
					live.host.mu.Lock()
					q := live.host.quitting
					live.host.mu.Unlock()
					if q != nil {
						q.answer(w.Name(), false)
						waitFor(t, "Quit to settle after cleanup", quitSettled)
					}
				})
				wid := liveMenuWindow(t, w)
				liveQuitBindings(t, w)
				clickField := func(selector string) {
					askIn(t, w, fmt.Sprintf(`document.querySelector(%q).scrollIntoView({block:'center'})`, selector))
					liveMenuClick(t, w, wid, selector, "1")
					waitFor(t, selector+" to take focus", func() bool {
						return askIn(t, w, fmt.Sprintf(`return document.activeElement.matches(%q)`, selector)) == "true"
					})
				}
				if sheet.name == "Clock" {
					const endTime = `input[aria-label="End time"]`
					clickField(endTime)
					xdotool(t, "key", "Up")
					waitFor(t, "an edited End time", func() bool {
						return askIn(t, w, `return document.querySelector('`+endTime+`').value`) == `"04:30"`
					})
				} else if sheet.name == "Notify" {
					clickField(`input[aria-label="Add Invitee"]`)
					xdotool(t, "type", "guest@example.test")
					xdotool(t, "key", "Return")
					waitFor(t, "the committed invitee", func() bool {
						return askIn(t, w, `return !!document.querySelector('[aria-label="Remove guest@example.test"]')`) == "true"
					})
				}
				clickField(location)
				xdotool(t, "type", "Desk")
				const editorField = `document.querySelector('` + location + `')`
				waitFor(t, "the typed Location", func() bool {
					return askIn(t, w, `return `+editorField+`.value`) == `"Desk"`
				})
				xdotool(t, "key", "Return")
				waitFor(t, sheet.heading+" to own focus", func() bool {
					if _, open := live.host.window(w.Name()); !open {
						t.Fatal("the event closed without its sheet")
					}
					if alert := askIn(t, w, `return document.querySelector('[role="alert"]')?.textContent`); alert != "null" {
						t.Fatalf("instead of showing the sheet, Save reported %s", alert)
					}
					return askIn(t, w, fmt.Sprintf(`const active = document.activeElement;
						return active.textContent === %q && active.closest('[aria-modal=true]')?.querySelector('h2')?.textContent === %q`,
						sheet.readyButton, sheet.heading)) == "true"
				})

				ack := make(chan struct{}, 1)
				t.Cleanup(live.app.Event.On(eventEventCloseState, func(e *application.CustomEvent) {
					if _, ok := e.Data.(float64); ok && e.Sender == w.Name() {
						select {
						case ack <- struct{}{}:
						default:
						}
					}
				}))
				eventDesktopKey(t, w, command.key)
				wantQuestion := `Save changes to "` + title + `"?`
				if sheet.name == "Notify" {
					// The active write already has a question. Do not replace it or send anything.
					wantQuestion = sheet.heading
				} else {
					eventQuestion(t, w, title)
				}
				if command.name == "Quit" {
					waitFor(t, "the event to acknowledge Quit without finishing", func() bool {
						live.host.mu.Lock()
						q := live.host.quitting
						live.host.mu.Unlock()
						if q == nil {
							return false
						}
						q.mu.Lock()
						defer q.mu.Unlock()
						return q.waiting[w.Name()] && q.deadlines[w.Name()] == nil
					})
				} else {
					select {
					case <-ack:
					case <-time.After(8 * time.Second):
						t.Fatal("the event did not acknowledge Close")
					}
				}
				askIn(t, w, `window.addEventListener('keyup', event => {
					if (event.key === 'z') window.liveEventTypingTarget = event.target.closest('[aria-modal=true]')?.querySelector('h2')?.textContent ?? event.target.tagName;
				}, true);`)
				xdotool(t, "key", "z")
				waitFor(t, "WebKit to receive the typed key", func() bool {
					return askIn(t, w, `return !!window.liveEventTypingTarget`) == "true"
				})
				if got := askIn(t, w, `return [window.liveEventTypingTarget, `+editorField+`.value]`); got != fmt.Sprintf(`[%q,"Desk"]`, wantQuestion) {
					t.Fatalf("typing did not stay in %s: %s", wantQuestion, got)
				}
				xdotool(t, "key", "Escape")
				waitFor(t, "Escape to dismiss the question and return focus to Location", func() bool {
					return askIn(t, w, `return !document.querySelector('[aria-modal=true]') && document.activeElement === `+editorField) == "true"
				})
				waitFor(t, "Escape to call off Quit", quitSettled)
				select {
				case <-requests:
					t.Fatal("Escape let Quit end the app")
				default:
				}
			})
		}
	}
}

func openLiveEventWithInvitees(t *testing.T) application.Window {
	t.Helper()
	fixture := serveLiveContact(t)
	ctx := t.Context()
	account, err := fixture.client.Account().Create(ctx, &api.AccountCreateParams{
		Kind: api.AccountKindICloud, Auth: api.AuthKindPassword, Email: "organizer@mailtest.test",
	})
	if err != nil {
		t.Fatal(err)
	}
	w := openLiveNewEvent(t, addLiveCalendar(t, fixture.db, account.ID))
	waitFor(t, "the Add Invitee field to render", func() bool {
		return askIn(t, w, `return !!document.querySelector('[aria-label="Add Invitee"]')`) == "true"
	})
	return w
}

func TestEscapeOfEventEditorWithTypedInvitee(t *testing.T) {
	w := openLiveEventWithInvitees(t)
	if got := askIn(t, w, `const input = document.querySelector('[aria-label="Add Invitee"]');
		input.focus(); return document.execCommand('insertText', false, 'guest@example.test')`); got != "true" {
		t.Fatalf("could not type an invitee: %s", got)
	}
	eventDesktopKey(t, w, "Escape")
	eventQuestion(t, w, "New Event")
	answerLiveEvent(t, w, "Cancel")
	if got := askIn(t, w, `const input = document.querySelector('[aria-label="Add Invitee"]');
		return !!document.querySelector('[aria-label="Remove guest@example.test"]') &&
			document.activeElement === input`); got != "true" {
		t.Errorf("Cancel lost the invitee or keyboard focus: %s", got)
	}
}

func TestEscapeOfEventEditorWithInviteeSuggestions(t *testing.T) {
	w := openLiveEventWithInvitees(t)
	if got := askIn(t, w, `const input = document.querySelector('[aria-label="Add Invitee"]');
		input.focus(); return document.execCommand('insertText', false, 'ada')`); got != "true" {
		t.Fatalf("could not type an invitee prefix: %s", got)
	}
	waitFor(t, "the Add Invitee list to suggest Ada", func() bool {
		return askIn(t, w, `const input = document.querySelector('[aria-label="Add Invitee"]');
			const option = document.querySelector('[aria-label="Add Invitee suggestions"] [role="option"]');
			return document.activeElement === input && input.value === 'ada' &&
				option?.textContent.includes('ada@example.com')`) == "true"
	})
	eventDesktopKey(t, w, "Escape")
	waitFor(t, "the Add Invitee list to close", func() bool {
		if _, open := live.host.window(w.Name()); !open {
			t.Fatal("Escape closed the event window along with the suggestion list")
		}
		return askIn(t, w, `return !document.querySelector('[aria-label="Add Invitee suggestions"]')`) == "true"
	})
	got := askIn(t, w, `const input = document.querySelector('[aria-label="Add Invitee"]');
		return { question: document.querySelector('[role="dialog"] h2')?.textContent ?? null,
			text: input.value, focused: document.activeElement === input,
			added: !!document.querySelector('[aria-label="Remove ada"]') }`)
	const want = `{"question":null,"text":"ada","focused":true,"added":false}`
	if got != want {
		t.Fatalf("first Escape did more than dismiss suggestions: got %s, want %s", got, want)
	}

	eventDesktopKey(t, w, "Escape")
	eventQuestion(t, w, "New Event")
	answerLiveEvent(t, w, "Cancel")
	if got := askIn(t, w, `return !!document.querySelector('[aria-label="Remove ada"]')`); got != "true" {
		t.Errorf("second Escape did not add the typed invitee: %s", got)
	}
}

func TestDesktopCloseAndQuitWithTypedInvitee(t *testing.T) {
	fixture := serveLiveContact(t)
	ctx := t.Context()
	account, err := fixture.client.Account().Create(ctx, &api.AccountCreateParams{
		Kind: api.AccountKindICloud, Auth: api.AuthKindPassword, Email: "organizer@mailtest.test",
	})
	if err != nil {
		t.Fatal(err)
	}
	calendarID := addLiveCalendar(t, fixture.db, account.ID)
	start := time.Now().UTC().Truncate(time.Hour).Add(time.Hour)
	end, title, zone, allDay := start.Add(time.Hour), "Original appointment", "UTC", false
	created, err := fixture.client.Calendar().Create(ctx, &api.CalendarCreateParams{
		CalendarID: &calendarID,
		Fields:     api.EventFields{Summary: &title, Start: &start, End: &end, TimeZone: &zone, AllDay: &allDay},
	})
	if err != nil || created.Event == nil {
		t.Fatalf("create the existing event: %v", err)
	}
	main, _ := live.host.window(mainWindow)
	liveQuitBindings(t, main)
	t.Cleanup(func() { ask(t, `window.restoreLiveQuitBindings?.(); return true`) })
	for _, command := range []struct{ name, key string }{{"Close", "alt+F4"}, {"Quit", "ctrl+q"}} {
		for _, kind := range []string{"New", "Existing"} {
			t.Run(command.name+"/"+kind, func(t *testing.T) {
				quitSettled := func() bool {
					live.host.mu.Lock()
					defer live.host.mu.Unlock()
					return live.host.quitting == nil
				}
				if command.name == "Quit" {
					requests := make(chan struct{}, 1)
					live.quitRequests.Store(&requests)
					t.Cleanup(func() {
						live.quitRequests.Store(nil)
						live.host.stopped.Store(false)
					})
					t.Cleanup(func() { waitFor(t, "Quit to settle after cleanup", quitSettled) })
				}
				var w application.Window
				wantTitle := title
				if kind == "New" {
					w = openLiveNewEvent(t, calendarID)
					wantTitle = "New Event"
				} else {
					w = openLiveEvent(t, fmt.Sprintf("event-%d", created.Event.ID), map[string]any{
						"kind": "edit", "id": created.Event.ID,
					})
				}
				liveQuitBindings(t, w)
				if got := askIn(t, w, `const input = document.querySelector('[aria-label="Add Invitee"]');
					input.focus(); return document.execCommand('insertText', false, 'guest@example.test')`); got != "true" {
					t.Fatalf("could not type an invitee: %s", got)
				}
				if got := askIn(t, w, `const input = document.querySelector('[aria-label="Add Invitee"]');
					return document.activeElement === input && input.value === 'guest@example.test' &&
						!document.querySelector('[aria-label="Remove guest@example.test"]')`); got != "true" {
					t.Fatalf("expected an invitee still typed in the focused field: %s", got)
				}
				eventDesktopKey(t, w, command.key)
				eventQuestion(t, w, wantTitle)
				answerLiveEvent(t, w, "Cancel")
				if got := askIn(t, w, `return !!document.querySelector('[aria-label="Remove guest@example.test"]')`); got != "true" {
					t.Errorf("Cancel lost the invitee: %s", got)
				}
				if command.name == "Quit" {
					waitFor(t, "Cancel to settle Quit", quitSettled)
					if live.host.stopped.Load() {
						t.Error("Cancel let Quit end the app")
					}
				}
			})
		}
	}
}

func TestNativeCloseOfEventEditorAfterPageStopsAnswering(t *testing.T) {
	fixture := serveLiveContact(t)
	w := openLiveNewEvent(t, addLiveCalendar(t, fixture.db, fixture.accountID))
	editLiveEventTitle(t, w, "Page stopped")
	acknowledged := make(chan struct{}, 1)
	off := live.app.Event.On(eventEventCloseState, func(e *application.CustomEvent) {
		if e.Sender == w.Name() && e.Data == float64(1) {
			select {
			case acknowledged <- struct{}{}:
			default:
			}
		}
	})
	t.Cleanup(off)
	eventDesktopKey(t, w, "alt+F4")
	eventQuestion(t, w, "Page stopped")
	select {
	case <-acknowledged:
	case <-time.After(8 * time.Second):
		t.Fatal("the first Close was not acknowledged")
	}
	if got := askIn(t, w, `const dispatch = window._wails.dispatchWailsEvent;
		window._wails.dispatchWailsEvent = (event) => {
			if (event.name !== 'frostmail:event-close') dispatch(event);
		};
		return typeof dispatch === 'function'`); got != "true" {
		t.Fatalf("could not drop the next Close event: %s", got)
	}
	closed := liveNativeClosing(t, w)
	eventDesktopKey(t, w, "alt+F4")
	select {
	case <-closed:
	case <-time.After(mainCloseTimeout + 8*time.Second):
		t.Fatal("an unanswered second Close did not close the event window")
	}
}

func TestQuitWithTwoEventsComposeAndContact(t *testing.T) {
	requests := make(chan struct{}, 1)
	live.quitRequests.Store(&requests)
	t.Cleanup(func() {
		live.quitRequests.Store(nil)
		live.host.stopped.Store(false)
	})
	ctx := t.Context()
	fixture := serveLiveContact(t)
	calendarID := addLiveCalendar(t, fixture.db, fixture.accountID)
	start := time.Now().UTC().Truncate(time.Hour).Add(time.Hour)
	summary, zone := "Original appointment", "UTC"
	end := start.Add(time.Hour)
	allDay := false
	created, err := fixture.client.Calendar().Create(ctx, &api.CalendarCreateParams{
		CalendarID: &calendarID,
		Fields:     api.EventFields{AllDay: &allDay, Summary: &summary, Start: &start, End: &end, TimeZone: &zone},
	})
	if err != nil || created.Event == nil {
		t.Fatalf("create the existing event: %v", err)
	}
	fresh := openLiveNewEvent(t, calendarID)
	existing := openLiveEvent(t, fmt.Sprintf("event-%d", created.Event.ID), map[string]any{
		"kind": "edit", "id": created.Event.ID,
	})
	editLiveEventTitle(t, fresh, "New appointment")
	editLiveEventTitle(t, existing, "Edited appointment")

	openLiveContactEditor(t, fixture)
	editLiveContactCompany(t, "Typed in People")
	answerLiveContactDialog(t, "Discard")
	main, _ := live.host.window(mainWindow)
	for _, w := range []application.Window{main, fresh, existing} {
		liveQuitBindings(t, w)
	}
	t.Cleanup(func() {
		ask(t, `window.restoreLiveQuitBindings?.(); window.restoreLiveContactDialog?.();
			document.querySelector('button[aria-label="Mail"]')?.click(); return true`)
	})

	existing.Minimise()
	waitFor(t, "the existing event to minimize", existing.IsMinimised)
	eventDesktopKey(t, fresh, "ctrl+q")
	eventQuestion(t, fresh, "New appointment")
	eventQuestion(t, existing, "Edited appointment")
	waitFor(t, "Quit to raise the minimized event's question", func() bool { return !existing.IsMinimised() })
	answerLiveEvent(t, fresh, "Cancel")
	waitFor(t, "Quit to be cancelled with the other event question still open", func() bool {
		live.host.mu.Lock()
		defer live.host.mu.Unlock()
		return live.host.quitting == nil
	})
	if got := askIn(t, fresh, `return document.querySelector('[aria-label="Title"]').value`); got != `"New appointment"` {
		t.Errorf("Cancel lost the event draft: %s", got)
	}
	select {
	case <-requests:
		t.Fatal("Cancel let Quit end the app")
	default:
	}

	eventDesktopKey(t, fresh, "ctrl+q")
	eventQuestion(t, fresh, "New appointment")
	draft, err := fixture.client.Draft().Create(ctx, &api.DraftCreateParams{Kind: api.DraftKindNew, AccountID: &fixture.accountID})
	if err != nil {
		t.Fatal(err)
	}
	if err := live.host.openCompose(draft.ID, true); err != nil {
		t.Fatal(err)
	}
	compose, ok := live.host.window(fmt.Sprintf("compose-%d", draft.ID))
	if !ok {
		t.Fatal("no compose window")
	}
	t.Cleanup(func() {
		live.app.Event.EmitEvent(&application.CustomEvent{Name: eventComposeCloseState, Sender: compose.Name(), Data: "finish"})
		waitFor(t, "the compose window to leave Wails", func() bool {
			_, open := live.app.Window.GetByName(compose.Name())
			return !open
		})
	})
	waitFor(t, "the compose editor", func() bool {
		return compose.IsVisible() && askIn(t, compose, `return !!document.querySelector('[aria-label="Subject"]')`) == "true"
	})
	if got := askIn(t, compose, `document.querySelector('[aria-label="Subject"]').focus();
		return document.execCommand('insertText', false, 'Typed in compose')`); got != "true" {
		t.Fatalf("could not edit the compose subject: %s", got)
	}
	liveQuitBindings(t, compose)
	composeAsked := make(chan struct{}, 1)
	t.Cleanup(live.app.Event.On(eventQuitting, func(e *application.CustomEvent) {
		if e.Sender == compose.Name() {
			select {
			case composeAsked <- struct{}{}:
			default:
			}
		}
	}))
	answerLiveEvent(t, fresh, "Don't Save")
	answerLiveEvent(t, existing, "Save")
	select {
	case <-requests:
	case <-time.After(8 * time.Second):
		t.Fatal("Quit did not finish after both event decisions")
	}
	if got := ask(t, `return window.liveContactDialogs.map(dialog => dialog.Title)`); got != `["Discard Contact Changes?"]` {
		t.Errorf("Quit did not ask about the contact edit: %s", got)
	}
	select {
	case <-composeAsked:
	case <-time.After(8 * time.Second):
		t.Error("Quit did not ask the compose window opened during the event question")
	}
	if saved, err := fixture.client.Draft().Get(ctx, &api.DraftGetParams{ID: draft.ID}); err != nil || saved.Content.Subject != "Typed in compose" {
		t.Errorf("Quit did not settle the compose draft: %+v, %v", saved, err)
	}
	if saved, err := fixture.client.Calendar().Event(ctx, &api.CalendarEventParams{ID: created.Event.ID}); err != nil || saved.Summary != "Edited appointment" {
		t.Errorf("the existing event was not saved before shutdown: %+v, %v", saved, err)
	}
}

func TestQuitAsksAboutContactEditedDuringEventQuestion(t *testing.T) {
	requests := make(chan struct{}, 1)
	live.quitRequests.Store(&requests)
	t.Cleanup(func() {
		live.quitRequests.Store(nil)
		live.host.stopped.Store(false)
	})
	fixture := serveLiveContact(t)
	w := openLiveNewEvent(t, addLiveCalendar(t, fixture.db, fixture.accountID))
	editLiveEventTitle(t, w, "Draft appointment")
	openLiveContactEditor(t, fixture)
	answerLiveContactDialog(t, "Keep editing")
	main, _ := live.host.window(mainWindow)
	liveQuitBindings(t, main)
	liveQuitBindings(t, w)
	t.Cleanup(func() {
		ask(t, `window.restoreLiveQuitBindings?.(); window.restoreLiveContactDialog?.();
			const buttons = document.querySelectorAll('form[aria-label="Contact editor"] button');
			[...buttons].find(b => b.textContent.trim() === 'Cancel')?.click(); return true`)
		waitFor(t, "the kept contact editor to close in cleanup", func() bool {
			return ask(t, `return !document.querySelector('form[aria-label="Contact editor"]')`) == "true"
		})
		ask(t, `document.querySelector('button[aria-label="Mail"]')?.click(); return true`)
	})

	eventDesktopKey(t, w, "ctrl+q")
	eventQuestion(t, w, "Draft appointment")
	// Let any request already sent to the clean contact editor finish so
	// the edit happens after that answer, not while it is still in flight.
	waitFor(t, "only the event decision to be pending", func() bool {
		live.host.mu.Lock()
		q := live.host.quitting
		live.host.mu.Unlock()
		if q == nil {
			return false
		}
		q.mu.Lock()
		defer q.mu.Unlock()
		return q.waiting[w.Name()] && !q.waiting[mainWindow]
	})
	editLiveContactCompany(t, "Typed while Quit waited")
	answerLiveEvent(t, w, "Don't Save")
	waitFor(t, "the contact answer to settle Quit", func() bool {
		live.host.mu.Lock()
		defer live.host.mu.Unlock()
		return live.host.quitting == nil
	})
	if live.host.stopped.Load() {
		t.Error("Quit tried to end the app with the contact edit still unsaved")
	}
	if got := ask(t, `return window.liveContactDialogs.map(dialog => dialog.Title)`); got != `["Discard Contact Changes?"]` {
		t.Errorf("Quit did not ask about the new contact edit: %s", got)
	}
	if got := ask(t, `const input = [...document.querySelectorAll('form[aria-label="Contact editor"] input')]
		.find(input => input.labels?.[0]?.textContent === 'Company'); return input?.value`); got != `"Typed while Quit waited"` {
		t.Errorf("Keep editing lost the company: %s", got)
	}
}

// In go test the shell's reflected package is its import path, not main.
// Route the page's production method names to the same real test bindings.
func liveQuitBindings(t *testing.T, w application.Window) {
	t.Helper()
	if got := askIn(t, w, fmt.Sprintf(`const fetchRuntime = window.fetch;
		window.restoreLiveQuitBindings = () => { window.fetch = fetchRuntime; };
		window.fetch = (url, init) => {
			const body = typeof init?.body === 'string' ? JSON.parse(init.body) : null;
			const method = body?.args?.methodName;
			if (!method?.startsWith('main.Shell.')) return fetchRuntime(url, init);
			body.args.methodName = %q + method.slice(4);
			return fetchRuntime(url, { ...init, body: JSON.stringify(body) });
		}; return true`, reflect.TypeFor[Shell]().PkgPath())); got != "true" {
		t.Fatalf("could not route %s's test bindings: %s", w.Name(), got)
	}
}
