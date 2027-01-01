import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { Session } from "../data/session";
import { Client, type EventFields } from "../rpc/gen/api";
import { CALENDARS, mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { EventWindow } from "./EventWindow";
import type { EditorTarget } from "./openEvent";

async function setup(target: EditorTarget, withSeries = false) {
  const mock = new MockTransport(mockData({ inbox: 5, now: new Date("2026-10-08T12:00:00Z") }));
  if (withSeries) {
    await new Client(mock).calendar.create({
      fields: {
        summary: "Team sync",
        allDay: false,
        start: "2026-10-06T10:00:00.000Z",
        end: "2026-10-06T10:30:00.000Z",
        timeZone: "UTC",
        rrule: "FREQ=DAILY;COUNT=5",
      },
    });
    // Assert timing writes at the RPC boundary; the mock normalizes time
    // fields before comparing `shown`, which makes it reject valid bundles.
    const call = mock.call.bind(mock);
    vi.spyOn(mock, "call").mockImplementation(<T,>(method: string, params: unknown) => {
      if (method === "calendar.update" && (params as { fields: EventFields }).fields.allDay !== undefined) {
        mock.calls.push({ method, params });
        return Promise.resolve({ restoreId: "test-write" } as T);
      }
      return call<T>(method, params);
    });
  }
  const close = vi.spyOn(window, "close").mockImplementation(() => {});
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>connecting</div>}>
      <EventWindow target={target} />
    </Session>,
  );
  await screen.findByLabelText("Title");
  const calls = (method: string) => mock.calls.filter((call) => call.method === method);
  return { calls, close };
}

const field = (name: string) => screen.getByLabelText(name) as HTMLInputElement;
const change = (name: string, value: string) => fireEvent.change(field(name), { target: { value } });
const click = (name: string) => fireEvent.click(screen.getByRole("button", { name }));
const submit = () => fireEvent.submit(field("Title").closest("form") as HTMLFormElement);

afterEach(() => {
  vi.restoreAllMocks();
});

describe("EventWindow with incomplete times", () => {
  it("saves nothing empty from a new event, then saves the recovered length", async () => {
    const { calls, close } = await setup({
      kind: "new",
      allDay: false,
      start: "2026-10-09T14:00:00.000Z",
      end: "2026-10-09T15:00:00.000Z",
      startDate: "",
      endDate: "",
    });
    change("Title", "Planning");
    const blocked = (message: string) => {
      expect(screen.getByText(message)).toBeTruthy();
      expect((screen.getByRole("button", { name: "Save" }) as HTMLButtonElement).disabled).toBe(true);
      submit();
      expect(calls("calendar.create")).toHaveLength(0);
    };

    change("Start date", "");
    blocked("Enter a start");
    change("Start date", "2026-10-10");
    change("Start time", "");
    blocked("Enter a start");
    change("Start time", "16:00");
    change("End date", "");
    blocked("Enter an end");
    change("End date", "2026-10-10");
    change("End time", "");
    blocked("Enter an end");
    change("End time", "17:00");

    click("Save");
    await waitFor(() => expect(close).toHaveBeenCalledOnce());
    expect(calls("calendar.create")).toHaveLength(1);
    expect(calls("calendar.create")[0]?.params).toEqual({
      calendarId: CALENDARS.work,
      fields: {
        summary: "Planning",
        allDay: false,
        start: "2026-10-10T16:00:00.000Z",
        end: "2026-10-10T17:00:00.000Z",
        timeZone: "UTC",
      },
    });
  });

  it("cannot submit a native padded year even after leaving the start date field", async () => {
    const { calls } = await setup({
      kind: "new",
      allDay: false,
      start: "2026-10-15T17:00:00.000Z",
      end: "2026-10-15T18:30:00.000Z",
      startDate: "",
      endDate: "",
    });
    change("Title", "Planning");
    change("Repeat", "daily");
    fireEvent.keyDown(field("Start date"), { key: "2" });
    change("Start date", "0002-10-15");
    fireEvent.blur(field("Start date"));
    expect(field("Start date").value).toBe("0002-10-15");
    expect(field("End date").value).toBe("2026-10-15");
    expect(screen.getByText("Enter a start")).toBeTruthy();
    expect((screen.getByRole("button", { name: "Save" }) as HTMLButtonElement).disabled).toBe(true);
    submit();
    expect(calls("calendar.create")).toHaveLength(0);
    change("End repeat", "date");
    expect(field("End repeat").value).toBe("never");

    for (const [key, value] of [
      ["2", "0002-10-15"],
      ["0", "0020-10-15"],
      ["2", "0202-10-15"],
      ["7", "2027-10-15"],
    ] as const) {
      fireEvent.keyDown(field("Start date"), { key });
      change("Start date", value);
    }
    expect(field("End date").value).toBe("2027-10-15");
    expect((screen.getByRole("button", { name: "Save" }) as HTMLButtonElement).disabled).toBe(false);
  });

  it("saves nothing empty from a repeating event, then sends its recovered length", async () => {
    const recurrenceId = "2026-10-06T10:00:00.000Z";
    const { calls, close } = await setup({ kind: "edit", id: 308, recurrenceId }, true);
    change("Start date", "");
    expect(screen.getByText("Enter a start")).toBeTruthy();
    expect((screen.getByRole("button", { name: "Save" }) as HTMLButtonElement).disabled).toBe(true);
    submit();
    expect(calls("calendar.update")).toHaveLength(0);

    change("Start date", "2026-10-07");
    click("Save");
    const scope = within(await screen.findByRole("dialog", { name: "Change Repeating Event" }));
    fireEvent.click(scope.getByRole("button", { name: "All Events" }));
    await waitFor(() => expect(close).toHaveBeenCalledOnce());
    expect(calls("calendar.update")).toHaveLength(1);
    expect(calls("calendar.update")[0]?.params).toMatchObject({
      id: 308,
      recurrenceId,
      scope: "all",
      fields: {
        allDay: false,
        start: "2026-10-07T10:00:00.000Z",
        end: "2026-10-07T10:30:00.000Z",
        timeZone: "UTC",
      },
    });
  });

  it("does not save an empty UNTIL after an all-day start is recovered", async () => {
    const { calls, close } = await setup({
      kind: "new",
      allDay: true,
      start: "",
      end: "",
      startDate: "2026-10-15",
      endDate: "2026-10-16",
    });
    change("Repeat", "daily");
    change("Start date", "");
    change("End repeat", "date");
    expect((screen.getByRole("button", { name: "Save" }) as HTMLButtonElement).disabled).toBe(true);
    submit();
    expect(calls("calendar.create")).toHaveLength(0);

    change("Start date", "2026-10-16");
    expect((screen.getByRole("button", { name: "Save" }) as HTMLButtonElement).disabled).toBe(false);
    click("Save");
    await waitFor(() => expect(calls("calendar.create")).toHaveLength(1));
    expect(calls("calendar.create")[0]?.params).toMatchObject({ fields: { rrule: "FREQ=DAILY" } });
    await waitFor(() => expect(close).toHaveBeenCalledOnce());
  });
});
