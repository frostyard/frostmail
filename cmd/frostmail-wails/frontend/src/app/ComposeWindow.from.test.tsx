import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";

import { Session } from "../data/session";
import { Client, type DraftMoveParams } from "../rpc/gen/api";
import { mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { CodeNotConnected, RPCError, type Transport } from "../rpc/transport";
import { ComposeWindow } from "./ComposeWindow";

afterEach(() => vi.restoreAllMocks());

function accounts() {
  const data = mockData({ inbox: 1 });
  const first = data.accounts[0];
  if (!first) throw new Error("expected fixture account");
  data.accounts.push(
    { ...first, id: 2, kind: "gmail", email: "gmail@mailtest.test", displayName: "Gmail" },
    { ...first, id: 3, email: "read@mailtest.test", displayName: "Read only", readOnly: true },
  );
  return new MockTransport(data);
}

it("keeps an upload and later edits when the move commits before its reply is lost", async () => {
  const mock = accounts();
  const client = new Client(mock);
  const d = await client.draft.create({ kind: "new", to: [{ name: "", address: "recipient@mailtest.test" }] });
  const close = vi.spyOn(window, "close").mockImplementation(() => {});
  const call = mock.call.bind(mock);
  let disconnect = (_reason: string) => {};
  let releaseUpload: (() => void) | undefined;
  const moves: DraftMoveParams[] = [];
  const first: Transport = {
    ...mock,
    maild: "local",
    onClose: (handler) => {
      disconnect = handler;
      return () => {};
    },
    onEvent: (handler) => mock.onEvent(handler),
    call: async <T,>(method: string, params: unknown): Promise<T> => {
      if (method === "draft.attachData") {
        await new Promise<void>((resolve) => {
          releaseUpload = resolve;
        });
        const attachment = await client.draft.attach({ id: d.id, path: "/fixture/notes.txt" });
        return { uploadId: "fixture", received: 5, attachment } as T;
      }
      if (method === "draft.move") {
        moves.push(params as DraftMoveParams);
        await call(method, params);
        disconnect("reply lost");
        throw new RPCError(CodeNotConnected, "reply lost");
      }
      return call<T>(method, params);
    },
  };
  const second: Transport = {
    maild: "local",
    onClose: () => () => {},
    onEvent: (handler) => mock.onEvent(handler),
    call: <T,>(method: string, params: unknown) => {
      if (method === "draft.move") moves.push(params as DraftMoveParams);
      return call<T>(method, params);
    },
  };
  const connect = vi.fn<() => Promise<Transport>>().mockResolvedValueOnce(first).mockResolvedValue(second);
  render(
    <Session connect={connect} keepOnDisconnect fallback={<div>connecting</div>}>
      <ComposeWindow draftId={d.id} fresh />
    </Session>,
  );
  const from = (await screen.findByRole("combobox", { name: "From" })) as HTMLSelectElement;
  expect(from.value).toBe(String(d.content.identityId));
  expect(screen.getByRole("option", { name: /Gmail/ })).toBeTruthy();
  expect(screen.queryByRole("option", { name: /Read only/ })).toBeNull();
  fireEvent.change(screen.getByLabelText("Files to attach"), {
    target: { files: [new File(["hello"], "notes.txt", { type: "text/plain" })] },
  });
  await waitFor(() => expect(releaseUpload).toBeDefined());
  const subject = screen.getByRole("textbox", { name: "Subject" });
  fireEvent.change(subject, { target: { value: "Before move" } });
  fireEvent.change(from, { target: { value: "2" } });
  expect(screen.getByRole("button", { name: "Send" })).toHaveProperty("disabled", true);
  expect(moves).toHaveLength(0);
  await act(async () => releaseUpload?.());
  await screen.findByRole("alert");
  expect(moves).toHaveLength(1);
  fireEvent.change(subject, { target: { value: "While disconnected" } });
  await waitFor(() => expect(connect).toHaveBeenCalledTimes(2), { timeout: 3000 });
  await waitFor(() => expect(moves).toHaveLength(2));
  expect(moves[1]).toEqual(moves[0]);
  await waitFor(async () => {
    const drafts = await client.draft.list({});
    expect(drafts).toHaveLength(1);
    expect(drafts[0]).toMatchObject({
      accountId: 2,
      content: { subject: "While disconnected", identityId: 2 },
      attachments: [{ filename: "notes.txt" }],
    });
  });
  expect(screen.getByRole("textbox", { name: "Subject" })).toBe(subject);
  fireEvent.click(screen.getByRole("button", { name: "Send" }));
  await waitFor(() => expect(close).toHaveBeenCalled());
  const moved = (await client.draft.list({}))[0];
  expect(moved?.id).not.toBe(d.id);
  expect(mock.calls.find((c) => c.method === "draft.send")?.params).toEqual({ id: moved?.id });
});

it("keeps a reopened draft's identities scoped to its account", async () => {
  const mock = accounts();
  const client = new Client(mock);
  const d = await client.draft.create({ kind: "new", accountId: 2 });
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>connecting</div>}>
      <ComposeWindow draftId={d.id} fresh={false} />
    </Session>,
  );
  await waitFor(() => expect(mock.calls.find((c) => c.method === "identity.list")?.params).toEqual({ accountId: 2 }));
  expect(screen.queryByRole("combobox", { name: "From" })).toBeNull();
});
