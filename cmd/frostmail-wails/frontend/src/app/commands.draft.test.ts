import { expect, it } from "vitest";

import { Client } from "../rpc/gen/api";
import { mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { markRead } from "./commands";

it("marks unread delivered members of a conversation read without marking its saved draft read", async () => {
  const data = mockData({ inbox: 2 });
  const [original, reply, draft] = data.messages;
  if (!original || !reply || !draft) throw new Error("incomplete fixture conversation");
  data.messages = [original, reply, draft];
  for (const message of data.messages) message.summary.threadId = 100;
  original.summary.flags.seen = true;
  reply.summary.flags.seen = false;
  draft.summary.flags = { ...draft.summary.flags, draft: true, seen: false };
  const mock = new MockTransport(data);
  await markRead(new Client(mock), [original.summary.id], [original.summary], true, true);
  expect(mock.message(reply.summary.id)?.summary.flags.seen).toBe(true);
  expect(mock.message(draft.summary.id)?.summary.flags.seen).toBe(false);
  expect(mock.calls.filter((call) => call.method === "message.setFlags").map((call) => call.params)).toEqual([
    { ids: [reply.summary.id], changes: { seen: true } },
  ]);
});
