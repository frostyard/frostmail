import { useEffect, useState } from "react";
import { useMail } from "../data/stores";
import type { SyncStatus } from "../rpc/gen/api";

const SLOW_CONNECTION_MS = 4_000;
export const mailConnectionStatusId = "mail-connection-status";
export const incomingUnreachable = "Frostmail can’t reach the incoming mail server.";

export function mailServerUnreachable(status: SyncStatus | undefined): boolean {
  return status?.errorClass === "network" || status?.errorClass === "timeout";
}

function AccountConnectionStatus({ email, status }: { email: string; status?: SyncStatus }) {
  // maild retains the last failure while a new pass lists and syncs.
  const unreachable =
    (status?.phase === "offline" || status?.phase === "failed" || status?.phase === "connecting") &&
    mailServerUnreachable(status);
  const connecting = status?.phase === "connecting" && !unreachable;
  const [slow, setSlow] = useState(false);
  useEffect(() => {
    if (!connecting) {
      setSlow(false);
      return;
    }
    const timer = setTimeout(() => setSlow(true), SLOW_CONNECTION_MS);
    return () => clearTimeout(timer);
  }, [connecting]);
  const message = unreachable
    ? incomingUnreachable
    : connecting && slow
      ? "Frostmail is still trying to reach the incoming mail server."
      : null;
  return (
    <div
      aria-live="polite"
      aria-atomic="true"
      tabIndex={message ? 0 : undefined}
      className={
        message
          ? "wrap-anywhere border-separator border-b bg-toolbar px-4 py-1.5 text-[13px] text-primary focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-focus"
          : undefined
      }
    >
      {message && `${email}: ${message}`}
    </div>
  );
}

/** Incoming mail connection feedback also reads over cached messages. */
export function MailConnectionStatus() {
  const accounts = useMail((state) => state.accounts);
  const sync = useMail((state) => state.sync);
  return (
    <div id={mailConnectionStatusId} className="max-h-[25%] shrink-0 overflow-y-auto">
      {accounts.map((account) => (
        <AccountConnectionStatus key={account.id} email={account.email} status={sync[account.id]} />
      ))}
    </div>
  );
}
