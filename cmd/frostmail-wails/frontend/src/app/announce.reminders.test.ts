// A due reminder's notification from a page the person cannot see
// (docs/plans/0021-the-react-ui-in-lodge.md, Phase 2, row A).
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { useMail, useUI } from "../data/stores";
import { useFrameWindow } from "../lodge/frameWindow";
import { type Lodge, setLodge } from "../lodge/lodge";
import { Client } from "../rpc/gen/api";
import { mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { pageHidden, watchAnnouncements } from "./announce";

class FakeNotification {
  static permission: NotificationPermission = "granted";
  static shown: FakeNotification[] = [];
  onclick: (() => void) | null = null;
  constructor(
    readonly title: string,
    readonly options: NotificationOptions,
  ) {
    FakeNotification.shown.push(this);
  }
  close() {}
}

const open = vi.fn();

/** inLodge sets the shell connection the page holds, with lodge's `visible`. */
function inLodge(visible: boolean) {
  setLodge({ open, visible } as unknown as Lodge);
}

function tab(state: DocumentVisibilityState) {
  vi.spyOn(document, "visibilityState", "get").mockReturnValue(state);
}

beforeEach(() => {
  useUI.setState(useUI.getInitialState());
  useFrameWindow.setState({ open: null });
  FakeNotification.permission = "granted";
  FakeNotification.shown = [];
  open.mockReset();
  vi.stubGlobal("Notification", FakeNotification);
});

afterEach(() => {
  setLodge(null);
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

async function setup() {
  const data = mockData({ inbox: 3, now: new Date("2026-10-08T12:00:00Z"), reminders: true });
  useMail.setState({ mailboxes: data.mailboxes.map((mb) => ({ ...mb, total: 0, unread: 0 })) });
  const mock = new MockTransport(data);
  const client = new Client(mock);
  const due = await client.calendar.reminders({});
  expect(due.length).toBeGreaterThan(0);
  const call = vi.spyOn(mock, "call");
  const stop = watchAnnouncements(client);
  /** fire is maild's event that reminders are due. */
  const fire = () => mock.emit({ event: "calendar.reminders", data: { count: due.length } });
  /** asked is how many times the page read the due reminders, which it does only to notify them. */
  const asked = () => call.mock.calls.filter(([method]) => method === "calendar.reminders").length;
  const tags = () => FakeNotification.shown.map((n) => n.options.tag);
  return { due, fire, asked, tags, stop };
}

describe("a due reminder", () => {
  it("notifies nothing from a page the person sees", async () => {
    tab("visible");
    inLodge(true);
    const { fire, asked, stop } = await setup();
    expect(pageHidden()).toBe(false);
    fire();
    expect(asked()).toBe(0);
    expect(FakeNotification.shown).toEqual([]);
    stop();
  });

  it("notifies from a hidden tab", async () => {
    tab("hidden");
    inLodge(true);
    const { due, fire, tags, stop } = await setup();
    fire();
    await vi.waitFor(() => expect(tags()).toEqual(due.map((r) => `reminder:${r.id}`)));
    stop();
  });

  it("notifies from a visible tab while another lodge app is in front, once each", async () => {
    tab("visible");
    inLodge(false);
    const { due, fire, asked, tags, stop } = await setup();
    expect(pageHidden()).toBe(true);
    fire();
    await vi.waitFor(() => expect(tags()).toEqual(due.map((r) => `reminder:${r.id}`)));
    // The same reminders, due again: the page reads them and shows none twice.
    fire();
    await vi.waitFor(() => expect(asked()).toBe(2));
    await Promise.resolve();
    expect(tags()).toEqual(due.map((r) => `reminder:${r.id}`));
    stop();
  });

  it("brings mail forward and opens the reminders on a click", async () => {
    tab("visible");
    inLodge(false);
    const { fire, stop } = await setup();
    fire();
    await vi.waitFor(() => expect(FakeNotification.shown.length).toBeGreaterThan(0));
    // The reminders open as the build's mode has them: a window here, and
    // the frame's route in the build for lodge (lodge/windows.test.tsx).
    const opened = vi.spyOn(window, "open").mockReturnValue(null);
    FakeNotification.shown[0]?.onclick?.();
    expect(open).toHaveBeenCalledWith("/mail/");
    await vi.waitFor(() => expect(opened).toHaveBeenCalledWith(expect.stringMatching(/#\/reminders$/), "reminders"));
    stop();
  });

  it("notifies nothing from a visible tab outside lodge", async () => {
    tab("visible");
    setLodge(null);
    const { fire, asked, stop } = await setup();
    expect(pageHidden()).toBe(false);
    fire();
    expect(asked()).toBe(0);
    stop();
  });
});
