import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { Session } from "../data/session";
import { Client, type EventFields } from "../rpc/gen/api";
import { mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { EventWindow } from "./EventWindow";

const ny = "America/New_York";
const secondStart = "2027-11-07T06:30:00.000Z";
const firstStart = "2027-11-07T05:30:00.000Z";
const originalEnd = "2027-11-07T07:30:00.000Z";
const newEnd = "2027-11-07T07:45:00.000Z";
const warningTitle = "The clocks go back";

async function setup(fields: EventFields = {}, recurrenceId = "") {
  const mock = new MockTransport(mockData({ inbox: 5, now: new Date(secondStart) }));
  const client = new Client(mock);
  const { event } = await client.calendar.create({
    fields: {
      summary: "Meeting",
      allDay: false,
      start: secondStart,
      end: originalEnd,
      timeZone: ny,
      ...fields,
    },
  });
  if (!event) throw new Error("missing fixture event");
  // Assert timing writes at the RPC boundary. The mock normalizes its time
  // fields before comparing `shown`, which makes it reject valid timing bundles.
  const call = mock.call.bind(mock);
  vi.spyOn(mock, "call").mockImplementation(<T,>(method: string, params: unknown) => {
    if (method === "calendar.update" && (params as { fields: EventFields }).fields.allDay !== undefined) {
      mock.calls.push({ method, params });
      return Promise.resolve({ restoreId: "test-write" } as T);
    }
    return call<T>(method, params);
  });
  const close = vi.spyOn(window, "close").mockImplementation(() => {});
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>connecting</div>}>
      <EventWindow target={{ kind: "edit", id: event.id, recurrenceId }} />
    </Session>,
  );
  await screen.findByLabelText("Title");
  const updates = () => mock.calls.filter(({ method }) => method === "calendar.update").map(({ params }) => params);
  return { client, id: event.id, updates, close };
}

const input = (name: string) => screen.getByLabelText<HTMLInputElement>(name);
const change = (name: string, value: string) => fireEvent.change(input(name), { target: { value } });
const click = (name: string) => fireEvent.click(screen.getByRole("button", { name }));
const warning = () => screen.getByRole("alertdialog", { name: warningTitle });

function expectNoWarning() {
  expect(screen.queryByRole("alertdialog", { name: warningTitle })).toBeNull();
}

afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllEnvs();
});

