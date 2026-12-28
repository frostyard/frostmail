import { act, fireEvent, render, screen, within } from "@testing-library/react";
import { beforeEach, expect, it, vi } from "vitest";

import { Session } from "../data/session";
import { useUI } from "../data/stores";
import { FIXTURE, mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { ReaderContainer } from "./ReaderContainer";

const invoke = vi.hoisted(() => vi.fn());
vi.mock("../shell/core", async (importOriginal) => ({
  ...(await importOriginal<typeof import("../shell/core")>()),
  invoke,
  isDesktop: () => true,
}));

beforeEach(() => {
  localStorage.clear();
  useUI.setState(useUI.getInitialState());
  invoke.mockReset();
});

async function setup(loadError?: string) {
  const data = mockData({ inbox: 1 });
  const message = data.messages.find((m) => m.summary.mailboxIds.includes(FIXTURE.inbox));
  if (!message) throw new Error("expected an inbox message");
  message.parts = [
    { path: "2", filename: "report.html", contentType: "text/html", disposition: "attachment", contentId: "", size: 7 },
  ];
  const id = message.summary.id;
  const mock = new MockTransport(data);
  const call = mock.call.bind(mock);
  vi.spyOn(mock, "call").mockImplementation((method, params) =>
    method === "message.part" && loadError ? Promise.reject(new Error(loadError)) : call(method, params),
  );
  useUI.setState({ selected: [id] });
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>Connecting</div>}>
      <ReaderContainer />
    </Session>,
  );
  return within(await screen.findByRole("list", { name: "Attachments" }));
}

it.each([
  { action: "open_part", button: /^report\.html/, failure: "shell", error: "the type .html is not allowed" },
  { action: "open_part", button: /^report\.html/, failure: "load", error: "mail server is offline" },
  { action: "save_part", button: /^Save report\.html$/, failure: "load", error: "mail server is offline" },
  { action: "save_part", button: /^Save report\.html$/, failure: "shell", error: "copy failed: permission denied" },
])("shows a plain attachment error when $action fails at $failure", async ({ action, button, failure, error }) => {
  if (failure === "shell") invoke.mockRejectedValueOnce(new Error(error));
  const strip = await setup(failure === "load" ? error : undefined);
  await act(async () => fireEvent.click(strip.getByRole("button", { name: button })));

  const reader = within(screen.getByRole("region", { name: "Message" }));
  expect(reader.getByRole("alert").textContent).toBe(
    action === "open_part" ? "Could not open this attachment." : "Could not save this attachment.",
  );
  if (failure === "load") expect(invoke).not.toHaveBeenCalled();
  else
    expect(invoke).toHaveBeenCalledWith(
      action,
      expect.objectContaining({ path: expect.stringMatching(/report\.html$/) }),
    );
});

it("clears the last attachment error when the next save is cancelled", async () => {
  invoke.mockRejectedValueOnce(new Error("copy failed")).mockResolvedValueOnce(false);
  const strip = await setup();
  const save = strip.getByRole("button", { name: "Save report.html" });
  await act(async () => fireEvent.click(save));
  const reader = within(screen.getByRole("region", { name: "Message" }));
  expect(reader.getByRole("alert").textContent).toBe("Could not save this attachment.");

  await act(async () => fireEvent.click(save));
  expect(invoke).toHaveBeenCalledTimes(2);
  expect(reader.queryByRole("alert")).toBeNull();
});
