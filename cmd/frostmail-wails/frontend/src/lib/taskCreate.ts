// The reason a New Task field shows when its create call rejects.
import { ErrorCode } from "../rpc/gen/api";
import { CodeNotConnected, RPCError } from "../rpc/session";

/**
 * taskCreateError distinguishes maild's refusal from an answer the app did not
 * get. An internal error or a lost connection can follow a committed create,
 * so those warn before another attempt instead of saying the task was not made.
 */
export function taskCreateError(err: unknown): string {
  const reason = err instanceof Error ? err.message : String(err);
  const detail = reason === "" ? "" : `: ${reason}`;
  if (err instanceof RPCError && err.code !== CodeNotConnected && err.code !== ErrorCode.internal) {
    return `The task was not added${detail}`;
  }
  return `Frostmail couldn't confirm that the task was added. Check your tasks before adding it again${detail}`;
}
