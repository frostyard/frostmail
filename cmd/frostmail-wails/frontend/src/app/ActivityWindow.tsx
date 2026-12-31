// The activity window's container (ADR-0055): maild's recent activity and
// each new entry as it comes, each account's sync state with Sync Now, and
// a filter by level. It reads; the only thing it asks maild to do is sync.
import { RefreshCw } from "lucide-react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";

import { useClient } from "../data/session";
import { useMail } from "../data/stores";
import { mailboxLabel } from "../lib/mailboxTree";
import { ErrorCode, type Mailbox } from "../rpc/gen/api";
import { RPCError } from "../rpc/transport";
import { isDesktop } from "../shell/core";
import { CloseButton } from "../shell/WindowButtons";
import { getCurrentWindow } from "../shell/window";
import { type ActivityNames, type ActivityRow, KEEP, LEVELS, type LevelFilter, merge, shown, toRows } from "./activity";

function closeWindow() {
  if (isDesktop())
    void getCurrentWindow()
      .close()
      .catch((err: unknown) => console.warn("close activity", err));
  else window.close();
}

const TIME = new Intl.DateTimeFormat(undefined, { hour: "numeric", minute: "2-digit", second: "2-digit" });

/** timeOf is an entry's time of day, as the console's first column shows it. */
export function timeOf(at: string): string {
  const date = new Date(at);
  return Number.isNaN(date.getTime()) ? "" : TIME.format(date);
}

const LEVEL_CLASS: Record<string, string> = {
  error: "text-flag-1",
  warn: "text-flag-2",
};

/** activityMailboxLabel names a sync path for the account that owns it. */
export function activityMailboxLabel(
  accountId: number,
  path: string | undefined,
  mailboxes: readonly Mailbox[],
): string | undefined {
  if (path === undefined) return undefined;
  const mailbox = mailboxes.find((m) => m.accountId === accountId && m.path === path);
  return mailbox ? mailboxLabel(mailbox) : path;
}

