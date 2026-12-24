import { describe, expect, it, vi } from "vitest";

import { Client } from "../rpc/gen/api";
import { mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { invoke } from "../shell/core";
import { watchAnnouncements } from "./announce";

vi.mock("../shell/core", () => ({ isDesktop: () => true, invoke: vi.fn(async () => {}) }));

describe("desktop mail announcements", () => {
  it("passes maild fallback notices to the shell only while connected", async () => {
    const mock = new MockTransport(mockData({ inbox: 1 }));
    const stop = watchAnnouncements(new Client(mock));
    const data = { accountId: 1, notes: [{ title: "Ann", body: "Plans", messageId: 2 }] };
    mock.emit({ event: "message.announced", data });
    await Promise.resolve();
    expect(invoke).toHaveBeenCalledExactlyOnceWith("notify_mail", data);
    stop();
    mock.emit({ event: "message.announced", data });
    await Promise.resolve();
    expect(invoke).toHaveBeenCalledTimes(1);
  });
});
