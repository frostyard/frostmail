package engine

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/calendar"
	"github.com/frostyard/frostmail/internal/pimsync"
	"github.com/frostyard/frostmail/internal/store"
)

// Calendar implements the calendar domain.
func (e *Engine) Calendar() api.CalendarService { return calendarService{e.d} }

type calendarService struct{ Deps }

// Range returns visible occurrences overlapping the requested days.
func (c calendarService) Range(ctx context.Context, p *api.CalendarRangeParams) ([]api.Occurrence, error) {
	zone, err := paramZone(p.TimeZone)
	if err != nil {
		return nil, err
	}
	from, err := time.Parse(time.DateOnly, p.From)
	if err != nil {
		return nil, api.InvalidParams("from must be YYYY-MM-DD")
	}
	to, err := time.Parse(time.DateOnly, p.To)
	if err != nil || !to.After(from) || to.After(from.AddDate(0, 0, 400)) {
		return nil, api.InvalidParams("to must be 1 to 400 days after from")
	}
	if _, agent := agentScope(ctx); agent {
		for _, id := range p.CalendarIDs {
			if _, err := c.admitCollection(ctx, id, api.CollectionKindCalendar, "calendar"); err != nil {
				return nil, err
			}
		}
	}
	occ, err := c.occurrences(ctx, store.OccurrenceFilter{From: dayInZone(from, zone), To: dayInZone(to, zone),
		FromDate: p.From, ToDate: p.To, CalendarIDs: p.CalendarIDs}, zone)
	if err != nil {
		return nil, err
	}
	return scopedFunc(ctx, occ, func(o api.Occurrence) int64 { return o.AccountID }), nil
}

// paramZone is the zone a call names, else maild's local zone.
func paramZone(name *string) (*time.Location, error) {
	if name == nil {
		return time.Local, nil
	}
	if *name == "" || *name == "Local" {
		return nil, api.InvalidParams("unknown time zone")
	}
	zone, err := time.LoadLocation(*name)
	if err != nil {
		return nil, api.InvalidParams("unknown time zone")
	}
	return zone, nil
}

// The days a search reads, around today, and how many occurrences it
// answers with.
const (
	searchYearsBack  = 5
	searchYearsAhead = 2
	searchLimit      = 100
	searchLimitMax   = 500
)

// Search returns the occurrences of the events that hold every word of
// the query, the nearest to now when there are more than the limit.
func (c calendarService) Search(ctx context.Context, p *api.CalendarSearchParams) ([]api.Occurrence, error) {
	zone, err := paramZone(p.TimeZone)
	if err != nil {
		return nil, err
	}
	words := strings.Fields(strings.ToLower(p.Query))
	if len(words) == 0 {
		return nil, api.InvalidParams("query must hold a word")
	}
	limit := searchLimit
	if p.Limit != nil {
		limit = int(*p.Limit)
		if limit < 1 || limit > searchLimitMax {
			return nil, api.InvalidParams("limit must be 1 to %d", searchLimitMax)
		}
	}
	texts, err := c.DB.EventTexts(ctx, store.EventsFilter{Visible: true, CalendarIDs: p.CalendarIDs})
	if err != nil {
		return nil, err
	}
	matches := map[int64]bool{}
	for id, text := range texts {
		text = strings.ToLower(text)
		if !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(text, w) }) {
			matches[id] = true
		}
	}
	if len(matches) == 0 {
		return []api.Occurrence{}, nil
	}
	now := c.DB.Now()
	y, m, d := now.In(zone).Date()
	today := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	from, to := today.AddDate(-searchYearsBack, 0, 0), today.AddDate(searchYearsAhead, 0, 1)
	rows, err := c.expandRange(ctx, store.OccurrenceFilter{From: dayInZone(from, zone), To: dayInZone(to, zone),
		FromDate: from.Format(time.DateOnly), ToDate: to.Format(time.DateOnly), CalendarIDs: p.CalendarIDs}, matches)
	if err != nil {
		return nil, err
	}
	out := sortedOccurrences(rows, zone)
	// In start order, the occurrence farthest from now is the first or the last.
	for len(out) > limit {
		if now.Sub(out[0].Start).Abs() >= out[len(out)-1].Start.Sub(now).Abs() {
			out = out[1:]
		} else {
			out = out[:len(out)-1]
		}
	}
	return out, nil
}

func dayInZone(day time.Time, zone *time.Location) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, zone).UTC()
}

