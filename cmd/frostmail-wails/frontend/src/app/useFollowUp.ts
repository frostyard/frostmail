// The sidebar's Follow Up data: the conversations waiting on other people
// (docs/specs/ui.md, Sidebar), kept fresh as maild changes.
import { useEffect, useState } from "react";

import { useClient } from "../data/session";
import { FOLLOW_UP_DAYS, FOLLOW_UP_LIMIT } from "../features/followup/FollowUp";
import type { Awaiting } from "../rpc/gen/api";
import { usePendingDismissals } from "./mailActions";

/** FOLLOW_UP_REFRESH_MS is how often the section asks again with no maild event. */
const FOLLOW_UP_REFRESH_MS = 15 * 60_000;

/** FOLLOW_UP_DEBOUNCE_MS is how long it waits after the last maild event. */
const FOLLOW_UP_DEBOUNCE_MS = 1000;

/** FOLLOW_UP_EVENTS are the events that can change who is waiting on a reply. */
const FOLLOW_UP_EVENTS = [
  "mailbox.changed",
  "message.changed",
  "message.removed",
  "vip.changed",
  "account.changed",
  "settings.changed",
];

/** without leaves out the conversations whose dismissal is pending. */
function without(awaiting: Awaiting, pending: number[]): Awaiting {
  const threads = awaiting.threads.filter((thread) => !pending.includes(thread.message.id));
  return { total: awaiting.total - (awaiting.threads.length - threads.length), threads };
}

/** useFollowUp loads the threads waiting on other people when the client
 *  connects, at once after a dismissal or its Undo, after other debounced
 *  maild events, and every 15 minutes. A thread leaves when its dismissal
 *  starts, and no answer brings it back until maild has answered that. */
export function useFollowUp(): Awaiting | undefined {
  const client = useClient();
  const [awaiting, setAwaiting] = useState<Awaiting>();
  useEffect(() => {
    let stopped = false;
    let request = 0;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const refresh = () => {
      const version = ++request;
      void client.thread
        .awaitingOthers({ limit: FOLLOW_UP_LIMIT, waitingDays: FOLLOW_UP_DAYS })
        .then((next) => {
          if (!stopped && version === request) setAwaiting(without(next, usePendingDismissals.getState().ids));
        })
        .catch((err: unknown) => {
          // The last answer stays: a failed refresh is not an empty section.
          if (!stopped) console.warn("follow up", err);
        });
    };
    const off = client.transport.onEvent((event) => {
      if (event.event === "message.followUpChanged") refresh();
      if (!FOLLOW_UP_EVENTS.includes(event.event)) return;
      clearTimeout(timer);
      timer = setTimeout(refresh, FOLLOW_UP_DEBOUNCE_MS);
    });
    const offPending = usePendingDismissals.subscribe(({ ids }, before) => {
      if (ids.length > before.ids.length) setAwaiting((now) => now && without(now, ids));
      // An answer on its way can be from before the dismissal: this drops it.
      else refresh();
    });
    refresh();
    const every = setInterval(refresh, FOLLOW_UP_REFRESH_MS);
    return () => {
      stopped = true;
      clearTimeout(timer);
      clearInterval(every);
      off();
      offPending();
    };
  }, [client]);
  return awaiting;
}