describe("saving at a repeated time", () => {
  it.each([ny, "Europe/Paris"])("warns before moving the unchanged start in the %s display zone", async (zone) => {
    vi.stubEnv("TZ", zone);
    expect(Intl.DateTimeFormat().resolvedOptions().timeZone).toBe(zone);
    const { id, updates, close } = await setup();
    expect(input("Time zone").value).toBe(ny);
    expect(input("Start time").value).toBe("01:30");
    change("End time", "02:45");
    click("Save");
    expect(warning().textContent).toContain("Saving will move the start");
    expect(updates()).toEqual([]);
    expect(close).not.toHaveBeenCalled();
    const back = within(warning()).getByRole("button", { name: "Back" });
    expect(document.activeElement).toBe(back);
    fireEvent.click(back);
    expectNoWarning();
    expect(input("End time").value).toBe("02:45");
    expect(updates()).toEqual([]);
    click("Save");
    fireEvent.click(within(warning()).getByRole("button", { name: "Save Anyway" }));
    await waitFor(() => expect(close).toHaveBeenCalledOnce());
    expect(updates()).toEqual([
      {
        id,
        fields: { allDay: false, start: firstStart, end: newEnd, timeZone: ny },
        shown: { allDay: false, start: secondStart, end: originalEnd, timeZone: ny },
      },
    ]);
  });

  it("warns about the unchanged end, including when saving from the close prompt", async () => {
    const { updates, close } = await setup({ start: "2027-11-07T04:30:00.000Z", end: secondStart });
    change("Start time", "00:45");
    change("End time", "01:30"); // Undo the editor's automatic end adjustment.
    click("Cancel");
    fireEvent.click(
      within(screen.getByRole("dialog", { name: 'Save changes to "Meeting"?' })).getByRole("button", { name: "Save" }),
    );
    expect(warning().textContent).toContain("Saving will move the end");
    expect(updates()).toEqual([]);
    fireEvent.keyDown(document.activeElement as HTMLElement, { key: "Escape" });
    expectNoWarning();
    expect(updates()).toEqual([]);
    expect(close).not.toHaveBeenCalled();
    expect(input("Start time").value).toBe("00:45");
    expect(input("End time").value).toBe("01:30");
    click("Save");
    fireEvent.click(within(warning()).getByRole("button", { name: "Save Anyway" }));
    await waitFor(() => expect(close).toHaveBeenCalledOnce());
    expect(updates()).toEqual([
      expect.objectContaining({
        fields: { allDay: false, start: "2027-11-07T04:45:00.000Z", end: firstStart, timeZone: ny },
      }),
    ]);
  });

  it("names both unchanged times if the new zone repeats them too", async () => {
    const { updates } = await setup({ end: "2027-11-07T06:45:00.000Z" });
    change("Time zone", "America/Toronto");
    expect(input("Start time").value).toBe("01:30");
    expect(input("End time").value).toBe("01:45");
    click("Save");
    expect(warning().textContent).toContain("Saving will move the start and end");
    expect(updates()).toEqual([]);
  });

  it("does not warn when neither time is sent, even if both are in the repeated hour", async () => {
    const end = "2027-11-07T06:45:00.000Z";
    const { client, id, updates, close } = await setup({ end });
    change("Title", "Renamed");
    click("Save");
    expectNoWarning();
    await waitFor(() => expect(close).toHaveBeenCalledOnce());
    expect(updates()).toEqual([{ id, fields: { summary: "Renamed" }, shown: { summary: "Meeting" } }]);
    expect(await client.calendar.event({ id })).toMatchObject({ start: secondStart, end });
  });

  it.each([
    ["the first occurrence of 01:30", firstStart, originalEnd, newEnd],
    ["an ordinary day", "2027-11-08T06:30:00.000Z", "2027-11-08T07:30:00.000Z", "2027-11-08T07:45:00.000Z"],
  ])("does not warn for %s when saving keeps the start", async (_, start, end, edited) => {
    const { updates, close } = await setup({ start, end });
    change("End time", "02:45");
    click("Save");
    expectNoWarning();
    await waitFor(() => expect(close).toHaveBeenCalledOnce());
    expect(updates()).toEqual([
      expect.objectContaining({ fields: { allDay: false, start, end: edited, timeZone: ny } }),
    ]);
  });

  it("does not warn for an all-day event", async () => {
    const { updates, close } = await setup({
      allDay: true,
      start: undefined,
      end: undefined,
      timeZone: undefined,
      startDate: "2027-11-07",
      endDate: "2027-11-08",
    });
    change("End date", "2027-11-08");
    click("Save");
    expectNoWarning();
    await waitFor(() => expect(close).toHaveBeenCalledOnce());
    expect(updates()).toEqual([
      expect.objectContaining({ fields: { allDay: true, startDate: "2027-11-07", endDate: "2027-11-09" } }),
    ]);
  });

  it.each([
    ["This Event", "this"],
    ["All Future Events", "future"],
    ["All Events", "all"],
  ])("keeps the existing behavior for the %s scope", async (label, scope) => {
    const { updates, close } = await setup(
      { start: "2027-11-06T06:30:00.000Z", end: "2027-11-06T07:30:00.000Z", rrule: "FREQ=DAILY;COUNT=4" },
      secondStart,
    );
    expect(input("Start time").value).toBe("01:30");
    change("End time", "02:45");
    click("Save");
    const sheet = within(screen.getByRole("dialog", { name: "Change Repeating Event" }));
    fireEvent.click(sheet.getByRole("button", { name: label }));
    expectNoWarning();
    await waitFor(() => expect(close).toHaveBeenCalledOnce());
    expect(updates()).toEqual([
      expect.objectContaining({
        recurrenceId: secondStart,
        scope,
        fields: { allDay: false, start: firstStart, end: newEnd, timeZone: ny },
      }),
    ]);
  });
});
