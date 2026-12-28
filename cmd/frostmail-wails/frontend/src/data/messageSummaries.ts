import type { Client, MessageSummary } from "../rpc/gen/api";

// Bound store queries and mutations for long selections.
export const MESSAGE_BATCH = 200;

export async function messageSummaries(client: Client, ids: number[]) {
  const rows = new Map<number, MessageSummary>();
  for (let i = 0; i < ids.length; i += MESSAGE_BATCH) {
    for (const row of await client.message.summaries({ ids: ids.slice(i, i + MESSAGE_BATCH) })) rows.set(row.id, row);
  }
  return rows;
}
