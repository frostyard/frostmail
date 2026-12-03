// A new message is written from the selected mailbox's account
// (frostyard/frostmail#495): the compose window offers only its draft's
// account's identities, so the account is chosen when the draft is made.
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { type Source, useMail, useUI } from "../data/stores";
import type { Client, DraftCreateParams, Mailbox } from "../rpc/gen/api";
import { compose } from "./commands";

const box = (id: number, accountId: number) => ({ id, accountId, name: `box ${id}`, role: "inbox" }) as Mailbox;

/** newMessage runs Compose with source selected, and gives what draft.create was asked. */
async function newMessage(source: Source): Promise<DraftCreateParams | undefined> {
  useUI.setState({ source });
  const create = vi.fn(async (_p: DraftCreateParams) => ({ id: 7 }));
  await compose({ draft: { create } } as unknown as Client, "compose", []);
  expect(create).toHaveBeenCalledOnce();
  return create.mock.calls[0]?.[0];
}

describe("a new message's account", () => {
  beforeEach(() => {
    // startNewMessage opens a browser window after the RPC completes.
    vi.spyOn(window, "open").mockReturnValue(null);
    useMail.setState({ mailboxes: [box(5, 1), box(9, 2), box(11, 3)] });
  });

  afterEach(() => {
    vi.restoreAllMocks();
    useUI.setState(useUI.getInitialState());
    useMail.setState(useMail.getInitialState());
  });

  it("is the selected mailbox's, for a mailbox of the second account and of the third", async () => {
    expect(await newMessage({ kind: "mailbox", mailboxId: 9 })).toEqual({ kind: "new", accountId: 2 });
    expect(await newMessage({ kind: "mailbox", mailboxId: 11 })).toEqual({ kind: "new", accountId: 3 });
    expect(await newMessage({ kind: "mailbox", mailboxId: 5 })).toEqual({ kind: "new", accountId: 1 });
  });

  it.each<Source>([
    { kind: "allInboxes" },
    { kind: "role", role: "sent" },
    { kind: "smart", id: 3 },
    { kind: "flagged" },
    { kind: "vips" },
  ])("is left to maild from a source that spans accounts: %o", async (source) => {
    expect(await newMessage(source)).toEqual({ kind: "new" });
  });

  it("is left to maild when the selected mailbox is not in the store", async () => {
    expect(await newMessage({ kind: "mailbox", mailboxId: 404 })).toEqual({ kind: "new" });
  });
});
