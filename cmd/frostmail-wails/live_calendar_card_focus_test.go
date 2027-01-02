//go:build integration && linux

package main

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/store"
)

func TestCalendarContactCardRowFocus(t *testing.T) {
	ready(t)
	const earlier = "Earlier notice"
	const current = "Current notice"
	const source = "Calendar card source"
	const target = "Calendar card target"
	const link = "https://calendar.example.test/notes"
	mail, ids := seedReaderWith(t, func(db *store.DB, account int64, ids []int64) {
		calendar := addLiveCalendar(t, db, account)
		ctx := t.Context()
		const address = "notices@mailtest.test"
		if err := db.Tx(ctx, func(tx *store.Tx) error {
			for _, id := range ids {
				if err := tx.IndexMessage(ctx, id, store.SearchDocFor(store.MessageHeader{From: store.Address{Addr: address}})); err != nil {
					return err
				}
			}
			for i, title := range []string{source, target} {
				start := time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, i)
				end := start.AddDate(0, 0, 1)
				uid := fmt.Sprintf("card-focus-%d", i)
				raw := fmt.Sprintf("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nBEGIN:VEVENT\r\nUID:%s\r\nSUMMARY:%s\r\nDTSTART;VALUE=DATE:%s\r\nDTEND;VALUE=DATE:%s\r\nORGANIZER:mailto:%s\r\nDESCRIPTION:%s\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n", uid, title, start.Format("20060102"), end.Format("20060102"), address, link)
				object, err := tx.PutObject(ctx, store.Object{CollectionID: calendar, Href: "/calendar/" + uid + ".ics", Kind: store.ObjectVEvent, UID: uid, Raw: []byte(raw)})
				if err != nil {
					return err
				}
				events, err := tx.IndexEvents(ctx, object, []store.EventRow{{UID: uid, Summary: title, Start: start, End: end, AllDay: true, Status: "confirmed", Organizer: address, Description: link}})
				if err != nil {
					return err
				}
				if err := tx.ReplaceInstances(ctx, object, []store.InstanceRow{{EventID: events[0], RecurrenceID: start.Format(time.DateOnly), Start: start, End: end, AllDay: true}}); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}, readerFixture{subject: earlier, mime: "text/plain", body: "Earlier message"}, readerFixture{subject: current, mime: "text/plain", body: "Current message"})
	w, wid := prepareReaderWindow(t)
	xdotool(t, "windowactivate", "--sync", wid)
	defer func() {
		xdotool(t, "key", "ctrl+1")
		waitFor(t, "the Mail toolbar again", func() bool {
			return ask(t, `return !!document.querySelector('[role="toolbar"] button[aria-label="To-Do Bar"]');`) == "true"
		})
	}()
	ask(t, `window.cardKeyups=0;
		const count=()=>window.cardKeyups++;
		window.addEventListener('keyup',count,true);
		window.stopCardKeyups=()=>window.removeEventListener('keyup',count,true);`)
	t.Cleanup(func() { ask(t, `window.stopCardKeyups(); delete window.stopCardKeyups; delete window.cardKeyups;`) })
	const pane = `section[aria-label="Event details"]`
	const organizer = pane + ` ul[aria-label="Organizer"] button`
	const card = `[role="dialog"]:is([aria-label="notices@mailtest.test"],[aria-label="Notices"])`
	const upcomingRow = card + ` button[aria-label^="` + target + `,"]`
	const recentRow = card + ` > section > button:nth-of-type(2)`
	mailSelection := func(t *testing.T, subject string) {
		t.Helper()
		waitFor(t, subject+" to be selected in Mail", func() bool {
			return ask(t, fmt.Sprintf(`return document.querySelector('section[aria-label="Message"] article')?.ariaLabel===%q;`, subject)) == "true"
		})
	}
	state := func(t *testing.T) []api.MessageSummary {
		t.Helper()
		rows, err := mail.Message().Summaries(t.Context(), &api.MessageSummariesParams{IDs: ids})
		if err != nil || len(rows) != 2 {
			t.Fatalf("fixture messages: %v, %v", rows, err)
		}
		return rows
	}
	for _, tc := range []struct {
		name, key, title, subject string
		narrow                    bool
	}{
		{"Upcoming Enter", "Return", target, current, false},
		{"Recent Mail Enter", "Return", source, earlier, false},
		{"Upcoming Space", "space", target, current, false},
		{"Recent Mail Space", "space", source, earlier, false},
		{"Upcoming click", "", target, current, false},
		{"Recent Mail click", "", source, earlier, false},
		{"Narrow Upcoming Enter", "Return", target, current, true},
		{"Narrow Recent Mail Enter", "Return", source, earlier, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			press := func(key string) {
				before := ask(t, `return window.cardKeyups;`)
				xdotool(t, "key", "--delay", "60", key)
				waitFor(t, key+" to reach the page", func() bool { return ask(t, `return window.cardKeyups;`) != before })
			}
			press("ctrl+1")
			clickPaneControl(t, wid, fmt.Sprintf(`[role="option"][data-message-id="%d"]`, ids[1]))
			mailSelection(t, current)
			before := state(t)
			press("ctrl+2")
			waitFor(t, "Calendar to show", func() bool {
				return ask(t, `return !!document.querySelector('section[aria-label="Calendar view"]');`) == "true"
			})
			if ask(t, `return !!document.querySelector('fieldset[aria-label="Calendars"]');`) == "false" {
				press("ctrl+alt+s")
			}
			press("ctrl+t")
			press("ctrl+alt+3")
			clickPaneControl(t, wid, `table[role="grid"] button[aria-label="`+source+`, all day"]`)
			if tc.narrow {
				w.SetMinSize(540, mainMinHeight)
				defer func() {
					xdotool(t, "windowsize", wid, "1200", "780")
					waitFor(t, "the wide window again", func() bool { return ask(t, `return innerWidth>1150;`) == "true" })
					w.SetMinSize(mainMinWidth, mainMinHeight)
				}()
				xdotool(t, "windowsize", wid, "540", "780")
				waitFor(t, "the narrow event pane", func() bool {
					return ask(t, `return !!document.querySelector('[data-narrow-pane="event"]');`) == "true"
				})
			}
			waitFor(t, "the organizer of the source event", func() bool {
				return ask(t, fmt.Sprintf(`return document.querySelector(%q)?.textContent==='notices@mailtest.test';`, organizer)) == "true"
			})
			clickPaneControl(t, wid, organizer)
			waitFor(t, "the pointer-opened card", func() bool {
				return ask(t, fmt.Sprintf(`return !!document.querySelector(%q);`, card)) == "true"
			})
			if tc.key != "" {
				// Escape returns to the organizer; open a fresh card with Enter.
				press("Escape")
				controlFocus(t, organizer, false)
				press("Return")
				controlFocus(t, card+` button:first-child`, true)
			}
			selector := upcomingRow
			if tc.subject == earlier {
				selector = recentRow
				waitFor(t, "Earlier notice in the card", func() bool {
					return ask(t, fmt.Sprintf(`return document.querySelector(%q)?.firstElementChild?.textContent===%q;`, recentRow, earlier)) == "true"
				})
			}
			if tc.key == "" {
				clickPaneControl(t, wid, selector)
			} else {
				waitFor(t, "the card row", func() bool {
					return ask(t, fmt.Sprintf(`return !!document.querySelector(%q);`, selector)) == "true"
				})
				for range 8 {
					if ask(t, fmt.Sprintf(`return document.activeElement.matches(%q);`, selector)) == "true" {
						break
					}
					press("Tab")
				}
				controlFocus(t, selector, true)
				press(tc.key)
			}
			waitFor(t, "the card to close and the event to show", func() bool {
				return ask(t, fmt.Sprintf(`return !document.querySelector(%q) && document.querySelector(%q)?.textContent===%q;`, card, pane+` h2`, tc.title)) == "true"
			})
			if tc.key == "" {
				if got := ask(t, fmt.Sprintf(`return document.activeElement.matches(%q);`, pane)); got != "false" {
					t.Fatal("click moved focus to the event details pane")
				}
			} else {
				focus := pane
				if tc.subject == earlier {
					focus = organizer
				}
				controlFocus(t, focus, true)
				press("ctrl+shift+u") // Mark Unread in Mail, not in Calendar.
				press("ctrl+shift+l") // Flag in Mail, not in Calendar.
				controlFocus(t, focus, true)
				press("Return")
				if focus == organizer {
					controlFocus(t, card+` button:first-child`, true)
					press("Escape")
					controlFocus(t, organizer, true)
				} else {
					controlFocus(t, pane, true)
					if got := ask(t, fmt.Sprintf(`return !document.querySelector(%q) && document.querySelector(%q)?.textContent===%q;`, card, pane+` h2`, tc.title)); got != "true" {
						t.Fatal("another Enter reopened the card or changed the event")
					}
					press("Right")
					controlFocus(t, organizer, true)
					press("Right")
					controlFocus(t, pane+` a[href="`+link+`"]`, true)
				}
			}
			clickPaneControl(t, wid, `button[aria-label="Mail"]`)
			mailSelection(t, tc.subject)
			for i, after := range state(t) {
				if !reflect.DeepEqual(after.MailboxIDs, before[i].MailboxIDs) || after.Flags != before[i].Flags {
					t.Fatalf("Calendar changed message %d: mailboxes %v -> %v, flags %+v -> %+v", after.ID, before[i].MailboxIDs, after.MailboxIDs, before[i].Flags, after.Flags)
				}
			}
		})
	}
}
