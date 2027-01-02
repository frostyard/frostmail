import { Lock } from "lucide-react";
import { type ReactNode, type Ref, useEffectEvent, useId, useLayoutEffect, useRef, useState } from "react";
import { isCalendarDate } from "../../lib/calendarDates";
import { type DraftErrors, type EventDraft, moveStart, validStart } from "../../lib/eventDraft";
import { alarmText, calendarColor, describeRecurrence } from "../../lib/eventText";
import {
  defaultRepeat,
  endOf,
  presetOf,
  presetRule,
  type RepeatEnd,
  type RepeatPreset,
  repeatOf,
  ruleOf,
  withEnd,
} from "../../lib/repeat";
import type { Address } from "../../rpc/gen/api";
import { FIELD } from "../settings/labels";
import { InviteesField } from "./InviteesField";
import { RepeatSheet } from "./RepeatSheet";

/** CalendarChoice names a writable calendar and its account. */
export interface CalendarChoice {
  id: number;
  name: string;
  color: string;
  account: string;
  invites?: boolean;
}

/** EventEditorProps supplies the controlled draft and available choices. */
export interface EventEditorProps {
  draft: EventDraft;
  onChange: (draft: EventDraft) => void;
  errors: DraftErrors;
  calendars: CalendarChoice[];
  zones: string[];
  locale: string;
  readOnly?: boolean;
  invited?: boolean;
  suggest?: (prefix: string) => Promise<Address[]>;
}

/** TIMED_ALERTS lists the timed event alert presets in menu order. */
export const TIMED_ALERTS: [minutes: number, label: string][] = [
  [0, "At time of event"],
  [5, "5 minutes before"],
  [10, "10 minutes before"],
  [15, "15 minutes before"],
  [30, "30 minutes before"],
  [60, "1 hour before"],
  [120, "2 hours before"],
  [1440, "1 day before"],
  [2880, "2 days before"],
  [10080, "1 week before"],
];

/** ALL_DAY_ALERTS lists the all-day event alert presets in menu order. */
export const ALL_DAY_ALERTS: [minutes: number, label: string][] = [
  [-540, "On the day at 9:00 AM"],
  [900, "1 day before at 9:00 AM"],
  [2340, "2 days before at 9:00 AM"],
  [9540, "1 week before at 9:00 AM"],
];

const PRESETS: [Exclude<RepeatPreset, "custom">, string][] = [
  ["never", "Never"],
  ["daily", "Every Day"],
  ["weekdays", "Every Weekday"],
  ["weekly", "Every Week"],
  ["biweekly", "Every 2 Weeks"],
  ["monthly", "Every Month"],
  ["yearly", "Every Year"],
];
const INPUT = `${FIELD} h-8 min-w-0 w-full disabled:opacity-40 aria-invalid:border-flag-1`;
const MESSAGE = "mt-1 text-[12px] leading-4 text-flag-1";

function Row({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="grid min-h-8 grid-cols-[80px_minmax(0,1fr)] items-start gap-x-3">
      <span className="pt-2 text-right text-[12px] leading-4 text-secondary">{label}</span>
      <div>{children}</div>
    </div>
  );
}

type DraftControls = Pick<EventEditorProps, "draft" | "onChange"> & { disabled?: boolean };

function DateRow({
  draft,
  onChange,
  disabled,
  part,
  error,
  rowRef,
}: Omit<DraftControls, "onChange"> & {
  part: "start" | "end";
  error?: string;
  onChange: (date: string, time: string) => void;
  rowRef?: Ref<HTMLDivElement>;
}) {
  const id = useId();
  const label = part === "start" ? "Start" : "End";
  const invalid = { "aria-invalid": Boolean(error), "aria-describedby": error ? id : undefined };
  const date = draft[`${part}Date`];
  const time = draft[`${part}Time`];
  return (
    <Row label={part === "start" ? "Starts" : "Ends"}>
      <div ref={rowRef} className="flex gap-2">
        <input
          aria-label={`${label} date`}
          type="date"
          className={INPUT}
          disabled={disabled}
          {...invalid}
          value={date}
          onChange={(event) => onChange(event.currentTarget.value, time)}
        />
        {!draft.allDay && (
          <input
            aria-label={`${label} time`}
            type="time"
            className={INPUT}
            disabled={disabled}
            {...invalid}
            value={time}
            onChange={(event) => onChange(date, event.currentTarget.value)}
          />
        )}
      </div>
      {error && (
        <p id={id} className={MESSAGE}>
          {error}
        </p>
      )}
    </Row>
  );
}

