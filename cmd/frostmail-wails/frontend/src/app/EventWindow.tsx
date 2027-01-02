// One event's draft and the requests that save it (docs/specs/pim-ui.md).

import { useCallback, useEffect, useId, useLayoutEffect, useMemo, useRef, useState } from "react";
import { flushSync } from "react-dom";
import { useClient } from "../data/session";
import { type CalendarChoice, EventEditor } from "../features/calendar/EventEditor";
import { useNotify } from "../features/calendar/NotifySheet";
import { ScopeSheet } from "../features/calendar/ScopeSheet";
import { ALERT, BUTTON, PRIMARY_BUTTON } from "../features/settings/labels";
import {
  changedFields,
  draftOf,
  type EventDraft,
  newDraft,
  repeatedTimeShifts,
  sendsInvitees,
  shownFields,
  startInputError,
  validate,
} from "../lib/eventDraft";
import { withNotify } from "../lib/notify";
import type { CalendarEvent, Client, EventFields, EventScope } from "../rpc/gen/api";
import { invoke, isDesktop } from "../shell/core";
import { EVENT_CLOSE, EVENT_QUITTING, eventCloseState, listen } from "../shell/event";
import { CloseButton } from "../shell/WindowButtons";
import { getCurrentWindow } from "../shell/window";
import { Sheet } from "../ui/Sheet";
import type { EditorTarget } from "./openEvent";
import { announceRestore } from "./pimUndo";

interface LoadedEvent {
  event: CalendarEvent | null;
  initial: EventDraft;
  calendars: CalendarChoice[];
  readOnly: boolean;
}

async function loadEvent(client: Client, target: EditorTarget, appZone: string): Promise<LoadedEvent> {
  const [accounts, collections] = await Promise.all([
    client.account.list(),
    client.account.collections({ kind: "calendar" }),
  ]);
  const writable = collections.filter(
    (calendar) => !calendar.readOnly && accounts.some((a) => a.id === calendar.accountId && !a.readOnly),
  );
  const choice = (calendar: (typeof collections)[number]): CalendarChoice => ({
    id: calendar.id,
    name: calendar.name,
    color: calendar.color,
    invites: calendar.invites,
    account: accounts.find((a) => a.id === calendar.accountId)?.email ?? "",
  });
  if (target.kind === "new") {
    const calendarId = target.calendarId ?? writable.find((c) => c.isDefault)?.id ?? writable[0]?.id;
    if (calendarId === undefined) throw new Error("No writable calendar is available.");
    return {
      event: null,
      initial: newDraft(target, calendarId, appZone),
      calendars: writable.map(choice),
      readOnly: false,
    };
  }
  const event = await client.calendar.event({
    id: target.id,
    ...(target.recurrenceId ? { recurrenceId: target.recurrenceId } : {}),
  });
  const readOnly = event.readOnly || !writable.some((c) => c.id === event.calendarId);
  const initial = draftOf(event, appZone);
  const ownCalendar = collections.filter((c) => c.id === event.calendarId);
  const staysInCalendar = (initial.invitees?.length ?? 0) > 0 && ownCalendar.some((c) => c.invites);
  return {
    event,
    initial,
    calendars: (readOnly || staysInCalendar ? ownCalendar : writable).map(choice),
    readOnly,
  };
}

function message(error: unknown): string {
  return error instanceof Error ? error.message : String(error);
}

function closeWindow(): void {
  if (isDesktop()) void getCurrentWindow().close();
  else window.close();
}

/** EventWindow loads and edits its target's event. */
export function EventWindow({ target }: { target: EditorTarget }) {
  const client = useClient();
  const appZone = Intl.DateTimeFormat().resolvedOptions().timeZone;
  const [loaded, setLoaded] = useState<LoadedEvent | null>(null);
  const [failure, setFailure] = useState("");
  useEffect(() => {
    let live = true;
    setLoaded(null);
    setFailure("");
    void loadEvent(client, target, appZone)
      .then((value) => live && setLoaded(value))
      .catch((error: unknown) => live && setFailure(message(error)));
    return () => {
      live = false;
    };
  }, [client, target, appZone]);
  if (!loaded) {
    return (
      <div className="flex h-full flex-col bg-window text-primary">
        <TitleStrip title="New Event" onClose={closeWindow} />
        <div className="p-5">
          {failure ? (
            <p role="alert" className={ALERT}>
              {failure}
            </p>
          ) : (
            "Loading…"
          )}
        </div>
      </div>
    );
  }
  return <LoadedEditor client={client} loaded={loaded} appZone={appZone} />;
}

