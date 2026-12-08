import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import type { Editor } from "@tiptap/react";
import { afterEach, expect, it, vi } from "vitest";

import { Session } from "../data/session";
import { Client, type DraftMoveParams, ErrorCode } from "../rpc/gen/api";
import { mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { CodeNotConnected, RPCError, type Transport } from "../rpc/transport";
import { ComposeWindow, SAVE_MS } from "./ComposeWindow";

afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

function accounts() {
  const data = mockData({ inbox: 1 });
  const first = data.accounts[0];
  if (!first) throw new Error("expected fixture account");
  data.accounts.push(
    { ...first, id: 2, kind: "gmail", email: "gmail@mailtest.test", displayName: "Gmail" },
    { ...first, id: 3, email: "read@mailtest.test", displayName: "Read only", readOnly: true },
    { ...first, id: 4, email: "third@mailtest.test", displayName: "Third account" },
  );
  return new MockTransport(data);
}

it.each([2, 4])("recovers the committed move and saves later edits for sender %i", async (lastAccount) => {
  const mock = accounts();
  const client = new Client(mock);
  const d = await client.draft.create({ kind: "new", to: [{ name: "", address: "recipient@mailtest.test" }] });
  const close = vi.spyOn(window, "close").mockImplementation(() => {});
  vi.stubGlobal(
    "confirm",
    vi.fn(() => true),
  );
  const call = mock.call.bind(mock);
  let disconnect = (_reason: string) => {};
  let releaseUpload: (() => void) | undefined;
  const moves: DraftMoveParams[] = [];
  let disconnected = false;
  const first: Transport = {
    ...mock,
    maild: "local",
    onClose: (handler) => {
      disconnect = handler;
      return () => {};
    },
    onEvent: (handler) => mock.onEvent(handler),
    call: async <T,>(method: string, params: unknown): Promise<T> => {
      if (disconnected) throw new RPCError(CodeNotConnected, "connection closed");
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
        disconnected = true;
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
      if (method === "draft.delete") throw new RPCError(ErrorCode.conflict, "Delete refused by maild");
      return call<T>(method, params);
    },
  };
  const connect = vi.fn<() => Promise<Transport>>().mockResolvedValueOnce(first).mockResolvedValue(second);
  render(
    <Session connect={connect} keepOnDisconnect={() => true} fallback={<div>connecting</div>}>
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
  if (lastAccount !== 2) fireEvent.change(from, { target: { value: String(lastAccount) } });
  fireEvent.click(screen.getByRole("button", { name: "Delete Draft" }));
  await waitFor(() =>
    expect(screen.getByRole("alert").textContent).toContain("The sending account change has not been confirmed"),
  );
  expect(close).not.toHaveBeenCalled();
  expect(subject).toHaveProperty("value", "While disconnected");
  await waitFor(() => expect(connect).toHaveBeenCalledTimes(2), { timeout: 3000 });
  await waitFor(() => expect(moves).toHaveLength(lastAccount === 2 ? 2 : 3));
  expect(moves[1]).toEqual(moves[0]);
  await waitFor(async () => {
    const drafts = await client.draft.list({});
    expect(drafts).toHaveLength(1);
    expect(drafts[0]).toMatchObject({
      accountId: lastAccount,
      content: { subject: "While disconnected", identityId: lastAccount },
      attachments: [{ filename: "notes.txt" }],
    });
  });
  expect(screen.getByRole("textbox", { name: "Subject" })).toBe(subject);
  fireEvent.change(subject, { target: { value: "Still editing after recovery" } });
  fireEvent.click(screen.getByRole("button", { name: "Delete Draft" }));
  await waitFor(() => expect(screen.getByRole("alert").textContent).toContain("Delete refused by maild"));
  expect(close).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole("button", { name: "Send" }));
  await waitFor(() => expect(close).toHaveBeenCalled());
  const moved = (await client.draft.list({}))[0];
  expect(moved?.id).not.toBe(d.id);
  expect(moved?.content.subject).toBe("Still editing after recovery");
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

it("keeps the moved body and attachment when closing a reload of a stale fresh URL", async () => {
  const mock = accounts();
  const client = new Client(mock);
  const original = await client.draft.create({ kind: "new" });
  const attachment = await client.draft.attach({ id: original.id, path: "/fixture/sender-proof.txt" });
  const moved = await client.draft.move({
    id: original.id,
    accountId: 2,
    content: { ...original.content, identityId: 2, subject: "Moved", html: "<p>Saved body</p>" },
  });
  const close = vi.spyOn(window, "close").mockImplementation(() => {});
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>connecting</div>}>
      <ComposeWindow draftId={moved.id} fresh />
    </Session>,
  );
  await screen.findByText("sender-proof.txt");
  expect((await screen.findByRole("textbox", { name: "Message body" })).textContent).toContain("Saved body");
  fireEvent.click(screen.getByRole("button", { name: "Close" }));
  await waitFor(() => expect(close).toHaveBeenCalledOnce());
  expect(mock.calls.some((call) => call.method === "draft.delete")).toBe(false);
  const saved = await client.draft.get({ id: moved.id });
  expect(saved.content.html).toBe("<p>Saved body</p>");
  expect(saved.attachments).toEqual([attachment]);
});

it("keeps the mailbox account as the initial sender and allows switching away", async () => {
  const mock = accounts();
  const client = new Client(mock);
  const d = await client.draft.create({ kind: "new", accountId: 2 });
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>connecting</div>}>
      <ComposeWindow draftId={d.id} fresh />
    </Session>,
  );
  const from = (await screen.findByRole("combobox", { name: "From" })) as HTMLSelectElement;
  expect(from.value).toBe("2");
  fireEvent.change(from, { target: { value: "1" } });
  await waitFor(async () => {
    const drafts = await client.draft.list({});
    expect(drafts).toHaveLength(1);
    expect(drafts[0]).toMatchObject({ accountId: 1, content: { identityId: 1 } });
  });
});

