// Calendar's search and detail selection in the window (docs/specs/pim-ui.md).
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { Session } from "../data/session";
import { useUI } from "../data/stores";
import { type CalendarEventParams, Client, type Occurrence } from "../rpc/gen/api";
import { mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { senderName } from "../testing/names";
import { MainWindow } from "./MainWindow";
import { openOccurrenceInMain } from "./reminders";

// The fixture's week is October 4–10, 2026 (UTC), which the tests' own
// clock has passed, so every result is under Earlier, the latest first.
// Team sync is a series the user organizes, daily at 10:00 from Tuesday.
async function setup({ invitation, todoBar }: { invitation?: number; todoBar?: boolean } = {}) {
  const data = mockData({ inbox: 5, now: new Date("2026-10-08T12:00:00Z"), invitation: invitation !== undefined });
  const invite = data.calendar?.invitations?.[0];
  if (invite && invitation !== undefined) invite.eventId = invitation;
  if (todoBar) useUI.getState().toggleTodoBar();
  const mock = new MockTransport(data);
  const client = new Client(mock);
  await client.calendar.create({
    fields: {
      summary: "Team sync",
      location: "Room 9",
      allDay: false,
      start: "2026-10-06T10:00:00.000Z",
      end: "2026-10-06T10:30:00.000Z",
      timeZone: "UTC",
      rrule: "FREQ=DAILY;COUNT=3",
    },
  });
  if (todoBar) {
    const soon = Date.now() + 60_000;
    await client.calendar.create({
      fields: {
        summary: "To-Do follow-up",
        allDay: false,
        start: new Date(soon).toISOString(),
        end: new Date(soon + 3_600_000).toISOString(),
        timeZone: "UTC",
      },
    });
  }
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>connecting</div>}>
      <MainWindow />
    </Session>,
  );
  await screen.findByRole("tree", { name: "Mailboxes" });
  fireEvent.keyDown(window, { key: "2", ctrlKey: true });
  await screen.findByRole("group", { name: "Thursday, October 8, 2026" });
  const calls = (method: string) => mock.calls.filter((c) => c.method === method);
  return { calls, client, data, invite, mock };
}

const field = () => screen.getByRole("searchbox", { name: "Search" }) as HTMLInputElement;
const pane = () => within(screen.getByRole("region", { name: "Event details" }));
// Intl puts thin and narrow no-break spaces in ranges and before AM/PM.
const norm = (text: string | null) => (text ?? "").replace(/[\u2009\u202f]/g, " ");
const names = () => screen.getAllByRole("option").map((o) => norm(o.getAttribute("aria-label")));

async function search(text: string) {
  fireEvent.keyDown(window, { key: "f", ctrlKey: true, altKey: true });
  fireEvent.change(field(), { target: { value: text } });
  fireEvent.keyDown(field(), { key: "Enter" });
  await screen.findByRole("listbox", { name: "Search results" });
}

beforeEach(() => {
  useUI.setState(useUI.getInitialState());
  useUI.setState({ calendarDate: "2026-10-08" });
});

afterEach(() => {
  vi.restoreAllMocks();
});

