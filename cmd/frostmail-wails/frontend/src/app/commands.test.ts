import { afterEach, describe, expect, it, vi } from "vitest";
import { type Source, useUI } from "../data/stores";
import type { ViewModel } from "../data/view";
import type { Client, Mailbox, MailboxRole, MessageMoveParams, MessageSummary } from "../rpc/gen/api";
import {
  archiveOf,
  loadSpamTarget,
  moveParams,
  selectedSummaries,
  sourceHolds,
  spamTarget,
  toggleSpam,
} from "./commands";
import { undo, useUndo } from "./undo";

function mb(id: number, accountId: number, path: string, role: MailboxRole, label = false): Mailbox {
  return { id, accountId, path, name: path, delimiter: "/", role, total: 0, unread: 0, label };
}

// Account 1 is IMAP with an Archive folder; account 2 is Gmail.
const work = mb(12, 2, "Work", "none", true);
const mailboxes = [
  mb(1, 1, "INBOX", "inbox"),
  mb(2, 1, "Archive", "archive"),
  mb(3, 1, "Projects", "none"),
  mb(10, 2, "INBOX", "inbox", true),
  mb(11, 2, "[Gmail]/All Mail", "all"),
  work,
  mb(20, 3, "INBOX", "inbox"),
  mb(21, 3, "All", "all"),
];

describe("archiveOf", () => {
  it("uses the archive mailbox", () => {
    expect(archiveOf(1, mailboxes)?.id).toBe(2);
  });
  it("uses All Mail on a Gmail account", () => {
    expect(archiveOf(2, mailboxes)?.id).toBe(11);
  });
  it("never archives into a virtual All folder of another server", () => {
    expect(archiveOf(3, mailboxes)).toBeUndefined();
  });
});

describe("moveParams", () => {
  it("leaves the mailbox the list shows", () => {
    expect(moveParams([5], work, { kind: "mailbox", mailboxId: 10 }, mailboxes)).toEqual({
      ids: [5],
      mailboxId: 12,
      fromMailboxId: 10,
    });
  });
  it("names no source for smart views or another account's mailbox", () => {
    expect(moveParams([5], work, { kind: "allInboxes" }, mailboxes)).toEqual({ ids: [5], mailboxId: 12 });
    expect(moveParams([5], work, { kind: "mailbox", mailboxId: 1 }, mailboxes)).toEqual({
      ids: [5],
      mailboxId: 12,
    });
  });
  it("leaves the account's mailbox of a unified source", () => {
    expect(moveParams([5], work, { kind: "role", role: "inbox" }, mailboxes)).toEqual({
      ids: [5],
      mailboxId: 12,
      fromMailboxId: 10,
    });
  });
});

function summary(id: number, over: Partial<MessageSummary> = {}): MessageSummary {
  return {
    id,
    accountId: 1,
    mailboxIds: [1],
    threadId: id,
    subject: `Message ${id}`,
    from: { name: "Test One", address: "test1@mailtest.test" },
    date: "2026-10-04T12:00:00Z",
    preview: "",
    flags: { seen: true, flagged: false, answered: false, forwarded: false, draft: false, flagColor: 0 },
    hasAttachments: false,
    size: 2000,
    threadCount: 1,
    ...over,
  };
}

afterEach(() => {
  useUI.setState({ revealing: null });
  useUndo.setState({ entries: [] });
});

