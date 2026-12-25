// What the compose window's Snippets menu puts into the text besides a
// snippet: the sending identity's signature, and an image the user picks.
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";

import { Session } from "../data/session";
import { Client, type DraftContent } from "../rpc/gen/api";
import { mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { ComposeWindow } from "./ComposeWindow";

async function setup(signatureHtml = "", freshReply = false) {
  const mock = new MockTransport(mockData({ inbox: 1, now: new Date("2026-11-07T12:00:00Z"), snippets: [] }));
  const client = new Client(mock);
  const draft = await client.draft.create(freshReply ? { kind: "reply", sourceId: 1 } : { kind: "new" });
  if (!freshReply) {
    await client.draft.update({
      id: draft.id,
      content: { ...draft.content, subject: "Hi", html: "<p>Body</p>", to: [{ name: "Bob", address: "bob@x.test" }] },
    });
  }
  if (signatureHtml !== "") await client.identity.update({ id: draft.content.identityId, signatureHtml });
  const close = vi.spyOn(window, "close").mockImplementation(() => {});
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>connecting</div>}>
      <ComposeWindow draftId={draft.id} fresh={freshReply} />
    </Session>,
  );
  await screen.findByRole("toolbar", { name: "Compose" });
  await waitFor(() => expect((screen.getByRole("button", { name: "Send" }) as HTMLButtonElement).disabled).toBe(false));
  const menuItems = async () => {
    fireEvent.click(screen.getByRole("button", { name: "Insert Snippet" }));
    return within(await screen.findByRole("menu")).getAllByRole("menuitem");
  };
  const lastSaved = () => {
    const updates = mock.calls.filter((call) => call.method === "draft.update");
    const last = updates.at(-1)?.params as { content: DraftContent } | undefined;
    return last?.content.html ?? "";
  };
  return { mock, menuItems, lastSaved, client, draft, close };
}

/** A 2 by 2 PNG's first bytes: enough for its type and size to be read. */
function png(): Uint8Array {
  const b = new Uint8Array(64);
  b.set([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 13, 0x49, 0x48, 0x44, 0x52, 0, 0, 0, 2, 0, 0, 0, 2]);
  return b;
}

afterEach(() => vi.restoreAllMocks());

describe("the compose window's Insert menu", () => {
  it("offers the identity's signature when it has one, and puts it where the cursor is", async () => {
    const user = userEvent.setup();
    const { menuItems, lastSaved } = await setup("<p>Ann Lee, Northwind</p>");
    const items = await menuItems();
    expect(items.map((item) => item.textContent)).toEqual(["No Snippets", "Signature", "Image…", "Edit Snippets…"]);
    await user.click(items[1] as HTMLElement);
    const body = await screen.findByRole("textbox", { name: "Message body" });
    await waitFor(() => expect(body.textContent).toContain("Ann Lee, Northwind"));
    await waitFor(() => expect(lastSaved()).toContain("Ann Lee, Northwind"));
  });

  it("offers no signature for an identity without one", async () => {
    const { menuItems } = await setup();
    expect((await menuItems()).map((item) => item.textContent)).toEqual(["No Snippets", "Image…", "Edit Snippets…"]);
  });

  it("puts a picked image into the text as the draft holds it, and saves the draft with it", async () => {
    const { lastSaved } = await setup();
    const input = screen.getByLabelText("Image to insert") as HTMLInputElement;
    expect(input.accept).toBe("image/png,image/jpeg,image/gif");
    fireEvent.change(input, { target: { files: [new File([png() as BlobPart], "chart.png", { type: "image/png" })] } });
    const body = await screen.findByRole("textbox", { name: "Message body" });
    // The editor draws a separator image of its own beside an inline node.
    await waitFor(() =>
      expect(body.querySelector('img[alt="chart.png"]')?.getAttribute("src") ?? "").toMatch(/^data:image\/png;base64,/),
    );
    await waitFor(() => expect(lastSaved()).toContain('src="data:image/png;base64,'));
  });

  it("waits for a pending inline image before closing a fresh reply", async () => {
    const user = userEvent.setup();
    const { client, draft, close } = await setup("", true);
    const file = new File([png() as BlobPart], "chart.png", { type: "image/png" });
    const read = file.arrayBuffer();
    let release = () => {};
    const held = new Promise<void>((resolve) => {
      release = resolve;
    });
    const reading = vi.spyOn(file, "arrayBuffer").mockImplementation(async () => {
      await held;
      return read;
    });
    try {
      fireEvent.change(screen.getByLabelText("Image to insert"), { target: { files: [file] } });
      expect(reading).toHaveBeenCalledTimes(1);
      await user.click(screen.getByRole("button", { name: "Close" }));
      expect(close).not.toHaveBeenCalled();
    } finally {
      release();
    }
    await waitFor(() => expect(close).toHaveBeenCalledTimes(1));
    expect((await client.draft.get({ id: draft.id })).content.html).toContain('src="data:image/png;base64,');
  });

  it("takes the first of 2 images picked together and refuses the second, when both would overfill the draft", async () => {
    await setup();
    const input = screen.getByLabelText("Image to insert") as HTMLInputElement;
    // 3 MiB each: either fits the draft as it is when both are picked, and
    // the 2 together are over its 8 MiB.
    const big = (name: string) => {
      const bytes = new Uint8Array(3 << 20);
      bytes.set(png());
      return new File([bytes as BlobPart], name, { type: "image/png" });
    };
    fireEvent.change(input, { target: { files: [big("one.png")] } });
    fireEvent.change(input, { target: { files: [big("two.png")] } });
    expect((await screen.findByRole("alert", {}, { timeout: 10_000 })).textContent).toContain(
      "The image would make this draft too large",
    );
    const body = screen.getByRole("textbox", { name: "Message body" });
    expect(body.querySelector('img[alt="one.png"]')).not.toBeNull();
    expect(body.querySelector('img[alt="two.png"]')).toBeNull();
  }, 20_000);

  it("refuses a file that is no image, whatever its name and type say, and says what to choose", async () => {
    const { mock } = await setup();
    const before = mock.calls.filter((call) => call.method === "draft.update").length;
    const input = screen.getByLabelText("Image to insert") as HTMLInputElement;
    const svg = new File(['<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>'], "chart.png", {
      type: "image/png",
    });
    fireEvent.change(input, { target: { files: [svg] } });
    expect((await screen.findByRole("alert")).textContent).toContain("Choose a PNG, JPEG or GIF");
    const body = screen.getByRole("textbox", { name: "Message body" });
    expect(body.querySelector("img")).toBeNull();
    expect(mock.calls.filter((call) => call.method === "draft.update")).toHaveLength(before);
  });
});