func (c calendarService) occurrences(ctx context.Context, f store.OccurrenceFilter, zone *time.Location) ([]api.Occurrence, error) {
	from, to, ok, err := c.DB.InstanceWindow(ctx)
	if err != nil {
		return nil, err
	}
	var rows []store.OccurrenceRow
	limit := f.Limit
	f.Limit = 0
	if ok && !f.From.Before(from) && !f.To.After(to) && f.FromDate >= from.Format(time.DateOnly) && f.ToDate <= to.Format(time.DateOnly) {
		rows, err = c.DB.Occurrences(ctx, f)
	} else {
		rows, err = c.expandRange(ctx, f, nil)
	}
	if err != nil {
		return nil, err
	}
	out := sortedOccurrences(rows, zone)
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// sortedOccurrences answers with rows in start order, all-day ones first.
func sortedOccurrences(rows []store.OccurrenceRow, zone *time.Location) []api.Occurrence {
	out := make([]api.Occurrence, 0, len(rows))
	for _, row := range rows {
		out = append(out, occurrenceAPI(row, zone))
	}
	slices.SortStableFunc(out, func(a, b api.Occurrence) int {
		if n := a.Start.Compare(b.Start); n != 0 {
			return n
		}
		if a.AllDay != b.AllDay {
			if a.AllDay {
				return -1
			}
			return 1
		}
		return cmp.Compare(a.EventID, b.EventID)
	})
	return out
}

// expandRange expands the events' occurrences in a range. With only set,
// it keeps the occurrences of those events alone.
func (c calendarService) expandRange(ctx context.Context, f store.OccurrenceFilter, only map[int64]bool) ([]store.OccurrenceRow, error) {
	events, err := c.DB.Events(ctx, store.EventsFilter{Visible: true, CalendarIDs: f.CalendarIDs})
	if err != nil {
		return nil, err
	}
	dateFrom, _ := time.Parse(time.DateOnly, f.FromDate)
	dateTo, _ := time.Parse(time.DateOnly, f.ToDate)
	from, to := f.From, f.To
	if dateFrom.Before(from) {
		from = dateFrom
	}
	if dateTo.After(to) {
		to = dateTo
	}
	out := []store.OccurrenceRow{}
	for len(events) > 0 {
		n := 1
		for n < len(events) && events[n].ObjectID == events[0].ObjectID {
			n++
		}
		group := events[:n]
		events = events[n:]
		if only != nil && !slices.ContainsFunc(group, func(e store.EventRow) bool { return only[e.ID] }) {
			continue
		}
		instances, err := pimsync.Instances(group, time.Local, from, to)
		if err != nil {
			return nil, err
		}
		byID := make(map[int64]store.EventRow, n)
		for _, e := range group {
			if f.WithEmail != "" {
				e, err = c.DB.Event(ctx, e.ID)
				if err != nil {
					return nil, err
				}
			}
			byID[e.ID] = e
		}
		for _, i := range instances {
			e := byID[i.EventID]
			if instanceMatches(i, f) && eventWithEmail(e, f.WithEmail) && (only == nil || only[i.EventID]) {
				out = append(out, store.OccurrenceRow{Instance: i, Event: e})
			}
		}
	}
	return out, nil
}

func instanceMatches(i store.InstanceRow, f store.OccurrenceFilter) bool {
	if i.AllDay {
		return i.Start.Format(time.DateOnly) < f.ToDate && i.End.Format(time.DateOnly) > f.FromDate
	}
	return i.Start.Before(f.To) && (i.End.After(f.From) || i.Start.Equal(i.End) && !i.Start.Before(f.From))
}

func eventWithEmail(e store.EventRow, email string) bool {
	return email == "" || e.Organizer == email || slices.ContainsFunc(e.Attendees, func(a store.AttendeeRow) bool { return a.Email == email })
}

func occurrenceAPI(row store.OccurrenceRow, zone *time.Location) api.Occurrence {
	e, i := row.Event, row.Instance
	out := api.Occurrence{EventID: i.EventID, RecurrenceID: i.RecurrenceID, CalendarID: e.CalendarID,
		AccountID: e.AccountID, Summary: e.Summary, Location: e.Location, AllDay: i.AllDay, Start: i.Start, End: i.End,
		Status: api.EventStatus(e.Status), Transparent: e.Transparent, Recurring: i.RecurrenceID != "", Answer: eventAnswer(e.PartStat)}
	if i.AllDay {
		out.StartDate, out.EndDate = i.Start.Format(time.DateOnly), i.End.Format(time.DateOnly)
		out.Start, out.End = dayInZone(i.Start, zone), dayInZone(i.End, zone)
	}
	return out
}

func eventAnswer(partStat string) *api.PartStat {
	if partStat == "" {
		return nil
	}
	answer := api.PartStat(partStat)
	return &answer
}

// Event returns an event or the requested occurrence of its series.
func (c calendarService) Event(ctx context.Context, p *api.CalendarEventParams) (*api.CalendarEvent, error) {
	e, err := c.DB.Event(ctx, p.ID)
	if err == nil && !admits(ctx, e.AccountID) {
		err = store.ErrNotFound
	}
	if err != nil {
		return nil, apiError(err, "calendar event")
	}
	var first *bool
	if p.RecurrenceID != nil && *p.RecurrenceID != e.RecurrenceID {
		var isFirst bool
		if e, isFirst, err = occurrenceOf(e, *p.RecurrenceID); err != nil {
			return nil, err
		}
		first = &isFirst
	} else if e.RecurrenceID != "" {
		if first, err = c.firstOccurrence(ctx, e); err != nil {
			return nil, err
		}
	}
	emails, err := c.eventUserEmails(ctx, e.AccountID)
	if err != nil {
		return nil, err
	}
	out := calendarEventAPI(e, emails)
	out.First = first
	return &out, nil
}

// occurrenceOf is a series master as one of its occurrences, and whether that
// is the first.
func occurrenceOf(master store.EventRow, recurrenceID string) (store.EventRow, bool, error) {
	if master.Recurrence == "" || master.RecurrenceID != "" {
		return master, false, api.NotFound("event is not a series master")
	}
	layout := store.TimeFormat
	if master.AllDay {
		layout = time.DateOnly
	}
	start, err := time.Parse(layout, recurrenceID)
	if err != nil || calendar.RecurrenceKey(start, master.AllDay) != recurrenceID {
		return master, false, api.NotFound("invalid recurrence id")
	}
	first := start.Equal(master.Start)
	master.End, master.Start = start.Add(master.End.Sub(master.Start)), start
	master.RecurrenceID = recurrenceID
	return master, first, nil
}

// firstOccurrence reports whether an override replaces its series' first
// occurrence; nil when the object has no master.
func (c calendarService) firstOccurrence(ctx context.Context, override store.EventRow) (*bool, error) {
	rows, err := c.DB.EventsByUID(ctx, override.AccountID, override.UID)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		if r.ObjectID == override.ObjectID && r.RecurrenceID == "" {
			first := calendar.RecurrenceKey(r.Start, r.AllDay) == override.RecurrenceID
			return &first, nil
		}
	}
	return nil, nil
}

