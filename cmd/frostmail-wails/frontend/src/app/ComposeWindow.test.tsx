import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";

import { Session } from "../data/session";
import { Client, type DraftContent, ErrorCode } from "../rpc/gen/api";
import { mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { CodeNotConnected, RPCError, type Transport } from "../rpc/transport";
import { ComposeWindow, SAVE_MS } from "./ComposeWindow";

async function setup(opts: { fresh?: boolean; content?: Partial<DraftContent>; signature?: string } = {}) {
  const mock = new MockTransport(mockData({ inbox: 3, now: new Date("2026-10-07T12:00:00Z") }), { undoMs: 50 });
  const client = new Client(mock);
  if (opts.signature) await client.identity.update({ id: 1, signatureHtml: opts.signature });
  const draft = await client.draft.create({ kind: "new" });
  if (opts.content) await client.draft.update({ id: draft.id, content: { ...draft.content, ...opts.content } });
  const close = vi.spyOn(window, "close").mockImplementation(() => {});
  const mount = () =>
    render(
      <Session connect={() => Promise.resolve(mock)} fallback={<div>connecting</div>}>
        <ComposeWindow draftId={draft.id} fresh={opts.fresh ?? false} />
      </Session>,
    );
  let view = mount();
  await screen.findByRole("toolbar", { name: "Compose" });
  const reload = async () => {
    view.unmount();
    view = mount();
    await screen.findByRole("toolbar", { name: "Compose" });
  };
  const calls = (method: string) => mock.calls.filter((c) => c.method === method);
  return { mock, client, draft, close, calls, reload };
}

const button = (name: string) => screen.getByRole("button", { name }) as HTMLButtonElement;

afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  document.title = "";
});