function newStartEdit(draft: EventDraft) {
  const endOverrides: Partial<Pick<EventDraft, "endDate" | "endTime">> = {};
  return { base: draft, lastRule: draft.rrule, endOverrides };
}

function EventDates({ draft, onChange, disabled, errors }: DraftControls & { errors: DraftErrors }) {
  const row = useRef<HTMLDivElement>(null);
  const startEdit = useRef<ReturnType<typeof newStartEdit> | undefined>(undefined);
  const beginStart = useEffectEvent(() => {
    // Returning to an incomplete start resumes the edit with the same base.
    if (validStart(draft)) startEdit.current = newStartEdit(draft);
  });
  const leaveStart = useEffectEvent(() => {
    if (validStart(draft)) startEdit.current = undefined;
  });
  useLayoutEffect(() => {
    const node = row.current;
    if (!node) return;
    // WebKitGTK can focus a date input without firing focusin.
    node.addEventListener("focus", beginStart, true);
    node.addEventListener("blur", leaveStart, true);
    return () => {
      node.removeEventListener("focus", beginStart, true);
      node.removeEventListener("blur", leaveStart, true);
    };
  }, []);

  const changeStart = (startDate: string, startTime: string) => {
    const focused = row.current?.contains(row.current.ownerDocument.activeElement);
    const edit = (!focused && validStart(draft) ? undefined : startEdit.current) ?? newStartEdit(draft);
    startEdit.current = edit;
    const next = { ...draft, startDate, startTime };
    if (!validStart(next)) {
      onChange(next);
      return;
    }
    // An explicit repeat edit while the start was invalid replaces the rule in the base.
    if (draft.rrule !== edit.lastRule) edit.base = { ...edit.base, rrule: draft.rrule };
    const { endDate, endTime, rrule } = edit.base;
    const moved = moveStart({ ...draft, endDate, endTime, rrule }, startDate, startTime, edit.base);
    edit.lastRule = moved.rrule;
    onChange({ ...moved, ...edit.endOverrides });
  };
  return (
    <>
      <DateRow
        draft={draft}
        disabled={disabled}
        part="start"
        error={errors.start}
        rowRef={row}
        onChange={changeStart}
      />
      <DateRow
        draft={draft}
        disabled={disabled}
        part="end"
        error={errors.end}
        onChange={(endDate, endTime) => {
          const edit = startEdit.current;
          if (edit && !validStart(draft)) {
            if (endDate !== draft.endDate) edit.endOverrides.endDate = endDate;
            if (endTime !== draft.endTime) edit.endOverrides.endTime = endTime;
          }
          onChange({ ...draft, endDate, endTime });
        }}
      />
    </>
  );
}

function EndRepeat({ draft, onChange, disabled }: DraftControls) {
  const end = endOf(draft.rrule, draft.timeZone);
  const change = (value: RepeatEnd) =>
    onChange({ ...draft, rrule: withEnd(draft.rrule, value, draft.allDay, draft.timeZone) });
  return (
    <Row label="End repeat">
      <div className="flex items-center gap-2 text-[13px]">
        <select
          aria-label="End repeat"
          className={INPUT}
          disabled={disabled}
          value={end.kind}
          onChange={(event) =>
            change(
              event.currentTarget.value === "date"
                ? { kind: "date", date: draft.startDate }
                : event.currentTarget.value === "count"
                  ? { kind: "count", count: 10 }
                  : { kind: "never" },
            )
          }
        >
          <option value="never">Never</option>
          <option value="date">On Date</option>
          <option value="count">After</option>
        </select>
        {end.kind === "date" && (
          <input
            aria-label="End repeat date"
            type="date"
            className={INPUT}
            disabled={disabled}
            value={end.date}
            onChange={(event) => {
              if (event.currentTarget.value) change({ kind: "date", date: event.currentTarget.value });
            }}
          />
        )}
        {end.kind === "count" && (
          <>
            <input
              aria-label="Repeat count"
              type="number"
              min={1}
              step={1}
              className={`${INPUT} max-w-20`}
              disabled={disabled}
              value={end.count}
              onChange={(event) => change({ kind: "count", count: Number(event.currentTarget.value) })}
            />
            <span>times</span>
          </>
        )}
      </div>
    </Row>
  );
}

