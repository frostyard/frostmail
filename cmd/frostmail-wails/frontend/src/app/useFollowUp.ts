// The sidebar's Follow Up data: the conversations waiting on other people
// (docs/specs/ui.md, Sidebar), kept fresh as maild changes.
import { useCallback, useEffect, useRef, useState } from "react";

import { useClient } from "../data/session";
import { FOLLOW_UP_DAYS, FOLLOW_UP_LIMIT } from "../features/followup/FollowUp";
import type { Awaiting } from "../rpc/gen/api";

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

/** FollowUpData is the list, and what a dismissal does to it. */
export interface FollowUpData {
  awaiting: Awaiting | undefined;
  /** Take a conversation off the list before maild answers. */
  drop: (threadId: number) => void;
  /** Ask maild again now. */
  refresh: () => void;
}

/** useFollowUp loads the threads waiting on other people when the client
 *  connects, at once after a dismissal or its Undo, after other debounced
 *  maild events, and every 15 minutes. */
export function useFollowUp(): FollowUpData {
  const client = useClient();
  const [awaiting, setAwaiting] = useState<Awaiting>();
  // Only the answer to the newest request counts.
  const request = useRef(0);
  const refresh = useCallback(() => {
    const version = ++request.current;
    void client.thread
      .awaitingOthers({ limit: FOLLOW_UP_LIMIT, waitingDays: FOLLOW_UP_DAYS })
      .then((next) => {
        if (version === request.current) setAwaiting(next);
      })
      .catch((err: unknown) => {
        // The last answer stays: a failed refresh is not an empty section.
        if (version === request.current) console.warn("follow up", err);
      });
  }, [client]);
  const drop = useCallback((threadId: number) => {
    request.current++; // an answer on its way still has the conversation
    setAwaiting((now) => {
      if (!now?.threads.some((thread) => thread.threadId === threadId)) return now;
      return { total: now.total - 1, threads: now.threads.filter((thread) => thread.threadId !== threadId) };
    });
  }, []);
  useEffect(() => {
    let timer: ReturnType<typeof setTimeout> | undefined;
    const off = client.transport.onEvent((event) => {
      if (event.event === "message.followUpChanged") refresh();
      if (!FOLLOW_UP_EVENTS.includes(event.event)) return;
      clearTimeout(timer);
      timer = setTimeout(refresh, FOLLOW_UP_DEBOUNCE_MS);
    });
    refresh();
    const every = setInterval(refresh, FOLLOW_UP_REFRESH_MS);
    return () => {
      request.current++;
      clearTimeout(timer);
      clearInterval(every);
      off();
    };
  }, [client, refresh]);
  return { awaiting, drop, refresh };
}
