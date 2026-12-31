import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { expect, it, vi } from "vitest";

import { Session } from "../data/session";
import { useMail, useUI } from "../data/stores";
import { Client } from "../rpc/gen/api";
import { mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { ReaderContainer } from "./ReaderContainer";

vi.mock("../shell/core", async (original) => ({
  ...(await original<typeof import("../shell/core")>()),
  isDesktop: () => true,
}));

it("updates the open plain-text reader without changing its wrapping or reopening its quotes", async () => {
  const data = mockData({ inbox: 1 });
  const [message] = data.messages;
  if (!message) throw new Error("no fixture message");
  message.summary.threadId = 0;
  message.summary.flags.seen = true;
  message.html = "";
  const longWord = "wide".repeat(120);
  message.text = `Item      Count\nPines     52\n\n> earlier count\n> ${longWord}\n> three\n> four\n> five`;
  useUI.setState({ selected: [message.summary.id] });
  const mock = new MockTransport(data);
  const client = new Client(mock);
  const { container } = render(
    <Session connect={() => Promise.resolve(mock)} fallback={null}>
      <ReaderContainer />
    </Session>,
  );
  await screen.findByText(/Item\s+Count/);
  await waitFor(() => expect(useMail.getState().settings?.plainTextFixedWidth).toBe(false));
  const body = container.querySelector(".text-scale > .text-reader-body") as HTMLElement | null;
  const quote = body?.querySelector('[data-quote-level="1"]');
  expect(quote?.textContent).toContain(longWord);
  expect(quote?.textContent).not.toContain("five");
  fireEvent.click(screen.getByRole("button", { name: "See More" }));
  expect(quote?.textContent).toContain("five");
  const expectBody = (fixed: boolean) => {
    expect(container.querySelector(".text-scale > .text-reader-body")).toBe(body);
    expect(body?.classList.contains("font-mono")).toBe(fixed);
    expect(body?.classList.contains("whitespace-pre-wrap")).toBe(true);
    expect(body?.classList.contains("break-words")).toBe(true);
    expect(quote?.textContent).toContain("five");
  };
  expectBody(false);
  const renderCalls = () => mock.calls.filter((c) => c.method === "message.render");
  const before = renderCalls().length;
  await act(() => client.settings.set({ plainTextFixedWidth: true }));
  await waitFor(() => expectBody(true));
  await act(() => client.settings.set({ readingFont: "serif" }));
  await waitFor(() => {
    expect(body?.dataset.readingFont).toBeUndefined();
    expect(body?.style.fontFamily).toBe("");
    expect(body?.classList.contains("font-mono")).toBe(true);
  });
  await act(() => client.settings.set({ plainTextFixedWidth: false }));
  await waitFor(() => {
    expectBody(false);
    expect(body?.dataset.readingFont).toBe("serif");
    expect(body?.style.fontFamily).toBe("");
  });
  await waitFor(() => expectBody(false));
  expect(renderCalls()).toHaveLength(before);
});

it("updates an open HTML reader's reading font without changing the rendered HTML", async () => {
  const data = mockData({ inbox: 1 });
  const [message] = data.messages;
  if (!message) throw new Error("no fixture message");
  message.summary.threadId = 0;
  message.summary.flags.seen = true;
  message.html = '<p style="font-family:Courier New,monospace">Own font</p><p>No own font</p>';
  useUI.setState({ selected: [message.summary.id] });
  const mock = new MockTransport(data);
  const client = new Client(mock);
  const { container } = render(
    <Session connect={() => Promise.resolve(mock)} fallback={null}>
      <ReaderContainer />
    </Session>,
  );
  await waitFor(() =>
    expect(container.querySelector("iframe")?.getAttribute("srcdoc")?.includes("Own font")).toBe(true),
  );
  const frame = container.querySelector("iframe");
  const before = frame?.getAttribute("srcdoc") ?? "";
  await act(() => client.settings.set({ readingFont: "system" }));
  await waitFor(() => {
    const srcdoc = container.querySelector("iframe")?.getAttribute("srcdoc") ?? "";
    expect(srcdoc).toContain("@media screen{body{font:14px/1.45 system-ui,sans-serif}}");
    expect(srcdoc).toContain('style="font-family:Courier New,monospace"');
  });
  await act(() => client.settings.set({ readingFont: "serif" }));
  await waitFor(() => {
    const srcdoc = container.querySelector("iframe")?.getAttribute("srcdoc") ?? "";
    expect(srcdoc).toContain('@media screen{body{font:14px/1.45 Georgia,"Times New Roman",serif}}');
  });
  expect(before).toContain("Own font");
});
