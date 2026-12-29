import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, expect, it } from "vitest";

import { Session } from "../data/session";
import { useUI } from "../data/stores";
import { Client } from "../rpc/gen/api";
import { mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { MainWindow } from "./MainWindow";

beforeEach(() => {
  localStorage.clear();
  useUI.setState(useUI.getInitialState());
});

it.each([
  ["Title", "title", "1", "mail"],
  ["Notes", "notes", "1", "mail"],
  ["Title", "title", "2", "calendar"],
  ["Notes", "notes", "2", "calendar"],
  ["Title", "title", "3", "people"],
  ["Notes", "notes", "3", "people"],
] as const)("saves focused %s (%s) on Ctrl+%s", async (name, field, key, module) => {
  const mock = new MockTransport(mockData({ inbox: 5, now: new Date() }));
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>connecting</div>}>
      <MainWindow />
    </Session>,
  );
  await screen.findByRole("tree", { name: "Mailboxes" });
  fireEvent.keyDown(window, { key: "4", ctrlKey: true });
  fireEvent.click(await screen.findByRole("option", { name: /Renew the passport/ }));
  const input = screen.getByRole<HTMLInputElement | HTMLTextAreaElement>("textbox", { name });
  const shown = input.value;
  act(() => input.focus());
  expect(document.activeElement).toBe(input);
  fireEvent.change(input, { target: { value: "My edit" } });
  const updates = () => mock.calls.filter((call) => call.method === "tasks.update").map((call) => call.params);
  expect(updates()).toEqual([]);

  fireEvent.keyDown(input, { key, ctrlKey: true });
  expect(useUI.getState().module).toBe(module);
  expect(updates()).toEqual([{ id: 403, [field]: "My edit", shown: { [field]: shown } }]);
  const client = new Client(mock);
  await waitFor(async () =>
    expect((await client.tasks.list({})).find((task) => task.id === 403)?.[field]).toBe("My edit"),
  );
});