func (c calendarService) eventUserEmails(ctx context.Context, id int64) ([]string, error) {
	account, err := c.DB.GetAccount(ctx, id)
	if err != nil {
		return nil, err
	}
	identities, err := c.DB.ListIdentities(ctx, id)
	if err != nil {
		return nil, err
	}
	out := []string{strings.ToLower(account.Email)}
	for _, i := range identities {
		out = append(out, strings.ToLower(i.Email))
	}
	return out, nil
}

func calendarEventAPI(e store.EventRow, emails []string) api.CalendarEvent {
	out := api.CalendarEvent{ID: e.ID, RecurrenceID: e.RecurrenceID, CalendarID: e.CalendarID, AccountID: e.AccountID,
		UID: e.UID, Summary: e.Summary, Location: e.Location, Description: e.Description, AllDay: e.AllDay,
		Start: e.Start, End: e.End, TimeZone: e.TZID, Recurring: e.Recurrence != "" || e.RecurrenceID != "",
		Recurrence: e.Recurrence, Status: api.EventStatus(e.Status), Transparent: e.Transparent,
		Answer: eventAnswer(e.PartStat), ReadOnly: e.ReadOnly, Attendees: []api.Attendee{}, Alarms: []int64{}}
	if strings.HasPrefix(e.TZID, "UTC") {
		out.TimeZone = ""
	}
	if e.AllDay {
		out.StartDate, out.EndDate = e.Start.Format(time.DateOnly), e.End.Format(time.DateOnly)
	}
	if e.Organizer != "" {
		out.Organizer = &api.Attendee{Email: e.Organizer, Name: e.OrganizerName, Role: api.AttendeeRoleChair,
			Answer: api.PartStatAccepted, IsUser: slices.Contains(emails, e.Organizer)}
	}
	for _, a := range e.Attendees {
		out.Attendees = append(out.Attendees, api.Attendee{Email: a.Email, Name: a.Name, Role: api.AttendeeRole(a.Role),
			Answer: api.PartStat(a.PartStat), IsUser: slices.Contains(emails, a.Email)})
	}
	for _, a := range e.Alarms {
		var before time.Duration
		if a.At != nil {
			before = e.Start.Sub(*a.At)
		} else if a.Offset != nil {
			before = -*a.Offset
			if a.RelatedEnd {
				before -= e.End.Sub(e.Start)
			}
		}
		out.Alarms = append(out.Alarms, int64(before/time.Minute))
	}
	return out
}

