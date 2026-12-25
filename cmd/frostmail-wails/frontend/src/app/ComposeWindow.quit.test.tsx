// Quit and an open compose window (cmd/frostmail-wails, quit.go): the shell
// asks each compose window before the app quits, and the window answers
// once maild holds what it shows, or that it does not. The app quits only
// on the first answer from every window.
import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";

import { Session } from "../data/session";
import { Client, type DraftContent } from "../rpc/gen/api";
import { mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { ComposeWindow, SAVE_MS } from "./ComposeWindow";

/** shell is the desktop as the window sees it: its events and the commands the window invokes. */
const shell = vi.hoisted(() => ({
  handlers: new Map<string, (event: { payload: unknown }) => void>(),
  invoke: vi.fn(async (_cmd: string, _args?: unknown): Promise<unknown> => null),
}));

vi.mock("../shell/core", async (importOriginal) => ({
  ...(await importOriginal<typeof import("../shell/core")>()),
  isDesktop: () => true,
  invoke: shell.invoke,
}));
vi.mock("../shell/event", async (importOriginal) => ({
  ...(await importOriginal<typeof import("../shell/event")>()),
  composeCloseState: async () => {},
  listen: async (name: string, handler: (event: { payload: unknown }) => void) => {
    shell.handlers.set(name, handler);
    return () => shell.handlers.delete(name);
  },
}));
vi.mock("../shell/window", () => ({
  getCurrentWindow: () => ({
    isMaximized: async () => false,
    onResized: async () => () => {},
    setTitle: async () => {},
    close: async () => {},
  }),
}));
vi.mock("../rpc/transport/wails", () => ({
  inFlatpak: () => false,
  filesAsBytes: () => false,
}));

afterEach(() => {
  vi.restoreAllMocks();
  shell.invoke.mockClear();
  shell.handlers.clear();
});

async function setup(fresh = false) {
  const mock = new MockTransport(mockData({ inbox: 1, now: new Date("2026-10-07T12:00:00Z") }));
  const client = new Client(mock);
  const draft = await client.draft.create(fresh ? { kind: "reply", sourceId: 1 } : { kind: "new" });
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>connecting</div>}>
      <ComposeWindow draftId={draft.id} fresh={fresh} />
    </Session>,
  );
  await screen.findByRole("toolbar", { name: "Compose" });
  await waitFor(() => expect(shell.handlers.has("frostmail:quitting")).toBe(true));
  const quit = () => shell.handlers.get("frostmail:quitting")?.({ payload: null });
  const answers = () => shell.invoke.mock.calls.filter(([cmd]) => cmd === "quit_saved").map(([, args]) => args);
  return { mock, quit, answers, client, draft };
}

