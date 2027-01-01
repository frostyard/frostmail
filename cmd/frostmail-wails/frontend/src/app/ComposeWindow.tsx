// A compose window: one draft, edited in place and saved to maild as it
// changes (docs/specs/compose-ui.md). maild keeps the draft and its server
// copy; this window only edits, attaches and sends.

import { EditorContent, useEditor, useEditorState } from "@tiptap/react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useClient } from "../data/session";
import { useMail } from "../data/stores";
import { AttachmentReminderSheet } from "../features/compose/AttachmentReminderSheet";
import { needsAttachmentReminder } from "../features/compose/attachmentReminder";
import { ComposeAttachments, type PendingAttachment } from "../features/compose/ComposeAttachments";
import { ComposeHeader } from "../features/compose/ComposeHeader";
import { type ComposeCommand, ComposeToolbar, FormatBar, type FormatCommand } from "../features/compose/ComposeToolbar";
import { TimeSheet } from "../features/later/TimeSheet";
import { isValidAddress } from "../lib/addressParse";
import { appLocale } from "../lib/calendarDates";
import { sendChoices } from "../lib/later";
import { type UploadChunk, uploadChunks, uploadFile } from "../lib/upload";
import { newMessageBody } from "../rpc/draftBody";
import {
  type Client,
  type Draft,
  type DraftAttachment,
  type DraftContent,
  ErrorCode,
  type Identity,
} from "../rpc/gen/api";
import { RPCError } from "../rpc/transport";
import { filesAsBytes } from "../rpc/transport/wails";
import { invoke, isDesktop } from "../shell/core";
import { ask, open as openFiles } from "../shell/dialog";
import { COMPOSE_CLOSE, composeCloseState, FILES_DROPPED, listen, QUITTING } from "../shell/event";
import { getCurrentWindow } from "../shell/window";
import {
  activeFormats,
  composeExtensions,
  insertImage,
  isBlank,
  runFormat,
  setLink,
  toEditorHTML,
  toMailHTML,
} from "./composeEditor";
import { inlineImage, MAX_DRAFT_BYTES, TOO_LARGE_DRAFT } from "./inlineImage";
import { openSettings } from "./settings";
import { useSnippets } from "./useSnippets";

/** SAVE_MS is how long edits wait before draft.update. */
export const SAVE_MS = 500;

/** A switch's editor state must survive a reconnect to maild. */
export interface ComposeHandoff {
  draftId?: number;
  sendPressed?: boolean;
  copyUnconfirmed?: boolean;
  recovery?: DraftContent;
  // Only a confirmed destination starts autosave for transferred content.
  saveRecoveryFor?: number;
  bodyEdited?: boolean;
  notice?: string;
}

/** ComposeWindow loads a draft and edits it. */
export function ComposeWindow(props: {
  draftId: number;
  fresh: boolean;
  touched?: { current: boolean };
  handoff?: { current: ComposeHandoff };
}) {
  const client = useClient();
  const [draft, setDraft] = useState<Draft | null>(null);
  const [failure, setFailure] = useState("");
  const localTouched = useRef(false);
  const localHandoff = useRef<ComposeHandoff>({});
  const handoff = props.handoff ?? localHandoff;

  useEffect(() => {
    let live = true;
    client.draft
      .get({ id: handoff.current.draftId ?? props.draftId })
      .then((d) => live && setDraft(d))
      .catch((err: unknown) => live && setFailure(message(err)));
    return () => {
      live = false;
    };
  }, [client, props.draftId, handoff]);

  if (!draft) {
    return (
      <div data-drag-region className="flex h-full items-center justify-center bg-window text-empty text-secondary">
        {failure === "" ? "Opening draft…" : `This draft cannot be opened: ${failure}`}
      </div>
    );
  }
  return (
    <Composer
      key={draft.id}
      client={client}
      initial={draft}
      fresh={props.fresh}
      windowDraftId={props.draftId}
      touched={props.touched ?? localTouched}
      handoff={handoff}
      onSwitch={setDraft}
    />
  );
}

function message(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}

async function closeWindow(): Promise<void> {
  if (isDesktop()) await composeCloseState("finish");
  else window.close();
}

async function discardDraft(client: Client, id: number, ifUnchanged?: string): Promise<void> {
  try {
    await client.draft.delete(ifUnchanged === undefined ? { id } : { id, ifUnchanged });
  } catch (err) {
    // The account or draft may have been removed while its editor was open.
    if (!(err instanceof RPCError && err.code === ErrorCode.notFound)) throw err;
  }
}