async function signatureSetup(original = "<p>Original sender</p>", destination = "<p>Destination sender</p>") {
  const mock = accounts();
  const client = new Client(mock);
  await client.identity.update({ id: 1, signatureHtml: original });
  await client.identity.update({ id: 2, signatureHtml: destination });
  await client.identity.update({ id: 4, signatureHtml: "<p>Third signature</p>" });
  const draft = await client.draft.create({ kind: "new" });
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>connecting</div>}>
      <ComposeWindow draftId={draft.id} fresh />
    </Session>,
  );
  const from = await screen.findByRole("combobox", { name: "From" });
  const body = (await screen.findByRole("textbox", { name: "Message body" })) as HTMLElement & { editor: Editor };
  const moveTo = async (accountId: number) => {
    fireEvent.change(from, { target: { value: String(accountId) } });
    return waitFor(
      async () => {
        const drafts = await client.draft.list({});
        expect(drafts).toHaveLength(1);
        expect(drafts[0]?.accountId).toBe(accountId);
        return drafts[0];
      },
      { timeout: SAVE_MS * 4 },
    );
  };
  return { body, client, draft, mock, moveTo };
}

it("replaces an untouched generated signature on consecutive sender switches", async () => {
  const { body, moveTo } = await signatureSetup();
  expect(body.textContent).toBe("Original sender");
  expect((await moveTo(2))?.content.html).toContain("<p>Destination sender</p>");
  expect(body.textContent).toBe("Destination sender");
  expect((await moveTo(4))?.content.html).toContain("<p>Third signature</p>");
  expect(body.textContent).toBe("Third signature");
});

it("replaces the generated signature while retaining matching body text and an attachment", async () => {
  const { body, client, draft, mock, moveTo } = await signatureSetup();
  const originalCall = mock.call.bind(mock);
  vi.spyOn(mock, "call").mockImplementation(async (method, params) => {
    if (method !== "draft.attachData") return originalCall(method, params);
    const attachment = await client.draft.attach({ id: draft.id, path: "/fixture/notes.txt" });
    return { uploadId: "fixture", received: 5, attachment };
  });
  act(() => {
    const { state, view } = body.editor;
    view.dispatch(state.tr.insertText("Original sender", 1));
  });
  fireEvent.change(screen.getByLabelText("Files to attach"), {
    target: { files: [new File(["hello"], "notes.txt", { type: "text/plain" })] },
  });
  await screen.findByText("notes.txt");
  const moved = await moveTo(2);
  expect(moved?.content.html).toBe("<p>Original sender</p><p><br></p><p>Destination sender</p>");
  expect(moved?.attachments).toMatchObject([{ filename: "notes.txt" }]);
});

it("keeps an edited signature on this and subsequent sender switches", async () => {
  const { body, moveTo } = await signatureSetup();
  act(() => {
    const { state, view } = body.editor;
    view.dispatch(state.tr.insertText(" (edited)", state.doc.content.size - 1));
  });
  for (const account of [2, 4]) {
    expect((await moveTo(account))?.content.html).toContain("<p>Original sender (edited)</p>");
    expect(body.textContent).toBe("Original sender (edited)");
  }
});

it("replaces an untouched signature with no signature and can add one on the next switch", async () => {
  const { body, moveTo } = await signatureSetup("<p>Original sender</p>", "");
  expect((await moveTo(2))?.content.html).not.toContain("Original sender");
  expect(body.textContent).toBe("");
  expect((await moveTo(4))?.content.html).toContain("<p>Third signature</p>");
});

it("leaves a deliberately removed signature absent on the next sender", async () => {
  const { body, moveTo } = await signatureSetup();
  act(() => {
    const { state, view } = body.editor;
    const beforeSignature = state.doc.child(0).nodeSize + state.doc.child(1).nodeSize;
    view.dispatch(state.tr.delete(beforeSignature, state.doc.content.size));
  });
  expect((await moveTo(2))?.content.html).not.toContain("Destination sender");
  expect(body.textContent).toBe("");
});

it("adds the destination signature when the first sender has none", async () => {
  const { body, moveTo } = await signatureSetup("");
  act(() => {
    const { state, view } = body.editor;
    view.dispatch(state.tr.insertText("Body", 1));
  });
  expect((await moveTo(2))?.content.html).toBe("<p>Body</p><p><br></p><p>Destination sender</p>");
});
