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
import { uploadFile } from "../lib/upload";
import { closeFrameWindow } from "../lodge/frameWindow";
import {
  type Client,
  type Draft,
  type DraftAttachment,
  type DraftContent,
  type DraftMoveParams,
  ErrorCode,
  type Identity,
} from "../rpc/gen/api";
import { CodeNotConnected, RPCError } from "../rpc/transport";
import { filesAsBytes, remoteMaild } from "../rpc/transport/wails";
import { invoke, isDesktop } from "../shell/core";
import { ask, open as openFiles } from "../shell/dialog";
import { FILES_DROPPED, listen, QUITTING } from "../shell/event";
import { getCurrentWindow } from "../shell/window";
import { moveCompose } from "./compose";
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
import { GeneratedSignature, replaceGeneratedSignature } from "./composeSignature";
import { inlineImage, MAX_DRAFT_BYTES, TOO_LARGE_DRAFT } from "./inlineImage";
import { openSettings } from "./settings";
import { useSnippets } from "./useSnippets";

/** SAVE_MS is how long edits wait before draft.update. */
export const SAVE_MS = 500;

/** ATTACHMENT_LIMIT is the attachment size the strip warns about (maild's limit). */
const ATTACHMENT_LIMIT = 25_000_000;

/** ComposeWindow loads a draft and edits it. */
export function ComposeWindow(props: { draftId: number; fresh: boolean }) {
  const client = useClient();
  const [fresh] = useState(props.fresh);
  const [draft, setDraft] = useState<Draft | null>(null);
  const [failure, setFailure] = useState("");

  useEffect(() => {
    if (draft) return;
    let live = true;
    client.draft
      .get({ id: props.draftId })
      .then((d) => live && setDraft(d))
      .catch((err: unknown) => live && setFailure(message(err)));
    return () => {
      live = false;
    };
  }, [client, draft, props.draftId]);

  if (!draft) {
    return (
      <div data-drag-region className="flex h-full items-center justify-center bg-window text-empty text-secondary">
        {failure === "" ? "Opening draft…" : `This draft cannot be opened: ${failure}`}
      </div>
    );
  }
  return <Composer client={client} initial={draft} fresh={fresh && draft.disposable === true} />;
}

function message(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}

function closeWindow(): void {
  if (closeFrameWindow()) return;
  if (isDesktop()) void getCurrentWindow().close();
  else window.close();
}

function basename(path: string): string {
  return path.split(/[\\/]/).pop() ?? path;
}