function basename(path: string): string {
  return path.split(/[\\/]/).pop() ?? path;
}

const SENT_FROM = "You cannot change accounts after pressing Send for this draft.";
const UNCONFIRMED_COPY = "The account change was not confirmed; close this window and check both Drafts mailboxes.";

/** Composer edits one loaded draft. */
function Composer(props: {
  client: Client;
  initial: Draft;
  fresh: boolean;
  windowDraftId: number;
  touched: { current: boolean };
  handoff: { current: ComposeHandoff };
  onSwitch: (draft: Draft) => void;
}) {
  const { client, initial, touched, handoff, onSwitch, windowDraftId } = props;
  const snippets = useSnippets();
  const accounts = useMail((s) => s.accounts);
  const id = initial.id;
  const newMessage = initial.kind === "new" && !initial.inReplyTo && initial.sourceId === undefined;
  const [content, setContent] = useState<DraftContent>(() => handoff.current.recovery ?? initial.content);
  const [attachments, setAttachments] = useState<DraftAttachment[]>(initial.attachments);
  const [attachmentLimit, setAttachmentLimit] = useState(initial.attachmentLimitBytes);
  const [pending, setPending] = useState<PendingAttachment[]>([]);
  const [identities, setIdentities] = useState<Identity[]>([]);
  const [identitiesSettled, setIdentitiesSettled] = useState(false);
  const [showBcc, setShowBcc] = useState(initial.content.bcc.length > 0);
  const [bccFocusRequest, setBccFocusRequest] = useState(0);
  const [toFocusRequest, setToFocusRequest] = useState(0);
  const [formatBar, setFormatBar] = useState(false);
  const [maximized, setMaximized] = useState(false);
  const [error, setError] = useState(
    () => handoff.current.notice ?? (handoff.current.copyUnconfirmed ? UNCONFIRMED_COPY : ""),
  );
  const [switching, setSwitching] = useState(false);
  const [linkUrl, setLinkUrl] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [closingWindow, setClosingWindow] = useState(false);
  const [sendLater, setSendLater] = useState<Date | null>(null);
  // The send the attachment reminder holds back; `at` is the user's Send Later choice.
  const [reminder, setReminder] = useState<{ at?: Date } | null>(null);
  const timeZone = Intl.DateTimeFormat().resolvedOptions().timeZone;
  const laterChoices = sendChoices(new Date(), timeZone, appLocale(navigator.language));

  // The content as last edited, the save timer, and whether maild is behind.
  const latest = useRef(content);
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const dirty = useRef(handoff.current.recovery !== undefined);
  const switchingRef = useRef(false);
  const switchedIdentity = useRef<number | undefined>(undefined);
  const fileFailures = useRef(0);
  const closing = useRef(false);
  const closeAnswer = useRef<Promise<boolean> | null>(null);
  const pendingChanges = useRef(new Set<Promise<void>>());
  const dropUpload = useRef<Promise<unknown>>(Promise.resolve());
  const fileInput = useRef<HTMLInputElement>(null);
  const imageInput = useRef<HTMLInputElement>(null);
  const saving = useRef<Promise<boolean>>(Promise.resolve(true));

  // flush saves what was edited since the last save, after any save in
  // flight, and resolves to whether maild took it. A save that failed
  // leaves the draft dirty, so the next flush sends it again.
  const flush = useCallback((): Promise<boolean> => {
    clearTimeout(timer.current);
    if (!dirty.current) return saving.current;
    dirty.current = false;
    const next = saving.current.then(() => {
      const sent = latest.current;
      return client.draft.update({ id, content: sent }).then(
        () => {
          if (handoff.current.recovery === sent) {
            delete handoff.current.recovery;
            delete handoff.current.saveRecoveryFor;
          }
          return true;
        },
        (err: unknown) => {
          dirty.current = true;
          setError(`The draft was not saved: ${message(err)}`);
          return false;
        },
      );
    });
    saving.current = next;
    return next;
  }, [client, handoff, id]);

  // saved saves until maild holds what the window shows, and resolves false
  // as soon as a save fails. Whoever acts on the stored draft waits for it:
  // maild sends, and keeps, the draft it holds, not the one on screen.
  const saved = useCallback(async (): Promise<boolean> => {
    for (;;) {
      const pendingSave = flush();
      if (!(await pendingSave)) return false;
      // Autosave may have queued a newer write behind this one and cleared
      // dirty before we resume. That queued write must finish too.
      if (!dirty.current && saving.current === pendingSave) return true;
    }
  }, [flush]);

  const change = useCallback(
    (patch: Partial<DraftContent>) => {
      touched.current = true;
      dirty.current = true;
      latest.current = { ...latest.current, ...patch };
      if (switchingRef.current || handoff.current.recovery) {
        const identityId = switchedIdentity.current;
        handoff.current.recovery = identityId === undefined ? latest.current : { ...latest.current, identityId };
        if (identityId !== undefined) handoff.current.saveRecoveryFor = handoff.current.draftId;
      }
      setContent(latest.current);
      clearTimeout(timer.current);
      timer.current = setTimeout(() => void flush(), SAVE_MS);
    },
    [flush, handoff, touched],
  );

  // The managed desktop close paths wait for the save below. Pagehide and
  // unmount remain a best effort fallback for edits if the page goes away.
  useEffect(() => {
    const onHide = () => void flush();
    // A recovered edit or starter-body change belongs to this draft now.
    if (dirty.current && handoff.current.saveRecoveryFor === id) {
      delete handoff.current.saveRecoveryFor;
      timer.current = setTimeout(() => void flush(), SAVE_MS);
    }
    window.addEventListener("pagehide", onHide);
    return () => {
      window.removeEventListener("pagehide", onHide);
      void flush();
    };
  }, [flush, handoff, id]);

  const editor = useEditor({
    extensions: composeExtensions(),
    content: toEditorHTML(content.html),
    autofocus: initial.content.to.length > 0 ? "start" : false,
    editorProps: {
      attributes: { "aria-label": "Message body", class: "compose-body", spellcheck: "true" },
      handleDOMEvents: {
        beforeinput: () => {
          // WebKit's input can arrive before TipTap updates its document.
          handoff.current.bodyEdited = true;
          return false;
        },
      },
    },
    onUpdate: ({ editor: e, transaction }) => {
      // On focus, StarterKit may append an empty paragraph after quoted
      // mail. Only the edit itself, not that appended maintenance, is input.
      if (transaction.docChanged) {
        handoff.current.bodyEdited = true;
        change({ html: toMailHTML(e.getHTML()) });
      }
    },
  });
  const active = useEditorState({ editor, selector: ({ editor: e }) => (e ? activeFormats(e) : {}) }) ?? {};

  const allIdentities = newMessage && accounts.some((a) => a.id !== initial.accountId && !a.readOnly);
  useEffect(() => {
    // Send waits so the attachment reminder can read the signature.
    let live = true;
    void client.identity
      .list(allIdentities ? {} : { accountId: initial.accountId })
      .then((list) => live && setIdentities(list))
      .catch(() => {})
      .finally(() => live && setIdentitiesSettled(true));
    return () => {
      live = false;
    };
  }, [client, initial.accountId, allIdentities]);

  const fromChoices = identities.filter(
    (identity) =>
      (newMessage || identity.accountId === initial.accountId) &&
      !accounts.some((account) => account.id === identity.accountId && account.readOnly),
  );

  useEffect(() => {
    const title = content.subject.trim() === "" ? "New Message" : content.subject;
    if (isDesktop()) void getCurrentWindow().setTitle(title);
    else document.title = title;
  }, [content.subject]);

  useEffect(() => {
    if (!isDesktop()) return;
    const win = getCurrentWindow();
    const update = () => void win.isMaximized().then(setMaximized);
    update();
    const off = win.onResized(update);
    return () => void off.then((f) => f());
  }, []);

  // Learning SMTP SIZE does not emit a change event. Refresh only the
  // budget on focus, never the editor or the locally tracked attachments.
  useEffect(() => {
    let request = 0;
    const refresh = () => {
      const current = ++request;
      void client.draft
        .get({ id })
        .then((draft) => {
          if (current === request) setAttachmentLimit(draft.attachmentLimitBytes);
        })
        .catch(() => {});
    };
    window.addEventListener("focus", refresh);
    return () => {
      request++;
      window.removeEventListener("focus", refresh);
    };
  }, [client, id]);

  // The sending identity's signature, for the Snippets menu's Signature.
  const signatureHtml = identities.find((i) => i.id === content.identityId)?.signatureHtml ?? "";
  const recipients = [...content.to, ...content.cc, ...content.bcc];
  const canSend =
    identitiesSettled &&
    !busy &&
    !switching &&
    !handoff.current.copyUnconfirmed &&
    pending.length === 0 &&
    recipients.length > 0 &&
    recipients.every((a) => isValidAddress(a.address));

  const attach = useCallback(
    (filename: string, start: () => Promise<DraftAttachment>) => {
      if (closing.current) return;
      touched.current = true;
      const key = `${Date.now()}-${Math.random()}`;
      setPending((p) => [...p, { key, filename }]);
      const job = start()
        .then((a) => {
          setAttachments((list) => [...list, a]);
        })
        .catch((err: unknown) => {
          fileFailures.current++;
          setError(`${filename} was not attached: ${message(err)}`);
        })
        .finally(() => {
          pendingChanges.current.delete(job);
          setPending((p) => p.filter((x) => x.key !== key));
        });
      pendingChanges.current.add(job);
    },
    [touched],
  );

  const attachPaths = useCallback(
    (paths: string[]) => {
      for (const path of paths) attach(basename(path), () => client.draft.attach({ id, path }));
    },
    [attach, client, id],
  );

  // The webview sends the file's bytes when maild cannot read a path this
  // machine sees: in a browser and in the Flatpak
  // (docs/specs/compose-ui.md, Attachments).
  const attachFiles = useCallback(
    (files: File[]) => {
      for (const file of files) attach(file.name, () => uploadFile(client, id, file));
    },
    [attach, client, id],
  );

  // The desktop receives native paths, not DOM Files. In the Flatpak only
  // the shell reads the portal path; maild receives bytes on this session.
  useEffect(() => {
    if (!isDesktop()) return;
    const off = listen<string[]>(FILES_DROPPED, ({ payload: paths }) => {
      if (!filesAsBytes()) {
        attachPaths(paths);
        return;
      }
      for (const path of paths) {
        const filename = basename(path);
        attach(filename, () => {
          // Keep every file pending, but upload one at a time: maild caps
          // concurrent uploads, and a drop can contain many files.
          const next = dropUpload.current.then(() =>
            uploadChunks(client, id, filename, (offset) => invoke<UploadChunk>("read_dropped_file", { path, offset })),
          );
          dropUpload.current = next.catch(() => {});
          return next;
        });
      }
    });
    return () => void off.then((f) => f());
  }, [attach, attachPaths, client, id]);
  useEffect(() => {
    if (isDesktop()) return;
    const hasFiles = (e: DragEvent) => e.dataTransfer?.types.includes("Files") === true;
    const over = (e: DragEvent) => {
      if (hasFiles(e)) e.preventDefault();
    };
    const drop = (e: DragEvent) => {
      if (!hasFiles(e)) return;
      e.preventDefault();
      attachFiles([...(e.dataTransfer?.files ?? [])]);
    };
    window.addEventListener("dragover", over);
    window.addEventListener("drop", drop);
    return () => {
      window.removeEventListener("dragover", over);
      window.removeEventListener("drop", drop);
    };
  }, [attachFiles]);

  const pickFiles = useCallback(async () => {
    if (closing.current) return;
    if (!isDesktop() || filesAsBytes()) {
      fileInput.current?.click();
      return;
    }
    const picked = await openFiles({ multiple: true, directory: false, title: "Attach Files" });
    if (picked === null) return;
    attachPaths(Array.isArray(picked) ? picked : [picked]);
  }, [attachPaths]);

  // Only a fresh new-message body that has never taken input is eligible.
  // Compare the entire stored HTML, not the editor's normalized rendering.
  const replacementBody = (identity: Identity): string | undefined => {
    if (
      !props.fresh ||
      !newMessage ||
      !editor ||
      editor.isDestroyed ||
      editor.view.composing ||
      handoff.current.bodyEdited
    )
      return;
    const { html, identityId } = latest.current;
    const previous = identities.find((candidate) => candidate.id === identityId);
    if (!previous || html !== newMessageBody(previous.signatureHtml)) return;
    const replacement = newMessageBody(identity.signatureHtml);
    return replacement === html ? undefined : replacement;
  };

  const changeFrom = async (identityId: number) => {
    if (closing.current || identityId === latest.current.identityId) return;
    const identity = fromChoices.find((candidate) => candidate.id === identityId);
    if (!identity) return;
    if (identity.accountId === initial.accountId) {
      const html = replacementBody(identity);
      if (
        html !== undefined &&
        editor?.chain().setContent(toEditorHTML(html), { emitUpdate: false }).setTextSelection(1).run()
      ) {
        change({ identityId, html });
      } else change({ identityId });
      return;
    }
    if (!newMessage) return;
    if (handoff.current.sendPressed) {
      setError(SENT_FROM);
      return;
    }
    if (handoff.current.copyUnconfirmed) {
      setError(UNCONFIRMED_COPY);
      return;
    }
    const previousFileFailures = fileFailures.current;
    closing.current = true;
    switchingRef.current = true;
    setSwitching(true);
    setError("");
    delete handoff.current.notice;
    setReminder(null);
    setSendLater(null);
    setLinkUrl(null);
    // Blur commits incomplete recipient input; let pending uploads, removals
    // and inline images finish against the old draft before saving it.
    if (document.activeElement instanceof HTMLElement) document.activeElement.blur();
    handoff.current.recovery = latest.current;
    try {
      while (pendingChanges.current.size > 0) await Promise.all(pendingChanges.current);
      if (fileFailures.current !== previousFileFailures || !(await saved())) return;
      delete handoff.current.recovery;
      delete handoff.current.saveRecoveryFor;
      const savedContent = latest.current;
      const old = await client.draft.get({ id });
      // The operation is not retried on an ambiguous response. The copy
      // could already be in Drafts, but we must never discard the original.
      touched.current = true;
      handoff.current.copyUnconfirmed = true;
      let next: Draft;
      try {
        next = await client.draft.copyToAccount({ id, updatedAt: old.updatedAt, identityId });
      } catch (err) {
        if (
          err instanceof RPCError &&
          [ErrorCode.notFound, ErrorCode.invalidParams, ErrorCode.conflict, ErrorCode.methodNotFound].some(
            (code) => code === err.code,
          )
        ) {
          delete handoff.current.copyUnconfirmed;
        }
        throw err;
      }
      const binding = { oldId: id, newId: next.id };
      if (isDesktop()) await invoke("rebind_compose", binding);
      // Remember the confirmed draft before discarding, even if the socket
      // closes and Session remounts the editor during the discard call.
      switchedIdentity.current = identityId;
      if (latest.current !== savedContent) {
        handoff.current.recovery = { ...latest.current, identityId };
        handoff.current.saveRecoveryFor = next.id;
      }
      handoff.current.draftId = next.id;
      delete handoff.current.copyUnconfirmed;
      try {
        await discardDraft(client, id, old.updatedAt);
      } catch (err) {
        handoff.current.notice =
          err instanceof RPCError ? message(err) : "The old draft’s discard was not confirmed; check Drafts.";
      } finally {
        if (isDesktop()) {
          void invoke("release_compose", binding).catch((err: unknown) => console.warn("release compose draft", err));
        }
      }
      // Decide after every await. If an editor update landed during the
      // copy or discard, recovery carries it to the new editor instead.
      if (next.content.html === latest.current.html) {
        const html = replacementBody(identity);
        if (html !== undefined) {
          handoff.current.recovery = { ...(handoff.current.recovery ?? next.content), html };
          handoff.current.saveRecoveryFor = next.id;
        }
      }
      onSwitch(next);
    } catch (err) {
      setError(handoff.current.copyUnconfirmed ? UNCONFIRMED_COPY : message(err));
    } finally {
      switchingRef.current = false;
      closing.current = false;
      setSwitching(false);
    }
  };

  const sendNow = useCallback(
    async (at?: Date) => {
      if (!canSend || closing.current) return;
      handoff.current.sendPressed = true;
      closing.current = true;
      setBusy(true);
      setError("");
      try {
        // maild sends the draft it holds. With a save that failed, that is
        // an older one: other recipients, another subject or body. Nothing
        // is sent then, and the edits stay in the window with the error.
        if (!(await saved())) {
          setBusy(false);
          return;
        }
        await client.draft.send(at ? { id, sendAt: at.toISOString() } : { id });
        await closeWindow();
      } catch (err) {
        setError(message(err));
        setBusy(false);
      } finally {
        closing.current = false;
      }
    },
    [canSend, saved, client, handoff, id],
  );

  // send checks the attachment reminder first; Send Anyway calls sendNow.
  const send = useCallback(
    async (at?: Date) => {
      if (!canSend || closing.current) return;
      handoff.current.sendPressed = true;
      const current = latest.current;
      const signature = identities.find((i) => i.id === current.identityId)?.signatureHtml ?? "";
      if (needsAttachmentReminder(current.html, signature, attachments.length)) {
        setReminder({ at });
        return;
      }
      await sendNow(at);
    },
    [canSend, handoff, identities, attachments.length, sendNow],
  );

  const isEmpty = useCallback(
    () =>
      recipients.length === 0 &&
      content.subject.trim() === "" &&
      attachments.length === 0 &&
      (editor ? isBlank(editor) : true),
    [recipients.length, content.subject, attachments.length, editor],
  );

  const discard = useCallback(async () => {
    if (closing.current) return;
    closing.current = true;
    try {
      if (!isEmpty()) {
        const sure = isDesktop()
          ? await ask("This draft will be deleted.", { title: "Delete Draft?", kind: "warning", okLabel: "Delete" })
          : window.confirm("Delete this draft?");
        if (!sure) return;
      }
      clearTimeout(timer.current);
      dirty.current = false;
      await discardDraft(client, id);
      await closeWindow();
    } catch (err) {
      setError(message(err));
    } finally {
      closing.current = false;
    }
  }, [isEmpty, client, id]);

  const close = useCallback(
    (quitting = false): Promise<boolean> => {
      // Wails broadcasts every Quit event to every editor. Another Quit
      // shares the running close's answer; during Send or Delete, ask only
      // whether maild holds the latest edits, as when no close is running.
      if (switchingRef.current) return Promise.resolve(false);
      if (closing.current) return quitting ? (closeAnswer.current ?? saved()) : Promise.resolve(false);
      closing.current = true;
      setClosingWindow(true);
      const settleDraft = async () => {
        // The recipient fields commit typed text on blur, even on a keyboard
        // or native close that didn't click away from the field first.
        if (document.activeElement instanceof HTMLElement) document.activeElement.blur();
        while (pendingChanges.current.size > 0) await Promise.all(pendingChanges.current);
        if (props.fresh && id === windowDraftId && !touched.current) {
          await discardDraft(client, id);
          return "discarded";
        }
        return (await saved()) ? "saved" : "unsaved";
      };
      const settled = settleDraft();
      const finish = async () => {
        try {
          const result = await settled;
          if (result === "unsaved") {
            if (quitting) return false;
            // Closing would lose what maild did not take: the user says so first.
            const text = "The latest changes to this draft were not saved. Close the window and lose them?";
            const lose = isDesktop()
              ? await ask(text, { title: "Close Without Saving?", kind: "warning", okLabel: "Close" })
              : window.confirm(text);
            if (!lose) return false;
          }
          // Close a discarded window even during Quit: another editor can
          // still refuse to quit, and this draft no longer exists.
          if (!quitting || result === "discarded") await closeWindow();
          return true;
        } catch (err) {
          setError(message(err));
          return false;
        }
      };
      const finished = finish().finally(() => {
        closeAnswer.current = null;
        closing.current = false;
        setClosingWindow(false);
      });
      // During a manual Close, report the save result without waiting for
      // the "Close Without Saving?" choice. Quit cannot make that choice.
      closeAnswer.current = quitting
        ? finished
        : settled.then(
            (result) => result !== "unsaved",
            () => false,
          );
      return finished;
    },
    [props.fresh, client, id, saved, touched, windowDraftId],
  );

  useEffect(() => {
    if (!isDesktop()) return;
    const warn = (err: unknown) => console.warn("compose window close", err);
    const requested = listen<{ draftId: number; id: number }>(COMPOSE_CLOSE, ({ payload }) => {
      if (payload.draftId !== windowDraftId) return;
      void composeCloseState(payload.id).catch(warn);
      void close();
    });
    const quitting = listen<unknown>(QUITTING, () => {
      void close(true).then((ok) => invoke("quit_saved", { ok }).catch(warn));
    });
    void composeCloseState("watch").catch(warn);
    return () => {
      void requested.then((off) => off());
      void quitting.then((off) => off());
      void composeCloseState("unwatch").catch(warn);
    };
  }, [windowDraftId, close]);

  const onCommand = useCallback(
    (cmd: ComposeCommand) => {
      switch (cmd) {
        case "send":
          void send();
          break;
        case "sendLater": {
          if (closing.current) break;
          const tomorrow = sendChoices(new Date(), timeZone, appLocale(navigator.language)).at(-1);
          if (canSend && tomorrow) setSendLater(tomorrow.at);
          break;
        }
        case "editSnippets":
          void openSettings("snippets").catch((err) => console.warn("settings", err));
          break;
        case "attach":
          void pickFiles();
          break;
        case "toggleFormatBar":
          setFormatBar((v) => !v);
          break;
        case "delete":
          void discard();
          break;
        case "minimize":
          if (isDesktop()) void getCurrentWindow().minimize();
          break;
        case "toggleMaximize":
          if (isDesktop()) void getCurrentWindow().toggleMaximize();
          break;
        case "close":
          void close();
          break;
      }
    },
    [send, pickFiles, discard, close, canSend, timeZone],
  );

  const onFormat = useCallback(
    (cmd: FormatCommand) => {
      if (!editor) return;
      if (cmd === "link") setLinkUrl((editor.getAttributes("link").href as string | undefined) ?? "");
      else runFormat(editor, cmd);
    },
    [editor],
  );

  useEffect(() => {
    const onBccKey = (e: KeyboardEvent) => {
      if (!e.ctrlKey || e.altKey || e.metaKey || !e.shiftKey) return;
      if (e.key.toLowerCase() !== "b") return;
      e.preventDefault();
      e.stopImmediatePropagation();
      if (content.bcc.length > 0) {
        setShowBcc(true);
        setBccFocusRequest((request) => request + 1);
        return;
      }
      if (showBcc) {
        const active = document.activeElement;
        if (active instanceof HTMLElement && active.getAttribute("aria-label") === "Bcc") {
          setToFocusRequest((request) => request + 1);
        }
        setShowBcc(false);
        return;
      }
      setShowBcc(true);
      setBccFocusRequest((request) => request + 1);
    };
    window.addEventListener("keydown", onBccKey, true);
    return () => window.removeEventListener("keydown", onBccKey, true);
  }, [content.bcc.length, showBcc]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (!e.ctrlKey || e.altKey || e.metaKey) return;
      const k = e.key.toLowerCase();
      const run = (f: () => void) => {
        e.preventDefault();
        f();
      };
      if (k === "enter" && !e.shiftKey) run(() => void send());
      else if (k === "a" && e.shiftKey) run(() => void pickFiles());
      else if (k === "backspace" && !e.shiftKey) run(() => void discard());
      else if (k === "w" && !e.shiftKey) run(() => void close());
      else if (k === "k" && !e.shiftKey) run(() => onFormat("link"));
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [send, pickFiles, discard, close, onFormat]);

  const suggest = useMemo(() => (prefix: string) => client.address.suggest({ prefix, limit: 8 }), [client]);

  return (
    <div className="flex h-full flex-col bg-window text-primary" data-file-drop-target inert={closingWindow}>
      <ComposeToolbar
        subject={content.subject}
        canSend={canSend}
        formatBarShown={formatBar}
        maximized={maximized}
        laterChoices={laterChoices}
        snippets={snippets}
        {...(signatureHtml === ""
          ? {}
          : {
              onInsertSignature: () => {
                if (editor && !closing.current) editor.chain().focus().insertContent(signatureHtml).run();
              },
            })}
        onInsertImage={() => imageInput.current?.click()}
        onInsertSnippet={(snippetId) => {
          const snippet = snippets.find((item) => item.id === snippetId);
          if (snippet && editor && !closing.current) editor.chain().focus().insertContent(snippet.html).run();
        }}
        onSendAt={(at) => void send(at)}
        onCommand={onCommand}
        windowControls={isDesktop()}
      />
      {sendLater && (
        <TimeSheet
          title="Send Later"
          initial={sendLater}
          now={new Date()}
          timeZone={timeZone}
          onChoose={(at) => {
            setSendLater(null);
            void send(at);
          }}
          onCancel={() => setSendLater(null)}
        />
      )}
      {reminder && (
        <AttachmentReminderSheet
          onCancel={() => setReminder(null)}
          onAttach={() => {
            setReminder(null);
            void pickFiles();
          }}
          onSendAnyway={() => {
            const { at } = reminder;
            setReminder(null);
            void sendNow(at);
          }}
        />
      )}
      {switching && (
        <div role="status" className="px-4 py-1.5 text-secondary">
          Changing account…
        </div>
      )}
      <div className="flex min-h-0 flex-1 flex-col" inert={switching}>
        <ComposeHeader
          content={content}
          identities={fromChoices}
          onFromChange={(identityId) => void changeFrom(identityId)}
          showBcc={showBcc}
          onShowBcc={() => {
            setShowBcc(true);
            setBccFocusRequest((request) => request + 1);
          }}
          bccFocusRequest={bccFocusRequest}
          toFocusRequest={toFocusRequest}
          onChange={change}
          suggest={suggest}
          autoFocusTo={initial.content.to.length === 0}
        />
        {formatBar && <FormatBar active={active} onCommand={onFormat} />}
        {linkUrl !== null && editor && (
          <LinkBar
            initial={linkUrl}
            onDone={(url) => {
              if (url !== null && !setLink(editor, url)) {
                setError("Links must start with http://, https:// or mailto:");
                return;
              }
              setLinkUrl(null);
              editor.commands.focus();
            }}
          />
        )}
        {error !== "" && (
          <div
            role="alert"
            className="flex items-center gap-2 border-b border-separator bg-banner px-4 py-1.5 text-[12px] leading-4 text-flag-1"
          >
            <span className="min-w-0 flex-1">{error}</span>
            <button
              type="button"
              onClick={() => {
                delete handoff.current.notice;
                setError("");
              }}
              className="text-accent"
            >
              Dismiss
            </button>
          </div>
        )}
        <div className="min-h-0 flex-1 overflow-y-auto">
          <EditorContent editor={editor} className="h-full" />
        </div>
        <input
          ref={fileInput}
          type="file"
          multiple
          hidden
          aria-label="Files to attach"
          onChange={(e) => {
            attachFiles([...(e.currentTarget.files ?? [])]);
            e.currentTarget.value = "";
          }}
        />
        <input
          ref={imageInput}
          type="file"
          accept="image/png,image/jpeg,image/gif"
          hidden
          aria-label="Image to insert"
          onChange={(e) => {
            const file = e.currentTarget.files?.[0];
            e.currentTarget.value = "";
            if (!file || !editor || closing.current) return;
            // The image goes into the text as the draft holds it: a data: URL.
            const job = inlineImage(file)
              .then((src) => {
                // The draft is measured now, with the image in it: it may have
                // changed, or taken another image, while this file was read.
                if (!insertImage(editor, src, file.name, MAX_DRAFT_BYTES)) {
                  fileFailures.current++;
                  setError(TOO_LARGE_DRAFT);
                } else setError("");
              })
              .catch((err: unknown) => {
                fileFailures.current++;
                setError(message(err));
              })
              .finally(() => pendingChanges.current.delete(job));
            pendingChanges.current.add(job);
          }}
        />
        <ComposeAttachments
          attachments={attachments}
          pending={pending}
          limit={attachmentLimit}
          onRemove={(attachmentId) => {
            if (closing.current) return;
            touched.current = true;
            const job = client.draft
              .detach({ id, attachmentId })
              .then(() => setAttachments((list) => list.filter((a) => a.id !== attachmentId)))
              .catch((err: unknown) => {
                fileFailures.current++;
                setError(message(err));
              })
              .finally(() => pendingChanges.current.delete(job));
            pendingChanges.current.add(job);
          }}
        />
      </div>
    </div>
  );
}

/** LinkBar asks for a link's URL above the editor; null cancels. */
function LinkBar(props: { initial: string; onDone: (url: string | null) => void }) {
  const [url, setUrl] = useState(props.initial);
  return (
    <div className="flex h-8 items-center gap-2 border-b border-separator bg-window px-4">
      <input
        type="text"
        aria-label="Link URL"
        placeholder="https://"
        spellCheck={false}
        // biome-ignore lint/a11y/noAutofocus: the bar opens to take a URL
        autoFocus
        value={url}
        onChange={(e) => setUrl(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === "Enter") {
            e.preventDefault();
            props.onDone(url);
          } else if (e.key === "Escape") {
            e.preventDefault();
            props.onDone(null);
          }
        }}
        className="min-w-0 flex-1 border-none bg-transparent text-[13px] leading-[18px] text-primary outline-none"
      />
      <button type="button" onClick={() => props.onDone(url)} className="text-[12px] leading-4 text-accent">
        {url.trim() === "" ? "Remove Link" : "Apply"}
      </button>
    </div>
  );
}
