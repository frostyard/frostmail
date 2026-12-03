// A reminder notification's click in the build for lodge, where the
// reminders are a route of the frame (docs/plans/0021-the-react-ui-in-lodge.md,
// Phase 3, row A). The shell here does what lodge's does with lodge.open: it
// brings mail forward, and sends navigate when the route differs from the
// one mail last reported. The message arrives after the click's own code
// has run, as a posted message does.
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { useMail, useUI } from "../data/stores";
import { openFrameWindow, useFrameWindow } from "../lodge/frameWindow";
import { type Lodge, setLodge } from "../lodge/lodge";
import { wireShell } from "../lodge/shell";
import { Client } from "../rpc/gen/api";
import { mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { watchAnnouncements } from "./announce";
import { watchReminders } from "./reminders";

vi.mock("../lodge/lodge", async (original) => ({
  ...(await original<typeof import("../lodge/lodge")>()),
  IN_LODGE: true,
}));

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

/** fakeShell is lodge's shell with another app in front of mail. */
function fakeShell() {
  let route = "";
  const opened: string[] = [];
  const navigate = new Set<(event: { route: string }) => void>();
  const l = {
    theme: "light",
    visible: false,
    route(r: string) {
      route = r;
    },
    on(type: string, fn: (event: { route: string }) => void) {
      if (type === "navigate") navigate.add(fn);
      return () => navigate.delete(fn);
    },
    open(url: string) {
      opened.push(url);
      const target = url.slice("/mail".length) || "/";
      if (target === route) return;
      route = target;
      setTimeout(() => {
        for (const fn of [...navigate]) fn({ route: target });
      }, 0);
    },
  };
  return { lodge: l as unknown as Lodge, opened, route: () => route };
}

const stops: (() => void)[] = [];

beforeEach(() => {
  useUI.setState(useUI.getInitialState());
  useFrameWindow.setState({ open: null });
  FakeNotification.permission = "granted";
  FakeNotification.shown = [];
  vi.stubGlobal("Notification", FakeNotification);
  vi.spyOn(document, "visibilityState", "get").mockReturnValue("visible");
});

afterEach(() => {
  for (const stop of stops.splice(0)) stop();
  setLodge(null);
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

/** setup wires the page as the app does, behind another lodge app, with due reminders. */
function setup() {
  const data = mockData({ inbox: 3, now: new Date("2026-10-08T12:00:00Z"), reminders: true });
  useMail.setState({ mailboxes: data.mailboxes.map((mb) => ({ ...mb, total: 0, unread: 0 })) });
  const mock = new MockTransport(data);
  const client = new Client(mock);
  const shell = fakeShell();
  setLodge(shell.lodge);
  stops.push(wireShell(shell.lodge, "/"));
  stops.push(watchAnnouncements(client));
  const fire = () => mock.emit({ event: "calendar.reminders", data: { count: 2 } });
  /** click fires the event and clicks the first notification it makes. */
  const click = async () => {
    fire();
    await vi.waitFor(() => expect(FakeNotification.shown.length).toBeGreaterThan(0));
    FakeNotification.shown[0]?.onclick?.();
    // Past the shell's navigate, when it sends one.
    await new Promise((resolve) => setTimeout(resolve, 10));
  };
  return { client, shell, click };
}

describe("a reminder notification's click in lodge", () => {
  it("keeps the reminders the main window opened behind another app", async () => {
    const { client, shell, click } = setup();
    // The main window raises the reminders on the same event (MainWindow.tsx).
    stops.push(watchReminders(client));
    await vi.waitFor(() => expect(useFrameWindow.getState().open).toEqual({ kind: "reminders" }));
    expect(shell.route()).toBe("/reminders");
    await click();
    expect(useFrameWindow.getState().open).toEqual({ kind: "reminders" });
    expect(shell.route()).toBe("/reminders");
    expect(shell.opened).toEqual(["/mail/reminders"]);
  });

  it("opens the reminders when the frame shows the mail", async () => {
    const { shell, click } = setup();
    expect(shell.route()).toBe("/");
    await click();
    expect(useFrameWindow.getState().open).toEqual({ kind: "reminders" });
    expect(shell.route()).toBe("/reminders");
  });

  it("leaves a window the person is in, and brings mail forward at it", async () => {
    const { shell, click } = setup();
    openFrameWindow({ kind: "compose", draftId: 5, fresh: false });
    expect(shell.route()).toBe("/compose/5");
    await click();
    expect(useFrameWindow.getState().open).toEqual({ kind: "compose", draftId: 5, fresh: false });
    expect(shell.route()).toBe("/compose/5");
    expect(shell.opened).toEqual(["/mail/compose/5"]);
  });
});
