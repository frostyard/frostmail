import { fireEvent, render, screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import { Session } from "../data/session";
import { Client, type Draft } from "../rpc/gen/api";
import { mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { ComposeWindow } from "./ComposeWindow";

it("updates the budget on focus without replacing a reopened draft's files or unsaved text", async () => {
  const mock = new MockTransport(mockData({ inbox: 3 }));
  const client = new Client(mock);
  const saved = await client.draft.create({ kind: "new" });
  const file = { id: 1, filename: "keep.bin", size: 30_000_000, contentType: "application/octet-stream" };
  let attachmentLimitBytes: number | undefined;
  const call = mock.call.bind(mock);
  vi.spyOn(mock, "call").mockImplementation(async (method, params) => {
    if (method === "draft.get") {
      const draft = (await call(method, params)) as Draft;
      return { ...draft, attachments: [file], attachmentLimitBytes };
    }
    return call(method, params);
  });
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>Connecting</div>}>
      <ComposeWindow draftId={saved.id} fresh={false} />
    </Session>,
  );
  // An older daemon may omit the field; the window does not assume 25 MB.
  await screen.findByText("1 file, 30 MB");
  const subject = screen.getByRole<HTMLInputElement>("textbox", { name: "Subject" });
  fireEvent.change(subject, { target: { value: "Unsaved subject" } });
  attachmentLimitBytes = 25_461_735;
  fireEvent.focus(window);
  await screen.findByText("1 file, 30 MB — over the 25.4 MB limit");
  expect(screen.getByRole("button", { name: "Remove keep.bin" })).toBeTruthy();
  expect(subject.value).toBe("Unsaved subject");
});
