// The reader's per-message header, attachment strip and remote-content
// banner (docs/specs/ui.md, Reader). The header shows the sender's avatar,
// name, date, subject and recipients; the strip lists a message's
// attachments as chips; the banner reports remote content and trackers that
// were held back and offers to load them.
import { Download, Ellipsis, File, Star } from "lucide-react";
import { Fragment, type KeyboardEvent, useEffect, useState } from "react";

import { avatarTone, displayName, formatAddressList, formatHeaderDate, formatSize, initials } from "../../lib/format";
import type { Address, Message, Part, RemoteImagePolicy } from "../../rpc/gen/api";

// Tailwind only generates a class it finds whole in the source, so the
// eight avatar tones are listed rather than built from the tone number.
export const AVATAR_CLASSES: Record<number, string> = {
  0: "bg-avatar-0",
  1: "bg-avatar-1",
  2: "bg-avatar-2",
  3: "bg-avatar-3",
  4: "bg-avatar-4",
  5: "bg-avatar-5",
  6: "bg-avatar-6",
  7: "bg-avatar-7",
};

/** MessageHeaderProps are a header's inputs. */
export interface MessageHeaderProps {
  message: {
    summary: Pick<Message["summary"], "from" | "subject"> & { date: string | null; id?: number };
    to: Address[];
    cc: Address[];
  };
  vip?: boolean;
  onAddress?: (address: Address, at: { x: number; y: number }, keyboardOpener?: HTMLButtonElement) => void;
  onMore?: (at: { x: number; y: number }) => void;
}

