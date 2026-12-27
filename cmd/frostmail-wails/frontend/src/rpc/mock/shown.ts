// What an editor showed, compared as maild compares it (ADR-0081).
import { ErrorCode } from "../gen/api";
import { RPCError } from "../transport";

/** checkShown refuses a save of set's fields when one that the editor showed is another here now. */
export function checkShown(what: string, set: object, shown: unknown, here: object): void {
  if (shown === undefined) return;
  const values = new Map(Object.entries(shown as object));
  const now = new Map(Object.entries(here));
  for (const [key, value] of Object.entries(set)) {
    if (value === undefined) continue;
    if (!values.has(key)) throw new RPCError(ErrorCode.invalidParams, `shown lacks ${key}, which the change sets`);
    if (JSON.stringify(values.get(key)) !== JSON.stringify(now.get(key))) {
      throw new RPCError(
        ErrorCode.conflict,
        `the ${key} of this ${what} changed after you opened it, so this save was refused and changed nothing; look at the new value before you save again`,
      );
    }
  }
}
