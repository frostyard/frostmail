// A request to open a message waits for a connected window (issue #149):
// docs/design/desktop.md, One app instance.

import { beforeEach, describe, expect, it, vi } from "vitest";
import type { useUI } from "../data/stores";
import type { Client } from "../rpc/gen/api";
import { CodeNotConnected } from "../rpc/session";

/** What the shell says of a launch: a message's id, or the id with whether to reply. */
type Launch = number | { message: number; reply?: boolean };

const env = vi.hoisted(() => ({
  startup: null as Launch | null,
  invoke: vi.fn(),
  openResponse: vi.fn(async (..._args: unknown[]) => {}),
  handlers: new Set<(e: { payload: Launch }) => void>(),
}));

vi.mock("../shell/core", () => ({ invoke: env.invoke, isDesktop: () => true }));
vi.mock("./compose", () => ({ openResponse: env.openResponse }));
vi.mock("../shell/event", () => ({
  listen: async (_name: string, h: (e: { payload: Launch }) => void) => {
    env.handlers.add(h);
    return () => {
      env.handlers.delete(h);
    };
  },
}));

type Summaries = (a: { ids: number[] }) => Promise<unknown[]>;
const fake = (summaries: Summaries) => ({ message: { summaries: vi.fn(summaries) } }) as unknown as Client;
/** deferred makes a client whose summaries calls the test settles by hand. */
function deferred() {
  const calls: { id: number; done: () => void; fail: (e: Error) => void }[] = [];
  const client = fake(
    ({ ids }) =>
      new Promise((resolve, reject) => {
        const id = ids[0] as number;
        calls.push({ id, done: () => resolve([{ id, accountId: 1, mailboxIds: [7] }]), fail: reject });
      }),
  );
  return { client, calls };
}
const found: Summaries = async ({ ids }) => [{ id: ids[0], accountId: 1, mailboxIds: [7] }];
const lost = async () => {
  throw new RPCError(CodeNotConnected, "the connection closed: x");
};
const emit = (payload: Launch) => {
  for (const h of [...env.handlers]) h({ payload });
};
const flush = () => new Promise((r) => setTimeout(r, 0));

// Classes are loaded again after vi.resetModules, so the tests take RPCError from the same load.
let mod: typeof import("./openMessage");
let RPCError: typeof import("../rpc/transport").RPCError;
let useUIRef: typeof useUI;
beforeEach(async () => {
  vi.resetModules();
  env.startup = null;
  env.handlers.clear();
  env.invoke.mockReset();
  env.openResponse.mockClear();
  env.invoke.mockImplementation(async () => env.startup);
  mod = await import("./openMessage");
  ({ RPCError } = await import("../rpc/transport"));
  const ui = (await import("../data/stores")).useUI;
  ui.getState().select([], null);
  useUIRef = ui;
});

