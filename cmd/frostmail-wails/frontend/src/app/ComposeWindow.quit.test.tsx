// Quit and an open compose window (cmd/frostmail-wails, quit.go): the shell
// asks each compose window before the app quits, and the window answers
// once maild holds what it shows, or that it does not. The app quits only
// on the first answer from every window.
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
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
  remoteMaild: () => false,
  inFlatpak: () => false,
  filesAsBytes: () => false,
}));

afterEach(() => {
  vi.restoreAllMocks();
  shell.invoke.mockClear();
  shell.handlers.clear();
});

async function setup() {
  const mock = new MockTransport(mockData({ inbox: 1, now: new Date("2026-10-07T12:00:00Z") }));
  const draft = await new Client(mock).draft.create({ kind: "new" });
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>connecting</div>}>
      <ComposeWindow draftId={draft.id} fresh={false} />
    </Session>,
  );
  await screen.findByRole("toolbar", { name: "Compose" });
  await waitFor(() => expect(shell.handlers.has("frostmail:quitting")).toBe(true));
  const quit = () => shell.handlers.get("frostmail:quitting")?.({ payload: null });
  const answers = () => shell.invoke.mock.calls.filter(([cmd]) => cmd === "quit_saved").map(([, args]) => args);
  return { mock, quit, answers };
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

  it("can Quit after a failed attachment without another edit", async () => {
    const { quit, answers } = await setup();
    fireEvent.change(screen.getByLabelText("Files to attach"), {
      target: { files: [new File([], "empty.txt")] },
    });
    expect((await screen.findByRole("alert")).textContent).toContain("empty.txt was not attached");
    quit();
    await waitFor(() => expect(answers()).toEqual([{ ok: true }]));
  });

  it("answers at once when nothing is unsaved", async () => {
    const { quit, answers } = await setup();
    quit();
    await waitFor(() => expect(answers()).toEqual([{ ok: true }]));
  });
});
