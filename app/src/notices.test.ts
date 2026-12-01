import { describe, expect, it } from "vitest";

import { noticeBridge } from "./notices";

function lodge(visible: boolean) {
  const opened: string[] = [];
  return { opened, visible, open: (url: string) => opened.push(url) };
}

describe("noticeBridge", () => {
  it("brings Mail forward with lodge.open at /mail plus the route", () => {
    const l = lodge(false);
    const bridge = noticeBridge(l, { visibilityState: "hidden" });
    bridge.show("/message/42");
    bridge.show("/reminders");
    bridge.show("/");
    bridge.show("message/7");
    expect(l.opened).toEqual(["/mail/message/42", "/mail/reminders", "/mail/", "/mail/message/7"]);
  });

  it("is hidden while the tab is hidden or another lodge app is in front", () => {
    expect(noticeBridge(lodge(true), { visibilityState: "visible" }).hidden()).toBe(false);
    expect(noticeBridge(lodge(true), { visibilityState: "hidden" }).hidden()).toBe(true);
    expect(noticeBridge(lodge(false), { visibilityState: "visible" }).hidden()).toBe(true);
    expect(noticeBridge(lodge(false), { visibilityState: "hidden" }).hidden()).toBe(true);
  });

  it("reads lodge's visible at each call, not once", () => {
    const l = { visible: true, open: () => {} };
    const bridge = noticeBridge(l, { visibilityState: "visible" });
    expect(bridge.hidden()).toBe(false);
    l.visible = false;
    expect(bridge.hidden()).toBe(true);
  });
});
