// The connection to maild and the stores it feeds (docs/design/desktop.md, The Wails client).
import { createContext, type ReactNode, useContext, useEffect, useState } from "react";

import { Client, type Event, PROTOCOL } from "../rpc/gen/api";
import { ServerModeError, StoreTooNewError, type Transport } from "../rpc/transport";
import { type OlderDrafts, watchOlderDrafts } from "./olderDrafts";
import { useMail } from "./stores";

const ClientContext = createContext<Client | null>(null);

/** useClient returns the connected client; it must be used under Session. */
export function useClient(): Client {
  const c = useContext(ClientContext);
  if (!c) throw new Error("useClient outside <Session>");
  return c;
}

/** Connect opens a transport to maild. */
export type Connect = () => Promise<Transport>;

/** RETRY_MS is how long Session waits before reconnecting. */
export const RETRY_MS = 1000;

/**
 * Session connects with connect, completes rpc.hello, subscribes to events,
 * loads the mail store, and renders children with the client. When the
 * connection ends it reconnects every RETRY_MS, rendering fallback meanwhile.
 */
export interface SessionProps {
  connect: Connect;
  children: ReactNode;
  fallback: ReactNode;
}

export function Session(props: SessionProps) {
  const { connect } = props;
  const [client, setClient] = useState<Client | null>(null);

  useEffect(() => {
    let stopped = false;
    let retry: ReturnType<typeof setTimeout> | undefined;
    let cleanup: (() => void) | undefined;

    const attempt = async () => {
      // Keep the recovery advice, and its button, while checking if maild is back.
      const { state } = useMail.getState().connection;
      if (state !== "store-too-new" && state !== "server-mode") {
        useMail.setState({ connection: { state: "connecting" } });
      }
      try {
        const transport = await connect();
        if (stopped) return;
        const c = new Client(transport);
        await c.rpc.hello({ protocol: PROTOCOL, client: "frostmail-app" });
        const older = watchOlderDrafts(c);
        const unwire = wire(c);
        cleanup = () => {
          older.stop();
          unwire();
        };
        await c.events.subscribe({});
        await reload(c, older);
        if (stopped) return;
        useMail.setState({ connection: { state: "ready" } });
        setClient(c);
        transport.onClose((reason) => {
          if (stopped) return;
          cleanup?.();
          setClient(null);
          useMail.setState({ connection: { state: "lost", reason } });
          retry = setTimeout(attempt, RETRY_MS);
        });
      } catch (err) {
        if (stopped) return;
        useMail.setState({
          connection:
            err instanceof StoreTooNewError
              ? { state: "store-too-new" }
              : err instanceof ServerModeError
                ? { state: "server-mode" }
                : { state: "lost", reason: err instanceof Error ? err.message : String(err) },
        });
        retry = setTimeout(attempt, RETRY_MS);
      }
    };
    void attempt();
    return () => {
      stopped = true;
      clearTimeout(retry);
      cleanup?.();
    };
  }, [connect]);

  if (!client) return <>{props.fallback}</>;
  return <ClientContext.Provider value={client}>{props.children}</ClientContext.Provider>;
}

async function reload(c: Client, older: OlderDrafts): Promise<void> {
  // The last connection's may be out of date.
  useMail.setState({ olderDrafts: new Set() });
  const [accounts, mailboxes, sync, outbox] = await Promise.all([
    c.account.list(),
    c.mailbox.list(),
    c.sync.status(),
    c.outbox.list({}),
    // Awaited, so no list or reader shows an older copy without its mark.
    older.load(),
  ]);
  useMail.setState({ accounts, mailboxes, sync: Object.fromEntries(sync.map((s) => [s.accountId, s])), outbox });
  // M5's preferences load on their own, so a maild without them still
  // shows mail.
  loadVips(c);
  loadBlocked(c);
  loadSettings(c);
  loadSmarts(c);
  loadRules(c);
}

function loadRules(c: Client): void {
  void c.rule
    .list()
    .then((rules) => useMail.setState({ rules }))
    .catch(() => {});
}

function loadSmarts(c: Client): void {
  void c.smart
    .list()
    .then((smarts) => useMail.setState({ smarts }))
    .catch(() => {});
}

function loadVips(c: Client): void {
  void c.vip
    .list()
    .then((vips) => useMail.setState({ vips }))
    .catch(() => {});
}

function loadBlocked(c: Client): void {
  void c.block
    .list()
    .then((blocked) => useMail.setState({ blocked }))
    .catch(() => {});
}

function loadSettings(c: Client): void {
  void c.settings
    .get()
    .then((settings) => useMail.setState({ settings }))
    .catch(() => {});
}

// wire keeps the mail store current from events; it returns the unsubscribe.
function wire(c: Client): () => void {
  let timer: ReturnType<typeof setTimeout> | undefined;
  const reloadSoon = () => {
    clearTimeout(timer);
    timer = setTimeout(() => {
      void Promise.all([c.account.list(), c.mailbox.list()])
        .then(([accounts, mailboxes]) => useMail.setState({ accounts, mailboxes }))
        .catch(() => {});
    }, 100);
  };
  let outboxTimer: ReturnType<typeof setTimeout> | undefined;
  const reloadOutbox = () => {
    clearTimeout(outboxTimer);
    outboxTimer = setTimeout(() => {
      void c.outbox
        .list({})
        .then((outbox) => useMail.setState({ outbox }))
        .catch(() => {});
    }, 50);
  };
  const off = c.transport.onEvent((e: Event) => {
    switch (e.event) {
      case "mailbox.changed":
      case "account.changed":
        reloadSoon();
        break;
      case "outbox.changed":
        reloadOutbox();
        break;
      case "vip.changed":
        loadVips(c);
        break;
      case "block.changed":
        loadBlocked(c);
        break;
      case "settings.changed":
        loadSettings(c);
        break;
      case "smart.changed":
        loadSmarts(c);
        break;
      case "rule.changed":
        loadRules(c);
        break;
      case "sync.progress":
        useMail.setState((s) => ({ sync: { ...s.sync, [e.data.status.accountId]: e.data.status } }));
        break;
    }
  });
  return () => {
    clearTimeout(timer);
    clearTimeout(outboxTimer);
    off();
  };
}
