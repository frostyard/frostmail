// The stored draft copies maild holds a newer version of (docs/specs/ui.md,
// Message list): what the list and the reader mark as older, both from here.
import type { Client } from "../rpc/gen/api";
import { useMail } from "./stores";

/** OlderDrafts keeps useMail's olderDrafts current for one connection. */
export interface OlderDrafts {
  /** load reads them; it settles when they are in the store, or could not be read. */
  load: () => Promise<void>;
  stop: () => void;
}

/**
 * watchOlderDrafts reloads the older copies as drafts and messages change: a
 * save tells of no draft change, only of the copies it adds and removes.
 */
export function watchOlderDrafts(client: Client): OlderDrafts {
  let stopped = false;
  let loading: Promise<void> | undefined;
  let again = false;
  let timer: ReturnType<typeof setTimeout> | undefined;
  // A removed copy keeps its mark: the reader shows it until its replacement
  // arrives. maild never uses an ID again.
  const marked = new Set<number>();
  const removed = new Set<number>();

  const read = async () => {
    try {
      const ids = await client.draft.olderCopies();
      if (stopped) return;
      for (const id of ids) marked.add(id);
      useMail.setState({ olderDrafts: new Set([...ids, ...removed]) });
    } catch (err) {
      // The marks there are stay: a failed call makes no copy current.
      console.warn("older draft copies", err);
    }
    loading = undefined;
    if (again) void load();
  };
  // One call at a time, so an older answer never replaces a newer one.
  const load = () => {
    again = loading !== undefined;
    loading ??= read();
    return loading;
  };
  const off = client.transport.onEvent((event) => {
    if (event.event === "message.removed") for (const id of event.data.ids) if (marked.has(id)) removed.add(id);
    if (event.event !== "draft.changed" && event.event !== "message.changed" && event.event !== "message.removed")
      return;
    // Not put off by further events, which a long sync or steady typing sends.
    timer ??= setTimeout(() => {
      timer = undefined;
      void load();
    }, 100);
  });
  return {
    load,
    stop: () => {
      stopped = true;
      clearTimeout(timer);
      off();
    },
  };
}
