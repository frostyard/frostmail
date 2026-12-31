import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, onTestFinished, vi } from "vitest";
import { Session } from "../data/session";
import { Client, type Draft, ErrorCode } from "../rpc/gen/api";
import { mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { RPCError } from "../rpc/transport";
import { ComposeWindow } from "./ComposeWindow";

const recipient = { name: "Ann", address: "ann@mailtest.test" };
const from = () => screen.getByRole<HTMLSelectElement>("combobox", { name: "From" });
const send = () => screen.getByRole<HTMLButtonElement>("button", { name: "Send" });
const b = 40;

function deferred() {
  let resolve = () => {};
  const promise = new Promise<void>((done) => {
    resolve = done;
  });
  onTestFinished(resolve);
  return { promise, resolve };
}

async function setup({ inReplyTo, signedBody }: { inReplyTo?: string; signedBody?: string } = {}) {
  const data = mockData({ inbox: 3 });
  const [first] = data.accounts;
  if (!first) throw new Error("missing fixture account");
  data.accounts.push(
    { ...first, id: b, email: "work@mailtest.test", displayName: "Work" },
    { ...first, id: b + 1, email: "readonly@mailtest.test", readOnly: true },
  );
  const mock = new MockTransport(data);
  const client = new Client(mock);
  const draft = await client.draft.create({ kind: "new", to: [recipient] });
  if (signedBody !== undefined) {
    await client.identity.update({ id: draft.content.identityId, signatureHtml: "<p>Personal</p>" });
    await client.identity.update({ id: b, signatureHtml: "<p>Work</p>" });
    await client.draft.update({ id: draft.id, content: { ...draft.content, html: signedBody } });
  }
  const orig = mock.call.bind(mock);
  const stub = vi.spyOn(mock, "call").mockImplementation(async (method, params) => {
    const answer = await orig(method, params);
    return method === "draft.get" && inReplyTo ? { ...(answer as Draft), inReplyTo } : answer;
  });
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>Connecting</div>}>
      <ComposeWindow draftId={draft.id} fresh={true} />
    </Session>,
  );
  if (inReplyTo) await waitFor(() => expect(send().disabled).toBe(false));
  else await screen.findByRole("option", { name: "Work <work@mailtest.test>" });
  return { mock, client, draft, orig, stub };
}

afterEach(() => vi.restoreAllMocks());

