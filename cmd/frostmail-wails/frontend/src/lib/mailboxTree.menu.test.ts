import { describe, expect, it } from "vitest";

import type { Account, Mailbox, MailboxRole } from "../rpc/gen/api";
import { mailboxMenuEntries } from "./mailboxTree";

function account(id = 1): Account {
  const server = { host: "h", port: 993, tls: "tls" as const, username: "me@x.test" };
  return {
    id,
    kind: "imap",
    email: "me@x.test",
    displayName: "Me",
    auth: "password",
    imap: server,
    smtp: server,
    createdAt: "2026-01-01T00:00:00Z",
    readOnly: false,
    notify: true,
    syncDays: 0,
    signedIn: true,
  };
}

function mb(id: number, path: string, role: MailboxRole, over: Partial<Mailbox> = {}): Mailbox {
  return {
    id,
    accountId: 1,
    path,
    name: path.split(/[./]/).pop() ?? path,
    delimiter: "/",
    role,
    total: 0,
    unread: 0,
    label: false,
    ...over,
  };
}

const labels = (entries: ReturnType<typeof mailboxMenuEntries>) =>
  new Map(entries.map((entry) => [entry.mailbox.id, entry.label]));

describe("mailboxMenuEntries", () => {
  it("uses Gmail's sidebar names, sidebar order, and paths for a double name", () => {
    const boxes: [Mailbox, Mailbox, Mailbox, Mailbox, Mailbox, Mailbox, Mailbox] = [
      mb(1, "[Gmail]/Sent Mail", "sent", { name: "Sent Mail", label: true }),
      mb(2, "Sent", "none", { name: "Sent", label: true }),
      mb(3, "INBOX", "inbox", { name: "INBOX" }),
      mb(4, "[Gmail]/All Mail", "all", { name: "All Mail", label: true }),
      mb(5, "[Gmail]/Trash", "trash", { name: "Trash", label: true }),
      mb(6, "Projects/Garden", "none", { name: "Garden", label: true }),
      mb(7, "Work/Garden", "none", { name: "Garden", label: true }),
    ];
    const entries = mailboxMenuEntries([account()], boxes, [
      boxes[6],
      boxes[1],
      boxes[4],
      boxes[0],
      boxes[2],
      boxes[5],
      boxes[3],
    ]);
    const byId = labels(entries);
    expect(byId.get(3)).toBe("Inbox");
    expect(byId.get(1)).toBe("Sent ([Gmail]/Sent Mail)");
    expect(byId.get(2)).toBe("Sent (Sent)");
    expect(byId.get(4)).toBe("All Mail");
    expect(byId.get(5)).toBe("Trash");
    expect(byId.get(6)).toBe("Projects / Garden");
    expect(byId.get(7)).toBe("Work / Garden");
    expect(entries.map((entry) => entry.mailbox.id)).toEqual([3, 1, 5, 4, 6, 2, 7]);
    const withoutDouble = labels(mailboxMenuEntries([account()], boxes, [boxes[0], boxes[2], boxes[3], boxes[4]]));
    expect(withoutDouble.get(1)).toBe("Sent");
  });

  it("follows the account's dot delimiter and tolerates a missing delimiter", () => {
    const boxes: [Mailbox, Mailbox, Mailbox, Mailbox, Mailbox] = [
      mb(1, "INBOX", "inbox", { name: "INBOX", delimiter: "." }),
      mb(2, "INBOX.Sent", "sent", { name: "Sent", delimiter: "." }),
      mb(3, "INBOX.Projects", "none", { name: "Projects", delimiter: "." }),
      mb(4, "INBOX.Projects.Garden", "none", { name: "Garden", delimiter: "." }),
      mb(5, "Flat/Path", "none", { name: "Flat/Path", delimiter: "" }),
    ];
    const byId = labels(mailboxMenuEntries([account()], boxes, [boxes[4], boxes[3], boxes[1], boxes[2], boxes[0]]));
    expect(byId.get(1)).toBe("Inbox");
    expect(byId.get(2)).toBe("Sent");
    expect(byId.get(3)).toBe("Inbox / Projects");
    expect(byId.get(4)).toBe("Inbox / Projects / Garden");
    expect(byId.get(5)).toBe("Flat/Path");
  });

  it("keeps the path for a mailbox without a sidebar row", () => {
    const listed = mb(1, "INBOX", "inbox", { name: "INBOX" });
    const unlisted = mb(2, "Ghost/Box", "none", { name: "Box" });
    expect(mailboxMenuEntries([account()], [listed], [unlisted])).toEqual([{ mailbox: unlisted, label: "Ghost/Box" }]);
  });
});
