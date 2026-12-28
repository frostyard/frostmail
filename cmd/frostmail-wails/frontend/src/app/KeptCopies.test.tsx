// The notices of new items that maild could not confirm were saved
// (docs/specs/pim-ui.md, Items that may not be saved).
import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, expect, it, vi } from "vitest";

import { Session } from "../data/session";
import { useUI } from "../data/stores";
import type { KeptCopy } from "../rpc/gen/api";
import { mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { MainWindow } from "./MainWindow";

const shell = vi.hoisted(() => ({ save: vi.fn(async (_options?: unknown): Promise<string | null> => null) }));
vi.mock("../shell/dialog", async (original) => ({ ...(await original<object>()), save: shell.save }));
vi.mock("../shell/core", async (original) => ({ ...(await original<object>()), isDesktop: () => true }));

beforeEach(() => {
  localStorage.clear();
  useUI.setState(useUI.getInitialState());
  shell.save.mockReset().mockResolvedValue(null);
});

const lunch: KeptCopy = {
  id: 4,
  accountId: 1,
  collection: "Home",
  kind: "event",
  change: "create",
  waiting: false,
  hasFile: true,
  title: "Lunch / plans",
  date: "2026-10-08T12:00:00.000Z",
  reason: "HTTP 503",
  keptAt: "2026-10-08T12:30:00Z",
};
const ann: KeptCopy = { ...lunch, id: 7, kind: "contact", title: "Ann", date: "" };
const task: KeptCopy = { ...lunch, id: 9, kind: "task", title: "", date: "" };

const text = {
  lunch: "Frostmail couldn't confirm that “Lunch / plans” was saved. Check your calendar before adding it again.",
  ann: "Frostmail couldn't confirm that “Ann” was saved. Check your contacts before adding it again.",
  task: "Frostmail couldn't confirm that a task with no title was saved. Check your tasks before adding it again.",
};

const withCopies = (kept: KeptCopy[]) =>
  new MockTransport({ ...mockData({ inbox: 3, now: new Date("2026-10-08T12:00:00Z") }), kept });

async function open(mock: MockTransport) {
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>connecting</div>}>
      <MainWindow />
    </Session>,
  );
  await screen.findByRole("listbox", { name: "Messages" });
}

const notices = () => screen.findByRole("region", { name: "Items that may not be saved" });
const button = (name: string, description: string) => screen.getByRole("button", { name, description });

it("names each item and where to look, and offers only a file and a dismissal", async () => {
  await open(withCopies([lunch, ann, task]));
  const region = within(await notices());
  for (const line of Object.values(text)) region.getByText(line);
  expect(region.getAllByRole("button").map((b) => b.textContent)).toEqual(
    [1, 2, 3].flatMap(() => ["Save as File…", "Dismiss"]),
  );
});

it("says what a failed or waiting change was, and offers no file where there is none", async () => {
  const edit: KeptCopy = { ...lunch, id: 11, change: "edit" };
  const gone: KeptCopy = { ...ann, id: 12, change: "delete", hasFile: false };
  const late = { waiting: true, hasFile: false };
  await open(
    withCopies([
      edit,
      gone,
      { ...gone, id: 13, title: "" },
      { ...lunch, id: 14, ...late },
      { ...edit, id: 15, ...late },
      { ...gone, id: 16, ...late },
    ]),
  );
  const region = within(await notices());
  expect(region.getAllByRole("status").map((line) => line.textContent)).toEqual([
    "Frostmail couldn't confirm that the change to “Lunch / plans” was saved. Check your calendar.",
    "Frostmail couldn't confirm that “Ann” was deleted. Check your contacts.",
    "Frostmail couldn't confirm that a contact was deleted. Check your contacts.",
    "Frostmail hasn't confirmed yet that “Lunch / plans” was saved. The change is still waiting.",
    "Frostmail hasn't confirmed yet that the change to “Lunch / plans” was saved. The change is still waiting.",
    "Frostmail hasn't confirmed yet that “Ann” was deleted. The change is still waiting.",
  ]);
  expect(region.getAllByRole("button").map((b) => b.textContent)).toEqual([
    "Save as File…",
    ...Array(6).fill("Dismiss"),
  ]);
});

it("shows the copies of an older maild, which sends only creations with a file", async () => {
  await open(
    withCopies([{ ...lunch, change: undefined, waiting: undefined, hasFile: undefined } as unknown as KeptCopy]),
  );
  within(await notices()).getByText(text.lunch);
  button("Save as File…", text.lunch);
});

it("dismisses only the notice pressed, and shows the rest again after a restart", async () => {
  const mock = withCopies([lunch, ann]);
  await open(mock);
  await notices();
  fireEvent.click(button("Dismiss", text.lunch));
  await waitFor(() => expect(screen.queryByText(text.lunch)).toBeNull());
  screen.getByText(text.ann);
  expect(mock.calls.filter((c) => c.method === "kept.dismiss").map((c) => c.params)).toEqual([{ id: 4 }]);

  cleanup();
  await open(mock);
  within(await notices()).getByText(text.ann);
  expect(screen.queryByText(text.lunch)).toBeNull();
});

it("shows a copy kept while the window is open", async () => {
  const mock = withCopies([]);
  await open(mock);
  expect(screen.queryByRole("region", { name: "Items that may not be saved" })).toBeNull();
  act(() => {
    mock.kept = [lunch];
    mock.emit({ event: "kept.changed", data: { accountId: 1 } });
  });
  within(await notices()).getByText(text.lunch);
});

it("has maild write the file where the dialog says, and keeps the notice", async () => {
  const mock = withCopies([lunch, ann]);
  await open(mock);
  await notices();
  shell.save.mockResolvedValueOnce("/tmp/Lunch.ics");
  fireEvent.click(button("Save as File…", text.lunch));
  await waitFor(() =>
    expect(mock.calls.filter((c) => c.method === "kept.save").map((c) => c.params)).toEqual([
      { id: 4, path: "/tmp/Lunch.ics" },
    ]),
  );
  expect(shell.save).toHaveBeenLastCalledWith({
    title: "Save as File",
    defaultPath: "Lunch - plans.ics",
    filters: [{ name: "iCalendar File", extensions: ["ics"] }],
  });
  // A closed dialog saves nothing.
  fireEvent.click(button("Save as File…", text.ann));
  await waitFor(() => expect(shell.save).toHaveBeenCalledTimes(2));
  expect(shell.save).toHaveBeenLastCalledWith(expect.objectContaining({ defaultPath: "Ann.vcf" }));
  await waitFor(() => expect(button("Save as File…", text.ann)).toHaveProperty("disabled", false));
  expect(mock.calls.filter((c) => c.method === "kept.save")).toHaveLength(1);
  screen.getByText(text.lunch);
});

it("says when the file could not be written, and keeps the notice", async () => {
  const mock = withCopies([lunch]);
  const call = mock.call.bind(mock);
  vi.spyOn(mock, "call").mockImplementation((method, params) =>
    method === "kept.save" ? Promise.reject(new Error("no space left")) : call(method, params),
  );
  await open(mock);
  await notices();
  shell.save.mockResolvedValueOnce("/tmp/Lunch.ics");
  fireEvent.click(button("Save as File…", text.lunch));
  await screen.findByText("The file was not saved: no space left");
  screen.getByText(text.lunch);
});
