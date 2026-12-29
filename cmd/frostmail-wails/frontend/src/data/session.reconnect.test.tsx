// A window that reconnects to maild keeps its selection (frostmail#186).
import { act, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it } from "vitest";

import { App } from "../app/App";
import type { MessageSummary } from "../rpc/gen/api";
import { mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import type { Transport } from "../rpc/transport";
import { useUI } from "./stores";

const NOW = new Date("2026-10-07T12:00:00Z");

beforeEach(() => {
  localStorage.clear();
  window.location.hash = "";
  useUI.setState(useUI.getInitialState());
});

/** maild is a mock of maild; each has the same mail. */
function maild(): MockTransport {
  return new MockTransport(mockData({ inbox: 3, now: NOW }));
}

/** connect answers each transport in turn, then the last one again. */
function connect(...transports: MockTransport[]): () => Promise<Transport> {
  let next = 0;
  return () => {
    const transport = transports[Math.min(next, transports.length - 1)];
    next += 1;
    if (!transport) throw new Error("connect with no transport");
    return Promise.resolve(transport);
  };
}

/** setFlags are the params of every message.setFlags a maild saw. */
function setFlags(mock: MockTransport): unknown[] {
  return mock.calls.filter((c) => c.method === "message.setFlags").map((c) => c.params);
}

/** served waits until this maild answers the window's list. */
async function served(mock: MockTransport): Promise<void> {
  await waitFor(
    () => expect(mock.calls.some((c) => c.method === "view.open" || c.method === "view.range")).toBe(true),
    { timeout: 15_000 },
  );
}

/** unseenRow is the id of the first row the list shows whose message is
 * unseen: the reader marks that one read, which shows the reader ran. */
async function unseenRow(mock: MockTransport): Promise<number> {
  const list = await screen.findByRole("listbox", { name: "Messages" });
  const rows = await waitFor(() => {
    const found = within(list).queryAllByRole("option");
    if (found.length === 0) throw new Error("the list has no rows yet");
    return found;
  });
  for (const row of rows) {
    const id = Number(row.getAttribute("data-message-id"));
    const [summary] = await mock.call<MessageSummary[]>("message.summaries", { ids: [id] });
    if (summary && !summary.flags.seen) return id;
  }
  throw new Error("the list shows no unseen message");
}

describe("a window that reconnects", () => {
  it("keeps the selected message", async () => {
    const a = maild();
    const c = maild();
    render(<App connect={connect(a, c)} />);

    const id = await unseenRow(a);
    act(() => useUI.getState().select([id]));
    await waitFor(() => expect(setFlags(a)).toContainEqual({ ids: [id], changes: { seen: true } }));

    a.close("network drop");
    await served(c);
    await waitFor(() => expect(useUI.getState().selected).toEqual([id]));
    // The reader runs on C with the same message.
    await waitFor(() => expect(setFlags(c)).toContainEqual({ ids: [id], changes: { seen: true } }));
  });
});