describe("spam commands across accounts", () => {
  const boxes = [...mailboxes, mb(5, 1, "Junk", "junk"), mb(13, 2, "[Gmail]/Spam", "junk")];

  function spamClient(rows: MessageSummary[], refusedMailbox?: number) {
    const refused = new Error("Account refused the move");
    const placements = new Map(rows.map((row) => [row.id, row]));
    const move = vi.fn(async ({ ids, mailboxId, fromMailboxId }: MessageMoveParams) => {
      if (mailboxId === refusedMailbox) throw refused;
      for (const id of ids) {
        const row = placements.get(id);
        if (row && (fromMailboxId === undefined || row.mailboxIds.includes(fromMailboxId))) {
          placements.set(id, { ...row, mailboxIds: [mailboxId] });
        }
      }
    });
    const summaries: Client["message"]["summaries"] = async ({ ids }) => ids.flatMap((id) => placements.get(id) ?? []);
    const client = { message: { move, summaries } } as unknown as Client;
    return { client, move, placements, refused };
  }

  function list(...rows: MessageSummary[]) {
    return {
      indexOf: (id: number) => rows.findIndex((row) => row.id === id),
      row: (i: number) => rows[i],
    } as ViewModel;
  }

  it.each<{ source: Source; from: [number, number]; to: [number, number] }>([
    { source: { kind: "allInboxes" }, from: [1, 10], to: [5, 13] },
    { source: { kind: "role", role: "junk" }, from: [5, 13], to: [1, 10] },
    { source: { kind: "flagged" }, from: [1, 13], to: [5, 13] },
  ])("moves both accounts from $from to $to even with one row unloaded", async ({ source, from, to }) => {
    const loaded = summary(201, { accountId: 2, mailboxIds: [from[1]] });
    const rows = [summary(101, { mailboxIds: [from[0]] }), loaded];
    const ids = rows.map(({ id }) => id);
    const { client, move, placements } = spamClient(rows);

    await toggleSpam(client, list(loaded), ids, source, boxes);
    expect(move.mock.calls).toEqual(
      ids.map((id, i) => [{ ids: [id], mailboxId: to[i], ...(source.kind === "role" && { fromMailboxId: from[i] }) }]),
    );
    expect(await undo(client)).toBe(true);
    expect([...placements.values()]).toEqual(rows);
    expect(await undo(client)).toBe(false);
  });

  it.each<{ source: Source }>([
    { source: { kind: "mailbox", mailboxId: 1 } },
    { source: { kind: "role", role: "inbox" } },
  ])("moves search results outside the selected $source.kind to Junk and back to Inbox", async ({ source }) => {
    const rows = [summary(101), summary(102, { mailboxIds: [2] }), summary(201, { accountId: 2, mailboxIds: [10] })];
    const ids = rows.map(({ id }) => id);
    const { client, move, placements } = spamClient(rows);

    await toggleSpam(client, list(...rows), ids, source, boxes);
    expect([...placements.values()].map((row) => row.mailboxIds)).toEqual([[5], [5], [13]]);
    expect(move).toHaveBeenCalledWith({ ids: [101, 102], mailboxId: 5 });

    await toggleSpam(client, list(...placements.values()), ids, source, boxes);
    expect([...placements.values()].map((row) => row.mailboxIds)).toEqual([[1], [1], [10]]);
    expect(move).toHaveBeenCalledWith({ ids: [101, 102], mailboxId: 1 });
    expect(move).toHaveBeenCalledWith({ ids: [201], mailboxId: 10 });
  });

  it.each([
    [1, false, 5],
    [5, true, 1],
  ] as const)(
    "chooses the menu action based on the unloaded message's membership %i",
    async (unloadedMailbox, notSpam, destination) => {
      const loaded = summary(201, { accountId: 2, mailboxIds: [13] });
      const { client } = spamClient([summary(101, { mailboxIds: [unloadedMailbox] }), loaded]);
      const target = await loadSpamTarget(client, [101, 201], [loaded], boxes);
      expect(target.notSpam).toBe(notSpam);
      expect(target.to?.id).toBe(destination);
    },
  );

  it("rejects an unavailable selected ID rather than moving only the other messages", async () => {
    const row = summary(101);
    const { client, move } = spamClient([row]);
    await expect(toggleSpam(client, list(row), [101, 201], { kind: "allInboxes" }, boxes)).rejects.toThrow("201");
    expect(move).not.toHaveBeenCalled();
  });

  it("does not offer or apply a move when one selected account has no Junk", async () => {
    const rows = [summary(101), summary(301, { accountId: 3, mailboxIds: [20] })];
    const model = list(...rows);
    const { client, move } = spamClient(rows);
    expect(spamTarget(model, [101, 301], boxes).to).toBeUndefined();
    await toggleSpam(client, model, [101, 301], { kind: "allInboxes" }, boxes);
    expect(move).not.toHaveBeenCalled();
  });

  it("reports the first account's failure after moving the second and remembering its Undo", async () => {
    const rows = [summary(101), summary(201, { accountId: 2, mailboxIds: [10] })];
    const { client, move, placements, refused } = spamClient(rows, 5);

    await expect(toggleSpam(client, list(...rows), [101, 201], { kind: "allInboxes" }, boxes)).rejects.toEqual(
      expect.objectContaining({ name: "AggregateError", errors: [refused] }),
    );
    expect(move.mock.calls).toEqual([[{ ids: [101], mailboxId: 5 }], [{ ids: [201], mailboxId: 13 }]]);
    expect(placements.get(101)?.mailboxIds).toEqual([1]);
    expect(placements.get(201)?.mailboxIds).toEqual([13]);
    expect(await undo(client)).toBe(true);
    expect(move.mock.calls.at(-1)).toEqual([{ ids: [201], mailboxId: 10, fromMailboxId: 13 }]);
    expect([...placements.values()]).toEqual(rows);
    expect(await undo(client)).toBe(false);
  });
});

describe("sourceHolds", () => {
  it("holds a message in the source's mailbox", () => {
    expect(sourceHolds({ kind: "mailbox", mailboxId: 1 }, summary(1), mailboxes)).toBe(true);
    expect(sourceHolds({ kind: "mailbox", mailboxId: 3 }, summary(1), mailboxes)).toBe(false);
  });
  it("holds a message in an inbox for All Inboxes", () => {
    expect(sourceHolds({ kind: "allInboxes" }, summary(1), mailboxes)).toBe(true);
    expect(sourceHolds({ kind: "allInboxes" }, summary(1, { mailboxIds: [2] }), mailboxes)).toBe(false);
  });
  it("holds every message for a source that is not one mailbox", () => {
    expect(sourceHolds({ kind: "flagged" }, summary(1, { mailboxIds: [2] }), mailboxes)).toBe(true);
  });
});

describe("selectedSummaries", () => {
  it("uses the pinned summary of a message the list has not loaded", () => {
    useUI.setState({ revealing: summary(7, { subject: "Pinned" }) });
    expect(selectedSummaries(null, [7]).map((s) => s.subject)).toEqual(["Pinned"]);
    expect(selectedSummaries(null, [8])).toEqual([]);
  });
});