describe("Calendar search", () => {
  it("opens the field with Ctrl+Alt+F and from the toolbar, with the keyboard in it", async () => {
    await setup();
    expect(screen.queryByRole("searchbox")).toBeNull();
    fireEvent.keyDown(window, { key: "f", ctrlKey: true, altKey: true });
    expect(field().placeholder).toBe("Search Events");
    expect(document.activeElement).toBe(field());
    expect(screen.queryByRole("button", { name: "Today" })).toBeNull();

    // Left empty, it closes; Escape closes it too.
    fireEvent.blur(field());
    expect(screen.queryByRole("searchbox")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Search Events" }));
    expect(document.activeElement).toBe(field());
    fireEvent.keyDown(field(), { key: "Escape" });
    expect(screen.queryByRole("searchbox")).toBeNull();
    expect(screen.getByRole("button", { name: "Today" })).toBeTruthy();
  });

  it("asks maild in the app's zone and lists the results in the view's place", async () => {
    const { calls } = await setup();
    await search("  team SYNC ");
    expect(calls("calendar.search").at(-1)?.params).toEqual({
      query: "team SYNC",
      timeZone: Intl.DateTimeFormat().resolvedOptions().timeZone,
    });
    expect(names()).toEqual([
      "Team sync, Thu, Oct 8, 2026 · 10:00 – 10:30 AM · Room 9",
      "Team sync, Wed, Oct 7, 2026 · 10:00 – 10:30 AM · Room 9",
      "Team sync, Tue, Oct 6, 2026 · 10:00 – 10:30 AM · Room 9",
    ]);
    expect(screen.getByText("Earlier")).toBeTruthy();
    expect(screen.getByText("Search Results")).toBeTruthy();
    expect(screen.getByText("3 results")).toBeTruthy();
    expect(screen.queryByRole("group", { name: "Thursday, October 8, 2026" })).toBeNull();
    // Blurring a field that holds a query keeps the search.
    fireEvent.blur(field());
    expect(screen.getByRole("listbox")).toBeTruthy();
  });

  it("finds an event by a person and by its notes, and says when nothing matches", async () => {
    await setup();
    await search("carmen");
    expect(new Set(names().map((name) => name?.split(",")[0]))).toEqual(new Set(["Standup", "Design review"]));
    fireEvent.change(field(), { target: { value: "screenshots" } });
    fireEvent.keyDown(field(), { key: "Enter" });
    await waitFor(() => expect(names()).toEqual(["Design review, Thu, Oct 8, 2026 · 2:00 – 3:30 PM · Studio B"]));
    expect(screen.getByText("1 result")).toBeTruthy();
    fireEvent.change(field(), { target: { value: "zeppelin" } });
    fireEvent.keyDown(field(), { key: "Enter" });
    await screen.findByText("No Results");
    expect(screen.getByText("0 results")).toBeTruthy();
  });

  it("selects a result's occurrence and day, moves with the arrows, and opens the editor on Enter", async () => {
    await setup();
    await search("team sync");
    fireEvent.click(screen.getByRole("option", { name: /Wed, Oct 7/ }));
    await pane().findByRole("heading", { name: "Team sync" });
    expect(useUI.getState().calendarDate).toBe("2026-10-07");
    const list = screen.getByRole("listbox");
    fireEvent.keyDown(list, { key: "ArrowDown" });
    expect(useUI.getState().calendarDate).toBe("2026-10-06");
    await waitFor(() => expect(pane().getByText(/October 6, 2026/)).toBeTruthy());
    // This test uses the browser fallback for opening the editor.
    const opened = vi.spyOn(window, "open").mockReturnValue(null);
    fireEvent.keyDown(list, { key: "Enter" });
    await waitFor(() => expect(opened).toHaveBeenCalled());
    expect(String(opened.mock.calls[0]?.[0])).toMatch(/#\/event\/\d+\?recurrenceId=/);
    opened.mockRestore();
  });

  it("returns to the view on the selected day with Escape, then clears the selection", async () => {
    await setup();
    await search("team sync");
    fireEvent.click(screen.getByRole("option", { name: /Tue, Oct 6/ }));
    await pane().findByRole("heading", { name: "Team sync" });
    fireEvent.keyDown(window, { key: "Escape" });
    await screen.findByRole("group", { name: "Tuesday, October 6, 2026" });
    expect(screen.queryByRole("searchbox")).toBeNull();
    expect(useUI.getState().calendarSelected).not.toBeNull();
    expect(useUI.getState().calendarSearch).toBe("");
    fireEvent.keyDown(window, { key: "Escape" });
    expect(useUI.getState().calendarSelected).toBeNull();
  });

  it("clears the event details when the shown search results omit the selection", async () => {
    await setup();
    await search("team sync");
    fireEvent.click(screen.getByRole("option", { name: /Wed, Oct 7/ }));
    await pane().findByRole("heading", { name: "Team sync" });

    fireEvent.change(field(), { target: { value: "room 9" } });
    fireEvent.keyDown(field(), { key: "Enter" });
    await waitFor(() => expect(screen.getByRole("option", { name: /Wed, Oct 7/, selected: true })).toBeTruthy());
    expect(pane().getByRole("heading", { name: "Team sync" })).toBeTruthy();

    fireEvent.change(field(), { target: { value: "lunch" } });
    fireEvent.keyDown(field(), { key: "Enter" });
    await screen.findByRole("option", { name: /^Lunch with Ann/ });
    await pane().findByText("No Event Selected");
    expect(useUI.getState().calendarSelected).toBeNull();
  });

  it("clears the event details when paging to a week with only other occurrences of the series", async () => {
    await setup();
    const thursday = within(screen.getByRole("group", { name: "Thursday, October 8, 2026" }));
    fireEvent.click(await thursday.findByRole("button", { name: /^Standup/ }));
    await pane().findByRole("heading", { name: "Standup" });

    fireEvent.click(screen.getByRole("button", { name: "Next Week" }));
    const nextThursday = within(await screen.findByRole("group", { name: "Thursday, October 15, 2026" }));
    await nextThursday.findByRole("button", { name: /^Standup/ });
    await pane().findByText("No Event Selected");
    expect(useUI.getState().calendarSelected).toBeNull();
  });

  it("keeps the details when a refresh removes the event from the shown week", async () => {
    const { client } = await setup();
    fireEvent.click(await screen.findByRole("button", { name: /^Lunch with Ann/ }));
    await pane().findByRole("heading", { name: "Lunch with Ann" });

    await act(async () => {
      await client.calendar.respond({ eventId: 303, answer: "declined" });
    });
    await waitFor(() => expect(screen.queryByRole("button", { name: /^Lunch with Ann/ })).toBeNull());
    expect(pane().getByRole("heading", { name: "Lunch with Ann" })).toBeTruthy();
    expect(useUI.getState().calendarSelected).toEqual({ eventId: 303, recurrenceId: "" });
  });

  it("asks again when the calendar changes", async () => {
    const { client, calls } = await setup();
    await search("lunch");
    expect(names()).toHaveLength(1);
    const before = calls("calendar.search").length;
    await act(async () => {
      await client.calendar.delete({ id: 303 });
    });
    await screen.findByText("No Results");
    expect(calls("calendar.search").length).toBeGreaterThan(before);
  });
});

describe("explicit openings and edits", () => {
  it.each([
    { name: "a recurring invitation", id: 301, summary: "Standup", query: "", declined: false },
    { name: "a declined invitation", id: 303, summary: "Lunch with Ann", query: "", declined: true },
    {
      name: "an invitation outside the open search",
      id: 303,
      summary: "Lunch with Ann",
      query: "standup",
      declined: false,
    },
  ])("opens $name from Mail", async ({ id, summary, query, declined }) => {
    const { invite, client } = await setup({ invitation: id });
    if (!invite) throw new Error("missing invitation fixture");
    if (declined)
      await act(async () => {
        await client.calendar.respond({ eventId: id, answer: "declined" });
      });
    if (query) await search(query);
    fireEvent.keyDown(window, { key: "1", ctrlKey: true });
    act(() => useUI.getState().select([invite.messageId], invite.messageId));
    const card = within(await screen.findByRole("region", { name: "Invitation" }));
    fireEvent.click(card.getByRole("button", { name: "Show in Calendar" }));
    if (query) await screen.findByRole("listbox", { name: "Search results" });
    else await screen.findAllByRole("button", { name: /^Standup/ });
    expect(await pane().findByRole("heading", { name: summary })).toBeTruthy();
    expect(useUI.getState().calendarSelected).toEqual({ eventId: id, recurrenceId: "" });
    expect(useUI.getState().calendarSearch).toBe(query);
    if (declined) expect(screen.queryByRole("button", { name: /^Lunch with Ann/ })).toBeNull();
  });

  it("opens a reminder outside an open search, even while the search is loading", async () => {
    const { mock } = await setup();
    const call = mock.call.bind(mock);
    let finishSearch: () => void = () => {};
    const held = new Promise<void>((resolve) => {
      finishSearch = resolve;
    });
    vi.spyOn(mock, "call").mockImplementation(async (method, params) => {
      if (method === "calendar.search" && (params as { query: string }).query === "standup") await held;
      return call(method, params);
    });
    try {
      await search("lunch");
      fireEvent.click(screen.getByRole("option", { name: /^Lunch with Ann/ }));
      await pane().findByRole("heading", { name: "Lunch with Ann" });
      fireEvent.change(field(), { target: { value: "standup" } });
      fireEvent.keyDown(field(), { key: "Enter" });
      expect(pane().getByRole("heading", { name: "Lunch with Ann" })).toBeTruthy();
      await act(() => openOccurrenceInMain({ eventId: 302, recurrenceId: "", date: "2026-10-08" }));
      await pane().findByRole("heading", { name: "Design review" });
    } finally {
      finishSearch();
    }
    await screen.findByRole("listbox", { name: "Search results" });
    expect(pane().getByRole("heading", { name: "Design review" })).toBeTruthy();
  });

  it("opens a To-Do Bar event outside the open search", async () => {
    await setup({ todoBar: true });
    await search("standup");
    fireEvent.keyDown(window, { key: "1", ctrlKey: true });
    const bar = within(await screen.findByRole("complementary", { name: "To-Do Bar" }));
    fireEvent.click(await bar.findByRole("button", { name: /^To-Do follow-up/ }));
    await screen.findByRole("listbox", { name: "Search results" });
    await pane().findByRole("heading", { name: "To-Do follow-up" });
    fireEvent.change(field(), { target: { value: "lunch" } });
    fireEvent.keyDown(field(), { key: "Enter" });
    await screen.findByRole("option", { name: /^Lunch with Ann/ });
    await pane().findByText("No Event Selected");
  });

  it.each(["contact card", "person pane"])("opens an event outside the open search from the %s", async (source) => {
    const { data } = await setup();
    await search("standup");
    let upcoming: HTMLElement;
    if (source === "contact card") {
      fireEvent.keyDown(window, { key: "1", ctrlKey: true });
      const ann = data.messages.find((m) => m.summary.from.address === "ann.smith@northwind.test")?.summary;
      if (!ann) throw new Error("missing message from Ann");
      act(() => useUI.getState().select([ann.id], ann.id));
      const [sender] = await screen.findAllByRole("button", { name: senderName(ann.from.address) });
      fireEvent.click(sender as HTMLElement);
      const card = within(await screen.findByRole("dialog", { name: "Ann Smith" }));
      upcoming = await card.findByRole("region", { name: "Upcoming" });
    } else {
      fireEvent.keyDown(window, { key: "3", ctrlKey: true });
      const contacts = within(await screen.findByRole("listbox", { name: "Contacts" }));
      fireEvent.click(await contacts.findByRole("option", { name: /Ann Smith/ }));
      upcoming = await screen.findByRole("region", { name: "Upcoming" });
    }
    fireEvent.click(within(upcoming).getByRole("button", { name: /^Lunch with Ann, / }));
    await screen.findByRole("listbox", { name: "Search results" });
    expect(await pane().findByRole("heading", { name: "Lunch with Ann" })).toBeTruthy();
  });

  it("keeps the details while browsing after a This Event edit gives the occurrence a new ID", async () => {
    const { client, mock } = await setup();
    const thursday = within(screen.getByRole("group", { name: "Thursday, October 8, 2026" }));
    fireEvent.click(await thursday.findByRole("button", { name: /^Team sync/ }));
    await pane().findByRole("heading", { name: "Team sync" });
    const key = useUI.getState().calendarSelected;
    if (!key?.recurrenceId) throw new Error("expected a selected occurrence");
    const original = await client.calendar.event({ id: key.eventId, recurrenceId: key.recurrenceId });
    const call = mock.call.bind(mock);
    // maild lists the override under its own row ID but still returns the
    // master occurrence when calendar.event is asked for the old ID.
    const overrideId = 999;
    vi.spyOn(mock, "call").mockImplementation(async <T,>(method: string, params: unknown): Promise<T> => {
      const result = await call<T>(method, params);
      if (method === "calendar.event") {
        const event = params as CalendarEventParams;
        if (event.id === key.eventId && event.recurrenceId === key.recurrenceId) return original as T;
      }
      if (method !== "calendar.range" && method !== "calendar.search") return result;
      return (result as Occurrence[]).map((o) =>
        o.eventId === key.eventId && o.recurrenceId === key.recurrenceId && o.summary === "Edited Team sync"
          ? { ...o, eventId: overrideId }
          : o,
      ) as T;
    });
    await act(async () => {
      await client.calendar.update({
        id: key.eventId,
        recurrenceId: key.recurrenceId,
        scope: "this",
        fields: { summary: "Edited Team sync" },
      });
    });
    await thursday.findByRole("button", { name: /^Edited Team sync/ });
    expect(pane().getByRole("heading", { name: "Team sync" })).toBeTruthy();

    await search("team sync");
    await screen.findByRole("option", { name: /^Edited Team sync/ });
    expect(pane().getByRole("heading", { name: "Team sync" })).toBeTruthy();

    fireEvent.change(field(), { target: { value: "team sync room 9" } });
    fireEvent.keyDown(field(), { key: "Enter" });
    await screen.findByRole("option", { name: /^Edited Team sync/ });
    expect(pane().getByRole("heading", { name: "Team sync" })).toBeTruthy();

    fireEvent.keyDown(field(), { key: "Escape" });
    await screen.findByRole("button", { name: /^Edited Team sync/ });
    expect(pane().getByRole("heading", { name: "Team sync" })).toBeTruthy();
    expect(useUI.getState().calendarSelected).toEqual(key);
  });
});