describe("changing From to another account", () => {
  it("waits for an attachment and the old save, then changes the visible From and discards the old draft", async () => {
    const user = userEvent.setup();
    const { mock, client, draft, orig, stub } = await setup();
    const upload = deferred();
    const copy = deferred();
    const methods: string[] = [];
    stub.mockImplementation(async (method, params) => {
      methods.push(method);
      if (method === "draft.attachData") {
        await upload.promise;
        const attachment = await orig("draft.attach", { id: draft.id, path: "/tmp/keep.txt" });
        return { attachment };
      }
      if (method === "draft.copyToAccount") {
        await copy.promise;
        return { ...((await orig(method, params)) as Draft), attachmentLimitBytes: 500 };
      }
      return orig(method, params);
    });
    expect(screen.queryByRole("option", { name: /readonly@mailtest.test/ })).toBeNull();
    await user.type(screen.getByRole("textbox", { name: "Subject" }), "Keep these words");
    await user.upload(screen.getByLabelText("Files to attach"), new File(["file data"], "keep.txt"));
    await waitFor(() => expect(methods).toContain("draft.attachData"));
    await user.selectOptions(from(), String(b));
    expect(from().value).toBe(String(draft.content.identityId));
    expect(send().disabled).toBe(true);
    expect(methods).not.toContain("draft.copyToAccount");
    upload.resolve();
    await waitFor(() => expect(methods).toContain("draft.copyToAccount"));
    expect(methods.indexOf("draft.update")).toBeLessThan(methods.indexOf("draft.copyToAccount"));
    expect(methods).not.toContain("draft.delete");
    expect(send().disabled).toBe(true);
    fireEvent.keyDown(window, { key: "Enter", ctrlKey: true });
    copy.resolve();
    await waitFor(() => expect(from().value).toBe(String(b)));
    expect(screen.getByRole<HTMLInputElement>("textbox", { name: "Subject" }).value).toBe("Keep these words");
    expect(screen.getByText("keep.txt")).toBeTruthy();
    expect(screen.getByText("1 file, 1 KB — over the 500 bytes limit")).toBeTruthy();
    const drafts = await client.draft.list({});
    expect(drafts).toMatchObject([{ accountId: b, content: { subject: "Keep these words", to: [recipient] } }]);
    expect(drafts[0]?.id).not.toBe(draft.id);
    expect(mock.calls.filter((c) => c.method === "draft.send")).toHaveLength(0);
  });

  it("leaves the saved and visible body unchanged when the accounts have different signatures", async () => {
    const user = userEvent.setup();
    const html = "<p>Keep all the words.</p><p><br></p><p>Personal</p>";
    const { client } = await setup({ signedBody: html });
    const before = screen.getByLabelText("Message body").innerHTML;
    await user.selectOptions(from(), String(b));
    await waitFor(() => expect(from().value).toBe(String(b)));
    expect(screen.getByLabelText("Message body").innerHTML).toBe(before);
    const drafts = await client.draft.list({});
    expect(drafts).toMatchObject([{ accountId: b, content: { html } }]);
  });

  it("keeps the original if an in-flight attachment is refused", async () => {
    const user = userEvent.setup();
    const { client, draft, orig, stub } = await setup();
    const upload = deferred();
    stub.mockImplementation(async (method, params) => {
      if (method === "draft.attachData") {
        await upload.promise;
        throw new Error("not accepted");
      }
      return orig(method, params);
    });
    await user.upload(screen.getByLabelText("Files to attach"), new File(["data"], "keep.txt"));
    await waitFor(() => expect(stub.mock.calls.some(([method]) => method === "draft.attachData")).toBe(true));
    await user.selectOptions(from(), String(b));
    upload.resolve();
    expect((await screen.findByRole("alert")).textContent).toContain("keep.txt was not attached");
    expect(stub.mock.calls.some(([method]) => method === "draft.copyToAccount" || method === "draft.delete")).toBe(
      false,
    );
    expect(await client.draft.list({})).toMatchObject([{ id: draft.id }]);
  });

  it.each([
    { fail: "draft.update", lost: false, count: 1, switched: false, notice: /not saved/i },
    { fail: "draft.get", lost: false, count: 1, switched: false, notice: /refused/i },
    { fail: "draft.copyToAccount", lost: false, count: 1, switched: false, notice: /refused/i },
    { fail: "draft.copyToAccount", lost: true, count: 2, switched: false, notice: /not confirmed/i },
    { fail: "draft.delete", lost: false, count: 2, switched: true, notice: /that change was refused/i },
    { fail: "draft.delete", lost: true, count: 1, switched: true, notice: /discard was not confirmed/i },
  ])("keeps the text when $fail fails (lost reply: $lost)", async ({ fail, lost, count, switched, notice }) => {
    const user = userEvent.setup();
    const { client, draft, orig, stub } = await setup();
    stub.mockImplementation(async (method, params) => {
      if (method !== fail) return orig(method, params);
      if (lost) {
        await orig(method, params);
        throw new Error("lost response");
      }
      throw new RPCError(ErrorCode.conflict, "That change was refused.");
    });
    await user.type(screen.getByRole("textbox", { name: "Subject" }), "Latest words");
    await user.selectOptions(from(), String(b));
    expect((await screen.findByRole("alert")).textContent).toMatch(notice);
    expect(screen.getByRole<HTMLInputElement>("textbox", { name: "Subject" }).value).toBe("Latest words");
    await waitFor(() => expect(from().value).toBe(String(switched ? b : draft.content.identityId)));
    if (lost && !switched) {
      expect(send().disabled).toBe(true);
      await user.selectOptions(from(), String(b));
      expect(stub.mock.calls.filter(([method]) => method === "draft.copyToAccount")).toHaveLength(1);
    }
    const drafts = await client.draft.list({});
    expect(drafts).toHaveLength(count);
    if (fail !== "draft.update") expect(drafts.every((d) => d.content.subject === "Latest words")).toBe(true);
    expect(stub.mock.calls.filter(([method]) => method === "draft.send")).toHaveLength(0);
  });

  it("refuses changing accounts after a definite Send refusal before queueing", async () => {
    const user = userEvent.setup();
    const { orig, stub } = await setup();
    stub.mockImplementation((method, params) => {
      if (method === "draft.send")
        return Promise.reject(new RPCError(ErrorCode.invalidParams, "Message is too large."));
      return orig(method, params);
    });
    await user.click(send());
    expect((await screen.findByRole("alert")).textContent).toContain("Message is too large.");
    await user.selectOptions(from(), String(b));
    expect(screen.getByRole("alert").textContent).toContain(
      "You cannot change accounts after pressing Send for this draft.",
    );
    expect(stub.mock.calls.some(([method]) => method === "draft.copyToAccount")).toBe(false);
  });

  it("does not offer another account for a server draft with In-Reply-To", async () => {
    await setup({ inReplyTo: "parent@mailtest.test" });
    expect(screen.queryByRole("combobox", { name: "From" })).toBeNull();
  });
});
