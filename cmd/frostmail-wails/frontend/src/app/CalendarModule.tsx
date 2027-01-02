// Calendar panes share the main window's sidebar width.

import {
  forwardRef,
  type KeyboardEvent,
  type RefObject,
  useEffect,
  useImperativeHandle,
  useRef,
  useState,
} from "react";
import { useClient } from "../data/session";
import { type Pane, useUI } from "../data/stores";
import { CalendarSidebar } from "../features/calendar/CalendarSidebar";
import { EventPane } from "../features/calendar/EventPane";
import { eventSelected } from "../features/calendar/eventStyle";
import { MonthGrid } from "../features/calendar/MonthGrid";
import { useNotify } from "../features/calendar/NotifySheet";
import { ScopeSheet } from "../features/calendar/ScopeSheet";
import { SearchResults } from "../features/calendar/SearchResults";
import { TimeGrid } from "../features/calendar/TimeGrid";
import { WeekStrip } from "../features/calendar/WeekStrip";
import { ModuleBar } from "../features/sidebar/ModuleBar";
import { addDays, monthGrid, viewRange, zoned } from "../lib/calendarDates";
import { canMove, dropFields, type Range, shiftedDays } from "../lib/eventDrag";
import { withNotify } from "../lib/notify";
import { movePaneControl } from "../lib/paneControls";
import { panePercent } from "../lib/panes";
import type {
  CalendarDeleteParams,
  CalendarEvent,
  CalendarUpdateParams,
  EventFields,
  Occurrence,
} from "../rpc/gen/api";
import { Splitter } from "../ui/Splitter";
import { ContactCardContainer, type ContactCardContainerProps } from "./ContactCardContainer";
import { calendarPane, useNarrow } from "./narrow";
import { openEvent } from "./openEvent";
import { rememberRestore } from "./pimUndo";
import type { CalendarData } from "./useCalendar";

/** CalendarHandle lets MainWindow focus panes, scroll hours and edit or delete the selection. */
export interface CalendarHandle {
  focus: (pane: Pane) => void;
  scroll: (hours: number) => void;
  edit: () => boolean;
  remove: () => boolean;
  hasPendingChange: () => boolean;
}

function useMonthLines(view: RefObject<HTMLElement | null>, month: boolean) {
  const [lines, setLines] = useState(4);
  useEffect(() => {
    const element = view.current;
    if (!element || !month) return;
    const measure = () => {
      const height = element.querySelector("[role='gridcell']")?.getBoundingClientRect().height ?? 0;
      setLines(height > 0 ? Math.max(2, Math.floor((height - 32) / 18)) : 4);
    };
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(element);
    return () => observer.disconnect();
  }, [view, month]);
  return lines;
}

function useCalendarDrag(data: CalendarData) {
  const client = useClient();
  const { track, isBusy, sheet } = useNotify();
  const scopeOpen = useRef(false);
  const [changing, setChanging] = useState<{ event: CalendarEvent; fields: EventFields } | null>(null);
  const writable = new Set(
    data.sections.flatMap((section) =>
      section.calendars.filter((calendar) => !calendar.readOnly).map((calendar) => calendar.id),
    ),
  );
  const update = (params: CalendarUpdateParams) => {
    void track((ask) =>
      withNotify((notify) => client.calendar.update({ ...params, ...(notify ? { notify } : {}) }), ask),
    )
      .then((result) => {
        if (result !== null) rememberRestore({ module: "calendar", restoreId: result.restoreId });
      })
      .catch((err: unknown) => console.warn("move event", err));
  };
  const drop = (occurrence: Occurrence, fieldsIn: (zone: string) => EventFields) => {
    if (!canMove(occurrence, writable)) return;
    void track(() =>
      client.calendar
        .event({
          id: occurrence.eventId,
          ...(occurrence.recurrenceId ? { recurrenceId: occurrence.recurrenceId } : {}),
        })
        .then((event) => {
          const fields = fieldsIn(event.timeZone || data.timeZone);
          if (event.recurring && event.recurrenceId) {
            scopeOpen.current = true;
            setChanging({ event, fields });
          } else update({ id: event.id, fields });
        }),
    ).catch((err: unknown) => console.warn("move event", err));
  };
  return {
    hasPendingChange: () => isBusy() || scopeOpen.current,
    notifySheet: sheet,
    canMove: (occurrence: Occurrence) => canMove(occurrence, writable),
    onMove: (occurrence: Occurrence, range: Range) => {
      if (
        new Date(range.start).getTime() === new Date(occurrence.start).getTime() &&
        new Date(range.end).getTime() === new Date(occurrence.end).getTime()
      )
        return;
      drop(occurrence, (zone) => dropFields(range, zone));
    },
    onMoveDays: (occurrence: Occurrence, days: number) => {
      if (days !== 0) drop(occurrence, (zone) => shiftedDays(occurrence, days, data.timeZone, zone));
    },
    onDraw: (range: Range) => {
      void openEvent({
        kind: "new",
        allDay: false,
        start: range.start,
        end: range.end,
        startDate: "",
        endDate: "",
      }).catch((err: unknown) => console.warn("new event", err));
    },
    scopeSheet: changing && (
      <ScopeSheet
        action="change"
        first={changing.event.first ?? false}
        onChoose={(scope) => {
          update({ id: changing.event.id, recurrenceId: changing.event.recurrenceId, scope, fields: changing.fields });
          scopeOpen.current = false;
          setChanging(null);
        }}
        onCancel={() => {
          scopeOpen.current = false;
          setChanging(null);
        }}
      />
    ),
  };
}

