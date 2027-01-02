// The reader: the selected message's conversation (docs/specs/ui.md, Reader).

import {
  forwardRef,
  type MouseEvent as ReactMouseEvent,
  type RefObject,
  useCallback,
  useEffect,
  useImperativeHandle,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { useClient } from "../data/session";
import { useMail, useUI } from "../data/stores";
import { TimeSheet } from "../features/later/TimeSheet";
import {
  AttachedMailReader,
  type AttachedMessage,
  attachmentOpenError,
  isAttachedMail,
} from "../features/reader/AttachedMailReader";
import { CollapsedMessage } from "../features/reader/CollapsedMessage";
import { ConversationDraft } from "../features/reader/ConversationDraft";
import { FindBar } from "../features/reader/FindBar";
import { type Answer, InvitationCard, invitationPart } from "../features/reader/InvitationCard";
import { MessageFrame } from "../features/reader/MessageFrame";
import {
  AttachmentStrip,
  BlockedBanner,
  MessageHeader,
  type MessageHeaderProps,
  ReminderBanner,
  RemoteBanner,
} from "../features/reader/MessageHeader";
import { PlainText } from "../features/reader/PlainText";
import { watchPrintLayout } from "../features/reader/printLayout";
import { RawSourceSheet } from "../features/reader/RawSourceSheet";
import { SenderCheckBanner } from "../features/reader/SenderCheckBanner";
import { UnsubscribeBanner } from "../features/reader/UnsubscribeBanner";
import { zoned } from "../lib/calendarDates";
import { whenText } from "../lib/later";
import { mailboxMenuEntries } from "../lib/mailboxTree";
import { filterMailto } from "../lib/mailto";
import { movePaneControl } from "../lib/paneControls";
import { readingFont as readingFontChoice } from "../lib/textSize";
import { isVip, vipSet } from "../lib/vips";
import type {
  Invitation,
  Message,
  MessageSource,
  MessageSummary,
  Part,
  RemoteImagePolicy,
  Rendering,
  Unsubscribe,
  UnsubscribeResult,
} from "../rpc/gen/api";
import { ContextMenu, type MenuItem } from "../shell/ContextMenu";
import { invoke, isDesktop } from "../shell/core";
import { printPage } from "../shell/print";
import { ContactCardContainer, type ContactCardContainerProps } from "./ContactCardContainer";
import { archiveOf, moveTargets, remindMessages } from "./commands";
import { DRAFT_OUTBOX_HELP, openDraftMessage } from "./compose";
import { messageTarget, runMailAction } from "./mailActions";
import { saveMessage } from "./saveMessage";
import { useCalendarFrame } from "./useCalendar";
import { useTextScale } from "./useTextScale";

/** MAX_CONVERSATION is how many messages the reader shows before "Show earlier". */
export const MAX_CONVERSATION = 20;

interface MoreRequest {
  id: number;
  action: "headers" | "source";
  count: number;
}

/** ReaderHandle lets the window direct the reader and check whether its open controls block Mail actions. */
export interface ReaderHandle {
  page: (direction: 1 | -1) => void;
  focus: () => void;
  blocksMailActionsAt: (target: Element) => boolean;
  more: (action: "headers" | "source") => void;
  /** find opens the find bar, or focuses its field and selects its text when
   *  it is open; false when no message shows. */
  find: () => boolean;
}

/**
 * openLink opens a checked URL in the system browser.
 */
export function openLink(url: string): void {
  const target = filterMailto(url);
  if (!target) return;
  if (isDesktop()) void invoke("open_link", { url: target }).catch((err: unknown) => console.warn("open link", err));
  else window.open(target, "_blank", "noopener,noreferrer");
}

/** ReaderContainer shows the selection in the reader pane. */
export const ReaderContainer = forwardRef<ReaderHandle>(function ReaderContainer(_props, ref) {
  const { selected, draftReader, setFocus } = useUI();
  const module = useUI((state) => state.module);
  const [contact, setContact] = useState<Omit<ContactCardContainerProps, "onClose"> | null>(null);
  const openContact = useCallback<NonNullable<MessageHeaderProps["onAddress"]>>(
    (address, at, keyboardOpener) => setContact({ address, at, keyboardOpener }),
    [],
  );
  const closeContact = useCallback(() => setContact(null), []);
  const scroller = useRef<HTMLElement>(null);
  useEffect(() => {
    const pane = scroller.current;
    if (pane) return watchPrintLayout(pane);
  }, []);
  // The find bar lives outside the scroller, so it stays in view. It belongs
  // to the selection and the module it opened on, so it closes when the
  // reader shows another selection or another module (docs/specs/ui.md, Find
  // in the message).
  const [finding, setFinding] = useState(false);
  const findInput = useRef<HTMLInputElement>(null);
  const [moreRequest, setMoreRequest] = useState<MoreRequest | null>(null);
  const id = selected.length === 1 ? selected[0] : undefined;
  const continuingDraft = draftReader?.selection === selected ? draftReader : null;
  const readerId = id ?? continuingDraft?.copyId;
  const readerKey = continuingDraft?.key ?? id;
  const findKey = `${module}:${readerKey ?? ""}`;
  const [findShownFor, setFindShownFor] = useState(findKey);
  if (findShownFor !== findKey) {
    setFindShownFor(findKey);
    setFinding(false);
  }
  useLayoutEffect(() => {
    // Focus on mount, before Done can return focus to the reader. A pending
    // passive effect could otherwise focus the input just before it unmounts.
    if (!finding) return;
    findInput.current?.focus();
    findInput.current?.select();
  }, [finding]);
  const closeFind = useCallback(() => {
    setFinding(false);
    // The reader has the keys again once the bar goes.
    scroller.current?.focus();
  }, []);
  useImperativeHandle(ref, () => ({
    page: (direction) => {
      const el = scroller.current;
      if (el) el.scrollBy({ top: direction * el.clientHeight * 0.9 });
    },
    focus: () => scroller.current?.focus(),
    blocksMailActionsAt: (target) =>
      target.closest("[data-expanded-recipients]") !== null ||
      // A pointer-opened card can leave focus on the opener or body.
      (contact !== null && (target === document.body || scroller.current?.contains(target) === true)),
    more: (action) => {
      if (id !== undefined) setMoreRequest((previous) => ({ id, action, count: (previous?.count ?? 0) + 1 }));
    },
    find: () => {
      if (id === undefined) return false;
      if (finding) {
        findInput.current?.focus();
        findInput.current?.select();
        return true;
      }
      setFinding(true);
      return true;
    },
  }));
  return (
    <div className="flex h-full flex-col">
      {finding && id !== undefined && <FindBar scroller={scroller.current} onClose={closeFind} inputRef={findInput} />}
      <section
        ref={scroller}
        // biome-ignore lint/a11y/noNoninteractiveTabindex: the reader is a focusable, scrollable pane.
        tabIndex={0}
        aria-label="Message"
        aria-keyshortcuts={id === undefined ? undefined : "ArrowLeft ArrowRight"}
        data-print-area
        onFocus={() => setFocus("reader")}
        onKeyDown={(event) => {
          movePaneControl(event, "[data-address-stop]");
          // Tab normally moves across panes. Visit a wide body's controls
          // within this pane first, then let Tab move out as usual.
          if (event.key !== "Tab" || event.altKey || event.ctrlKey || event.metaKey) return;
          const pane = event.currentTarget;
          const stops = [pane, ...pane.querySelectorAll<HTMLElement>("[data-full-width-stop]")].filter(
            (stop) => stop.getClientRects().length > 0,
          );
          const from = event.target instanceof HTMLElement ? stops.indexOf(event.target) : -1;
          const next = from < 0 ? undefined : stops[from + (event.shiftKey ? -1 : 1)];
          if (!next) return;
          event.preventDefault();
          event.stopPropagation();
          next.focus();
        }}
        className="min-h-0 flex-1 overflow-y-auto bg-window outline-none"
      >
        {selected.length === 0 && <Empty text="No Message Selected" />}
        {selected.length > 1 && <Empty text={`${selected.length} Messages Selected`} />}
        {readerId !== undefined && readerKey !== undefined && (
          <Conversation
            key={readerKey}
            id={readerId}
            readerKey={readerKey}
            readerPane={scroller}
            hidden={id === undefined}
            onAddress={openContact}
            moreRequest={moreRequest}
          />
        )}
        {contact && (
          <ContactCardContainer
            key={contact.address.address}
            {...contact}
            focusRecentMail={() => scroller.current?.focus({ preventScroll: true })}
            onClose={closeContact}
          />
        )}
      </section>
    </div>
  );
});

function Empty({ text }: { text: string }) {
  return <div className="flex h-full items-center justify-center text-empty text-secondary">{text}</div>;
}

function visibleSelection(selectedId: number) {
  const { selected } = useUI.getState();
  return !document.hidden && selected.length === 1 && selected[0] === selectedId;
}

function accountIsReadOnly(accountId: number) {
  return useMail.getState().accounts.some((account) => account.id === accountId && account.readOnly);
}

function Conversation({
  id,
  readerKey,
  readerPane,
  hidden,
  onAddress,
  moreRequest,
}: {
  id: number;
  readerKey: number;
  readerPane: RefObject<HTMLElement | null>;
  hidden: boolean;
  onAddress: MessageHeaderProps["onAddress"];
  moreRequest: MoreRequest | null;
}) {
  const client = useClient();
  // Only the Trash mailboxes matter here; counts change on every flag change.
  const trashKey = useMail((s) =>
    s.mailboxes
      .filter((mb) => mb.role === "trash")
      .map((mb) => mb.id)
      .join(","),
  );
  const readOnlyKey = useMail((s) =>
    s.accounts
      .filter((a) => a.readOnly)
      .map((a) => a.id)
      .join(","),
  );
  // Older daemons may report a copy without the Draft flag. Match the
  // Drafts mailbox too, as the list does when opening a saved draft.
  const draftsKey = useMail((s) =>
    s.mailboxes
      .filter((mb) => mb.role === "drafts")
      .map((mb) => mb.id)
      .join(","),
  );
  const olderDrafts = useMail((s) => s.olderDrafts);
  const [items, setItems] = useState<{ selectedId: number; mail: MessageSummary[]; drafts: MessageSummary[] } | null>(
    null,
  );
  const [showAll, setShowAll] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const { now } = useCalendarFrame();
  // The selected message and what was unread when it opened show expanded;
  // the rest collapse to a row each (docs/specs/ui.md, Reader, P-310).
  const [expanded, setExpanded] = useState<ReadonlySet<number>>(() => new Set([readerKey]));
  const setOpen = useCallback((message: number, open: boolean) => {
    setExpanded((previous) => {
      if (previous.has(message) === open) return previous;
      const next = new Set(previous);
      if (open) next.add(message);
      else next.delete(message);
      return next;
    });
  }, []);
  // A More Actions request for the collapsed selected message expands it,
  // and the expanded message then replays that request (moreFrom).
  const lastMoreRequest = useRef(moreRequest?.count ?? 0);
  // A message's entry is used once: the message takes it when it runs the
  // request (onMoreTaken), so a later mount does not replay it.
  const moreFrom = useRef(new Map<number, number>());
  const opened = useRef(false);
  // Only an opening or an explicit row expansion can add a read mark.
  // A body mount alone may be the result of a refresh or Show Earlier.
  const pendingRead = useRef(new Set<number>());
  const markRendered = useCallback(
    (summary: MessageSummary) => {
      if (!pendingRead.current.delete(summary.id) || !visibleSelection(id)) return;
      if (summary.flags.seen || summary.flags.draft || accountIsReadOnly(summary.accountId)) return;
      if (useMail.getState().mailboxes.some((mb) => mb.role === "drafts" && summary.mailboxIds.includes(mb.id))) return;
      void client.message.setFlags({ ids: [summary.id], changes: { seen: true } }).catch(() => {});
    },
    [client, id],
  );
  useEffect(() => {
    if (!moreRequest || moreRequest.count <= lastMoreRequest.current) return;
    lastMoreRequest.current = moreRequest.count;
    if (moreRequest.id !== id || expanded.has(readerKey)) return;
    moreFrom.current.set(id, moreRequest.count - 1);
    setOpen(readerKey, true);
  }, [moreRequest, id, readerKey, expanded, setOpen]);

  useEffect(() => {
    let cancelled = false;
    let loading = false;
    let pending = false;
    let timer: ReturnType<typeof setTimeout> | undefined;
    let accountId: number | undefined;
    let known = new Map<number, MessageSummary>();
    const trash = new Set(trashKey === "" ? [] : trashKey.split(",").map(Number));
    const readOnly = new Set(readOnlyKey === "" ? [] : readOnlyKey.split(",").map(Number));
    const draftMailboxes = new Set(draftsKey === "" ? [] : draftsKey.split(",").map(Number));
    const inTrash = (r: MessageSummary) => r.mailboxIds.some((mb) => trash.has(mb));
    const isDraft = (r: MessageSummary) => r.flags.draft || r.mailboxIds.some((mb) => draftMailboxes.has(mb));

    const soon = () => {
      pending = true;
      if (!cancelled && !loading && timer === undefined) {
        // One save or send can remove a copy and add another in separate
        // notifications. Read the latest membership, not the event order.
        timer = setTimeout(() => {
          timer = undefined;
          void load();
        }, 50);
      }
    };
    const load = async (opening = false) => {
      pending = false;
      loading = true;
      try {
        const [s] = await client.message.summaries({ ids: [id] });
        if (cancelled || !s) return;
        accountId = s.accountId;
        const rows = s.threadId === 0 ? [s] : await client.thread.messages({ id: s.threadId });
        if (cancelled || (isDraft(s) && !rows.some((row) => row.id === id))) return;
        known = new Map(rows.map((r) => [r.id, r]));
        const mail: MessageSummary[] = [];
        const drafts: MessageSummary[] = [];
        for (const row of [...rows].reverse()) {
          if (row.id === id || !inTrash(row) || inTrash(s)) (isDraft(row) ? drafts : mail).push(row);
        }
        const delivered = new Set(mail.map((row) => row.id));
        for (const message of pendingRead.current) {
          if (!delivered.has(message)) pendingRead.current.delete(message);
        }
        // Only the opening decides what starts expanded and what can be
        // marked read. Refreshes can remove, but never add, pending marks.
        if (!opened.current) {
          opened.current = true;
          const unread = rows.filter((r) => !r.flags.seen).map((r) => (r.id === id ? readerKey : r.id));
          if (unread.length > 0) setExpanded((previous) => new Set([...previous, ...unread]));
          if (opening && id === readerKey && visibleSelection(id)) {
            for (const row of mail.slice(0, MAX_CONVERSATION)) {
              if (!row.flags.seen && !readOnly.has(row.accountId)) pendingRead.current.add(row.id);
            }
          }
        }
        setError(null);
        setItems({ selectedId: id, mail, drafts });
      } catch (err: unknown) {
        // Keep the last successful conversation on a transient reload failure.
        if (!cancelled && !opened.current) setError(err instanceof Error ? err.message : String(err));
      } finally {
        loading = false;
        if (pending) soon();
      }
    };
    const off = client.transport.onEvent((event) => {
      if (accountId !== undefined && "accountId" in event.data && event.data.accountId !== accountId) return;
      if (event.event === "outbox.changed") {
        if (loading || [...known.values()].some(isDraft)) soon();
      } else if (event.event === "message.removed") {
        for (const message of event.data.ids) pendingRead.current.delete(message);
        if (loading || event.data.ids.some((message) => message === id || known.has(message))) soon();
      } else if (event.event === "message.changed") {
        const ids = event.data.ids;
        if (
          ids.some((message) => {
            const row = known.get(message);
            return !row || isDraft(row);
          })
        ) {
          soon();
        } else {
          // Ordinary flag changes (including our own mark-read) do not
          // reload the thread. A known row can still move into Drafts.
          void client.message
            .summaries({ ids })
            .then((rows) => {
              if (cancelled) return;
              if (
                rows.some((row) => {
                  const before = known.get(row.id);
                  return (
                    before && (isDraft(row) || inTrash(row) !== inTrash(before) || row.threadId !== before.threadId)
                  );
                })
              )
                soon();
            })
            .catch(() => {});
        }
      }
    });
    void load(true);
    return () => {
      cancelled = true;
      clearTimeout(timer);
      off();
    };
  }, [client, id, readerKey, trashKey, draftsKey, readOnlyKey]);

  if (error) return hidden ? null : <Empty text={error} />;
  if (!items) return null;
  const { selectedId, mail, drafts } = items;
  const shown = showAll ? mail : mail.slice(0, MAX_CONVERSATION);
  const collapsible = mail.length + drafts.length > 1;
  function renderMessage(s: MessageSummary, draft: boolean) {
    // Use the stable reader key for the selected copy, including while an
    // in-flight reload still displays the preceding copy.
    const expansionId = s.id === selectedId ? readerKey : s.id;
    const open = !collapsible || expanded.has(expansionId);
    const collapsed = (
      <CollapsedMessage
        key={s.id}
        summary={s}
        now={now}
        onExpand={() => {
          if (!draft && visibleSelection(id) && !accountIsReadOnly(s.accountId)) pendingRead.current.add(s.id);
          setOpen(expansionId, true);
        }}
      />
    );
    if (!open && !draft) return collapsed;
    return (
      <article
        key={s.id}
        aria-label={draft ? `Draft: ${s.subject.trim() || "(No Subject)"}` : s.subject}
        className={open ? "pb-2" : undefined}
      >
        {draft && (
          <ConversationDraft
            onResume={s.editableDraft === true ? () => openDraftMessage(client, s.id) : undefined}
            blockedReason={DRAFT_OUTBOX_HELP}
            older={olderDrafts.has(s.id)}
          />
        )}
        {open ? (
          <ConversationMessage
            summary={s}
            readerPane={readerPane}
            onAddress={onAddress}
            moreRequest={moreRequest}
            moreFrom={moreFrom.current.get(s.id)}
            onMoreTaken={() => moreFrom.current.delete(s.id)}
            onOpened={!draft && pendingRead.current.has(s.id) ? markRendered : undefined}
            onCollapse={
              collapsible
                ? () => {
                    moreFrom.current.delete(s.id);
                    pendingRead.current.delete(s.id);
                    setOpen(expansionId, false);
                  }
                : undefined
            }
          />
        ) : (
          collapsed
        )}
      </article>
    );
  }
  return (
    <div hidden={hidden} className="divide-y divide-separator">
      {drafts.map((s) => renderMessage(s, true))}
      {shown.map((s) => renderMessage(s, false))}
      {shown.length < mail.length && (
        <button
          type="button"
          className="w-full py-3 text-[12px] text-accent"
          onClick={() => setShowAll(true)}
        >{`Show ${mail.length - shown.length} Earlier Messages`}</button>
      )}
    </div>
  );
}

function ConversationMessage({
  summary,
  readerPane,
  onAddress,
  moreRequest,
  moreFrom,
  onMoreTaken,
  onOpened,
  onCollapse,
}: {
  summary: MessageSummary;
  readerPane: RefObject<HTMLElement | null>;
  onAddress: MessageHeaderProps["onAddress"];
  moreRequest: MoreRequest | null;
  /** The More Actions count after which this message replays requests; the current count when absent. */
  moreFrom?: number | undefined;
  /** Says the message took the requests up to moreRequest's count. */
  onMoreTaken?: (() => void) | undefined;
  /** Takes a pending read mark once the body renders in a visible window. */
  onOpened?: ((summary: MessageSummary) => void) | undefined;
  /** Collapses the message to its row, in a conversation of 2 or more. */
  onCollapse?: (() => void) | undefined;
}) {
  const client = useClient();
  // The body draws at the user's text size in the desktop app (P-957).
  const scale = useTextScale();
  const fixedWidth = useMail((s) => isDesktop() && s.settings?.plainTextFixedWidth === true);
  const readingFont = useMail((s) => (isDesktop() ? readingFontChoice(s.settings) : "default"));
  const vips = useMail((s) => s.vips);
  const vipAddresses = useMemo(() => vipSet(vips), [vips]);
  const [message, setMessage] = useState<Message | null>(null);
  const [rendering, setRendering] = useState<Rendering | null>(null);
  const [loadedSizes, setLoadedSizes] = useState<Record<string, number>>({});
  const [attachmentError, setAttachmentError] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [loadingRemote, setLoadingRemote] = useState(false);
  const [remoteError, setRemoteError] = useState<string | null>(null);
  const [latestSummary, setCurrentSummary] = useState<MessageSummary | null>(null);
  const openedSummary = latestSummary ?? message?.summary;
  const currentSummary = latestSummary ?? summary;
  const senderAddress = currentSummary.from.address;
  const blocked = useMail((s) => s.blocked.some((sender) => sender.address === senderAddress.toLowerCase()));
  const [reminderSheet, setReminderSheet] = useState<Date | null>(null);
  const [more, setMore] = useState<{ x: number; y: number; target: ReturnType<typeof messageTarget> } | null>(null);
  const mailboxes = useMail((s) => s.mailboxes);
  const accounts = useMail((s) => s.accounts);
  const [headers, setHeaders] = useState<string | null>(null);
  const [source, setSource] = useState<MessageSource | null>(null);
  const readOnly = useMail((s) => s.accounts.find((account) => account.id === summary.accountId)?.readOnly === true);
  const id = summary.id;
  const part = message ? invitationPart(message.parts) : undefined;
  const { invitation, busy, onAnswer, onAdd } = useInvitation(id, part !== undefined);
  const unsubscribe = useUnsubscribe(id, !!message?.listUnsubscribe, readOnly);
  const { timeZone, locale, now } = useCalendarFrame();

  useEffect(() => {
    let stopped = false;
    let request = 0;
    const refresh = () => {
      const version = ++request;
      void client.message
        .summaries({ ids: [id] })
        .then((rows) => {
          const row = rows[0];
          if (!stopped && request === version && row) setCurrentSummary(row);
        })
        .catch((err: unknown) => console.warn("refresh message summary", err));
    };
    const off = client.transport.onEvent((event) => {
      if (event.event === "message.changed" && event.data.ids.includes(id)) refresh();
    });
    refresh();
    return () => {
      stopped = true;
      off();
    };
  }, [client, id]);

  useEffect(() => {
    let cancelled = false;
    const fail = (err: unknown) => {
      if (!cancelled) setError(err instanceof Error ? err.message : String(err));
    };
    client.message.get({ id }).then((m) => !cancelled && setMessage(m), fail);
    client.message.render({ id }).then((r) => !cancelled && setRendering(r), fail);
    return () => {
      cancelled = true;
    };
  }, [client, id]);

  useEffect(() => {
    if (!rendering || !openedSummary || !onOpened) return;
    if (!document.hidden) {
      onOpened(openedSummary);
      return;
    }
    const onVisibilityChange = () => {
      if (document.hidden) return;
      document.removeEventListener("visibilitychange", onVisibilityChange);
      onOpened(openedSummary);
    };
    document.addEventListener("visibilitychange", onVisibilityChange);
    return () => document.removeEventListener("visibilitychange", onVisibilityChange);
  }, [rendering, openedSummary, onOpened]);

  const updateRemote = useCallback(
    async (policy?: RemoteImagePolicy) => {
      setLoadingRemote(true);
      setRemoteError(null);
      try {
        if (policy !== undefined) await client.message.setRemoteImagePolicy({ id, policy });
        setRendering(
          await client.message.render({
            id,
            remote: policy === undefined ? true : undefined,
          }),
        );
      } catch (err: unknown) {
        setRemoteError(err instanceof Error ? err.message : String(err));
      } finally {
        setLoadingRemote(false);
      }
    },
    [client, id],
  );

  // If rendering didn't have the part, opening, saving or making its
  // thumbnail can still tell us the size without a separate request.
  const loadPart = useCallback(
    async (part: Part) => {
      const file = await client.message.part({ id, path: part.path });
      setLoadedSizes((sizes) => ({ ...sizes, [part.path]: file.size }));
      return file;
    },
    [client, id],
  );

  const [attachedMessage, setAttachedMessage] = useState<AttachedMessage | null>(null);
  const openPart = useCallback(
    (part: Part) => {
      setAttachmentError(null);
      void loadPart(part)
        .then(async (f) => {
          if (isDesktop()) {
            const attachedMail = isAttachedMail(part) || isAttachedMail(f);
            const opened = await invoke<AttachedMessage | null>("open_part", { path: f.path, attachedMail });
            if (opened) setAttachedMessage(opened);
          } else {
            window.open(`/mailpart/${f.path}`, "_blank", "noopener,noreferrer");
          }
        })
        .catch((err: unknown) => setAttachmentError(attachmentOpenError(err, isAttachedMail(part))));
    },
    [loadPart],
  );

  // The shell uses the desktop’s own dialog to choose where to save a part.
  const savePart = useCallback(
    (part: Part) => {
      setAttachmentError(null);
      void loadPart(part)
        .then((f) => {
          if (isDesktop()) return invoke("save_part", { path: f.path, filename: f.filename });
        })
        .catch(() => setAttachmentError("Could not save this attachment."));
    },
    [loadPart],
  );
  // A small picture of an image attachment, which the shell draws.
  const thumbnail = useCallback(
    async (part: Part): Promise<string> => {
      const f = await loadPart(part);
      return invoke<string>("part_thumbnail", { path: f.path });
    },
    [loadPart],
  );

  const moreAction = useCallback(
    async (action: string) => {
      if (action === "headers") {
        if (headers !== null) setHeaders(null);
        else setHeaders((await client.message.source({ id })).headers);
      } else if (action === "source") {
        setSource(await client.message.source({ id }));
      } else if (action === "save") {
        await saveMessage(client, id, summary.subject);
      } else if (action === "print") {
        printPage();
      }
    },
    [client, id, headers, summary.subject],
  );

  // New articles start at the current count so retained requests cannot
  // replay after a selection change or revealing earlier messages.
  const lastMoreRequest = useRef(moreFrom ?? moreRequest?.count ?? 0);
  useEffect(() => {
    if (!moreRequest || moreRequest.count <= lastMoreRequest.current) return;
    lastMoreRequest.current = moreRequest.count;
    onMoreTaken?.();
    if (moreRequest.id === id)
      void moreAction(moreRequest.action).catch((err: unknown) =>
        setError(err instanceof Error ? err.message : String(err)),
      );
  }, [moreRequest, id, moreAction, onMoreTaken]);

  return (
    <>
      {message && (
        // biome-ignore lint/a11y/noStaticElementInteractions lint/a11y/useKeyWithClickEvents: a click on the header collapses the message, as in Mail.app; the header's controls keep their keys, and Tab moves past the message (docs/specs/ui.md, Reader).
        <div onClick={onCollapse ? (event) => collapseFrom(event, onCollapse) : undefined}>
          <MessageHeader
            message={message}
            onAddress={onAddress}
            onMore={(at) => setMore({ ...at, target: messageTarget(currentSummary) })}
            vip={isVip(message.summary.from.address, vipAddresses)}
          />
        </div>
      )}
      {message?.senderCheck === "fail" && (
        <SenderCheckBanner
          address={message.summary.from.address}
          showing={headers !== null}
          onToggle={() => {
            void moreAction("headers").catch((err: unknown) =>
              setError(err instanceof Error ? err.message : String(err)),
            );
          }}
        />
      )}
      {more && (
        <ContextMenu
          {...more}
          items={[
            {
              kind: "item",
              id: "headers",
              label: headers === null ? "Show All Headers" : "Hide All Headers",
              keys: "Ctrl+Shift+H",
            },
            { kind: "item", id: "source", label: "Raw Source…", keys: "Ctrl+Alt+U" },
            { kind: "separator" },
            { kind: "item", id: "save", label: "Save As…" },
            { kind: "item", id: "print", label: "Print…", keys: "Ctrl+P" },
            ...(!readOnly && !currentSummary.flags.draft
              ? [
                  { kind: "separator" } as const,
                  ...(archiveOf(summary.accountId, mailboxes)
                    ? [{ kind: "item", id: "archive", label: "Archive This Message" } as const]
                    : []),
                  { kind: "item", id: "delete", label: "Delete This Message" } as const,
                  {
                    kind: "submenu",
                    id: "move",
                    label: "Move This Message to",
                    items: mailboxMenuEntries(accounts, mailboxes, moveTargets(currentSummary, mailboxes)).map(
                      ({ mailbox: mb, label }): MenuItem => ({
                        kind: "item",
                        id: `move:${mb.id}`,
                        label,
                      }),
                    ),
                  } as const,
                ]
              : []),
          ]}
          onSelect={(action) => {
            if (action === "archive" || action === "delete") void runMailAction(client, more.target, { kind: action });
            else if (action.startsWith("move:"))
              void runMailAction(client, more.target, { kind: "move", to: Number(action.slice(5)) });
            else
              void moreAction(action).catch((err: unknown) =>
                setError(err instanceof Error ? err.message : String(err)),
              );
          }}
          onClose={() => setMore(null)}
        />
      )}
      {headers !== null && (
        <section aria-label="All Headers" className="px-4 pb-4">
          <pre className="whitespace-pre-wrap break-words select-text font-mono text-[11px] leading-4 text-secondary">
            {headers}
          </pre>
        </section>
      )}
      {source && (
        <RawSourceSheet
          text={source.text}
          truncated={source.truncated}
          onClose={() => setSource(null)}
          onSave={() => {
            void saveMessage(client, id, summary.subject).catch((err: unknown) =>
              setError(err instanceof Error ? err.message : String(err)),
            );
          }}
        />
      )}
      {currentSummary.remindAt && (
        <ReminderBanner
          when={whenText(new Date(currentSummary.remindAt), now, timeZone, locale)}
          disabled={readOnly}
          onChange={() => setReminderSheet(new Date(currentSummary.remindAt ?? ""))}
          onClear={() => {
            void remindMessages(client, [id]).catch((err: unknown) => console.warn("clear reminder", err));
          }}
        />
      )}
      {reminderSheet && (
        <TimeSheet
          title="Remind Me"
          initial={reminderSheet}
          now={now}
          timeZone={timeZone}
          onCancel={() => setReminderSheet(null)}
          onChoose={(at) => {
            if (!readOnly)
              void remindMessages(client, [id], at).catch((err: unknown) => console.warn("change reminder", err));
            setReminderSheet(null);
          }}
        />
      )}
      {blocked && (
        <BlockedBanner
          onUnblock={() => {
            void client.block
              .remove({ addresses: [senderAddress] })
              .catch((err: unknown) => console.warn("unblock sender", err));
          }}
        />
      )}
      {unsubscribe.info && (
        <UnsubscribeBanner
          info={unsubscribe.info}
          method={unsubscribe.method}
          busy={unsubscribe.busy}
          failed={unsubscribe.failed}
          onUnsubscribe={unsubscribe.onUnsubscribe}
        />
      )}
      {invitation && (
        <InvitationCard
          invitation={invitation}
          timeZone={timeZone}
          locale={locale}
          busy={busy}
          onAnswer={onAnswer}
          onAdd={onAdd}
          onShowInCalendar={() => {
            const ui = useUI.getState();
            const e = invitation.event;
            ui.selectOccurrence(
              invitation.eventId ? { eventId: invitation.eventId, recurrenceId: "" } : null,
              e.allDay ? e.startDate : zoned(e.start, timeZone).date,
            );
            ui.setModule("calendar");
          }}
        />
      )}
      {rendering && (
        <RemoteBanner
          remote={rendering.remote}
          trackers={rendering.trackers}
          loading={loadingRemote}
          onLoad={() => void updateRemote()}
          policy={rendering.remoteImagePolicy}
          onPolicyChange={(policy) => void updateRemote(policy)}
        />
      )}
      {remoteError && (
        <p role="alert" className="px-5 py-2 text-reader-meta text-secondary">
          {remoteError}
        </p>
      )}
      {error && <p className="px-5 py-4 text-reader-meta text-secondary">{error}</p>}
      {rendering &&
        (rendering.html !== "" ? (
          <MessageFrame
            html={rendering.html}
            onOpenLink={openLink}
            quoteSource={summary.id}
            scale={scale}
            readerPane={readerPane}
            readingFont={readingFont}
          />
        ) : (
          <div data-quote-source={summary.id}>
            <div className="text-scale">
              <PlainText
                text={rendering.text}
                onOpenLink={openLink}
                fixedWidth={fixedWidth}
                readingFont={readingFont}
              />
            </div>
          </div>
        ))}
      {attachmentError && (
        <p role="alert" className="px-5 py-2 text-reader-meta text-secondary">
          {attachmentError}
        </p>
      )}
      {attachedMessage && (
        <AttachedMailReader
          message={attachedMessage}
          onClose={() => setAttachedMessage(null)}
          onOpenLink={openLink}
          scale={scale}
          fixedWidth={fixedWidth}
          readingFont={readingFont}
        />
      )}
      {message && (
        <AttachmentStrip
          parts={invitation ? message.parts.filter((p) => p !== part) : message.parts}
          sizes={{ ...rendering?.attachmentSizes, ...loadedSizes }}
          onOpen={openPart}
          {...(isDesktop() ? { onSave: savePart } : {})}
          {...(isDesktop() ? { thumbnail } : {})}
        />
      )}
    </>
  );
}

/**
 * collapseFrom collapses a message on a click in its header, except a click
 * on a control in it (an address, More Actions) or one that ends a text
 * selection (docs/specs/ui.md, Reader).
 */
function collapseFrom(event: ReactMouseEvent<HTMLElement>, collapse: () => void): void {
  const target = event.target;
  if (target instanceof Element && target.closest("button, a, input, select, textarea, [role='button']")) return;
  const selection = window.getSelection();
  if (selection && !selection.isCollapsed && event.currentTarget.contains(selection.anchorNode)) return;
  collapse();
}

function useUnsubscribe(id: number, active: boolean, readOnly: boolean) {
  const client = useClient();
  const [info, setInfo] = useState<Unsubscribe | null>(null);
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState(false);
  const running = useRef(false);
  useEffect(() => {
    if (!active) return;
    let cancelled = false;
    void client.message.unsubscribeInfo({ id }).then(
      (result) => {
        if (!cancelled) setInfo(result);
      },
      (err: unknown) => console.warn("load unsubscribe info", err),
    );
    return () => {
      cancelled = true;
    };
  }, [client, id, active]);
  const methods = info?.methods.filter((method) => method !== "mail" || !readOnly) ?? [];
  const onUnsubscribe = () => {
    if (running.current || methods.length === 0) return;
    running.current = true;
    setBusy(true);
    setFailed(false);
    void (async () => {
      for (const method of methods) {
        let result: UnsubscribeResult;
        try {
          result = await client.message.unsubscribe({ id, method });
        } catch (err: unknown) {
          console.warn("unsubscribe", err);
          continue;
        }
        if (result.url) openLink(result.url);
        try {
          setInfo(await client.message.unsubscribeInfo({ id }));
        } catch (err: unknown) {
          console.warn("refresh unsubscribe info", err);
        }
        return;
      }
      setFailed(true);
    })().finally(() => {
      running.current = false;
      setBusy(false);
    });
  };
  return { info: active ? info : null, method: methods[0], busy, failed, onUnsubscribe };
}

function useInvitation(messageId: number, active: boolean) {
  const client = useClient();
  const [invitation, setInvitation] = useState<Invitation | null>(null);
  const [busy, setBusy] = useState(false);
  const refresh = useRef<() => void>(() => {});
  useEffect(() => {
    if (!active) return;
    let stopped = false;
    let request = 0;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const load = () => {
      const version = ++request;
      void client.calendar.invitation({ messageId }).then(
        (inv) => {
          if (!stopped && request === version) setInvitation(inv);
        },
        () => {
          if (!stopped && request === version) setInvitation(null);
        },
      );
    };
    const soon = () => {
      clearTimeout(timer);
      timer = setTimeout(load, 100);
    };
    refresh.current = soon;
    load();
    const off = client.transport.onEvent((event) => {
      // Undo Send can take back an answer without a calendar change.
      if (event.event === "calendar.changed" || (event.event === "outbox.changed" && event.data.deleted)) soon();
    });
    return () => {
      stopped = true;
      clearTimeout(timer);
      off();
      refresh.current = () => {};
    };
  }, [client, messageId, active]);
  // A ref, not busy: two clicks before the card re-renders (a double
  // click) must still send one answer.
  const answering = useRef(false);
  const onAnswer = (answer: Answer) => {
    if (answering.current) return;
    answering.current = true;
    setBusy(true);
    void client.calendar
      .respond({ messageId, answer })
      .catch((err: unknown) => console.warn("answer invitation", err))
      .finally(() => {
        answering.current = false;
        setBusy(false);
        refresh.current();
      });
  };
  const onAdd = () => {
    if (answering.current) return;
    answering.current = true;
    setBusy(true);
    void client.calendar
      .addFromMessage({ messageId })
      .catch((err: unknown) => console.warn("add event to calendar", err))
      .finally(() => {
        answering.current = false;
        setBusy(false);
        refresh.current();
      });
  };
  return { invitation: active ? invitation : null, busy, onAnswer, onAdd };
}
