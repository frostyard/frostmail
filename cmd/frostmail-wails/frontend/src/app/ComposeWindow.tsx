// A compose window: one draft, edited in place and saved to maild as it
// changes (docs/specs/compose-ui.md). maild keeps the draft and its server
// copy; this window only edits, attaches and sends.

import { EditorContent, useEditor, useEditorState } from "@tiptap/react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useClient } from "../data/session";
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

/** ATTACHMENT_LIMIT is the attachment size the strip warns about (maild's limit). */
const ATTACHMENT_LIMIT = 25_000_000;

/** ComposeWindow loads a draft and edits it. */
export function ComposeWindow(props: { draftId: number; fresh: boolean; touched?: { current: boolean } }) {
  const client = useClient();
  const [draft, setDraft] = useState<Draft | null>(null);
  const [failure, setFailure] = useState("");
  const localTouched = useRef(false);

  useEffect(() => {
    let live = true;
    client.draft
      .get({ id: props.draftId })
      .then((d) => live && setDraft(d))
      .catch((err: unknown) => live && setFailure(message(err)));
    return () => {
      live = false;
    };
  }, [client, props.draftId]);

  if (!draft) {
    return (
      <div data-drag-region className="flex h-full items-center justify-center bg-window text-empty text-secondary">
        {failure === "" ? "Opening draft…" : `This draft cannot be opened: ${failure}`}
      </div>
    );
  }
  return <Composer client={client} initial={draft} fresh={props.fresh} touched={props.touched ?? localTouched} />;
}

function message(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}

async function closeWindow(): Promise<void> {
  if (isDesktop()) await composeCloseState("finish");
  else window.close();
}

async function discardDraft(client: Client, id: number): Promise<void> {
  try {
    await client.draft.delete({ id });
  } catch (err) {
    // The account or draft may have been removed while its editor was open.
    if (!(err instanceof RPCError && err.code === ErrorCode.notFound)) throw err;
  }
}

function basename(path: string): string {
  return path.split(/[\\/]/).pop() ?? path;
}