function CalendarView({
  data,
  elementRef,
  pendingRef,
  narrow = false,
  onOpen,
}: {
  data: CalendarData;
  elementRef: RefObject<HTMLElement | null>;
  pendingRef: RefObject<(() => boolean) | null>;
  /** A narrow window shows the selected day alone, whatever the view. */
  narrow?: boolean;
  /** Opens the selected occurrence in the event editor. */
  onOpen?: () => void;
}) {
  const ui = useUI();
  const { hasPendingChange, scopeSheet, notifySheet, onMove, onDraw, ...drag } = useCalendarDrag(data);
  useImperativeHandle(pendingRef, () => hasPendingChange);
  const view = narrow ? "day" : ui.calendarView;
  const lines = useMonthLines(elementRef, view === "month");
  const range = viewRange(view, data.date, data.weekStart);
  const days =
    view === "month"
      ? monthGrid(data.date, data.weekStart)
      : Array.from({ length: view === "day" ? 1 : 7 }, (_, index) => addDays(range.from, index));
  const props = {
    ...drag,
    days,
    occurrences: data.occurrences,
    colors: data.colors,
    timeZone: data.timeZone,
    locale: data.locale,
    today: data.today,
    selected: ui.calendarSelected,
    onSelect: (occurrence: CalendarData["occurrences"][number]) =>
      ui.selectOccurrence(
        { eventId: occurrence.eventId, recurrenceId: occurrence.recurrenceId },
        occurrence.allDay ? occurrence.startDate : zoned(occurrence.start, data.timeZone).date,
      ),
    onShowDay: (date: string) => {
      ui.setCalendarDate(date);
      ui.setCalendarView("day");
    },
  };
  // A narrow window has no search field, so it never shows results.
  if (!narrow && ui.calendarSearch !== "")
    return (
      <>
        <SearchResults
          occurrences={data.search.occurrences}
          failed={data.search.failed}
          colors={data.colors}
          timeZone={data.timeZone}
          locale={data.locale}
          now={data.now}
          selected={ui.calendarSelected}
          onSelect={props.onSelect}
          onOpen={() => onOpen?.()}
        />
        {scopeSheet}
        {notifySheet}
      </>
    );
  return (
    <>
      {view === "month" ? (
        <MonthGrid {...props} selectedDate={data.date} lines={lines} onSelectDate={ui.setCalendarDate} />
      ) : (
        <TimeGrid {...props} now={data.now} onMove={onMove} onDraw={onDraw} />
      )}
      {scopeSheet}
      {notifySheet}
    </>
  );
}

interface CalendarModuleProps {
  data: CalendarData;
  resizeSidebar: (delta: number) => void;
  endDrag: () => void;
}