describe("ComposeWindow", () => {
  it("shows the draft and titles the window with its subject", async () => {
    await setup({ content: { subject: "Lunch", to: [{ name: "Bob", address: "bob@x.test" }] } });
    expect((screen.getByRole("textbox", { name: "Subject" }) as HTMLInputElement).value).toBe("Lunch");
    expect(screen.getByRole("button", { name: "Bob" }).getAttribute("title")).toBe("Bob <bob@x.test>");
    await waitFor(() => expect(document.title).toBe("Lunch"));
    expect(screen.getByRole("textbox", { name: "Message body" })).toBeTruthy();
  });

  it("saves edits after a pause", async () => {
    const user = userEvent.setup();
    const { calls } = await setup();
    await user.type(screen.getByRole("textbox", { name: "Subject" }), "Hi");
    expect(calls("draft.update")).toHaveLength(0);
    await waitFor(() => expect(calls("draft.update")).toHaveLength(1), { timeout: SAVE_MS * 4 });
    const params = calls("draft.update")[0]?.params as { content: DraftContent };
    expect(params.content.subject).toBe("Hi");
  });

  it("sends only with valid recipients, then closes", async () => {
    const user = userEvent.setup();
    const { calls, close } = await setup({ content: { subject: "Go" } });
    expect(button("Send").disabled).toBe(true);
    await user.type(screen.getByRole("combobox", { name: "To" }), "nope,");
    expect(button("Send").disabled).toBe(true);
    await user.click(screen.getByRole("button", { name: "nope" }));
    await user.keyboard("{Delete}");
    await user.type(screen.getByRole("combobox", { name: "To" }), "bob@x.test,");
    expect(button("Send").disabled).toBe(false);
    await user.click(button("Send"));
    await waitFor(() => expect(close).toHaveBeenCalled());
    const update = calls("draft.update").at(-1)?.params as { content: DraftContent };
    expect(update.content.to).toEqual([{ name: "", address: "bob@x.test" }]);
    expect(calls("draft.send")).toHaveLength(1);
  });

  it("shows a refused send and stays open", async () => {
    const user = userEvent.setup();
    const { mock, close } = await setup({ content: { to: [{ name: "", address: "bob@x.test" }] } });
    const original = mock.call.bind(mock);
    vi.spyOn(mock, "call").mockImplementation((method: string, params: unknown) =>
      method === "draft.send" ? Promise.reject(new Error("the server is unhappy")) : original(method, params),
    );
    await user.click(button("Send"));
    expect((await screen.findByRole("alert")).textContent).toContain("the server is unhappy");
    expect(close).not.toHaveBeenCalled();
    expect(button("Send").disabled).toBe(false);
  });

  it("does not send when the latest save fails, and keeps the edits", async () => {
    const user = userEvent.setup();
    const { mock, close, calls } = await setup({
      content: { subject: "Old", to: [{ name: "", address: "bob@x.test" }] },
    });
    const original = mock.call.bind(mock);
    const failing = vi
      .spyOn(mock, "call")
      .mockImplementation((method: string, params: unknown) =>
        method === "draft.update" ? Promise.reject(new Error("maild is away")) : original(method, params),
      );
    const subject = screen.getByRole("textbox", { name: "Subject" }) as HTMLInputElement;
    await user.clear(subject);
    await user.type(subject, "New");
    await user.click(button("Send"));
    // maild still holds "Old": sending now would send that.
    expect((await screen.findByRole("alert")).textContent).toContain("The draft was not saved: maild is away");
    await waitFor(() => expect(button("Send").disabled).toBe(false));
    expect(calls("draft.send")).toHaveLength(0);
    expect(close).not.toHaveBeenCalled();
    expect(subject.value).toBe("New");

    // With maild back, the same press saves the edits, then sends them.
    failing.mockRestore();
    await user.click(button("Send"));
    await waitFor(() => expect(close).toHaveBeenCalled());
    const saved = calls("draft.update").at(-1)?.params as { content: DraftContent };
    expect(saved.content.subject).toBe("New");
    expect(calls("draft.send")).toHaveLength(1);
  });

  it("asks before closing a draft whose save failed, and stays open on No", async () => {
    const user = userEvent.setup();
    const { mock, close } = await setup({ content: { subject: "Old" } });
    const original = mock.call.bind(mock);
    vi.spyOn(mock, "call").mockImplementation((method: string, params: unknown) =>
      method === "draft.update" ? Promise.reject(new Error("maild is away")) : original(method, params),
    );
    const confirm = vi.fn(() => false);
    vi.stubGlobal("confirm", confirm);
    await user.type(screen.getByRole("textbox", { name: "Subject" }), "er");
    await user.click(button("Close"));
    await waitFor(() => expect(confirm).toHaveBeenCalledTimes(1));
    expect(close).not.toHaveBeenCalled();
    confirm.mockReturnValue(true);
    await user.click(button("Close"));
    await waitFor(() => expect(close).toHaveBeenCalled());
  });

  it("discards a fresh draft closed with only its initial signature", async () => {
    const user = userEvent.setup();
    const { calls, close, client, draft } = await setup({ fresh: true, signature: "<p>Initial signature</p>" });
    expect(screen.getByRole("textbox", { name: "Message body" }).textContent).toContain("Initial signature");
    await user.click(button("Close"));
    await waitFor(() => expect(close).toHaveBeenCalled());
    expect(calls("draft.update")).toHaveLength(0);
    expect(calls("draft.delete")).toHaveLength(1);
    await expect(client.draft.get({ id: draft.id })).rejects.toThrow();
  });

  it.each(["content", "attachment"])(
    "keeps a same-account draft with saved %s after reload and close",
    async (edit) => {
      const user = userEvent.setup();
      const { calls, close, client, draft, reload } = await setup({
        fresh: true,
        signature: "<p>Initial signature</p>",
      });
      if (edit === "content") {
        await user.type(screen.getByRole("textbox", { name: "Subject" }), "Autosaved subject");
      } else {
        await client.draft.attach({ id: draft.id, path: "/fixture/fixture.txt" });
      }
      const read = () => client.draft.get({ id: draft.id });
      await waitFor(async () => expect((await read()).disposable).toBe(false), { timeout: SAVE_MS * 4 });
      await reload();
      await user.click(button("Close"));
      await waitFor(() => expect(close).toHaveBeenCalled());
      expect(calls("draft.delete")).toHaveLength(0);
      const saved = await read();
      expect(saved.accountId).toBe(draft.accountId);
      expect(saved.content.html).toContain("Initial signature");
      if (edit === "content") expect(saved.content.subject).toBe("Autosaved subject");
      else expect(saved.attachments).toMatchObject([{ filename: "fixture.txt" }]);
    },
  );

  it("keeps a reopened draft closed untouched, saving pending edits first", async () => {
    const user = userEvent.setup();
    const { calls, close } = await setup({ fresh: false });
    await user.click(button("Close"));
    await waitFor(() => expect(close).toHaveBeenCalled());
    expect(calls("draft.delete")).toHaveLength(0);

    close.mockClear();
    await user.type(screen.getByRole("textbox", { name: "Subject" }), "x");
    await user.click(button("Close"));
    await waitFor(() => expect(close).toHaveBeenCalled());
    expect(calls("draft.update").length).toBeGreaterThan(0);
  });

  it("persists edits before a delayed delete, including when the editor remounts before refusal", async () => {
    vi.stubGlobal("confirm", () => true);
    const { mock, client, draft, close, reload, calls } = await setup({ fresh: true });
    const original = mock.call.bind(mock);
    let refuse: ((error: Error) => void) | undefined;
    const deleting = vi.fn(
      () =>
        new Promise<never>((_, reject) => {
          refuse = reject;
        }),
    );
    vi.spyOn(mock, "call").mockImplementation((method: string, params: unknown) =>
      method === "draft.delete" ? deleting() : original(method, params),
    );

    fireEvent.change(screen.getByRole("textbox", { name: "Subject" }), { target: { value: "Saved before delete" } });
    fireEvent.click(button("Delete Draft"));
    await waitFor(() => expect(deleting).toHaveBeenCalledOnce());
    expect((await client.draft.get({ id: draft.id })).content.subject).toBe("Saved before delete");
    expect(screen.getByLabelText("Message body").getAttribute("contenteditable")).toBe("false");

    await reload();
    expect(screen.getByRole("textbox", { name: "Subject" })).toHaveProperty("value", "Saved before delete");
    const reads = calls("draft.get").length;
    refuse?.(new RPCError(ErrorCode.conflict, "Delete refused"));
    await waitFor(() => expect(calls("draft.get")).toHaveLength(reads + 1));
    expect(close).not.toHaveBeenCalled();
    expect(deleting).toHaveBeenCalledOnce();
    expect((await client.draft.get({ id: draft.id })).disposable).toBe(false);
  });

  it("reconciles a lost applied delete by reading the original ID without repeating the delete", async () => {
    vi.stubGlobal("confirm", () => true);
    const { mock, client, draft, close, calls } = await setup({ fresh: true });
    const original = mock.call.bind(mock);
    const deleting = vi.fn(async () => {
      await original("draft.delete", { id: draft.id });
      throw new RPCError(CodeNotConnected, "Delete reply lost");
    });
    vi.spyOn(mock, "call").mockImplementation((method: string, params: unknown) =>
      method === "draft.delete" ? deleting() : original(method, params),
    );
    fireEvent.change(screen.getByRole("textbox", { name: "Subject" }), { target: { value: "Last edit" } });
    fireEvent.click(button("Delete Draft"));
    await waitFor(() => expect(close).toHaveBeenCalledOnce());
    expect(calls("draft.update")).toHaveLength(1);
    expect(calls("draft.delete")).toHaveLength(1);
    expect(calls("draft.get")).toHaveLength(2);
    expect(deleting).toHaveBeenCalledOnce();
    expect(await client.draft.list({})).toEqual([]);
  });

  it("checks the same draft after reconnect when the applied delete lost its connection", async () => {
    vi.stubGlobal("confirm", () => true);
    const mock = new MockTransport(mockData({ inbox: 1 }));
    const client = new Client(mock);
    const draft = await client.draft.create({ kind: "new" });
    const close = vi.spyOn(window, "close").mockImplementation(() => {});
    let disconnect = (_reason: string) => {};
    let offline = false;
    const old: Transport = {
      maild: "local",
      onClose: (handler) => {
        disconnect = handler;
        return () => {};
      },
      onEvent: (handler) => mock.onEvent(handler),
      call: async <T,>(method: string, params: unknown) => {
        if (offline) throw new RPCError(CodeNotConnected, "connection closed");
        const result = await mock.call<T>(method, params);
        if (method === "draft.delete") {
          offline = true;
          disconnect("Delete reply lost");
          throw new RPCError(CodeNotConnected, "Delete reply lost");
        }
        return result;
      },
    };
    const connect = vi.fn<() => Promise<Transport>>().mockResolvedValueOnce(old).mockResolvedValue(mock);
    render(
      <Session connect={connect} keepOnDisconnect={() => true} fallback={<div>connecting</div>}>
        <ComposeWindow draftId={draft.id} fresh />
      </Session>,
    );
    fireEvent.change(await screen.findByRole("textbox", { name: "Subject" }), { target: { value: "Before delete" } });
    fireEvent.click(button("Delete Draft"));
    await waitFor(() => expect(close).toHaveBeenCalledOnce(), { timeout: 3500 });
    expect(connect).toHaveBeenCalledTimes(2);
    expect(mock.calls.filter((call) => call.method === "draft.delete")).toHaveLength(1);
    expect(mock.calls.filter((call) => call.method === "draft.get").at(-1)?.params).toEqual({ id: draft.id });
    expect(await client.draft.list({})).toEqual([]);
  });

  it("deletes an empty draft without asking", async () => {
    const user = userEvent.setup();
    const confirm = vi.fn(() => true);
    vi.stubGlobal("confirm", confirm);
    const { calls, close } = await setup();
    await user.click(button("Delete Draft"));
    await waitFor(() => expect(close).toHaveBeenCalled());
    expect(confirm).not.toHaveBeenCalled();
    expect(calls("draft.delete")).toHaveLength(1);
  });

  it("asks before deleting a draft with content", async () => {
    const user = userEvent.setup();
    const confirm = vi.fn(() => false);
    vi.stubGlobal("confirm", confirm);
    const { calls, close } = await setup({ content: { subject: "Keep me" } });
    await user.click(button("Delete Draft"));
    expect(confirm).toHaveBeenCalled();
    expect(calls("draft.delete")).toHaveLength(0);
    expect(close).not.toHaveBeenCalled();
  });

  it("shows Bcc on Ctrl+Shift+B and the format bar from the toolbar", async () => {
    const user = userEvent.setup();
    await setup();
    expect(screen.queryByRole("combobox", { name: "Bcc" })).toBeNull();
    await user.keyboard("{Control>}{Shift>}b{/Shift}{/Control}");
    expect(screen.getByRole("combobox", { name: "Bcc" })).toBeTruthy();
    await user.click(button("Show Format Bar"));
    expect(screen.getByRole("toolbar", { name: "Format" })).toBeTruthy();
    expect(button("Show Format Bar").getAttribute("aria-pressed")).toBe("true");
  });
});

