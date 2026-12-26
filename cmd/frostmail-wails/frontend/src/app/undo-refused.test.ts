import { expect, it } from "vitest";

import { Client } from "../rpc/gen/api";
import { FIXTURE, mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { undo, useUndo } from "./undo";

it("tries the rest of the inverse calls after an RPC refusal", async () => {
  const data = mockData({ inbox: 1 });
  const mock = new MockTransport(data);
  const id = data.messages.find((m) => m.summary.mailboxIds.includes(FIXTURE.inbox))?.summary.id ?? 0;
  useUndo.setState({
    entries: [
      [
        { method: "move", params: { ids: [id], mailboxId: 99999, fromMailboxId: FIXTURE.inbox } },
        { method: "move", params: { ids: [id], mailboxId: FIXTURE.receipts, fromMailboxId: FIXTURE.inbox } },
      ],
    ],
  });
  await expect(undo(new Client(mock))).rejects.toThrow();
  expect(mock.message(id)?.summary.mailboxIds).toEqual([FIXTURE.receipts]);
});
