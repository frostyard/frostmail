import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it, vi } from "vitest";

import { Client } from "../rpc/gen/api";
import { mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import type { Transport } from "../rpc/transport";
import { App } from "./App";

afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  document.title = "";
});

it("keeps an edited fresh reply when App reconnects to the same maild and then closes", async () => {
  const user = userEvent.setup();
  // Two connections, one backing mail store: only the first wire drops.
  const maild = new MockTransport(mockData({ inbox: 1 }));
  maild.maild = "local";
  let disconnect: ((reason: string) => void) | undefined;
  const first: Transport = {
    maild: maild.maild,
    call: maild.call.bind(maild),
    onEvent: maild.onEvent.bind(maild),
    onClose: (handler) => {
      disconnect = handler;
      return () => {
        disconnect = undefined;
      };
    },
  };
  const connect = vi.fn(async (): Promise<Transport> => maild).mockResolvedValueOnce(first);
  const client = new Client(maild);
  const draft = await client.draft.create({ kind: "reply", sourceId: 1 });
  vi.stubGlobal("__frostmailCompose", draft.id);
  vi.stubGlobal("__frostmailComposeFresh", true);
  vi.stubGlobal("__frostmailMaild", "local");
  const close = vi.spyOn(window, "close").mockImplementation(() => {});
  render(<App connect={connect} />);

  const originalSubject = await screen.findByRole("textbox", { name: "Subject" });
  await user.type(originalSubject, " tomorrow");
  const edited = `${draft.content.subject} tomorrow`;
  await waitFor(async () => expect((await client.draft.get({ id: draft.id })).content.subject).toBe(edited));
  expect(disconnect).toBeDefined();
  act(() => disconnect?.("connection lost"));
  expect(screen.getByRole("status").textContent).toContain("Reconnecting to maild");
  expect(screen.queryByRole("textbox", { name: "Subject" })).toBeNull();
  expect(await screen.findByDisplayValue(edited, undefined, { timeout: 5_000 })).not.toBe(originalSubject);
  expect(connect).toHaveBeenCalledTimes(2);

  await user.click(screen.getByRole("button", { name: "Close" }));
  await waitFor(() => expect(close).toHaveBeenCalledTimes(1));
  expect((await client.draft.unsaved({})).map((d) => [d.id, d.content.subject])).toEqual([[draft.id, edited]]);
});
