import type { Source } from "../data/stores";
import type { Account, Mailbox, SyncStatus } from "../rpc/gen/api";
import { openSettings } from "./settings";

function failureReason(account: Account, status: SyncStatus | undefined): string | undefined {
  // An older maild has no errorClass. Its phase still tells us when to
  // offer recovery, without showing or trying to interpret raw errors.
  const error = status?.errorClass ?? status?.phase;
  switch (error) {
    case "auth":
    case "unauthorized":
      return account.auth === "oauth2"
        ? "Frostmail couldn’t sign in. Sign in again in Account Settings."
        : "Frostmail couldn’t sign in. Check your username and update your password in Account Settings.";
    case "tls":
      return "Frostmail couldn’t establish a secure connection. The mail server’s certificate may not be trusted. Check the incoming mail server settings or contact your mail provider.";
    case "network":
    case "timeout":
      return "Frostmail couldn’t reach the mail server. Check your internet connection and the incoming mail server settings.";
    case "internal":
      return "Frostmail couldn’t finish checking for mail. If your keyring is locked, unlock it, then try again.";
    case "offline":
    case "failed":
      return "Frostmail couldn’t finish checking for mail. Try again in a moment.";
    case "refused":
    case "quota":
    case "protocol":
      return "Frostmail couldn’t finish checking for mail. Check the incoming mail server settings or contact your mail provider.";
  }
}

type Failure = { account: Account; reason: string };

/** Only actual mailbox lists can mistake an account's failure for an empty folder. */
export function mailFetchFailures(
  source: Source,
  mailboxes: Mailbox[],
  accounts: Account[],
  sync: Record<number, SyncStatus>,
): Failure[] {
  if (source.kind !== "allInboxes" && source.kind !== "role" && source.kind !== "mailbox") return [];
  const owner = source.kind === "mailbox" ? mailboxes.find((mb) => mb.id === source.mailboxId)?.accountId : undefined;
  return accounts.flatMap((account) => {
    if (source.kind === "mailbox" && account.id !== owner) return [];
    const reason = failureReason(account, sync[account.id]);
    return reason ? [{ account, reason }] : [];
  });
}

/** MailFetchFailure replaces the empty state while an incoming account cannot sync. */
export function MailFetchFailure({ failures }: { failures: Failure[] }) {
  return (
    <div className="flex min-h-full flex-col items-center justify-center gap-3 px-5 py-4 text-center">
      <div role="status" className="max-w-sm">
        <h2 className="text-empty font-semibold text-primary">Mail could not be fetched</h2>
        <ul className="mt-2 space-y-2 text-[13px] text-secondary">
          {failures.map(({ account, reason }) => (
            <li key={account.id}>
              <div className="wrap-anywhere font-medium text-primary">{account.email}</div>
              <p>{reason}</p>
            </li>
          ))}
        </ul>
      </div>
      <button
        type="button"
        className="rounded-md bg-accent px-3 py-1 text-[13px] font-semibold text-accent-contrast focus-visible:ring-2 focus-visible:ring-focus"
        onClick={() =>
          void openSettings("accounts").catch((err: unknown) => console.warn("open account settings", err))
        }
        onKeyDown={(event) => {
          // Keep the button's native activation, not the message-list shortcut.
          if (event.key === "Enter" || event.key === " ") event.stopPropagation();
        }}
      >
        Open Account Settings
      </button>
    </div>
  );
}