// Reminders returns the fired reminders currently visible.
func (c calendarService) Reminders(ctx context.Context, _ *api.CalendarRemindersParams) ([]api.Reminder, error) {
	rows, err := c.DB.ActiveReminders(ctx, c.DB.Now())
	if err != nil {
		return nil, err
	}
	out := make([]api.Reminder, 0, len(rows))
	for _, r := range rows {
		id, err := reminderID(r.AlarmKey)
		if err != nil {
			return nil, err
		}
		reminder := api.Reminder{ID: id, EventID: r.Instance.EventID, RecurrenceID: r.Instance.RecurrenceID,
			CalendarID: r.Event.CalendarID, Summary: r.Event.Summary, Location: r.Event.Location,
			AllDay: r.Instance.AllDay, Start: r.Instance.Start, DueAt: r.DueAt}
		if reminder.AllDay {
			reminder.StartDate = r.Instance.Start.Format(time.DateOnly)
			reminder.Start = dayInZone(r.Instance.Start, time.UTC)
		}
		out = append(out, reminder)
	}
	return out, nil
}

// ReminderID is the calendar.reminders id of a reminder's key, for maild's
// scheduler to find the reminders it fired.
func ReminderID(key store.AlarmKey) string {
	id, _ := reminderID(key) // a key always encodes
	return id
}

func reminderID(key store.AlarmKey) (string, error) {
	data, err := json.Marshal([4]any{key.CollectionID, key.UID, key.RecurrenceID, store.FormatTime(key.TriggerAt)})
	if err != nil {
		return "", fmt.Errorf("encode reminder id: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(data), nil
}

func reminderKeys(ids []string) ([]store.AlarmKey, error) {
	if len(ids) == 0 {
		return nil, api.InvalidParams("ids must not be empty")
	}
	keys := make([]store.AlarmKey, 0, len(ids))
	for _, id := range ids {
		key, err := decodeReminderID(id)
		if err != nil {
			return nil, api.InvalidParams("invalid reminder id")
		}
		keys = append(keys, key)
	}
	return keys, nil
}

func decodeReminderID(id string) (store.AlarmKey, error) {
	var key store.AlarmKey
	data, err := base64.RawURLEncoding.DecodeString(id)
	if err != nil {
		return key, err
	}
	var parts []jsontext.Value
	if err := json.Unmarshal(data, &parts); err != nil {
		return key, err
	}
	if len(parts) != 4 {
		return key, fmt.Errorf("reminder id must contain four fields")
	}
	var trigger string
	for i, dest := range []any{&key.CollectionID, &key.UID, &key.RecurrenceID, &trigger} {
		if string(parts[i]) == "null" {
			return key, fmt.Errorf("null reminder id field")
		}
		if err := json.Unmarshal(parts[i], dest); err != nil {
			return key, err
		}
	}
	key.TriggerAt, err = store.ParseTime(trigger)
	return key, err
}

// Snooze hides reminders until the requested instant.
func (c calendarService) Snooze(ctx context.Context, p *api.CalendarSnoozeParams) error {
	keys, err := reminderKeys(p.IDs)
	if err != nil {
		return err
	}
	return c.DB.Tx(ctx, func(tx *store.Tx) error {
		_, err := tx.SnoozeReminders(ctx, keys, p.Until)
		return err
	})
}

// Dismiss stops showing reminders.
func (c calendarService) Dismiss(ctx context.Context, p *api.CalendarDismissParams) error {
	keys, err := reminderKeys(p.IDs)
	if err != nil {
		return err
	}
	return c.DB.Tx(ctx, func(tx *store.Tx) error {
		_, err := tx.DismissReminders(ctx, keys, c.DB.Now())
		return err
	})
}