function TitleStrip({ title, onClose, busy }: { title: string; onClose: () => void; busy?: boolean }) {
  // Keep the window title in sync with the editor before the updated form is visible.
  useLayoutEffect(() => {
    if (isDesktop()) void getCurrentWindow().setTitle(title);
    else document.title = title;
  }, [title]);
  return (
    <div data-drag-region className="flex h-8 shrink-0 items-center gap-2 border-b border-separator px-3">
      <span data-drag-region className="min-w-0 flex-1 truncate text-[13px] font-semibold">
        {title}
      </span>
      <CloseButton onClose={onClose} disabled={busy} className="text-secondary disabled:opacity-40" />
    </div>
  );
}

function closeError(err: unknown) {
  console.warn("event window close", err);
}

function LoadedEditor({ client, loaded, appZone }: { client: Client; loaded: LoadedEvent; appZone: string }) {
  const { ask, sheet } = useNotify();
  const { event, initial, calendars, readOnly } = loaded;
  const [draft, setDraft] = useState(initial);
  const [showStartError, setShowStartError] = useState(false);
  const [busy, setBusy] = useState(false);
  const writing = useRef(false);
  const finished = useRef(false);
  const quitID = useRef<number | null>(null);
  const [failure, setFailure] = useState("");
  const [closing, setClosing] = useState(false);
  const [scopeAction, setScopeAction] = useState<"change" | "delete" | null>(null);
  const [timeWarning, setTimeWarning] = useState<{ fields: EventFields; times: string } | null>(null);
  const modal = closing || scopeAction !== null || timeWarning !== null || busy;
  // Remember the editor field before the first sheet, not a control in a sheet it replaces.
  const returnFocus = useRef<HTMLElement | null>(null);
  const rememberFocus = useCallback(() => {
    const active = document.activeElement;
    returnFocus.current = active instanceof HTMLElement ? active : null;
  }, []);
  useLayoutEffect(() => {
    if (modal) return;
    returnFocus.current?.focus();
    returnFocus.current = null;
  }, [modal]);
  const title = draft.summary || "New Event";
  const errors = validate(draft);
  const missingStart = startInputError(draft);
  const invalid = Object.keys(errors).length > 0;
  const invited = Boolean(event?.organizer && !event.organizer.isUser);
  const original = event ? initial : null;
  const cannotInvite = sendsInvitees(original, draft) && !calendars.find((c) => c.id === draft.calendarId)?.invites;
  const cannotSave = invalid || cannotInvite;
  const canReportMissingStart = missingStart !== undefined && !errors.invitees && !cannotInvite;
  const saveDisabled = busy || (cannotSave && !canReportMissingStart);
  // An invalid draft still counts as an edit, but cannot be converted to RPC fields yet.
  const dirty = !readOnly && (invalid || Object.keys(changedFields(initial, draft)).length > 0);
  const zones = useMemo(
    () => [...new Set([appZone, ...(event?.timeZone ? [event.timeZone] : []), ...Intl.supportedValuesOf("timeZone")])],
    [appZone, event?.timeZone],
  );
  const finish = useCallback(() => {
    if (finished.current) return;
    if (isDesktop()) {
      finished.current = true;
      void eventCloseState("finish").catch(closeError);
    } else closeWindow();
  }, []);
  const keep = useCallback(() => {
    setClosing(false);
    if (!isDesktop()) return;
    void eventCloseState("keep").catch(closeError);
    const id = quitID.current;
    if (id !== null) {
      quitID.current = null;
      void invoke("event_quit_state", { id, state: "keep" }).catch(closeError);
    }
  }, []);
  const close = useCallback(() => {
    if (finished.current) return false;
    if (writing.current || dirty) {
      if (!modal) rememberFocus();
      setScopeAction(null);
      setTimeWarning(null);
      setClosing(true);
      return true;
    }
    finish();
    return false;
  }, [dirty, finish, modal, rememberFocus]);

  // Register once: an edit updates the decision without unwatching the window.
  const requestClose = useRef(close);
  useLayoutEffect(() => {
    requestClose.current = close;
  }, [close]);
  const settleClose = useCallback(() => {
    // Add Invitee commits on blur; restore focus and read the close decision after React applies that edit.
    const active = document.activeElement;
    if (active instanceof HTMLElement) {
      flushSync(() => active.blur());
      if (active.isConnected) active.focus();
    }
    return requestClose.current();
  }, []);
  useLayoutEffect(() => {
    if (!isDesktop()) return;
    let live = true;
    let lastQuit: number | null = null;
    const off = [
      listen<{ id: number }>(EVENT_CLOSE, ({ payload }) => {
        if (!live) return;
        void eventCloseState(payload.id).catch(closeError);
        settleClose();
      }),
      listen<number>(EVENT_QUITTING, ({ payload: id }) => {
        if (!live) return;
        let state = "ack";
        if (lastQuit !== id) {
          lastQuit = id;
          quitID.current = id;
          if (settleClose()) state = "ask";
        }
        void invoke("event_quit_state", { id, state }).catch(closeError);
      }),
    ];
    // Wails registers each listener synchronously, before listen returns its promise.
    void eventCloseState("watch").catch(closeError);
    return () => {
      live = false;
      for (const cleanup of off) void cleanup.then((stop) => stop());
      void eventCloseState("unwatch").catch(closeError);
    };
  }, [settleClose]);
  useEffect(() => {
    const onKey = (key: KeyboardEvent) => {
      if (key.key !== "Escape" || key.defaultPrevented) return;
      key.preventDefault();
      if (timeWarning) {
        setTimeWarning(null);
        keep();
      } else if (scopeAction) {
        setScopeAction(null);
        keep();
      } else if (closing) keep();
      else if (!writing.current) settleClose();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [closing, keep, scopeAction, settleClose, timeWarning]);

  const perform = async (action: "change" | "delete", scope?: EventScope, confirmedFields?: EventFields) => {
    if (writing.current || finished.current || readOnly || (action === "change" && cannotSave)) return;
    if (action === "delete" && (!event || invited)) return;
    const fields = confirmedFields ?? (action === "change" ? changedFields(original, draft) : {});
    if (event && !confirmedFields) {
      const times = repeatedTimeShifts(event, initial, draft, fields);
      if (times.length > 0) {
        setTimeWarning({ fields, times: times.join(" and ") });
        return;
      }
    }
    setTimeWarning(null);
    writing.current = true;
    setBusy(true);
    setFailure("");
    setScopeAction(null);
    try {
      const occurrence =
        event?.recurring && event.recurrenceId && scope ? { recurrenceId: event.recurrenceId, scope } : {};
      const result = await withNotify((notify) => {
        const notification = notify ? { notify } : {};
        if (action === "delete" && event)
          return client.calendar.delete({ id: event.id, ...occurrence, ...notification });
        return event
          ? client.calendar.update({
              id: event.id,
              ...occurrence,
              fields,
              shown: shownFields(event, fields),
              ...notification,
            })
          : client.calendar.create({ calendarId: draft.calendarId, fields, ...notification });
      }, ask);
      if (result === null) {
        keep();
        return;
      }
      await announceRestore({ module: "calendar", restoreId: result.restoreId }).catch((err: unknown) =>
        console.warn("announce event restore", err),
      );
      finish();
    } catch (error) {
      setFailure(message(error));
      keep();
    } finally {
      writing.current = false;
      setBusy(false);
    }
  };
  const request = (action: "change" | "delete") => {
    if (timeWarning || writing.current || finished.current || readOnly) return;
    if (action === "change" && cannotSave) {
      if (canReportMissingStart) {
        setShowStartError(true);
        if (closing) keep();
      }
      return;
    }
    if (action === "delete" && invited) return;
    if (!modal) rememberFocus();
    setClosing(false);
    if (action === "change" && event && !dirty) {
      finish();
    } else if (event?.recurring && event.recurrenceId) {
      setScopeAction(action);
    } else {
      void perform(action);
    }
  };

  return (
    <div className="flex h-full flex-col bg-window text-primary" inert={timeWarning !== null}>
      <TitleStrip title={title} onClose={() => !writing.current && close()} busy={busy} />
      <form
        className="flex min-h-0 flex-1 flex-col"
        noValidate={missingStart !== undefined}
        onSubmit={(submit) => {
          submit.preventDefault();
          request("change");
        }}
      >
        <div className="min-h-0 flex-1 overflow-y-auto">
          <fieldset disabled={busy}>
            <EventEditor
              draft={draft}
              onChange={(next) => {
                if (
                  next.startDate !== draft.startDate ||
                  next.startTime !== draft.startTime ||
                  next.allDay !== draft.allDay
                ) {
                  setShowStartError(false);
                }
                setDraft(next);
              }}
              errors={missingStart && !showStartError ? { ...errors, start: undefined } : errors}
              calendars={calendars}
              zones={zones}
              locale={navigator.language}
              readOnly={readOnly}
              invited={invited}
              suggest={(prefix) => client.address.suggest({ prefix, limit: 8 })}
            />
          </fieldset>
          {failure && (
            <p role="alert" className={`${ALERT} mx-5 mb-4`}>
              {failure}
            </p>
          )}
        </div>
        <footer className="flex shrink-0 items-center gap-2 border-t border-separator p-5">
          {event && !readOnly && !invited && (
            <button
              type="button"
              disabled={busy}
              className="text-[13px] leading-4 text-flag-1 disabled:opacity-40"
              onClick={() => request("delete")}
            >
              Delete Event
            </button>
          )}
          <div className="ml-auto flex gap-2">
            {readOnly ? (
              <button type="button" className={BUTTON} onClick={close}>
                Close
              </button>
            ) : (
              <>
                <button type="button" className={BUTTON} disabled={busy} onClick={close}>
                  Cancel
                </button>
                <button type="submit" className={PRIMARY_BUTTON} disabled={saveDisabled}>
                  Save
                </button>
              </>
            )}
          </div>
        </footer>
      </form>
      {scopeAction && (
        <ScopeSheet
          action={scopeAction}
          first={event?.first ?? false}
          onChoose={(scope) => void perform(scopeAction, scope)}
          onCancel={() => {
            setScopeAction(null);
            keep();
          }}
        />
      )}
      {closing && !sheet && (
        <CloseSheet
          title={title}
          busy={busy}
          canSave={!saveDisabled}
          onSave={() => request("change")}
          onDiscard={() => !writing.current && finish()}
          onCancel={keep}
        />
      )}
      {sheet}
      {timeWarning && (
        <Sheet
          portal
          title="The clocks go back"
          role="alertdialog"
          description={`Saving will move the ${timeWarning.times} to the other occurrence of the same clock time.`}
          width={420}
          showClose={false}
          closeOnOverlay={false}
          initialFocus="first"
          onClose={() => {
            setTimeWarning(null);
            keep();
          }}
        >
          <div className="flex justify-end gap-2">
            <button
              type="button"
              className={BUTTON}
              onClick={() => {
                setTimeWarning(null);
                keep();
              }}
            >
              Back
            </button>
            <button
              type="button"
              className={PRIMARY_BUTTON}
              onClick={() => void perform("change", undefined, timeWarning.fields)}
            >
              Save Anyway
            </button>
          </div>
        </Sheet>
      )}
    </div>
  );
}

function CloseSheet({
  title,
  busy,
  canSave,
  onSave,
  onDiscard,
  onCancel,
}: {
  title: string;
  busy: boolean;
  canSave: boolean;
  onSave: () => void;
  onDiscard: () => void;
  onCancel: () => void;
}) {
  const titleId = useId();
  const dialog = useRef<HTMLDivElement>(null);
  const takeFocus = useCallback(() => {
    const root = dialog.current;
    if (root && !root.contains(document.activeElement)) {
      root.querySelector<HTMLButtonElement>("button:not(:disabled)")?.focus();
    }
  }, []);
  // Take the next key at commit, and take focus back if the replaced sheet
  // restores its opener during passive cleanup.
  useLayoutEffect(takeFocus, [takeFocus]);
  useEffect(takeFocus, [takeFocus]);
  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-window/60">
      <div
        ref={dialog}
        role="dialog"
        aria-modal="true"
        aria-labelledby={titleId}
        tabIndex={-1}
        className="w-[420px] max-h-[90vh] overflow-y-auto rounded-[10px] border border-separator bg-window p-5 outline-none"
        onKeyDown={(key) => {
          key.stopPropagation();
          if (key.key === "Escape") {
            key.preventDefault();
            onCancel();
          } else if (key.key === "Tab") {
            const controls = Array.from(key.currentTarget.querySelectorAll<HTMLButtonElement>("button:not(:disabled)"));
            const index = controls.indexOf(document.activeElement as HTMLButtonElement);
            key.preventDefault();
            controls[(index + (key.shiftKey ? controls.length - 1 : 1)) % controls.length]?.focus();
          }
        }}
        onKeyUp={(key) => key.stopPropagation()}
      >
        <h2 id={titleId} className="mb-4 text-[13px] font-semibold">
          Save changes to "{title}"?
        </h2>
        {busy && (
          <p role="status" className="mb-4 text-[13px]">
            An event change is in progress.
          </p>
        )}
        <div className="flex flex-col items-end gap-2">
          <button type="button" className={PRIMARY_BUTTON} disabled={!canSave} onClick={onSave}>
            Save
          </button>
          <button type="button" className={BUTTON} disabled={busy} onClick={onDiscard}>
            Don't Save
          </button>
          <button type="button" className={BUTTON} onClick={onCancel}>
            Cancel
          </button>
        </div>
      </div>
    </div>
  );
}
