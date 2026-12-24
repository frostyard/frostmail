import type { MessageSummary } from "../rpc/gen/api";

/** A view supplies the conversation's count; a plain summary is one message. */
export function isUnread(row: MessageSummary): boolean {
  return row.threadUnread === undefined ? !row.flags.seen : row.threadUnread > 0;
}
