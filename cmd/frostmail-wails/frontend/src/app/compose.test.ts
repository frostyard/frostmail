// A compose window learns which maild owns its draft, so it never opens that
// id on another one (docs/specs/settings-ui.md, Server pane).
import { beforeEach, describe, expect, it, vi } from "vitest";

import { type Client, type Draft, type DraftCreateParams, ErrorCode } from "../rpc/gen/api";
import { RPCError } from "../rpc/transport";
import { applyRole, parseRole, recoverComposeRole } from "../shell/role";

const env = vi.hoisted(() => ({
  invoke: vi.fn<(...args: unknown[]) => Promise<unknown>>().mockResolvedValue(null),
  maild: "local" as string | undefined,
  tauri: true,
}));

vi.mock("../shell/core", async (importOriginal) => ({
  ...(await importOriginal<typeof import("../shell/core")>()),
  invoke: env.invoke,
  isDesktop: () => env.tauri,
}));
vi.mock("../rpc/transport/wails", () => ({ maildKey: () => env.maild }));

const { composeTarget, moveCompose, openCompose, openDraftMessage, startDraft } = await import("./compose");

beforeEach(() => {
  env.tauri = true;
  env.maild = "local";
  env.invoke.mockClear();
});

describe("startDraft", () => {
  it("retries once without quote when an older maild rejects it", async () => {
    const create = vi
      .fn<(params: DraftCreateParams) => Promise<Draft>>()
      .mockRejectedValueOnce(new RPCError(ErrorCode.invalidParams, "unknown member quote"))
      .mockResolvedValueOnce({ id: 7 } as Draft);
    const client = { draft: { create } } as unknown as Client;
    await startDraft(client, "reply", 12, "selected text");
    expect(create.mock.calls).toEqual([
      [{ kind: "reply", sourceId: 12, quote: "selected text" }],
      [{ kind: "reply", sourceId: 12 }],
    ]);
    expect(env.invoke).toHaveBeenCalledWith("open_compose", { draftId: 7, fresh: true, maild: "local" });
  });

  it("does not retry other errors", async () => {
    const error = new RPCError(ErrorCode.unavailable, "offline");
    const create = vi.fn().mockRejectedValue(error);
    const client = { draft: { create } } as unknown as Client;
    await expect(startDraft(client, "reply", 12, "selected text")).rejects.toBe(error);
    expect(create).toHaveBeenCalledTimes(1);
    expect(env.invoke).not.toHaveBeenCalled();
  });

  it("does not retry invalidParams when no quote was sent", async () => {
    const error = new RPCError(ErrorCode.invalidParams, "bad source");
    const create = vi.fn().mockRejectedValue(error);
    const client = { draft: { create } } as unknown as Client;
    await expect(startDraft(client, "reply", 12)).rejects.toBe(error);
    expect(create).toHaveBeenCalledTimes(1);
    expect(env.invoke).not.toHaveBeenCalled();
  });

  it("does not retry a failed fallback", async () => {
    const error = new RPCError(ErrorCode.invalidParams, "bad source");
    const create = vi.fn().mockRejectedValue(error);
    const client = { draft: { create } } as unknown as Client;
    await expect(startDraft(client, "reply", 12, "selected text")).rejects.toBe(error);
    expect(create).toHaveBeenCalledTimes(2);
    expect(env.invoke).not.toHaveBeenCalled();
  });
});

describe("openCompose", () => {
  it("passes the key of the maild that owns the draft", async () => {
    await openCompose(7, true);
    expect(env.invoke).toHaveBeenCalledWith("open_compose", { draftId: 7, fresh: true, maild: "local" });
  });

  it("passes no key before any connection", async () => {
    env.maild = undefined;
    await openCompose(7);
    expect(env.invoke).toHaveBeenCalledWith("open_compose", { draftId: 7, fresh: false, maild: null });
  });
});

it("updates the desktop reload address and registry through repeated moves", async () => {
  const before = window.location.href;
  const role = { compose: 7, fresh: true, maild: "lodge:https://mail.test" };
  try {
    window.history.replaceState(null, "", `?role=${encodeURIComponent(JSON.stringify(role))}`);
    await moveCompose(7, 8);
    await moveCompose(8, 10);
    expect(parseRole(window.location.search)).toEqual({ ...role, compose: 10, fresh: false });
    expect(env.invoke.mock.calls).toEqual([
      ["move_compose", { oldId: 7, draftId: 8 }],
      ["move_compose", { oldId: 8, draftId: 10 }],
    ]);
  } finally {
    window.history.replaceState(null, "", before);
  }
});

it("recovers the latest desktop draft when the webview restarts at its opener URL", async () => {
  const before = window.location.href;
  try {
    window.history.replaceState(null, "", `?role=${encodeURIComponent(JSON.stringify({ compose: 7, fresh: true }))}`);
    applyRole();
    env.invoke.mockResolvedValueOnce(10);
    await recoverComposeRole();
    expect(window.__frostmailCompose).toBe(10);
    expect(window.__frostmailComposeFresh).toBe(false);
    expect(parseRole(window.location.search)).toEqual({ compose: 10, fresh: false });
  } finally {
    delete window.__frostmailCompose;
    delete window.__frostmailComposeFresh;
    window.history.replaceState(null, "", before);
  }
});

it("passes the previous draft ID when opening a moved copy from Drafts", async () => {
  const open = vi.fn().mockResolvedValue({ id: 8, movedFrom: 7 });
  await openDraftMessage({ draft: { open } } as unknown as Client, 42);
  expect(env.invoke).toHaveBeenCalledWith("open_compose", { draftId: 8, fresh: false, maild: "local", movedFrom: 7 });
});

it("rekeys the standalone popup without navigating the mounted editor", async () => {
  env.tauri = false;
  const before = window.location.href;
  const name = window.name;
  try {
    window.history.replaceState(null, "", "#/compose/7?fresh");
    window.name = "compose-7";
    await moveCompose(7, 8);
    expect(composeTarget()).toEqual({ draftId: 8, fresh: false });
    expect(window.name).toBe("compose-8");
  } finally {
    window.history.replaceState(null, "", before);
    window.name = name;
  }
});
