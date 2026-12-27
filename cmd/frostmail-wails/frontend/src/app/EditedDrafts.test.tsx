// A draft edited offline shows as edited in Drafts (docs/specs/ui.md, Message
// list): the server's copy stays old, and must not pass for the newest text.
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { Session } from "../data/session";
import { useUI } from "../data/stores";
import type { Draft, DraftContent } from "../rpc/gen/api";
import { FIXTURE, mockData } from "../rpc/mock/fixture";
import { type MockMessage, MockTransport } from "../rpc/mock/mock";
import { MainWindow } from "./MainWindow";

beforeEach(() => {
  localStorage.clear();
  useUI.setState(useUI.getInitialState());
});
afterEach(() => vi.restoreAllMocks());

const OLDER = /A newer version of this draft is on this computer/;

async function setup() {
  const data = mockData({ inbox: 2 });
  const seed = data.messages[0];
  if (!seed) throw new Error("no fixture message");
  const copy = (
    id: number,
    subject: string,
    text: string,
    key: string,
    accountId: number = FIXTURE.accountId,
  ): MockMessage => ({
    ...seed,
    html: "",
    text,
    summary: {
      ...seed.summary,
      id,
      accountId,
      threadId: 0,
      mailboxIds: [FIXTURE.drafts],
      flags: { ...seed.summary.flags, draft: true, seen: true },
      hasAttachments: false,
      editableDraft: true,
      draftMessageId: `${key}@drafts.test`,
      subject,
      preview: text,
    },
  });
  const mock = new MockTransport({
    ...data,
    messages: [
      copy(10, "Trip", "Meet at noon", "trip"),
      copy(11, "Budget", "Numbers to follow", "budget"),
      // Message-IDs are only an account's own.
      copy(12, "Trip elsewhere", "Another account's draft", "trip", 2),
    ],
  });
  useUI.getState().setSource({ kind: "mailbox", mailboxId: FIXTURE.drafts });
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>connecting</div>}>
      <MainWindow />
    </Session>,
  );
  await row(10);
  // What a compose window does: open the stored draft, then store each edit.
  const opened = await mock.call<Draft>("draft.open", { messageId: 10 });
  const edit = (content: Partial<DraftContent>) =>
    act(async () => {
      await mock.call("draft.update", { id: opened.id, content: { ...opened.content, ...content } });
    });
  return { mock, copy, edit };
}

const row = async (id: number) => {
  const list = await screen.findByRole("listbox", { name: "Messages" });
  return waitFor(() => {
    const found = list.querySelector<HTMLElement>(`[data-message-id="${id}"]`);
    if (!found) throw new Error(`no row ${id}`);
    return found;
  });
};

it("shows the newest subject and text on the draft's row, marked Not Saved, and leaves other rows alone", async () => {
  const { edit } = await setup();
  expect((await row(10)).textContent).toContain("Meet at noon");
  expect((await row(10)).textContent).not.toContain("Not Saved");

  await edit({ subject: "Trip moved", html: "<p>Meet at three instead</p><p>Meet at noon</p>" });
  await waitFor(async () => expect((await row(10)).textContent).toContain("Meet at three instead"));
  expect(within(await row(10)).getByText("Trip moved")).toBeTruthy();
  expect(within(await row(10)).getByText("Not Saved")).toBeTruthy();
  for (const [id, text] of [
    [11, "Numbers to follow"],
    [12, "Another account's draft"],
  ] as const) {
    expect((await row(id)).textContent).toContain(text);
    expect((await row(id)).textContent).not.toContain("Not Saved");
  }

  // A later edit replaces the one shown.
  await edit({ subject: "Trip moved again", html: "<p>Meet at four</p>" });
  await waitFor(async () => expect((await row(10)).textContent).toContain("Meet at four"));
});

it("says over the opened copy that a newer version is on this computer", async () => {
  const { edit } = await setup();
  fireEvent.click(await row(10));
  const article = await screen.findByRole("article", { name: "Draft: Trip" });
  await within(article).findByText("Meet at noon");
  expect(within(article).queryByText(OLDER)).toBeNull();
  await edit({ html: "<p>Meet at three instead</p>" });
  expect(await within(article).findByText(OLDER)).toBeTruthy();
  expect(within(article).getByRole("button", { name: "Continue Writing" })).toBeTruthy();

  fireEvent.click(await row(11));
  await screen.findByRole("article", { name: "Draft: Budget" });
  expect(screen.queryByText(OLDER)).toBeNull();
});

it("shows an edit made before the list opened, and drops the mark once the server has the newest copy", async () => {
  const { mock, copy, edit } = await setup();
  act(() => useUI.getState().setSource({ kind: "mailbox", mailboxId: FIXTURE.inbox }));
  await edit({ html: "<p>Meet at three instead</p>" });
  act(() => useUI.getState().setSource({ kind: "mailbox", mailboxId: FIXTURE.drafts }));
  await waitFor(async () => expect((await row(10)).textContent).toContain("Meet at three instead"));

  // Saving tells of the copies only: no draft changed.
  act(() => {
    mock.remove([10]);
    mock.add([copy(20, "Trip", "Meet at three instead", "trip")]);
  });
  await waitFor(async () => expect((await row(20)).textContent).toContain("Meet at three instead"));
  await waitFor(async () => expect((await row(20)).textContent).not.toContain("Not Saved"));
});
