import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";

import { Session } from "../data/session";
import { Client, type DraftContent, type DraftKind, ErrorCode } from "../rpc/gen/api";
import { mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { RPCError } from "../rpc/transport";
import { ComposeWindow, SAVE_MS } from "./ComposeWindow";

async function setup(
  opts: { fresh?: boolean; content?: Partial<DraftContent>; kind?: DraftKind; alias?: boolean } = {},
) {
  const mock = new MockTransport(mockData({ inbox: 3, now: new Date("2026-10-07T12:00:00Z") }), { undoMs: 50 });
  const client = new Client(mock);
  const draft = await client.draft.create(opts.kind ? { kind: opts.kind, sourceId: 1 } : { kind: "new" });
  const alias = opts.alias
    ? await client.identity.create({ accountId: draft.accountId, email: "alias@example.test" })
    : undefined;
  if (opts.content) await client.draft.update({ id: draft.id, content: { ...draft.content, ...opts.content } });
  const close = vi.spyOn(window, "close").mockImplementation(() => {});
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>connecting</div>}>
      <ComposeWindow draftId={draft.id} fresh={opts.fresh ?? false} />
    </Session>,
  );
  await screen.findByRole("toolbar", { name: "Compose" });
  const calls = (method: string) => mock.calls.filter((c) => c.method === method);
  return { mock, client, draft, close, calls, alias };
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

  it("discards a fresh draft closed untouched", async () => {
    const user = userEvent.setup();
    const { calls, close } = await setup({ fresh: true });
    await user.click(button("Close"));
    await waitFor(() => expect(close).toHaveBeenCalled());
    expect(calls("draft.delete")).toHaveLength(1);
  });

  it("closes an untouched reply whose draft is already gone", async () => {
    const user = userEvent.setup();
    const { calls, client, close, draft } = await setup({ kind: "reply", fresh: true });
    // The open editor still has its contents, but another client deleted the draft.
    await client.draft.delete({ id: draft.id });
    await user.click(button("Close"));
    await waitFor(() => expect(close).toHaveBeenCalledTimes(1));
    expect(calls("draft.delete")).toHaveLength(2);
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("does not treat another draft deletion error as an already discarded draft", async () => {
    const user = userEvent.setup();
    const { mock, close } = await setup({ kind: "reply", fresh: true });
    const original = mock.call.bind(mock);
    vi.spyOn(mock, "call").mockImplementation((method: string, params: unknown) =>
      method === "draft.delete"
        ? Promise.reject(new RPCError(ErrorCode.unavailable, "maild is away"))
        : original(method, params),
    );
    await user.click(button("Close"));
    expect((await screen.findByRole("alert")).textContent).toContain("maild is away");
    expect(close).not.toHaveBeenCalled();
  });

  it.each(["reply", "replyall", "forward"] as const)(
    "discards an untouched %s instead of listing it in Drafts",
    async (kind) => {
      const user = userEvent.setup();
      const { client, calls, close, draft } = await setup({ kind, fresh: true });
      expect((await client.draft.unsaved({})).map((d) => d.id)).toContain(draft.id);
      // A click in the body, without any editing, is not draft content.
      await user.click(screen.getByRole("textbox", { name: "Message body" }));
      await user.click(button("Close"));
      await waitFor(() => expect(close).toHaveBeenCalled());
      expect(calls("draft.update")).toHaveLength(0);
      expect(await client.draft.unsaved({})).toEqual([]);
    },
  );

  it("keeps a reply with only a recipient typed before Ctrl+W", async () => {
    const user = userEvent.setup();
    const { client, close } = await setup({ kind: "reply", fresh: true });
    await user.type(screen.getByRole("combobox", { name: "Cc" }), "new@example.test");
    await user.keyboard("{Control>}w{/Control}");
    await waitFor(() => expect(close).toHaveBeenCalled());
    expect((await client.draft.unsaved({}))[0]?.content.cc).toContainEqual({ name: "", address: "new@example.test" });
  });

  it("keeps a reply with only the subject edited and autosaved", async () => {
    const user = userEvent.setup();
    const { client, calls, close, draft } = await setup({ kind: "reply", fresh: true });
    await user.type(screen.getByRole("textbox", { name: "Subject" }), " tomorrow");
    await waitFor(() => expect(calls("draft.update")).toHaveLength(1), { timeout: SAVE_MS * 4 });
    await user.click(button("Close"));
    await waitFor(() => expect(close).toHaveBeenCalled());
    expect((await client.draft.unsaved({}))[0]?.content.subject).toBe(`${draft.content.subject} tomorrow`);
  });

  it("keeps a forward with only the body edited", async () => {
    const user = userEvent.setup();
    const { client, close } = await setup({ kind: "forward", fresh: true });
    await user.type(screen.getByRole("textbox", { name: "Message body" }), "Please read.");
    await user.click(button("Close"));
    await waitFor(() => expect(close).toHaveBeenCalled());
    expect((await client.draft.unsaved({}))[0]?.content.html).toContain("Please read.");
  });

  it("keeps a reply all with only the sender changed", async () => {
    const user = userEvent.setup();
    const { client, close, alias } = await setup({ kind: "replyall", fresh: true, alias: true });
    expect(alias).toBeDefined();
    await user.selectOptions(await screen.findByRole("combobox", { name: "From" }), String(alias?.id));
    await user.click(button("Close"));
    await waitFor(() => expect(close).toHaveBeenCalled());
    expect((await client.draft.unsaved({}))[0]?.content.identityId).toBe(alias?.id);
  });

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

  it("shows Bcc from the To-row button and puts the cursor in Bcc without saving", async () => {
    const user = userEvent.setup();
    const { calls } = await setup();
    const show = button("Show Bcc");
    expect(show.textContent).toBe("Bcc");
    expect(show.getAttribute("title")).toBe("Show Bcc (Ctrl+Shift+B)");
    expect(show.getAttribute("aria-keyshortcuts")).toBe("Control+Shift+B");
    expect(show.tabIndex).toBe(-1);
    await user.click(show);
    const bcc = screen.getByRole("combobox", { name: "Bcc" });
    expect(document.activeElement).toBe(bcc);
    expect(screen.queryByRole("button", { name: "Show Bcc" })).toBeNull();
    expect(calls("draft.update")).toHaveLength(0);
  });

  it("uses Ctrl+Shift+B in the message body only for Bcc and does not change or save the draft", async () => {
    const user = userEvent.setup();
    const { calls } = await setup({ content: { html: "<p>Body text</p>" } });
    const body = screen.getByRole("textbox", { name: "Message body" });
    await user.click(body);
    expect(document.activeElement).toBe(body);
    const before = body.innerHTML;
    const updatesBefore = calls("draft.update").length;
    vi.useFakeTimers();
    try {
      fireEvent.keyDown(body, { key: "B", code: "KeyB", keyCode: 66, ctrlKey: true, shiftKey: true });
      expect(body.innerHTML).toBe(before);
      expect(document.activeElement).toBe(screen.getByRole("combobox", { name: "Bcc" }));
      await act(() => vi.advanceTimersByTimeAsync(SAVE_MS + 1));
      expect(calls("draft.update")).toHaveLength(updatesBefore);
    } finally {
      vi.useRealTimers();
    }
    await user.click(button("Show Format Bar"));
    await user.click(button("Quote"));
    expect(body.querySelector("blockquote")?.textContent).toBe("Body text");
  });

  it.each(["Send without an attachment?", "Send Later"])(
    "leaves Bcc and focus alone while %s is open, and Escape still closes it",
    async (title) => {
      const user = userEvent.setup();
      await setup({ content: { html: "<p>See attached</p>", to: [{ name: "", address: "bob@x.test" }] } });
      await waitFor(() => expect(button("Send").disabled).toBe(false));
      if (title === "Send Later") {
        await user.click(button("Send Later"));
        await user.click(screen.getByRole("menuitem", { name: "Send Later…" }));
      } else {
        await user.click(button("Send"));
      }
      const sheet = await screen.findByRole("dialog", { name: title });
      const focused = document.activeElement;
      expect(sheet.contains(focused)).toBe(true);
      expect(screen.queryByRole("combobox", { name: "Bcc" })).toBeNull();
      await user.keyboard("{Control>}{Shift>}b{/Shift}{/Control}");
      expect(document.activeElement).toBe(focused);
      expect(screen.queryByRole("combobox", { name: "Bcc" })).toBeNull();
      await user.keyboard("{Escape}");
      expect(screen.queryByRole("dialog", { name: title })).toBeNull();
      await user.keyboard("{Control>}{Shift>}b{/Shift}{/Control}");
      expect(document.activeElement).toBe(screen.getByRole("combobox", { name: "Bcc" }));
    },
  );

  it("keeps Tab from To on Cc when the Bcc button is hidden", async () => {
    const user = userEvent.setup();
    await setup();
    const to = screen.getByRole("combobox", { name: "To" });
    await user.click(to);
    await user.tab();
    expect(document.activeElement).toBe(screen.getByRole("combobox", { name: "Cc" }));
  });

  it("keeps the Bcc button in the To row with many recipients", async () => {
    await setup({
      content: {
        to: [
          { name: "One", address: "one@x.test" },
          { name: "Two", address: "two@x.test" },
          { name: "Three", address: "three@x.test" },
          { name: "Four", address: "four@x.test" },
          { name: "Five", address: "five@x.test" },
        ],
      },
    });
    const to = screen.getByRole("combobox", { name: "To" });
    const show = button("Show Bcc");
    const toLabel = Array.from(document.querySelectorAll("[data-header-label]")).find((el) => el.textContent === "To:");
    const row = toLabel?.parentElement;
    expect(row?.contains(show)).toBe(true);
    expect(show.className).toContain("shrink-0");
    expect(show.className).not.toContain("absolute");
  });

  it("shows Bcc on Ctrl+Shift+B and the format bar from the toolbar", async () => {
    const user = userEvent.setup();
    await setup();
    expect(screen.queryByRole("combobox", { name: "Bcc" })).toBeNull();
    await user.keyboard("{Control>}{Shift>}b{/Shift}{/Control}");
    const bcc = screen.getByRole("combobox", { name: "Bcc" });
    expect(document.activeElement).toBe(bcc);
    await user.click(button("Show Format Bar"));
    expect(screen.getByRole("toolbar", { name: "Format" })).toBeTruthy();
    expect(button("Show Format Bar").getAttribute("aria-pressed")).toBe("true");
  });

  it("hides an empty Bcc row with the shortcut and returns the cursor to To", async () => {
    const user = userEvent.setup();
    await setup();
    await user.keyboard("{Control>}{Shift>}b{/Shift}{/Control}");
    expect(document.activeElement).toBe(screen.getByRole("combobox", { name: "Bcc" }));
    await user.keyboard("{Control>}{Shift>}b{/Shift}{/Control}");
    expect(screen.queryByRole("combobox", { name: "Bcc" })).toBeNull();
    expect(document.activeElement).toBe(screen.getByRole("combobox", { name: "To" }));
  });

  it("keeps uncommitted Bcc text in the field when the shortcut is pressed", async () => {
    const user = userEvent.setup();
    await setup();
    await user.keyboard("{Control>}{Shift>}b{/Shift}{/Control}");
    const bcc = screen.getByRole<HTMLInputElement>("combobox", { name: "Bcc" });
    await user.type(bcc, "blind@x.test");
    await user.keyboard("{Control>}{Shift>}b{/Shift}{/Control}");
    expect(screen.queryByRole("combobox", { name: "Bcc" })).toBe(bcc);
    expect(document.activeElement).toBe(bcc);
    expect(bcc.value).toBe("blind@x.test");
  });

  it("keeps Bcc open with addresses and moves the cursor there", async () => {
    const user = userEvent.setup();
    await setup({ content: { bcc: [{ name: "", address: "blind@x.test" }] } });
    expect(screen.getByRole("combobox", { name: "Bcc" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Show Bcc" })).toBeNull();
    await user.click(screen.getByRole("combobox", { name: "To" }));
    await user.keyboard("{Control>}{Shift>}b{/Shift}{/Control}");
    expect(screen.getByRole("combobox", { name: "Bcc" })).toBeTruthy();
    expect(document.activeElement).toBe(screen.getByRole("combobox", { name: "Bcc" }));
  });
});