/** Composer edits one loaded draft. */
function Composer(props: { client: Client; initial: Draft; fresh: boolean; touched: { current: boolean } }) {
  const { client, initial, touched } = props;
  const snippets = useSnippets();
  const id = initial.id;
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
  const [closingWindow, setClosingWindow] = useState(false);
  const [sendLater, setSendLater] = useState<Date | null>(null);
  // The send the attachment reminder holds back; `at` is the user's Send Later choice.
  const [reminder, setReminder] = useState<{ at?: Date } | null>(null);
  const timeZone = Intl.DateTimeFormat().resolvedOptions().timeZone;
  const laterChoices = sendChoices(new Date(), timeZone, appLocale(navigator.language));

  // The content as last edited, the save timer, and whether maild is behind.
  const latest = useRef(content);
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const dirty = useRef(false);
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
    const next = saving.current.then(() =>
      client.draft.update({ id, content: latest.current }).then(
        () => true,
        (err: unknown) => {
          dirty.current = true;
          setError(`The draft was not saved: ${message(err)}`);
          return false;
        },
      ),
    );
    saving.current = next;
    return next;
  }, [client, id]);

  // saved saves until maild holds what the window shows, and resolves false
  // as soon as a save fails. Whoever acts on the stored draft waits for it:
  // maild sends, and keeps, the draft it holds, not the one on screen.
  const saved = useCallback(async (): Promise<boolean> => {
    for (;;) {
      if (!(await flush())) return false;
      if (!dirty.current) return true;
    }
  }, [flush]);

  const change = useCallback(
    (patch: Partial<DraftContent>) => {
      touched.current = true;
      dirty.current = true;
      latest.current = { ...latest.current, ...patch };
      setContent(latest.current);
      clearTimeout(timer.current);
      timer.current = setTimeout(() => void flush(), SAVE_MS);
    },
    [flush, touched],
  );

  // The managed desktop close paths wait for the save below. Pagehide and
  // unmount remain a best effort fallback for edits if the page goes away.
  useEffect(() => {
    const onHide = () => void flush();
    window.addEventListener("pagehide", onHide);
    return () => {
      window.removeEventListener("pagehide", onHide);
      void flush();
    };
  }, [flush]);

  const editor = useEditor({
    extensions: composeExtensions(),
    content: toEditorHTML(initial.content.html),
    autofocus: initial.content.to.length > 0 ? "start" : false,
    editorProps: {
      attributes: { "aria-label": "Message body", class: "compose-body", spellcheck: "true" },
    },
    onUpdate: ({ editor: e, transaction }) => {
      // On focus, StarterKit may append an empty paragraph after quoted
      // mail. Only the edit itself, not that appended maintenance, is input.
      if (transaction.docChanged) change({ html: toMailHTML(e.getHTML()) });
    },
  });
  const active = useEditorState({ editor, selector: ({ editor: e }) => (e ? activeFormats(e) : {}) }) ?? {};

  useEffect(() => {
    // Send waits for this answer (canSend) so the reminder can read the signature.
    // A failed list keeps identities empty: the signature is "", and a reminder
    // too many is safe, a missed one is not.
    void client.identity
      .list({ accountId: initial.accountId })
      .then(setIdentities)
      .catch(() => {})
      .finally(() => setIdentitiesSettled(true));
  }, [client, initial.accountId]);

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
  const recipients = [...content.to, ...content.cc, ...content.bcc];
  const canSend =
    identitiesSettled &&
    !busy &&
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
        .catch((err: unknown) => setError(`${filename} was not attached: ${message(err)}`))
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
      if (!canSend || closing.current) return;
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
    [canSend, saved, client, id],
  );

  // send checks the attachment reminder first; Send Anyway calls sendNow.
  const send = useCallback(
    async (at?: Date) => {
      if (!canSend) return;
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
      if (closing.current) return quitting ? (closeAnswer.current ?? saved()) : Promise.resolve(false);
      closing.current = true;
      setClosingWindow(true);
      const settleDraft = async () => {
        // The recipient fields commit typed text on blur, even on a keyboard
        // or native close that didn't click away from the field first.
        if (document.activeElement instanceof HTMLElement) document.activeElement.blur();
        while (pendingChanges.current.size > 0) await Promise.all(pendingChanges.current);
        if (props.fresh && !touched.current) {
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
    [props.fresh, client, id, saved, touched],
  );

  useEffect(() => {
    if (!isDesktop()) return;
    const warn = (err: unknown) => console.warn("compose window close", err);
    const requested = listen<{ draftId: number; id: number }>(COMPOSE_CLOSE, ({ payload }) => {
      if (payload.draftId !== id) return;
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
  }, [id, close]);

  const onCommand = useCallback(
    (cmd: ComposeCommand) => {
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
      if (!editor) return;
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
                if (editor) editor.chain().focus().insertContent(signatureHtml).run();
              },
            })}
        onInsertImage={() => imageInput.current?.click()}
        onInsertSnippet={(snippetId) => {
          const snippet = snippets.find((item) => item.id === snippetId);
          if (snippet && editor) editor.chain().focus().insertContent(snippet.html).run();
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
      <ComposeHeader
        content={content}
        identities={identities}
        showBcc={showBcc}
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
          <button type="button" onClick={() => setError("")} className="text-accent">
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
              setError(insertImage(editor, src, file.name, MAX_DRAFT_BYTES) ? "" : TOO_LARGE_DRAFT);
            })
            .catch((err: unknown) => setError(message(err)))
            .finally(() => pendingChanges.current.delete(job));
          pendingChanges.current.add(job);
        }}
      />
      <ComposeAttachments
        attachments={attachments}
        pending={pending}
        limit={ATTACHMENT_LIMIT}
        onRemove={(attachmentId) => {
          touched.current = true;
          client.draft
            .detach({ id, attachmentId })
            .then(() => setAttachments((list) => list.filter((a) => a.id !== attachmentId)))
            .catch((err: unknown) => setError(message(err)));
        }}
      />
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