/** CalendarModule shows calendars, occurrences and the selected event. */
export const CalendarModule = forwardRef<CalendarHandle, CalendarModuleProps>(function CalendarModule(props, ref) {
  const ui = useUI();
  const narrow = useNarrow();
  const client = useClient();
  const { track, isBusy, sheet } = useNotify();
  const viewPending = useRef<(() => boolean) | null>(null);
  const sidebar = useRef<HTMLFieldSetElement>(null);
  const view = useRef<HTMLElement>(null);
  const reader = useRef<HTMLElement>(null);
  const [card, setCard] = useState<Omit<ContactCardContainerProps, "onClose"> | null>(null);
  const [deleting, setDeleting] = useState<CalendarEvent | null>(null);
  const data = props.data;
  const { calendarSelected, calendarSelectionCheck, calendarSearch, calendarView, finishCalendarSelectionCheck } = ui;
  useEffect(() => {
    const check = calendarSelectionCheck;
    if (!check || !calendarSelected) return;
    const searching = calendarSearch !== "";
    const changedWeek =
      calendarView === "week" &&
      (check.query !== "" ||
        (check.view === "week" &&
          viewRange("week", check.date || data.today, data.weekStart).from !==
            viewRange("week", data.date, data.weekStart).from));
    if (narrow || !(searching ? calendarSearch !== check.query : changedWeek)) {
      finishCalendarSelectionCheck(check, false);
      return;
    }
    // Only consume this navigation with its own answer, not stale rows or a
    // later calendar.changed refresh. A failed request is not an empty result.
    const answer = searching ? data.search.occurrences : data.rangeReady ? data.occurrences : null;
    if (searching ? data.search.failed : data.rangeFailed) finishCalendarSelectionCheck(check, false);
    else if (answer !== null) {
      finishCalendarSelectionCheck(
        check,
        !answer.some(
          (o) =>
            (searching || o.answer !== "declined") &&
            (eventSelected(o, calendarSelected) ||
              (calendarSelected.recurrenceId === "" && o.eventId === calendarSelected.eventId) ||
              // This Event can give the occurrence a new row ID. A result at
              // the original recurrence slot could be that override, so
              // keep the pane without changing which event it loads.
              (calendarSelected.recurrenceId !== "" &&
                o.recurrenceId === calendarSelected.recurrenceId &&
                (!data.event || o.calendarId === data.event.calendarId))),
        ),
      );
    }
  }, [
    calendarSelected,
    calendarSelectionCheck,
    calendarSearch,
    calendarView,
    data,
    finishCalendarSelectionCheck,
    narrow,
  ]);
  const event = data.event;
  const section = data.sections.find((section) =>
    section.calendars.some((calendar) => calendar.id === event?.calendarId),
  );
  const calendar = section?.calendars.find((calendar) => calendar.id === event?.calendarId);
  const writable = !!event && !!calendar && !calendar.readOnly && !event.readOnly;
  const invitation = !!event?.organizer && !event.organizer.isUser;
  const edit = () => {
    if (!writable || !event) return false;
    void openEvent({ kind: "edit", id: event.id, recurrenceId: event.recurrenceId }, event.summary).catch(
      (err: unknown) => console.warn("edit event", err),
    );
    return true;
  };
  const deleteEvent = (params: CalendarDeleteParams) => {
    void track((ask) =>
      withNotify((notify) => client.calendar.delete({ ...params, ...(notify ? { notify } : {}) }), ask),
    )
      .then((result) => {
        if (result === null) return;
        rememberRestore({ module: "calendar", restoreId: result.restoreId });
        ui.selectOccurrence(null);
      })
      .catch((err: unknown) => console.warn("delete event", err));
  };
  const remove = () => {
    if (!writable || invitation || !event) return false;
    if (event.recurring && event.recurrenceId) setDeleting(event);
    else deleteEvent({ id: event.id });
    return true;
  };
  useImperativeHandle(ref, () => ({
    focus: (pane) => {
      if (pane === "sidebar") sidebar.current?.focus();
      else if (pane === "list") view.current?.focus();
      else reader.current?.focus();
    },
    scroll: (hours) => {
      const scroller = view.current?.querySelector<HTMLElement>(".overflow-y-auto");
      if (scroller) scroller.scrollTop += hours * 48;
    },
    edit,
    remove,
    hasPendingChange: () => isBusy() || viewPending.current?.() === true || deleting !== null,
  }));
  const sidebarList = (
    <CalendarSidebar
      sections={data.sections}
      selected={data.date}
      today={data.today}
      weekStart={data.weekStart}
      busy={data.busy}
      locale={data.locale}
      onSelect={(date) => {
        // A narrow window shows the day picked, not an event picked before.
        if (narrow) ui.selectOccurrence(null);
        ui.setCalendarDate(date);
      }}
      onToggle={(id, enabled) => {
        void client.account
          .setCollection({ id, enabled })
          .catch((err: unknown) => console.warn("calendar visibility", err));
      }}
      onMakeDefault={(id) => {
        void client.account
          .setCollection({ id, isDefault: true })
          .catch((err: unknown) => console.warn("calendar default", err));
      }}
    />
  );
  function eventPaneKey(event: KeyboardEvent<HTMLElement>) {
    ui.setCalendarFocus("reader");
    movePaneControl(event, "a[href], [data-event-person-stop]");
  }
  const eventPane = (
    <EventPane
      event={event}
      calendar={calendar && section ? { ...calendar, account: section.title } : null}
      timeZone={data.timeZone}
      locale={data.locale}
      onEdit={writable ? edit : undefined}
      onDelete={writable && !invitation ? remove : undefined}
      onPerson={(email, name, anchor, keyboard) => {
        const rect = anchor.getBoundingClientRect();
        setCard({
          address: { address: email, name },
          at: { x: rect.left, y: rect.bottom },
          keyboardOpener: keyboard ? anchor : undefined,
        });
      }}
    />
  );
  const focusEventDetails = () => reader.current?.focus({ focusVisible: true });
  const sheets = (
    <>
      {card && (
        <ContactCardContainer
          key={card.address.address}
          {...card}
          focusUpcoming={focusEventDetails}
          onClose={() => setCard(null)}
        />
      )}
      {deleting && (
        <ScopeSheet
          action="delete"
          first={deleting.first ?? false}
          onChoose={(scope) => {
            deleteEvent({ id: deleting.id, recurrenceId: deleting.recurrenceId, scope });
            setDeleting(null);
          }}
          onCancel={() => setDeleting(null)}
        />
      )}
      {sheet}
    </>
  );
  if (narrow) {
    // One pane at a time (docs/specs/ui.md, Narrow windows): the day under
    // its week, with the month and calendars, or the event, over it.
    const pane = calendarPane(ui.calendarsOpen, ui.calendarSelected);
    return (
      <div className="relative flex min-h-0 flex-1 flex-col" data-narrow-pane={pane}>
        <div className="flex min-h-0 flex-1 flex-col" inert={pane !== "day"}>
          <WeekStrip
            selected={data.date}
            today={data.today}
            weekStart={data.weekStart}
            busy={data.busy}
            locale={data.locale}
            onSelect={ui.setCalendarDate}
          />
          <section
            ref={view}
            aria-label="Calendar view"
            tabIndex={-1}
            onFocus={() => ui.setCalendarFocus("list")}
            onClick={() => ui.setCalendarFocus("list")}
            onKeyDown={() => ui.setCalendarFocus("list")}
            className="min-h-0 flex-1 outline-none"
          >
            <CalendarView data={data} elementRef={view} pendingRef={viewPending} narrow />
          </section>
        </div>
        {pane === "calendars" && (
          <fieldset
            ref={sidebar}
            aria-label="Calendars"
            tabIndex={-1}
            onFocus={() => ui.setCalendarFocus("sidebar")}
            className="absolute inset-0 z-10 m-0 overflow-y-auto border-0 bg-sidebar p-0 outline-none"
          >
            {sidebarList}
          </fieldset>
        )}
        {pane === "event" && (
          <section
            ref={reader}
            aria-label="Event details"
            tabIndex={-1}
            onFocus={() => ui.setCalendarFocus("reader")}
            onKeyDown={eventPaneKey}
            className="absolute inset-0 z-10 overflow-y-auto bg-window"
          >
            {eventPane}
          </section>
        )}
        {sheets}
      </div>
    );
  }
  return (
    <div className="flex min-h-0 flex-1">
      {ui.sidebarVisible && (
        <>
          <fieldset
            ref={sidebar}
            aria-label="Calendars"
            tabIndex={-1}
            onFocus={() => ui.setCalendarFocus("sidebar")}
            onClick={() => ui.setCalendarFocus("sidebar")}
            onKeyDown={() => ui.setCalendarFocus("sidebar")}
            className="flex h-full shrink-0 flex-col bg-sidebar outline-none"
            style={{ width: ui.sidebarWidth }}
          >
            <div className="min-h-0 flex-1 overflow-y-auto">{sidebarList}</div>
            <ModuleBar modules={["mail", "calendar", "people", "tasks"]} current={ui.module} onSelect={ui.setModule} />
          </fieldset>
          <Splitter
            orientation="vertical"
            label="Resize sidebar"
            value={panePercent(ui.sidebarWidth)}
            onStart={props.endDrag}
            onMove={props.resizeSidebar}
            onEnd={props.endDrag}
          />
        </>
      )}
      <section
        ref={view}
        aria-label="Calendar view"
        tabIndex={-1}
        onFocus={() => ui.setCalendarFocus("list")}
        onClick={() => ui.setCalendarFocus("list")}
        onKeyDown={() => ui.setCalendarFocus("list")}
        className="h-full min-w-0 flex-1 outline-none"
      >
        <CalendarView data={data} elementRef={view} pendingRef={viewPending} onOpen={edit} />
      </section>
      <section
        ref={reader}
        aria-label="Event details"
        tabIndex={-1}
        onFocus={() => ui.setCalendarFocus("reader")}
        onClick={() => ui.setCalendarFocus("reader")}
        onKeyDown={eventPaneKey}
        className="h-full w-[320px] shrink-0 border-l border-separator"
      >
        {eventPane}
      </section>
      {sheets}
    </div>
  );
});