function addressActivation(event: KeyboardEvent<HTMLButtonElement>) {
  if (event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return;
  if (event.key !== " " && event.key !== "Enter") return;
  // Let the button activate instead of running the reader's Space shortcut.
  event.stopPropagation();
  if (event.repeat) event.preventDefault();
}

function AddressButton({
  address,
  onAddress,
  className,
  comma,
}: {
  address: Address;
  onAddress: NonNullable<MessageHeaderProps["onAddress"]>;
  className?: string;
  comma?: boolean;
}) {
  const name = displayName(address);
  return (
    <button
      type="button"
      aria-label={name === address.address ? address.address : `${name}, ${address.address}`}
      title={address.address}
      data-address-stop
      className={className ? `text-left ${className}` : "max-w-full wrap-anywhere text-left"}
      onKeyDown={addressActivation}
      onClick={(event) => {
        const opener = event.currentTarget;
        const rect = opener.getBoundingClientRect();
        const at = { x: rect.left, y: rect.bottom };
        if (event.detail === 0 && document.activeElement === opener) onAddress(address, at, opener);
        else onAddress(address, at);
      }}
    >
      {name}
      {comma && <span aria-hidden="true">,</span>}
    </button>
  );
}

function AddressLine({
  label,
  addresses,
  onAddress,
}: {
  label: string;
  addresses: Address[];
  onAddress: MessageHeaderProps["onAddress"];
}) {
  const [open, setOpen] = useState(false);
  if (addresses.length === 0) return null;
  const hasMore = addresses.length > 3;
  const shown = open ? addresses : addresses.slice(0, 3);
  const seen = new Map<string, number>();
  const keyed = shown.map((address) => {
    const base = `${address.address}:${address.name}`;
    const count = seen.get(base) ?? 0;
    seen.set(base, count + 1);
    return { address, key: count === 0 ? base : `${base}#${count}` };
  });
  const hidden = addresses.length - 3;
  if (!onAddress) {
    return (
      <div className="text-reader-meta text-secondary truncate">
        {`${label}: `}
        {formatAddressList(addresses)}
      </div>
    );
  }
  const preview = !open && hasMore;
  const buttons = keyed.map(({ address, key }, index) => (
    <Fragment key={key}>
      {index > 0 && (open ? " " : ", ")}
      <AddressButton address={address} onAddress={onAddress} comma={open && index < keyed.length - 1} />
    </Fragment>
  ));
  return (
    // biome-ignore lint/a11y/noStaticElementInteractions: delegate Escape from the buttons in this line.
    <div
      className={`text-reader-meta text-secondary ${open ? "break-words wrap-anywhere" : "flex min-w-0"}`}
      data-expanded-recipients={open || undefined}
      onKeyDown={(event) => {
        if (
          !open ||
          !hasMore ||
          event.key !== "Escape" ||
          event.altKey ||
          event.ctrlKey ||
          event.metaKey ||
          event.shiftKey
        )
          return;
        event.preventDefault();
        event.stopPropagation();
        event.currentTarget.querySelector<HTMLButtonElement>("button[aria-expanded]")?.focus({ focusVisible: true });
        setOpen(false);
      }}
    >
      <span
        className={
          open
            ? "contents"
            : `min-w-0 truncate has-[:focus-visible]:whitespace-normal${preview ? " recipient-preview" : ""}`
        }
      >
        {preview ? (
          <>
            <span className="recipient-preview-label">{`${label}: `}</span>
            <span className="recipient-preview-names">
              {buttons[0]}
              <span className="recipient-preview-rest">{buttons.slice(1)}</span>
            </span>
          </>
        ) : (
          <>
            {`${label}: `}
            {buttons}
          </>
        )}
      </span>
      {hasMore && (
        <>
          {" "}
          <button
            type="button"
            data-address-stop
            aria-expanded={open}
            aria-label={open ? `Show less in ${label}` : `Show ${hidden} more in ${label}`}
            className={open ? "print:hidden" : "ml-1 shrink-0"}
            onClick={() => setOpen((value) => !value)}
            onKeyDown={addressActivation}
          >
            {open ? "Show less" : `& ${hidden} more`}
          </button>
        </>
      )}
    </div>
  );
}

/** MessageHeader shows the sender, subject, recipients and date. */
export function MessageHeader(props: MessageHeaderProps) {
  const { summary, to, cc } = props.message;
  const subject = summary.subject.trim();

  return (
    <header className="flex gap-3 px-5 py-4">
      <div
        aria-hidden="true"
        className={`size-10 shrink-0 rounded-full flex items-center justify-center text-[13px] font-semibold text-white ${
          AVATAR_CLASSES[avatarTone(summary.from.address)] ?? ""
        }`}
      >
        {initials(summary.from)}
      </div>
      <div className="min-w-0 flex-1 select-text">
        <div className="flex items-baseline gap-2">
          <span className="flex min-w-0 flex-1 items-center gap-1">
            {props.onAddress ? (
              <AddressButton
                address={summary.from}
                onAddress={props.onAddress}
                className="text-reader-sender truncate text-left"
              />
            ) : (
              <span className="text-reader-sender truncate" title={summary.from.address}>
                {displayName(summary.from)}
              </span>
            )}
            {props.vip && (
              <Star size={12} role="img" aria-label="VIP" className="shrink-0 fill-current text-secondary" />
            )}
          </span>
          <span className="text-reader-meta text-secondary shrink-0">
            {summary.date && formatHeaderDate(new Date(summary.date))}
          </span>
          {props.onMore && (
            <button
              type="button"
              aria-label="More Actions"
              title="More Actions"
              aria-haspopup="menu"
              className="flex size-7 shrink-0 items-center justify-center text-secondary print:hidden"
              onClick={(event) => {
                const rect = event.currentTarget.getBoundingClientRect();
                props.onMore?.({ x: rect.left, y: rect.bottom });
              }}
            >
              <Ellipsis size={16} />
            </button>
          )}
        </div>
        <div className="text-reader-subject">{subject === "" ? "(No Subject)" : subject}</div>
        <AddressLine key={`${summary.id ?? ""}:to`} label="To" addresses={to} onAddress={props.onAddress} />
        <AddressLine key={`${summary.id ?? ""}:cc`} label="Cc" addresses={cc} onAddress={props.onAddress} />
      </div>
    </header>
  );
}

/** AttachmentStripProps are the attachment strip's inputs. */
export interface AttachmentStripProps {
  parts: Part[];
  /** Decoded byte counts by part path; missing entries have no size label. */
  sizes?: Readonly<Record<string, number>>;
  onOpen: (part: Part) => void;
  /** Saves a part to a file, where the reader offers it: to a destination the user chooses. */
  onSave?: (part: Part) => void;
  /** In the desktop app: a small picture of an image part, as a data: URL. */
  thumbnail?: (part: Part) => Promise<string>;
}

/** THUMBNAILED are the image types the reader asks a thumbnail of. */
const THUMBNAILED = new Set(["image/png", "image/jpeg", "image/gif", "image/webp", "image/bmp"]);

/** Thumbnail shows an image part's small picture once the shell has drawn it, and nothing until then or without one. */
function Thumbnail({ part, load }: { part: Part; load: (part: Part) => Promise<string> }) {
  const [src, setSrc] = useState<string | null>(null);
  useEffect(() => {
    let live = true;
    setSrc(null);
    load(part)
      .then((url) => {
        // Only a picture the shell made is shown: a PNG as a data: URL.
        if (live && url.startsWith("data:image/png;base64,")) setSrc(url);
      })
      .catch(() => {});
    return () => {
      live = false;
    };
  }, [part, load]);
  if (src === null) return null;
  return <img src={src} alt="" className="max-h-[92px] max-w-[160px] rounded-md border border-separator" />;
}

/**
 * isAttachment is whether a part is listed as a file: marked attachment, attached mail, or
 * named and not an image marked inline. maild has the same rule
 * (mimex.IsReaderAttachment).
 */
function isAttachment(part: Part): boolean {
  if (part.disposition === "attachment" || part.contentType === "message/rfc822") return true;
  return part.filename !== "" && (part.disposition !== "inline" || !part.contentType.startsWith("image/"));
}

/** AttachmentStrip shows a message's attachments as chips. */
export function AttachmentStrip(props: AttachmentStripProps) {
  const attachments = props.parts.filter(isAttachment);
  if (attachments.length === 0) {
    return null;
  }

  return (
    <ul aria-label="Attachments" className="flex flex-wrap gap-2 px-5 pb-4">
      {attachments.map((part) => {
        const size = props.sizes?.[part.path];
        return (
          <li key={part.path} className="flex items-end gap-0.5">
            {props.thumbnail && THUMBNAILED.has(part.contentType.toLowerCase()) && (
              <Thumbnail part={part} load={props.thumbnail} />
            )}
            <button
              type="button"
              title={part.filename}
              className="flex h-8 items-center gap-2 rounded-md bg-banner px-2"
              onClick={() => props.onOpen(part)}
            >
              <File size={16} className="text-secondary" />
              <span className="max-w-[200px] truncate text-[12px]">
                {part.filename === "" ? "Untitled" : part.filename}
              </span>
              {size !== undefined && (
                <span className="text-[12px] text-secondary tabular-nums">{formatSize(size)}</span>
              )}
            </button>
            {props.onSave && (
              <button
                type="button"
                aria-label={`Save ${part.filename === "" ? "Untitled" : part.filename}`}
                title="Save"
                className="flex h-8 w-7 items-center justify-center rounded-md bg-banner text-secondary"
                onClick={() => props.onSave?.(part)}
              >
                <Download size={14} />
              </button>
            )}
          </li>
        );
      })}
    </ul>
  );
}

/** RemoteBannerProps are the remote-content banner's inputs. */
export interface RemoteBannerProps {
  /** Remote resources not loaded. */
  remote: number;
  /** Tracking images removed. */
  trackers: number;
  /** A load or preference change is in progress. */
  loading?: boolean;
  /** Omit for read-only attached mail, which never loads remote content. */
  onLoad?: () => void;
  policy?: RemoteImagePolicy | undefined;
  onPolicyChange?: (policy: RemoteImagePolicy) => void;
}

/** RemoteBanner offers to load remote content. */
export function RemoteBanner(props: RemoteBannerProps) {
  const { remote, trackers, loading, onLoad, policy, onPolicyChange } = props;
  if (remote === 0 && trackers === 0 && policy === undefined) {
    return null;
  }

  const sentences: string[] = [];
  if (remote > 0 || policy !== undefined) {
    sentences.push("This message contains remote content.");
  }
  if (trackers > 0) {
    sentences.push(`${trackers} tracker${trackers === 1 ? "" : "s"} blocked.`);
  }

  return (
    <div className="flex flex-wrap items-center gap-2 bg-banner px-5 py-2 text-[12px]">
      <span role="status">{sentences.join(" ")}</span>
      <div className="ml-auto flex flex-wrap items-center gap-2">
        {onLoad && remote > 0 && policy !== "never" && (
          <button
            type="button"
            className="h-6 shrink-0 whitespace-nowrap rounded border border-separator bg-window px-2"
            disabled={loading}
            onClick={onLoad}
          >
            {loading ? "Loading…" : "Load Remote Content"}
          </button>
        )}
        {policy !== undefined && onPolicyChange && (
          <label className="flex items-center gap-1">
            Images from this sender
            <select
              className="h-6 rounded border border-separator bg-window px-1"
              value={policy}
              disabled={loading}
              onChange={(event) => {
                const value = event.currentTarget.value;
                if (value === "always" || value === "never" || value === "default") onPolicyChange(value);
              }}
            >
              <option value="default">Use default</option>
              <option value="always">Always load</option>
              <option value="never">Never load</option>
            </select>
          </label>
        )}
      </div>
    </div>
  );
}

/** BlockedBanner identifies a blocked sender and offers to unblock them. */
export function BlockedBanner(props: { onUnblock: () => void }) {
  return (
    <div role="status" className="flex items-center gap-2 bg-banner px-5 py-2 text-[12px]">
      <span>This message is from a blocked sender.</span>
      <button
        type="button"
        className="ml-auto h-6 shrink-0 whitespace-nowrap rounded border border-separator bg-window px-2"
        onClick={props.onUnblock}
      >
        Unblock
      </button>
    </div>
  );
}

/** ReminderBanner offers to change or clear a pending reminder. */
export function ReminderBanner(props: { when: string; disabled?: boolean; onChange: () => void; onClear: () => void }) {
  return (
    <div role="status" className="flex items-center gap-2 bg-banner px-5 py-2 text-[12px]">
      <span>{`Remind Me: ${props.when}`}</span>
      <button
        type="button"
        className="ml-auto h-6 shrink-0 whitespace-nowrap rounded border border-separator bg-window px-2 disabled:opacity-40"
        disabled={props.disabled}
        onClick={props.onChange}
      >
        Change…
      </button>
      <button
        type="button"
        className="h-6 shrink-0 whitespace-nowrap rounded border border-separator bg-window px-2 disabled:opacity-40"
        disabled={props.disabled}
        onClick={props.onClear}
      >
        Clear
      </button>
    </div>
  );
}