function Alerts({ draft, onChange, disabled }: DraftControls) {
  const presets = draft.allDay ? ALL_DAY_ALERTS : TIMED_ALERTS;
  const next = presets.find(([minutes]) => !draft.alarms.includes(minutes));
  return (
    <Row label="Alerts">
      <div className="space-y-1">
        {draft.alarms.map((alarm, index) => (
          <select
            // biome-ignore lint/suspicious/noArrayIndexKey: An alert's list position is its only identity.
            key={index}
            aria-label={`Alert ${index + 1}`}
            className={INPUT}
            disabled={disabled}
            value={alarm}
            onChange={(event) =>
              onChange({
                ...draft,
                alarms:
                  event.currentTarget.value === "none"
                    ? draft.alarms.filter((_, position) => position !== index)
                    : draft.alarms.map((value, position) =>
                        position === index ? Number(event.currentTarget.value) : value,
                      ),
              })
            }
          >
            <option value="none">None</option>
            {presets.map(([minutes, label]) => (
              <option key={minutes} value={minutes}>
                {label}
              </option>
            ))}
            {!presets.some(([minutes]) => minutes === alarm) && <option value={alarm}>{alarmText(alarm)}</option>}
          </select>
        ))}
        <button
          type="button"
          className="text-[12px] leading-4 text-accent hover:underline disabled:opacity-40"
          disabled={disabled || !next}
          onClick={() => {
            if (next) onChange({ ...draft, alarms: [...draft.alarms, next[0]] });
          }}
        >
          Add Alert
        </button>
      </div>
    </Row>
  );
}

function CalendarSelect({ draft, onChange, disabled, calendars }: DraftControls & { calendars: CalendarChoice[] }) {
  return (
    <Row label="Calendar">
      <select
        aria-label="Calendar"
        className={INPUT}
        disabled={disabled}
        value={draft.calendarId}
        onChange={(event) => onChange({ ...draft, calendarId: Number(event.currentTarget.value) })}
      >
        {[...new Set(calendars.map((calendar) => calendar.account))].map((account) => (
          <optgroup key={account} label={account}>
            {calendars
              .filter((calendar) => calendar.account === account)
              .map((calendar) => (
                <option key={calendar.id} value={calendar.id} style={{ color: calendarColor(calendar.color) }}>
                  ● {calendar.name}
                </option>
              ))}
          </optgroup>
        ))}
      </select>
    </Row>
  );
}

