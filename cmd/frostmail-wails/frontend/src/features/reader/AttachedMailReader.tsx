import { ArrowLeft, X } from "lucide-react";
import { useLayoutEffect, useRef, useState } from "react";
import type { Address, Part, ReadingFont } from "../../rpc/gen/api";
import { invoke } from "../../shell/core";
import { IconButton } from "../../ui/IconButton";
import { MessageFrame } from "./MessageFrame";
import { AttachmentStrip, MessageHeader, RemoteBanner } from "./MessageHeader";
import { PlainText } from "./PlainText";

export interface AttachedMessage {
  subject: string;
  from: Address;
  to: Address[];
  cc: Address[];
  date: string | null;
  html: string;
  text: string;
  remote: number;
  trackers: number;
  parts: Part[];
}

export function isAttachedMail(part: Pick<Part, "contentType" | "filename">): boolean {
  return part.contentType.toLowerCase() === "message/rfc822" || /\.eml$/i.test(part.filename);
}

export function attachmentOpenError(err: unknown, attachedMail: boolean): string {
  // Match only the shell's known parse refusals, never show paths or MIME text.
  const message = String(err);
  for (const [reason, label] of [
    ["attached message is too large to open", "This attached message is too large to open."],
    ["attached messages are nested too deeply", "These attached messages are nested too deeply."],
    ["attached message has too many MIME parts or levels", "This attached message has too many parts or levels."],
    ["attached message is damaged or is not an email", "This attached message is damaged or is not an email."],
  ] as const) {
    if (message.includes(reason)) return label;
  }
  return attachedMail ? "Could not open this attached message." : "Could not open this attachment.";
}

function thumbnail(part: Part): Promise<string> {
  return invoke<string>("part_thumbnail", { path: part.path });
}

/** A modal keeps the carrying mail in place but prevents acting on it. */
export function AttachedMailReader({
  message,
  onClose,
  onOpenLink,
  scale,
  fixedWidth,
  readingFont,
}: {
  message: AttachedMessage;
  onClose: () => void;
  onOpenLink: (url: string) => void;
  scale: number;
  fixedWidth: boolean;
  readingFont: ReadingFont;
}) {
  const dialog = useRef<HTMLDialogElement>(null);
  const pane = useRef<HTMLElement>(null);
  const close = useRef<HTMLButtonElement>(null);
  const [stack, setStack] = useState([message]);
  const [failure, setFailure] = useState<{ page: AttachedMessage; text: string }>();
  const page = stack.at(-1) ?? message;

  useLayoutEffect(() => {
    const el = dialog.current;
    el?.showModal();
    return () => el?.close();
  }, []);
  // biome-ignore lint/correctness/useExhaustiveDependencies: a page change replaces its focused attachment controls.
  useLayoutEffect(() => {
    close.current?.focus();
  }, [page]);

  const open = async (part: Part) => {
    setFailure(undefined);
    try {
      const next = await invoke<AttachedMessage | null>("open_part", {
        path: part.path,
        attachedMail: isAttachedMail(part),
      });
      if (next) setStack((current) => (current.at(-1) === page ? [...current, next] : current));
    } catch (err) {
      setFailure({ page, text: attachmentOpenError(err, isAttachedMail(part)) });
    }
  };
  const save = async (part: Part) => {
    setFailure(undefined);
    try {
      await invoke("save_part", { path: part.path, filename: part.filename });
    } catch {
      setFailure({ page, text: "Could not save this attachment." });
    }
  };

  return (
    <dialog
      ref={dialog}
      aria-label="Attached message"
      aria-modal="true"
      className="m-auto w-[min(760px,92vw)] max-w-none rounded-xl border border-separator bg-window text-primary shadow-popover backdrop:bg-backdrop"
      onKeyDown={(event) => event.stopPropagation()}
      onCancel={(event) => {
        event.preventDefault();
        onClose();
      }}
    >
      <div className="flex items-center gap-2 border-b border-separator px-4 py-2">
        {stack.length > 1 && (
          <IconButton
            label="Back to previous attached message"
            icon={ArrowLeft}
            onClick={() => {
              setFailure(undefined);
              setStack((current) => current.slice(0, -1));
            }}
          />
        )}
        <h2 className="flex-1 text-empty font-semibold">Attached message</h2>
        <button
          ref={close}
          type="button"
          aria-label="Close attached message"
          className="rounded p-1 text-secondary hover:bg-banner"
          onClick={onClose}
        >
          <X size={16} />
        </button>
      </div>
      <section ref={pane} className="max-h-[75vh] overflow-auto" key={stack.length}>
        <MessageHeader message={{ summary: page, to: page.to, cc: page.cc }} />
        <RemoteBanner remote={page.remote} trackers={page.trackers} />
        {page.html ? (
          <MessageFrame
            html={page.html}
            onOpenLink={onOpenLink}
            scale={scale}
            readerPane={pane}
            readingFont={readingFont}
          />
        ) : (
          <div className="text-scale">
            <PlainText text={page.text} onOpenLink={onOpenLink} fixedWidth={fixedWidth} readingFont={readingFont} />
          </div>
        )}
        {failure?.page === page && (
          <p role="alert" className="px-5 py-2 text-reader-meta text-secondary">
            {failure.text}
          </p>
        )}
        <AttachmentStrip
          parts={page.parts}
          sizes={Object.fromEntries(page.parts.map((part) => [part.path, part.size]))}
          onOpen={(part) => void open(part)}
          onSave={(part) => void save(part)}
          thumbnail={thumbnail}
        />
      </section>
    </dialog>
  );
}