it.each(["Send", "Close"])("allows %s after a failed attachment without another edit", async (action) => {
  const { close, calls } = await setup({ content: { to: [{ name: "", address: "bob@x.test" }] } });
  const confirm = vi.fn(() => false);
  vi.stubGlobal("confirm", confirm);
  fireEvent.change(screen.getByLabelText("Files to attach"), {
    target: { files: [new File([], "empty.txt")] },
  });
  expect((await screen.findByRole("alert")).textContent).toContain("empty.txt was not attached");
  await waitFor(() => expect(button("Send").disabled).toBe(false));
  fireEvent.click(button(action));
  await waitFor(() => expect(close).toHaveBeenCalledOnce());
  expect(confirm).not.toHaveBeenCalled();
  expect(calls("draft.send")).toHaveLength(action === "Send" ? 1 : 0);
});

it("autosaves text while an upload is still pending", async () => {
  const { mock, calls } = await setup();
  const original = mock.call.bind(mock);
  let finish: (() => void) | undefined;
  vi.spyOn(mock, "call").mockImplementation((method: string, params: unknown) => {
    if (method !== "draft.attachData") return original(method, params);
    return new Promise((_resolve, reject) => {
      finish = () => reject(new Error("fixture upload refused"));
    });
  });
  fireEvent.change(screen.getByLabelText("Files to attach"), {
    target: { files: [new File(["hello"], "held.txt")] },
  });
  try {
    await waitFor(() => expect(finish).toBeDefined());
    fireEvent.change(screen.getByRole("textbox", { name: "Subject" }), { target: { value: "Saved while uploading" } });
    await waitFor(() => {
      expect(calls("draft.update").at(-1)?.params).toMatchObject({ content: { subject: "Saved while uploading" } });
    });
  } finally {
    finish?.();
  }
});
