// The drafts edited since their server copy was saved (docs/specs/ui.md,
// Message list): a stored copy of one is not its newest version, which only
// this computer holds until the copy is replaced (offline, for one).
import { useEffect, useState } from "react";

import { draftPreview } from "../features/list/UnsavedDraftRow";
import type { Client, MessageSummary } from "../rpc/gen/api";

/** DraftEdit is what a row shows of a draft's newest version. */
export type DraftEdit = Pick<MessageSummary, "subject" | "preview" | "hasAttachments">;

/** EditedDrafts holds the edits by account and Message-ID (editOf). */
export type EditedDrafts = ReadonlyMap<string, DraftEdit>;

const NONE: EditedDrafts = new Map();

const keyOf = (accountId: number, draftMessageId: string) => `${accountId}:${draftMessageId}`;

/** editOf is the newer version of the draft a row is a stored copy of, if there is one. */
export function editOf(edited: EditedDrafts, row: MessageSummary): DraftEdit | undefined {
  return row.draftMessageId ? edited.get(keyOf(row.accountId, row.draftMessageId)) : undefined;
}

/**
 * useEditedDrafts returns the edited drafts, refreshed as drafts change and,
 * while there are any, as messages do: saving a copy tells of no draft change,
 * only of the copy's arrival.
 */
export function useEditedDrafts(client: Client): EditedDrafts {
  const [edited, setEdited] = useState(NONE);
  useEffect(() => {
    let stopped = false;
    let request = 0;
    // Whether there may be edits: also until maild has answered.
    let held = true;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const load = () => {
      const version = ++request;
      timer = undefined;
      held = true;
      void client.draft
        .edited()
        .then((list) => {
          if (stopped || version !== request) return;
          held = list.length > 0;
          setEdited(
            held
              ? new Map(
                  list.map(({ draftMessageId, draft }) => [
                    keyOf(draft.accountId, draftMessageId),
                    {
                      subject: draft.content.subject,
                      preview: draftPreview(draft.content.html),
                      hasAttachments: draft.attachments.length > 0,
                    },
                  ]),
                )
              : NONE,
          );
        })
        // What was known stays: an edit doesn't stop being one.
        .catch((err: unknown) => console.warn("edited drafts", err));
    };
    // Not put off by further events, which a long sync or steady typing sends.
    const soon = () => {
      timer ??= setTimeout(load, 100);
    };
    const off = client.transport.onEvent((event) => {
      if (event.event === "draft.changed" || (event.event === "message.changed" && held)) soon();
    });
    load();
    return () => {
      stopped = true;
      clearTimeout(timer);
      off();
    };
  }, [client]);
  return edited;
}