describe("Quit with an open compose window", () => {
  it("answers only after a slow save and the edit queued behind it are both saved", async () => {
    const user = userEvent.setup();
    const { mock, quit, answers } = await setup();
    const original = mock.call.bind(mock);
    // Each draft.update waits at maild until the test lets it through.
    const waiting: { content: DraftContent; release: () => void }[] = [];
    vi.spyOn(mock, "call").mockImplementation((method: string, params: unknown) => {
      if (method !== "draft.update") return original(method, params);
      return new Promise((resolve) => {
        waiting.push({
          content: (params as { content: DraftContent }).content,
          release: () => resolve(original(method, params)),
        });
      });
    });
    const subject = screen.getByRole("textbox", { name: "Subject" });
    await user.type(subject, "A");
    // The first save is on its way and maild has not answered it.
    await waitFor(() => expect(waiting).toHaveLength(1), { timeout: SAVE_MS * 4 });
    // Another edit, queued behind that save; then Quit.
    await user.type(subject, "B");
    quit();
    // Longer than a fixed wait would have been: no answer while a save is out.
    await new Promise((resolve) => setTimeout(resolve, 600));
    expect(answers(), "the window answered Quit while its save was still out").toEqual([]);
    expect(waiting).toHaveLength(1);

    waiting[0]?.release();
    // The queued edit goes only now, and Quit still waits for it.
    await waitFor(() => expect(waiting).toHaveLength(2));
    expect(waiting[1]?.content.subject).toBe("AB");
    expect(answers()).toEqual([]);

    waiting[1]?.release();
    await waitFor(() => expect(answers()).toEqual([{ ok: true }]));
  });

  it("answers that the draft is not saved when its save fails, and keeps the edits", async () => {
    const user = userEvent.setup();
    const { mock, quit, answers } = await setup();
    const original = mock.call.bind(mock);
    vi.spyOn(mock, "call").mockImplementation((method: string, params: unknown) =>
      method === "draft.update" ? Promise.reject(new Error("maild is away")) : original(method, params),
    );
    const subject = screen.getByRole("textbox", { name: "Subject" }) as HTMLInputElement;
    await user.type(subject, "Keep me");
    quit();
    await waitFor(() => expect(answers()).toEqual([{ ok: false }]));
    expect((await screen.findByRole("alert")).textContent).toContain("The draft was not saved: maild is away");
    expect(subject.value).toBe("Keep me");
  });

  it("keeps a reply with only a file attached, waiting for that attachment before Quit", async () => {
    const { client, mock, quit, answers } = await setup(true);
    const original = mock.call.bind(mock);
    let releaseFile = () => {};
    const file = new Promise<void>((resolve) => {
      releaseFile = resolve;
    });
    const attach = vi.fn(async (params: unknown) => {
      await file;
      return original("draft.attach", params);
    });
    vi.spyOn(mock, "call").mockImplementation((method: string, params: unknown) =>
      method === "draft.attach" ? attach(params) : original(method, params),
    );
    try {
      await act(() => shell.handlers.get("frostmail:files-dropped")?.({ payload: ["/tmp/notes.txt"] }));
      expect(attach).toHaveBeenCalledTimes(1);
      await act(quit);
      expect(answers()).toEqual([]);
    } finally {
      releaseFile();
    }
    await waitFor(() => expect(answers()).toEqual([{ ok: true }]));
    expect((await client.draft.unsaved({}))[0]?.attachments.map((a) => a.filename)).toEqual(["notes.txt"]);
    expect(mock.calls.filter((c) => c.method === "draft.update" || c.method === "draft.delete")).toEqual([]);
  });

  it("keeps a fresh reply once the user tries to attach a file, even if the attach fails", async () => {
    const { client, draft, mock, quit, answers } = await setup(true);
    const original = mock.call.bind(mock);
    vi.spyOn(mock, "call").mockImplementation((method: string, params: unknown) =>
      method === "draft.attach" ? Promise.reject(new Error("cannot read the file")) : original(method, params),
    );
    await act(() => shell.handlers.get("frostmail:files-dropped")?.({ payload: ["/tmp/notes.txt"] }));
    expect((await screen.findByRole("alert")).textContent).toContain("cannot read the file");
    await act(quit);
    await waitFor(() => expect(answers()).toEqual([{ ok: true }]));
    expect((await client.draft.unsaved({})).map((d) => d.id)).toEqual([draft.id]);
  });

  it("discards an untouched reply before answering Quit", async () => {
    const { client, mock, quit, answers } = await setup(true);
    quit();
    await waitFor(() => expect(answers()).toEqual([{ ok: true }]));
    expect(mock.calls.filter((c) => c.method === "draft.update")).toEqual([]);
    expect(await client.draft.unsaved({})).toEqual([]);
  });

  it("allows Quit when the untouched reply was already removed", async () => {
    const { client, draft, quit, answers } = await setup(true);
    await client.draft.delete({ id: draft.id });
    quit();
    await waitFor(() => expect(answers()).toEqual([{ ok: true }]));
  });

  it("answers at once when nothing is unsaved", async () => {
    const { quit, answers } = await setup();
    quit();
    await waitFor(() => expect(answers()).toEqual([{ ok: true }]));
  });
});
