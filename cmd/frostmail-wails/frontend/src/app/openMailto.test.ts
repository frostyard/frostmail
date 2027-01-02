import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { useMail, useUI } from "../data/stores";
import type { Account, Client, DraftCreateParams, Mailbox } from "../rpc/gen/api";
import type { NewMessagePrefill } from "./compose";
import { watchMailto } from "./openMailto";

const shell = vi.hoisted(() => ({
  invoke: vi.fn(),
  listen: vi.fn(),
}));
vi.mock("../shell/core", async (original) => ({
  ...(await original<typeof import("../shell/core")>()),
  invoke: shell.invoke,
  isDesktop: () => true,
}));
vi.mock("../shell/event", async (original) => ({
  ...(await original<typeof import("../shell/event")>()),
  listen: shell.listen,
}));

const first: NewMessagePrefill = {
  to: [{ name: "", address: "a@x.test" }],
  cc: [{ name: "", address: "b@x.test" }],
  bcc: [{ name: "", address: "c@x.test" }],
  subject: "Café",
  body: "First\r\nSecond",
};
const later: NewMessagePrefill = { to: [{ name: "", address: "other@x.test" }] };

let pending: NewMessagePrefill[];
let notify: () => void;
let stop: (() => void) | undefined;

function start() {
  const create = vi.fn(async (_p: DraftCreateParams) => ({ id: create.mock.calls.length }));
  stop = watchMailto({ draft: { create } } as unknown as Client);
  return create;
}

beforeEach(() => {
  pending = [first];
  shell.invoke
    .mockReset()
    .mockImplementation(async (name: string) => (name === "take_mailto" ? pending.splice(0) : null));
  shell.listen.mockReset().mockImplementation(async (_name: string, receive: () => void) => {
    notify = receive;
    return vi.fn();
  });
});

afterEach(() => {
  stop?.();
  stop = undefined;
  useMail.setState(useMail.getInitialState());
  useUI.setState(useUI.getInitialState());
});

it("opens the pending launch and a later link as separate fresh drafts in the New Message account", async () => {
  useMail.setState({
    accounts: [{ id: 1 }, { id: 2 }] as Account[],
    mailboxes: [{ id: 7, accountId: 2 }] as Mailbox[],
  });
  useUI.setState({ source: { kind: "mailbox", mailboxId: 7 } });
  const create = start();
  await vi.waitFor(() => expect(shell.invoke).toHaveBeenCalledWith("open_compose", { draftId: 1, fresh: true }));
  expect(create.mock.calls).toEqual([[{ ...first, kind: "new", accountId: 2 }]]);

  useMail.setState({ accounts: [{ id: 1 }, { id: 2, readOnly: true }] as Account[] });
  pending.push(later);
  notify();
  notify();
  await vi.waitFor(() => expect(shell.invoke).toHaveBeenCalledWith("open_compose", { draftId: 2, fresh: true }));
  expect(create.mock.calls).toEqual([[{ ...first, kind: "new", accountId: 2 }], [{ ...later, kind: "new" }]]);
});

it("takes the launch without drafting when no account is set up", async () => {
  const create = start();
  await vi.waitFor(() => expect(pending).toHaveLength(0));
  expect(create).not.toHaveBeenCalled();
  expect(shell.invoke).toHaveBeenCalledExactlyOnceWith("take_mailto");
});
