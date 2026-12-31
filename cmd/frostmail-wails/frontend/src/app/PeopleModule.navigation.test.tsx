import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { Session } from "../data/session";
import { useUI } from "../data/stores";
import { mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { MainWindow } from "./MainWindow";
import { NARROW } from "./narrow";
import { openOccurrenceInMain } from "./reminders";

const now = new Date("2026-10-08T12:00:00Z");
const picked = { contentType: "image/jpeg", data: "cGhvdG8=" };
vi.mock("../lib/photo", async (original) => ({
  ...(await original<typeof import("../lib/photo")>()),
  scalePhoto: async () => picked,
}));

const editor = () => within(screen.getByRole("form", { name: "Contact editor" }));
const field = (name: string) => editor().getByRole("textbox", { name });
const type = (name: string, value: string) => fireEvent.change(field(name), { target: { value } });
const click = (name: string) => fireEvent.click(screen.getByRole("button", { name }));
const ctrl = (key: string) => fireEvent.keyDown(window, { key, ctrlKey: true });
const photo = () => within(editor().getByRole("button", { name: "Change Photo" })).getByRole("presentation");

beforeEach(() => {
  useUI.setState(useUI.getInitialState());
  vi.useFakeTimers({ toFake: ["Date"] });
  vi.setSystemTime(now);
});
afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

async function edit(action: string, failedMethod: string) {
  const mock = new MockTransport(mockData({ inbox: 5, now }));
  const call = mock.call.bind(mock);
  let refuse = true;
  const rpc = vi.spyOn(mock, "call").mockImplementation(async <T,>(method: string, params: unknown) => {
    if (method === failedMethod && refuse) {
      refuse = false;
      throw new Error("Write refused");
    }
    return call<T>(method, params);
  });
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>Connecting</div>}>
      <MainWindow />
    </Session>,
  );
  await screen.findByRole("toolbar", { name: "Toolbar" });
  ctrl("3");
  if (action === "Edit Contact") fireEvent.click(await screen.findByRole("option", { name: /Ann Smith/ }));
  fireEvent.click(await screen.findByRole("button", { name: action }));
  const file = new File(["jpeg"], "photo.jpg", { type: "image/jpeg" });
  fireEvent.change(editor().getByLabelText("Photo file"), { target: { files: [file] } });
  await editor().findByRole("button", { name: "Remove Photo" });
  return (name: string) => rpc.mock.calls.filter(([method]) => method === name).map(([, params]) => params);
}

async function openReminderAndReturn(narrow = false) {
  const occurrence = { eventId: 301, recurrenceId: "2026-10-08T09:00:00.000Z", date: "2026-10-08" };
  await act(() => openOccurrenceInMain(occurrence));
  expect(useUI.getState().module).toBe("calendar");
  expect(useUI.getState().calendarSelected).toEqual({
    eventId: occurrence.eventId,
    recurrenceId: occurrence.recurrenceId,
  });
  expect(useUI.getState().calendarDate).toBe(occurrence.date);
  await within(screen.getByRole("region", { name: "Event details" })).findByRole("heading", { name: "Standup" });
  expect(screen.queryByRole("form", { name: "Contact editor" })).toBeNull();
  if (narrow)
    fireEvent.click(within(screen.getByRole("toolbar", { name: "Modules" })).getByRole("button", { name: "People" }));
  else ctrl("3");
  await screen.findByRole("form", { name: "Contact editor" });
}

it("returns to an existing contact with its refused draft, and Cancel discards it", async () => {
  const calls = await edit("Edit Contact", "people.update");
  type("Company", "Draft company");
  click("Done");
  expect((await editor().findByRole("alert")).textContent).toBe("Write refused");
  await openReminderAndReturn();
  expect(field("Company")).toHaveProperty("value", "Draft company");
  expect(photo().getAttribute("src")).toBe(`data:${picked.contentType};base64,${picked.data}`);
  expect(editor().getByRole("alert").textContent).toBe("Write refused");

  // Recent Mail is also live inside the detail pane while editing.
  const recent = within(await screen.findByRole("region", { name: "Recent Mail" }));
  fireEvent.click(recent.getByRole("button", { name: /^Re: Offsite plan/ }));
  await screen.findByRole("tree", { name: "Mailboxes" });
  ctrl("3");
  expect(field("Company")).toHaveProperty("value", "Draft company");

  click("Cancel");
  click("Edit Contact");
  expect(field("Company")).toHaveProperty("value", "Northwind");
  expect(editor().queryByRole("alert")).toBeNull();
  expect(editor().queryByRole("button", { name: "Remove Photo" })).toBeNull();
  expect(calls("people.update")).toHaveLength(1);
  expect(calls("people.setPhoto")).toHaveLength(0);
});

it("returns to a new contact whose photo failed, and Done does not create it again", async () => {
  const calls = await edit("New Contact", "people.setPhoto");
  type("First", "Kai");
  type("Company", "Draft company");
  click("Done");
  const error = "The contact was saved, but not its photo: Write refused";
  expect((await editor().findByRole("alert")).textContent).toBe(error);
  await openReminderAndReturn();
  expect(field("First")).toHaveProperty("value", "Kai");
  expect(field("Company")).toHaveProperty("value", "Draft company");
  expect(photo().getAttribute("src")).toBe(`data:${picked.contentType};base64,${picked.data}`);
  expect(editor().getByRole("alert").textContent).toBe(error);

  click("Done");
  await waitFor(() => expect(useUI.getState().peopleEditing).toBeNull());
  expect(calls("people.create")).toHaveLength(1);
  expect(calls("people.update")).toHaveLength(0);
  expect(calls("people.setPhoto")).toHaveLength(2);
  expect(calls("people.setPhoto")[1]).toEqual(calls("people.setPhoto")[0]);
  click("New Contact");
  expect(field("First")).toHaveProperty("value", "");
  expect(field("Company")).toHaveProperty("value", "");
  expect(editor().queryByRole("alert")).toBeNull();
  expect(editor().queryByRole("button", { name: "Remove Photo" })).toBeNull();
});

it("opens the occurrence over the narrow calendar sidebar and returns by the People tab", async () => {
  vi.stubGlobal("matchMedia", (media: string) => ({
    matches: media === NARROW,
    media,
    addEventListener: () => {},
    removeEventListener: () => {},
  }));
  useUI.getState().openCalendars(true);
  await edit("New Contact", "people.create");
  type("First", "Kai");
  await openReminderAndReturn(true);
  expect(field("First")).toHaveProperty("value", "Kai");
  expect(document.activeElement).toBe(screen.getByRole("region", { name: "Contact details" }));
});