/** ActivityWindow shows what maild does in the background. */
export function ActivityWindow() {
  const client = useClient();
  const accounts = useMail((s) => s.accounts);
  const mailboxes = useMail((s) => s.mailboxes);
  const sync = useMail((s) => s.sync);
  const [rows, setRows] = useState<ActivityRow[]>([]);
  const [filter, setFilter] = useState<LevelFilter>("all");
  const [error, setError] = useState("");
  const [unsupported, setUnsupported] = useState(false);

  const names = useMemo<ActivityNames>(() => {
    const n: ActivityNames = { accounts: {}, mailboxes: {}, mailboxPaths: {} };
    for (const a of accounts) n.accounts[a.id] = a.email;
    for (const m of mailboxes) {
      const label = mailboxLabel(m);
      n.mailboxes[m.id] = label;
      const known = n.mailboxPaths[m.path];
      if (known === undefined) n.mailboxPaths[m.path] = label;
      else if (known !== label) n.mailboxPaths[m.path] = m.name;
    }
    return n;
  }, [accounts, mailboxes]);
  // An entry that arrives is written with the names known then.
  const latestNames = useRef(names);
  latestNames.current = names;

  useEffect(() => {
    document.title = "Activity";
    if (isDesktop()) void getCurrentWindow().setTitle("Activity");
  }, []);

  // Each connection: subscribe first, so no entry falls between the recent
  // ones and the live ones, then read the recent ones. A new connection may
  // be a new run of maild, whose seq starts again.
  useEffect(() => {
    let live = true;
    const fail = (err: unknown) => {
      if (!live) return;
      // A maild older than the activity domain has nothing to show.
      if (err instanceof RPCError && err.code === ErrorCode.methodNotFound) setUnsupported(true);
      else setError(err instanceof Error ? err.message : String(err));
    };
    const off = client.transport.onEvent((event) => {
      if (event.event !== "activity.added") return;
      void toRows([event.data.entry], latestNames.current)
        .then((added) => {
          if (live) setRows((held) => merge(held, added));
        })
        .catch(fail);
    });
    void client.activity
      .subscribe({})
      .then(() => client.activity.recent({ limit: KEEP }))
      .then((recent) => toRows(recent, latestNames.current))
      .then((recent) => {
        if (!live) return;
        setError("");
        setRows((held) => {
          const newest = recent.reduce((max, row) => Math.max(max, row.seq), 0);
          return merge(
            held,
            recent,
            held.some((row) => row.seq > newest),
          );
        });
      })
      .catch(fail);
    return () => {
      live = false;
      off();
      void client.activity.unsubscribe({}).catch(() => {});
    };
  }, [client]);

  const syncNow = useCallback(
    (accountId: number) => {
      void client.sync
        .now({ accountId })
        .catch((err: unknown) => setError(err instanceof Error ? err.message : String(err)));
    },
    [client],
  );

  const list = shown(rows, filter);
  return (
    <div className="flex h-full flex-col bg-window">
      <header data-drag-region className="flex h-[36px] shrink-0 items-center gap-2 border-b border-separator px-3">
        <h1 data-drag-region className="flex-1 text-[13px]/[16px] font-semibold">
          Activity
        </h1>
        <label className="flex items-center gap-1 text-[12px] text-secondary">
          Show
          <select
            aria-label="Show"
            className="h-6 rounded-md border border-separator bg-window px-1 text-[12px] text-primary"
            value={filter}
            onChange={(e) => setFilter(e.target.value as LevelFilter)}
          >
            {LEVELS.map((level) => (
              <option key={level.id} value={level.id}>
                {level.label}
              </option>
            ))}
          </select>
        </label>
        <CloseButton
          onClose={closeWindow}
          size={14}
          className="flex h-7 w-7 items-center justify-center rounded-md hover:bg-selection-inactive"
        />
      </header>
      {accounts.length > 0 && (
        <ul aria-label="Accounts" className="shrink-0 border-b border-separator py-1">
          {accounts.map((account) => {
            const status = sync[account.id];
            const mailbox = activityMailboxLabel(account.id, status?.mailbox, mailboxes);
            const state = [status?.phase ?? "idle", mailbox, status?.error].filter(Boolean).join(" · ");
            return (
              <li key={account.id} className="flex h-7 items-center gap-2 px-3">
                <span className="min-w-0 flex-1 truncate text-[13px]">{account.email}</span>
                <span
                  className={`max-w-[55%] truncate text-[12px] ${status?.error ? "text-flag-1" : "text-secondary"}`}
                  title={state}
                >
                  {state}
                </span>
                <button
                  type="button"
                  aria-label={`Sync ${account.email} now`}
                  title="Sync Now"
                  className="flex h-6 w-6 shrink-0 items-center justify-center rounded-md hover:bg-selection-inactive"
                  onClick={() => syncNow(account.id)}
                >
                  <RefreshCw size={13} />
                </button>
              </li>
            );
          })}
        </ul>
      )}
      {error !== "" && (
        <p role="alert" className="shrink-0 border-b border-separator px-3 py-1 text-[12px] text-flag-1">
          {error}
        </p>
      )}
      {unsupported ? (
        <p className="flex flex-1 items-center justify-center px-6 text-center text-secondary">
          This maild is older than the activity log.
        </p>
      ) : list.length === 0 ? (
        <p className="flex flex-1 items-center justify-center text-secondary">No Activity</p>
      ) : (
        <ol aria-label="Activity entries" className="min-h-0 flex-1 select-text overflow-y-auto py-1">
          {list.map((row) => (
            <li key={row.seq} data-level={row.level} className="flex gap-2 px-3 py-[2px] text-[12px]/[18px]">
              <time dateTime={row.at} className="w-[76px] shrink-0 text-secondary tabular-nums">
                {timeOf(row.at)}
              </time>
              <span className="w-[150px] shrink-0 truncate text-secondary" title={row.source}>
                {row.source}
              </span>
              <span className={`min-w-0 flex-1 ${LEVEL_CLASS[row.level] ?? ""}`}>{row.text}</span>
            </li>
          ))}
        </ol>
      )}
    </div>
  );
}