/** EventEditor renders a controlled event draft and its Custom Repeat sheet. */
export function EventEditor({
  draft,
  onChange,
  errors,
  calendars,
  zones,
  locale,
  readOnly,
  invited,
  suggest = async () => [],
}: EventEditorProps) {
  const [repeatOpen, setRepeatOpen] = useState(false);
  const zoneErrorId = useId();
  const disabled = Boolean(readOnly || invited);
  const controls = { draft, onChange, disabled };
  const startDateValid = isCalendarDate(draft.startDate);
  const preset = presetOf(draft.rrule, draft.startDate);
  const availableZones = zones.includes(draft.timeZone) ? zones : [...zones, draft.timeZone];
  const changeRule = (rule: string) =>
    onChange({ ...draft, rrule: withEnd(rule, endOf(draft.rrule, draft.timeZone), draft.allDay, draft.timeZone) });
  return (
    <div className="space-y-2 p-5">
      <input
        aria-label="Title"
        placeholder="New Event"
        className={`${INPUT} text-[17px] leading-[22px] font-semibold`}
        disabled={disabled}
        value={draft.summary}
        onChange={(event) => onChange({ ...draft, summary: event.currentTarget.value })}
      />
      {readOnly && (
        <p className="flex items-center gap-1 text-[12px] leading-4 text-secondary">
          <Lock size={12} aria-hidden="true" />
          Read-only
        </p>
      )}
      <input
        aria-label="Location"
        placeholder="Add Location"
        className={INPUT}
        disabled={disabled}
        value={draft.location}
        onChange={(event) => onChange({ ...draft, location: event.currentTarget.value })}
      />
      <Row label="All-day">
        <input
          aria-label="All-day"
          type="checkbox"
          className="my-2"
          disabled={disabled}
          checked={draft.allDay}
          onChange={(event) => onChange({ ...draft, allDay: event.currentTarget.checked })}
        />
      </Row>
      <EventDates {...controls} errors={errors} />
      {!draft.allDay && (
        <Row label="Time zone">
          <select
            aria-label="Time zone"
            className={INPUT}
            disabled={disabled}
            value={draft.timeZone}
            aria-invalid={Boolean(errors.timeZone)}
            aria-describedby={errors.timeZone ? zoneErrorId : undefined}
            onChange={(event) => onChange({ ...draft, timeZone: event.currentTarget.value })}
          >
            {availableZones.map((zone) => (
              <option key={zone} value={zone}>
                {zone}
              </option>
            ))}
          </select>
          {errors.timeZone && (
            <p id={zoneErrorId} className={MESSAGE}>
              {errors.timeZone}
            </p>
          )}
        </Row>
      )}
      <Row label="Repeat">
        <select
          aria-label="Repeat"
          className={INPUT}
          disabled={disabled}
          value={preset}
          onChange={(event) => {
            const value = event.currentTarget.value;
            if (value === "edit") {
              if (startDateValid) setRepeatOpen(true);
            } else if (value !== "custom") changeRule(presetRule(value as Exclude<RepeatPreset, "custom">));
          }}
        >
          {PRESETS.map(([value, label]) => (
            <option key={value} value={value}>
              {label}
            </option>
          ))}
          {preset === "custom" && <option value="custom">{describeRecurrence(`RRULE:${draft.rrule}`, locale)}</option>}
          <option value="edit">Custom…</option>
        </select>
      </Row>
      {draft.rrule && <EndRepeat {...controls} />}
      <CalendarSelect {...controls} calendars={calendars} />
      <Row label="Invitees">
        <InviteesField
          invitees={draft.invitees ?? []}
          onChange={(invitees) => onChange({ ...draft, invitees })}
          suggest={suggest}
          available={Boolean(calendars.find((calendar) => calendar.id === draft.calendarId)?.invites)}
          disabled={disabled}
        />
        {errors.invitees && <p className={MESSAGE}>{errors.invitees}</p>}
      </Row>
      <Alerts {...controls} disabled={readOnly} />
      <Row label="Show as">
        <select
          aria-label="Show as"
          className={INPUT}
          disabled={disabled}
          value={draft.transparent ? "free" : "busy"}
          onChange={(event) => onChange({ ...draft, transparent: event.currentTarget.value === "free" })}
        >
          <option value="busy">Busy</option>
          <option value="free">Free</option>
        </select>
      </Row>
      <textarea
        aria-label="Notes"
        placeholder="Notes"
        className={`${INPUT} min-h-[120px] py-2`}
        disabled={disabled}
        value={draft.description}
        onChange={(event) => onChange({ ...draft, description: event.currentTarget.value })}
      />
      {repeatOpen && !disabled && startDateValid && (
        <RepeatSheet
          initial={repeatOf(draft.rrule, draft.startDate) ?? defaultRepeat(draft.startDate)}
          start={draft.startDate}
          locale={locale}
          onCancel={() => setRepeatOpen(false)}
          onChoose={(repeat) => {
            changeRule(ruleOf(repeat, draft.startDate));
            setRepeatOpen(false);
          }}
        />
      )}
    </div>
  );
}
