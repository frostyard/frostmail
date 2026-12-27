// A save over a field that changed elsewhere since the editor opened is
// refused, and the draft stays (docs/design/calendar-write-states.md, PR 3).
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { Session } from "../data/session";
import { Client, type EventFields } from "../rpc/gen/api";
import { mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { EventWindow } from "./EventWindow";
import type { EditorTarget } from "./openEvent";

async function setup(target: EditorTarget) {
  const mock = new MockTransport(mockData({ inbox: 5, now: new Date("2026-10-08T12:00:00Z") }));
  const other = new Client(mock);
  await other.calendar.create({
    fields: {
      summary: "Team sync",
      allDay: false,
      start: "2026-10-06T10:00:00.000Z",
      end: "2026-10-06T10:30:00.000Z",
      timeZone: "UTC",
      rrule: "FREQ=DAILY;COUNT=5",
    },
  });
  const close = vi.spyOn(window, "close").mockImplementation(() => {});
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>connecting</div>}>
      <EventWindow target={target} />
    </Session>,
  );
  await screen.findByLabelText("Title");
  return { other, close };
}

const field = (name: string) => screen.getByLabelText(name) as HTMLInputElement;
const save = () => fireEvent.click(screen.getByRole("button", { name: "Save" }));

afterEach(() => {
  vi.restoreAllMocks();
});

describe("a stale event save", () => {
  it.each<[string, EventFields]>([
    ["title", { summary: "Renamed elsewhere" }],
    ["times", { allDay: false, start: "2026-10-08T08:00:00.000Z", end: "2026-10-08T09:00:00.000Z", timeZone: "UTC" }],
  ])("is refused when the %s changed elsewhere, and keeps the draft", async (what, elsewhere) => {
    const { other, close } = await setup({ kind: "edit", id: 302, recurrenceId: "" });
    await other.calendar.update({ id: 302, fields: elsewhere });
    const [name, mine] = what === "title" ? ["Title", "Mine"] : ["End time", "23:45"];
    fireEvent.change(field(name), { target: { value: mine } });
    const before = await other.calendar.event({ id: 302 });
    save();
    expect((await screen.findByRole("alert")).textContent).toContain("nothing was saved");
    expect(field(name).value).toBe(mine);
    expect(close).not.toHaveBeenCalled();
    expect(await other.calendar.event({ id: 302 })).toEqual(before);
    // It stays refused: a second Save does not go over the change unseen.
    save();
    await waitFor(() => expect(field("Title").disabled).toBe(false));
    expect(await other.calendar.event({ id: 302 })).toEqual(before);
  });

  it("is saved when only another field changed, and keeps both", async () => {
    const { other, close } = await setup({ kind: "edit", id: 302, recurrenceId: "" });
    await other.calendar.update({ id: 302, fields: { location: "Room 9" } });
    fireEvent.change(field("Title"), { target: { value: "Mine" } });
    save();
    await waitFor(() => expect(close).toHaveBeenCalled());
    expect(await other.calendar.event({ id: 302 })).toMatchObject({ summary: "Mine", location: "Room 9" });
  });

  it.each(["This Event", "All Future Events", "All Events"])("is refused for a series, with %s", async (scope) => {
    const recurrenceId = "2026-10-08T10:00:00.000Z";
    const { other, close } = await setup({ kind: "edit", id: 308, recurrenceId });
    await other.calendar.update({ id: 308, recurrenceId, scope: "this", fields: { summary: "Renamed elsewhere" } });
    fireEvent.change(field("Title"), { target: { value: "Mine" } });
    save();
    const sheet = within(await screen.findByRole("dialog", { name: "Change Repeating Event" }));
    fireEvent.click(sheet.getByRole("button", { name: scope }));
    expect((await screen.findByRole("alert")).textContent).toContain("nothing was saved");
    expect(field("Title").value).toBe("Mine");
    expect(close).not.toHaveBeenCalled();
    expect((await other.calendar.event({ id: 308, recurrenceId })).summary).toBe("Renamed elsewhere");
  });
});