/** Composer edits one loaded draft. */
function Composer(props: { client: Client; initial: Draft; fresh: boolean }) {
  const { client, initial } = props;
  const snippets = useSnippets();
  const currentDraft = useRef({ id: initial.id, accountId: initial.accountId });
  const attemptedMove = useRef<DraftMoveParams | null>(null);
  const canMove = props.fresh && initial.kind === "new";
  const accounts = useMail((s) => s.accounts);
  const [content, setContent] = useState<DraftContent>(initial.content);
  const [attachments, setAttachments] = useState<DraftAttachment[]>(initial.attachments);
  const [pending, setPending] = useState<PendingAttachment[]>([]);
  const [identities, setIdentities] = useState<Identity[]>([]);
  const [identitiesSettled, setIdentitiesSettled] = useState(false);
  const [showBcc, setShowBcc] = useState(initial.content.bcc.length > 0);
  const [formatBar, setFormatBar] = useState(false);
  const [maximized, setMaximized] = useState(false);
  const [error, setError] = useState("");
  const [linkUrl, setLinkUrl] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [sendLater, setSendLater] = useState<Date | null>(null);
  // The send the attachment reminder holds back; `at` is the user's Send Later choice.
  const [reminder, setReminder] = useState<{ at?: Date } | null>(null);
  const timeZone = Intl.DateTimeFormat().resolvedOptions().timeZone;
  const laterChoices = sendChoices(new Date(), timeZone, appLocale(navigator.language));

  // The content as last edited, the save timer, and whether maild is behind.
  const latest = useRef(content);
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const dirty = useRef(false);
  const deleting = useRef(false);
  const [discarding, setDiscarding] = useState(false);
  const pendingDelete = useRef<{ id: number; error: unknown } | null>(null);
  const mounted = useRef(false);
  const deleteClient = useRef(client);
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);
  const touched = useRef(false);
  const fileInput = useRef<HTMLInputElement>(null);
  const imageInput = useRef<HTMLInputElement>(null);
  const saving = useRef<Promise<boolean>>(Promise.resolve(true));
  const attachmentWork = useRef<Promise<void>>(Promise.resolve());

  // A transport failure can lose a committed move's reply. Recover its ID
  // with the original request before applying any newer edits.
  const move = useCallback(
    async (params: DraftMoveParams) => {
      attemptedMove.current = params;
      const { id, accountId } = await client.draft.move(params).catch((err: unknown) => {
        if (err instanceof RPCError && err.code !== CodeNotConnected) attemptedMove.current = null;
        throw err;
      });
      await moveCompose(params.id, id);
      currentDraft.current = { id, accountId };
      attemptedMove.current = null;
    },
    [client],
  );

  // flush saves what was edited since the last save, after any save in
  // flight, and resolves to whether maild took it. A save that failed
  // leaves the draft dirty, so the next flush sends it again.
  const flush = useCallback((): Promise<boolean> => {
    clearTimeout(timer.current);
    if (!dirty.current) return saving.current;
    dirty.current = false;
    const attachmentsBeforeSave = attachmentWork.current;
    const next = saving.current.then(async () => {
      const content = latest.current;
      try {
        const retry = attemptedMove.current;
        if (retry) await move(retry);
        if (retry?.content !== content) {
          const { id, accountId } = currentDraft.current;
          const target = identities.find((i) => i.id === content.identityId)?.accountId ?? accountId;
          if (canMove && target !== accountId) {
            // Only changing the draft ID must wait for earlier attachments.
            await attachmentsBeforeSave;
            await move({ id, accountId: target, content });
          } else {
            await client.draft.update({ id, content });
          }
        }
        setError((error) => (error.startsWith("The draft was not saved: ") ? "" : error));
        return true;
      } catch (err) {
        dirty.current = true;
        setError(`The draft was not saved: ${message(err)}`);
        return false;
      }
    });
    saving.current = next;
    return next;
  }, [client, canMove, identities, move]);

  // saved saves until maild holds what the window shows, and resolves false
  // as soon as a save fails. Whoever acts on the stored draft waits for it:
  // maild sends, and keeps, the draft it holds, not the one on screen.
  const saved = useCallback(async (): Promise<boolean> => {
    for (;;) {
      const contentSave = flush();
      if (!(await contentSave)) return false;
      const pendingAttachments = attachmentWork.current;
      await pendingAttachments;
      if (!dirty.current && contentSave === saving.current && pendingAttachments === attachmentWork.current)
        return true;
    }
  }, [flush]);

  const change = useCallback(
    (patch: Partial<DraftContent>) => {
      if (deleting.current) return;
      touched.current = true;
      dirty.current = true;
      latest.current = { ...latest.current, ...patch };
      setContent(latest.current);
      clearTimeout(timer.current);
      timer.current = setTimeout(() => void flush(), SAVE_MS);
    },
    [flush],
  );

  // Save what is left when the window goes away. When the app is about to
  // quit, the shell asks first and waits for this window's answer: whether
  // maild holds what the window shows (cmd/frostmail-wails, quit.go). On a
  // failed save the shell does not quit, and the window stays with its
  // edits and the error.
  const flushOnExit = useRef(flush);
  const savedOnQuit = useRef(saved);
  useEffect(() => {
    flushOnExit.current = flush;
    savedOnQuit.current = saved;
  }, [flush, saved]);
  const previousClient = useRef(client);
  useEffect(() => {
    if (client === previousClient.current) return;
    previousClient.current = client;
    let live = true;
    void saving.current.then(() => {
      if (live && dirty.current) void flushOnExit.current();
    });
    return () => {
      live = false;
    };
  }, [client]);
  useEffect(() => () => void flushOnExit.current(), []);
  useEffect(() => {
    const onHide = () => void flushOnExit.current();
    window.addEventListener("pagehide", onHide);
    const quitting = isDesktop()
      ? listen<unknown>(QUITTING, () => {
          void savedOnQuit
            .current()
            .then((ok) => invoke("quit_saved", { ok }).catch((err: unknown) => console.warn("quit", err)));
        })
      : null;
    return () => {
      window.removeEventListener("pagehide", onHide);
      void quitting?.then((off) => off());
    };
  }, []);

  const editor = useEditor({
    extensions: [...composeExtensions(), ...(canMove ? [GeneratedSignature] : [])],
    content: toEditorHTML(initial.content.html),
    autofocus: initial.content.to.length > 0 ? "start" : false,
    editorProps: {
      attributes: { "aria-label": "Message body", class: "compose-body", spellcheck: "true" },
    },
    onUpdate: ({ editor: e }) => change({ html: toMailHTML(e.getHTML()) }),
  });
  const active = useEditorState({ editor, selector: ({ editor: e }) => (e ? activeFormats(e) : {}) }) ?? {};

  useEffect(() => {
    // Send waits for this answer (canSend) so the reminder can read the signature.
    // A failed list keeps identities empty: the signature is "", and a reminder
    // too many is safe, a missed one is not.
    void client.identity
      .list(canMove ? {} : { accountId: initial.accountId })
      .then(setIdentities)
      .catch(() => {})
      .finally(() => setIdentitiesSettled(true));
  }, [client, canMove, initial.accountId]);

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

  // The sending identity's signature, for the Snippets menu's Signature.
  const signatureHtml = identities.find((i) => i.id === content.identityId)?.signatureHtml ?? "";
  const fromOptions = canMove
    ? identities.filter((i) => i.id === content.identityId || accounts.some((a) => a.id === i.accountId && !a.readOnly))
    : identities;
  const selectedAccount =
    identities.find((i) => i.id === content.identityId)?.accountId ?? currentDraft.current.accountId;
  const recipients = [...content.to, ...content.cc, ...content.bcc];
  const canSend =
    identitiesSettled &&
    !busy &&
    !accounts.find((a) => a.id === selectedAccount)?.readOnly &&
    pending.length === 0 &&
    recipients.length > 0 &&
    recipients.every((a) => isValidAddress(a.address));

  const withDraft = useCallback(<T,>(operation: (id: number) => Promise<T>): Promise<T> => {
    // Take the current save before queuing this attachment. A later move
    // can wait for this operation without waiting on itself.
    const task = Promise.all([saving.current, attachmentWork.current]).then(() => {
      if (attemptedMove.current) throw new Error("The sending account change has not been confirmed");
      return operation(currentDraft.current.id);
    });
    attachmentWork.current = task.then(
      () => undefined,
      () => undefined,
    );
    return task;
  }, []);

  const attachPaths = useCallback(
    (paths: string[]) => {
      if (deleting.current) return;
      for (const path of paths) {
        const key = `${Date.now()}-${Math.random()}`;
        touched.current = true;
        setPending((p) => [...p, { key, filename: basename(path) }]);
        withDraft((id) => client.draft.attach({ id, path }))
          .then((a) => setAttachments((list) => [...list, a]))
          .catch((err: unknown) =>
            setError(
              remoteMaild()
                ? `${basename(path)} was not attached: a maild behind lodge cannot read this computer's files; use Attach Files.`
                : `${basename(path)} was not attached: ${message(err)}`,
            ),
          )
          .finally(() => setPending((p) => p.filter((x) => x.key !== key)));
      }
    },
    [client, withDraft],
  );

  // The webview sends the file's bytes when maild cannot read a path this
  // machine sees: in a browser, on a maild behind lodge, and in the Flatpak
  // (docs/specs/compose-ui.md, Attachments).
  const attachFiles = useCallback(
    (files: File[]) => {
      if (deleting.current) return;
      for (const file of files) {
        const key = `${Date.now()}-${Math.random()}`;
        touched.current = true;
        setPending((p) => [...p, { key, filename: file.name }]);
        withDraft((id) => uploadFile(client, id, file))
          .then((a) => setAttachments((list) => [...list, a]))
          .catch((err: unknown) => setError(`${file.name} was not attached: ${message(err)}`))
          .finally(() => setPending((p) => p.filter((x) => x.key !== key)));
      }
    },
    [client, withDraft],
  );

  // Files dropped anywhere on the window are attached: as paths in the app
  // on a maild of its own, as bytes in a browser, on a maild behind lodge and
  // in the Flatpak, whose compose windows leave drops to the webview
  // (open_compose).
  useEffect(() => {
    if (!isDesktop() || filesAsBytes()) return;
    const off = listen<string[]>(FILES_DROPPED, (e) => attachPaths(e.payload));
    return () => void off.then((f) => f());
  }, [attachPaths]);
  useEffect(() => {
    if (isDesktop() && !filesAsBytes()) return;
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
    if (!isDesktop() || filesAsBytes()) {
      fileInput.current?.click();
      return;
    }
    const picked = await openFiles({ multiple: true, directory: false, title: "Attach Files" });
    if (picked === null) return;
    attachPaths(Array.isArray(picked) ? picked : [picked]);
  }, [attachPaths]);

  const sendNow = useCallback(
    async (at?: Date) => {
      if (!canSend || deleting.current) return;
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
        const { id } = currentDraft.current;
        await client.draft.send(at ? { id, sendAt: at.toISOString() } : { id });
        closeWindow();
      } catch (err) {
        setError(message(err));
        setBusy(false);
      }
    },
    [canSend, saved, client],
  );

  // send checks the attachment reminder first; Send Anyway calls sendNow.
  const send = useCallback(
    async (at?: Date) => {
      if (!canSend || deleting.current) return;
      const current = latest.current;
      const signature = identities.find((i) => i.id === current.identityId)?.signatureHtml ?? "";
      if (needsAttachmentReminder(current.html, signature, attachments.length)) {
        setReminder({ at });
        return;
      }
      await sendNow(at);
    },
    [canSend, identities, attachments.length, sendNow],
  );

  const isEmpty = useCallback(
    () =>
      recipients.length === 0 &&
      content.subject.trim() === "" &&
      attachments.length === 0 &&
      (editor ? isBlank(editor) : true),
    [recipients.length, content.subject, attachments.length, editor],
  );

  const unlockDiscard = useCallback(() => {
    pendingDelete.current = null;
    deleting.current = false;
    editor?.setEditable(true, false);
    setDiscarding(false);
  }, [editor]);

  const reconcileDelete = useCallback(
    async (connection: Client) => {
      const pending = pendingDelete.current;
      if (!pending) return;
      try {
        await connection.draft.get({ id: pending.id });
      } catch (err) {
        if (pendingDelete.current !== pending) return;
        if (err instanceof RPCError && err.code === ErrorCode.notFound) {
          pendingDelete.current = null;
          if (mounted.current) closeWindow();
        } else {
          setError(`Could not confirm draft deletion: ${message(pending.error)}`);
        }
        return;
      }
      if (pendingDelete.current !== pending) return;
      setError(message(pending.error));
      unlockDiscard();
    },
    [unlockDiscard],
  );

  useEffect(() => {
    if (client === deleteClient.current) return;
    deleteClient.current = client;
    void reconcileDelete(client);
  }, [client, reconcileDelete]);

  const discard = useCallback(async () => {
    if (deleting.current) return;
    if (!isEmpty()) {
      const sure = isDesktop()
        ? await ask("This draft will be deleted.", { title: "Delete Draft?", kind: "warning", okLabel: "Delete" })
        : window.confirm("Delete this draft?");
      if (!sure || deleting.current) return;
    }
    deleting.current = true;
    editor?.setEditable(false, false);
    setDiscarding(true);
    if (!(await saved())) {
      if (attemptedMove.current) setError("The sending account change has not been confirmed");
      unlockDiscard();
      return;
    }
    const { id } = currentDraft.current;
    try {
      await client.draft.delete({ id });
      if (mounted.current) closeWindow();
    } catch (err) {
      // Delete may have committed before the reply was lost. Read the
      // persisted draft to resolve the outcome, including after reconnect.
      pendingDelete.current = { id, error: err };
      await reconcileDelete(deleteClient.current);
    }
  }, [isEmpty, client, editor, saved, reconcileDelete, unlockDiscard]);

  const close = useCallback(async () => {
    if (deleting.current) {
      if ((await saved()) && mounted.current) closeWindow();
      return;
    }
    if (props.fresh && !touched.current) {
      clearTimeout(timer.current);
      await client.draft.delete({ id: currentDraft.current.id, ifUntouched: true }).catch(() => {});
    } else if (!(await saved())) {
      // Closing would lose what maild did not take: the user says so first.
      const text = "The latest changes to this draft were not saved. Close the window and lose them?";
      const lose = isDesktop()
        ? await ask(text, { title: "Close Without Saving?", kind: "warning", okLabel: "Close" })
        : window.confirm(text);
      if (!lose) return;
    }
    closeWindow();
  }, [props.fresh, client, saved]);

  const onCommand = useCallback(
    (cmd: ComposeCommand) => {
      if (deleting.current && cmd !== "close" && cmd !== "minimize" && cmd !== "toggleMaximize") return;
      switch (cmd) {
        case "send":
          void send();
          break;
        case "sendLater": {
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
      if (!editor || deleting.current) return;
      if (cmd === "link") setLinkUrl((editor.getAttributes("link").href as string | undefined) ?? "");
      else runFormat(editor, cmd);
    },
    [editor],
  );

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
      else if (k === "b" && e.shiftKey) run(() => setShowBcc((v) => !v));
      else if (k === "backspace" && !e.shiftKey) run(() => void discard());
      else if (k === "w" && !e.shiftKey) run(() => void close());
      else if (k === "k" && !e.shiftKey) run(() => onFormat("link"));
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [send, pickFiles, discard, close, onFormat]);

  const suggest = useMemo(() => (prefix: string) => client.address.suggest({ prefix, limit: 8 }), [client]);

  return (
    <div className="flex h-full flex-col bg-window text-primary">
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
                if (editor && !deleting.current) editor.chain().focus().insertContent(signatureHtml).run();
              },
            })}
        onInsertImage={() => {
          if (!deleting.current) imageInput.current?.click();
        }}
        onInsertSnippet={(snippetId) => {
          const snippet = snippets.find((item) => item.id === snippetId);
          if (snippet && editor && !deleting.current) editor.chain().focus().insertContent(snippet.html).run();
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
      {error !== "" && (
        <div
          role="alert"
          className="flex items-center gap-2 border-b border-separator bg-banner px-4 py-1.5 text-[12px] leading-4 text-flag-1"
        >
          <span className="min-w-0 flex-1">{error}</span>
          <button type="button" onClick={() => setError("")} className="text-accent">
            Dismiss
          </button>
        </div>
      )}
      <div className="contents" inert={discarding}>
        <ComposeHeader
          content={content}
          identities={fromOptions}
          fromDisabled={busy || (canMove && !editor)}
          fromLabel={(identity) => {
            const sameAddress = fromOptions.some(
              (i) => i.accountId !== identity.accountId && i.email.toLowerCase() === identity.email.toLowerCase(),
            );
            const account = accounts.find((a) => a.id === identity.accountId);
            return sameAddress && account ? `${account.kind}, ${account.email}` : undefined;
          }}
          showBcc={showBcc}
          onChange={(patch) => {
            if (deleting.current) return;
            if (editor && canMove && patch.identityId !== undefined && patch.identityId !== latest.current.identityId) {
              const identity = identities.find((item) => item.id === patch.identityId);
              if (identity) replaceGeneratedSignature(editor, identity.signatureHtml);
            }
            change(patch);
          }}
          suggest={suggest}
          autoFocusTo={initial.content.to.length === 0}
        />
        {formatBar && <FormatBar active={active} onCommand={onFormat} />}
        {linkUrl !== null && editor && (
          <LinkBar
            initial={linkUrl}
            onDone={(url) => {
              if (deleting.current) return;
              if (url !== null && !setLink(editor, url)) {
                setError("Links must start with http://, https:// or mailto:");
                return;
              }
              setLinkUrl(null);
              editor.commands.focus();
            }}
          />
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
            if (!file || !editor) return;
            // The image goes into the text as the draft holds it: a data: URL.
            inlineImage(file)
              .then((src) => {
                // The draft is measured now, with the image in it: it may have
                // changed, or taken another image, while this file was read.
                if (deleting.current) return;
                setError(insertImage(editor, src, file.name, MAX_DRAFT_BYTES) ? "" : TOO_LARGE_DRAFT);
              })
              .catch((err: unknown) => setError(message(err)));
          }}
        />
        <ComposeAttachments
          attachments={attachments}
          pending={pending}
          limit={ATTACHMENT_LIMIT}
          onRemove={(attachmentId) => {
            if (deleting.current) return;
            touched.current = true;
            withDraft((id) => client.draft.detach({ id, attachmentId }))
              .then(() => setAttachments((list) => list.filter((a) => a.id !== attachmentId)))
              .catch((err: unknown) => setError(message(err)));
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