describe("watchOpenRequests", () => {
  it("opens at once with a connected client", async () => {
    const c = fake(found);
    mod.watchOpenRequests(c);
    await flush();
    emit(5);
    await flush();
    expect(c.message.summaries).toHaveBeenCalledTimes(1);
    expect(useUIRef.getState().anchor).toBe(5);
  });

  it("keeps an event that arrives with no client for the next one (#149)", async () => {
    mod.watchOpenRequests(fake(found))();
    await flush();
    emit(6);
    await flush();
    expect(useUIRef.getState().anchor).not.toBe(6);
    const c = fake(found);
    mod.watchOpenRequests(c);
    await flush();
    expect(c.message.summaries).toHaveBeenCalledTimes(1);
    expect(useUIRef.getState().anchor).toBe(6);
  });

  it("keeps a request that fails with a lost connection", async () => {
    const dead = fake(lost);
    mod.watchOpenRequests(dead);
    await flush();
    emit(8);
    await flush();
    expect(dead.message.summaries).toHaveBeenCalledTimes(1);
    const c = fake(found);
    mod.watchOpenRequests(c);
    await flush();
    expect(useUIRef.getState().anchor).toBe(8);
  });

  it("drops a request that maild refused", async () => {
    const warn = vi.spyOn(console, "warn").mockImplementation(() => {});
    const bad = fake(async () => {
      throw new RPCError(-32602, "bad id");
    });
    mod.watchOpenRequests(bad);
    await flush();
    emit(9);
    await flush();
    const c = fake(found);
    mod.watchOpenRequests(c);
    await flush();
    expect(c.message.summaries).not.toHaveBeenCalled();
    expect(warn).toHaveBeenCalled();
    warn.mockRestore();
  });

  it("asks for the startup message once, across clients", async () => {
    env.startup = 4;
    const stop = mod.watchOpenRequests(fake(found));
    await flush();
    stop();
    mod.watchOpenRequests(fake(found));
    await flush();
    expect(env.invoke.mock.calls.filter((c) => c[0] === "startup_message")).toHaveLength(1);
    expect(useUIRef.getState().anchor).toBe(4);
  });

  it("starts a reply to the message of a --reply-message launch, once it shows", async () => {
    env.startup = { message: 4, reply: true };
    const c = fake(found);
    mod.watchOpenRequests(c);
    await flush();
    expect(useUIRef.getState().anchor).toBe(4);
    expect(env.openResponse.mock.calls).toEqual([[c, "reply", 4]]);
  });

  it("starts a reply for a later launch's --reply-message, and none for --open-message", async () => {
    const c = fake(found);
    mod.watchOpenRequests(c);
    await flush();
    emit(9);
    await flush();
    expect(useUIRef.getState().anchor).toBe(9);
    expect(env.openResponse).not.toHaveBeenCalled();
    emit({ message: 6, reply: true });
    await flush();
    expect(useUIRef.getState().anchor).toBe(6);
    expect(env.openResponse.mock.calls).toEqual([[c, "reply", 6]]);
  });

  it("does not switch modules for startup or Reply, even when the module is idle", async () => {
    env.startup = 4;
    env.invoke.mockImplementation(async (name) => (name === "startup_message" ? env.startup : false));
    useUIRef.getState().setModule("people");
    const c = fake(found);
    mod.watchOpenRequests(c, () => true);
    await flush();
    expect(useUIRef.getState()).toMatchObject({ module: "people", anchor: 4 });
    emit({ message: 5, reply: true });
    await flush();
    expect(useUIRef.getState()).toMatchObject({ module: "people", anchor: 5 });
    expect(env.openResponse).toHaveBeenCalledWith(c, "reply", 5);
    expect(env.invoke).not.toHaveBeenCalledWith("editor_open");
  });

  it("checks for new edits again after waiting for the desktop", async () => {
    let answer = (_open: boolean) => {};
    const editors = new Promise<boolean>((resolve) => {
      answer = resolve;
    });
    env.invoke.mockImplementation(async (name) => (name === "editor_open" ? editors : null));
    useUIRef.getState().setModule("tasks");
    let idle = true;
    mod.watchOpenRequests(fake(found), () => idle);
    await flush();
    emit(7);
    await flush();
    expect(env.invoke).toHaveBeenCalledWith("editor_open");
    idle = false;
    answer(false);
    await flush();
    expect(useUIRef.getState()).toMatchObject({ module: "tasks", anchor: 7 });
  });

  it("starts no reply to a message maild does not have, and takes no id that is not one", async () => {
    const none = fake(async () => []);
    mod.watchOpenRequests(none);
    await flush();
    emit({ message: 6, reply: true });
    await flush();
    expect(env.openResponse).not.toHaveBeenCalled();
    emit(0);
    emit({ message: -2, reply: true });
    emit({ message: 1.5 });
    await flush();
    expect(none.message.summaries).toHaveBeenCalledTimes(1);
  });

  it("lets a newer request replace an older one", async () => {
    mod.watchOpenRequests(fake(found))();
    await flush();
    emit(1);
    emit(2);
    const c = fake(found);
    mod.watchOpenRequests(c);
    await flush();
    expect(c.message.summaries).toHaveBeenCalledTimes(1);
    expect(useUIRef.getState().anchor).toBe(2);
  });

  it("does not let a late answer for an older request replace a newer one", async () => {
    const d = deferred();
    mod.watchOpenRequests(d.client);
    await flush();
    emit(1);
    emit(2);
    expect(d.calls.map((c) => c.id)).toEqual([1, 2]);
    d.calls[1]?.done();
    await flush();
    expect(useUIRef.getState().anchor).toBe(2);
    d.calls[0]?.done();
    await flush();
    expect(useUIRef.getState().anchor).toBe(2);
  });

  it("A, B, A: the last A opens, and an old answer clears nothing", async () => {
    const d = deferred();
    mod.watchOpenRequests(d.client);
    await flush();
    emit(1);
    emit(2);
    emit(1);
    expect(d.calls.map((c) => c.id)).toEqual([1, 2, 1]);
    d.calls[0]?.done(); // the first A is stale
    d.calls[1]?.done();
    await flush();
    expect(useUIRef.getState().anchor).not.toBe(2);
    expect(useUIRef.getState().anchor).not.toBe(1);
    d.calls[2]?.done();
    await flush();
    expect(useUIRef.getState().anchor).toBe(1);
  });

  it("opens once when the client changes during a delivery", async () => {
    const old = deferred();
    const next = deferred();
    const stop = mod.watchOpenRequests(old.client);
    await flush();
    emit(3);
    stop();
    mod.watchOpenRequests(next.client);
    await flush();
    expect(next.calls.map((c) => c.id)).toEqual([3]);
    old.calls[0]?.fail(new RPCError(CodeNotConnected, "closed"));
    next.calls[0]?.done();
    await flush();
    expect(useUIRef.getState().anchor).toBe(3);
  });
});
