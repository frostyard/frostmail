// The contact card mail shows for an address (docs/specs/pim-ui.md).
import { type ReactNode, useId, useLayoutEffect, useRef } from "react";
import { formatListDate } from "../../lib/format";
import type { Address, ContactCard } from "../../rpc/gen/api";
import { Avatar } from "./Avatar";

/** AddState is where Add to Contacts stands. */
export type AddState = "idle" | "adding" | "added" | { error: string };

/** ContactPopoverProps are the contact card's inputs. */
export interface ContactPopoverProps {
  /** The address the card was opened for; shown until card arrives. */
  address: Address;
  /** people.card's answer, or null while it is pending. */
  card: ContactCard | null;
  /** The person's photo as a data: URL, when loaded. */
  photo?: string;
  upcoming?: ReactNode;
  /** The anchor below the name, in window pixels. */
  at: { x: number; y: number };
  /** The focused address button when activated by keyboard. */
  keyboardOpener?: HTMLElement;
  /** The clock for the recent mail's dates. */
  now: Date;
  add: AddState;
  vip?: boolean;
  vipBusy?: boolean;
  onVip?: () => void;
  blocked?: boolean;
  blockBusy?: boolean;
  onBlock?: () => void;
  onCompose: () => void;
  onAdd: () => void;
  onOpenPerson: (id: number) => void;
  onOpenMessage: (id: number) => void;
  /** Stable destination for keyboard focus when Recent Mail replaces the opener. */
  focusRecentMail?: () => void;
  onClose: () => void;
}

/** ContactPopover shows who an address is and what to do with them. */
export function ContactPopover(props: ContactPopoverProps) {
  const { address, card, photo, at, now, add, onCompose, onAdd, onOpenPerson, onOpenMessage, onClose } = props;
  const dialog = useRef<HTMLDivElement>(null);
  const message = useRef<HTMLButtonElement>(null);
  const opener = useRef<HTMLElement | null>(null);
  const keyboardFocus = useRef(false);
  const lastButton = useRef<HTMLButtonElement | null>(null);
  const recentId = useId();
  const name = card?.name.trim() || address.name.trim() || address.address;
  useLayoutEffect(() => {
    opener.current =
      props.keyboardOpener ?? (document.activeElement instanceof HTMLElement ? document.activeElement : null);
    keyboardFocus.current = props.keyboardOpener !== undefined;
    const root = dialog.current;
    if (!root || !keyboardFocus.current) return;
    const position = () => {
      root.style.top = `${Math.max(0, Math.min(at.y, window.innerHeight - root.offsetHeight))}px`;
    };
    position();
    message.current?.focus({ focusVisible: true });
    const resize = new ResizeObserver(position);
    resize.observe(root);
    window.addEventListener("resize", position);
    return () => {
      resize.disconnect();
      window.removeEventListener("resize", position);
    };
  }, [at.y, props.keyboardOpener]);
  useLayoutEffect(() => {
    const button = lastButton.current;
    // Add to Contacts is replaced by its status while it runs.
    if (keyboardFocus.current && document.activeElement === document.body && button && !button.isConnected) {
      message.current?.focus({ focusVisible: true });
    }
  });
  useLayoutEffect(() => {
    const keydown = (event: KeyboardEvent) => {
      const root = dialog.current;
      const target = event.target;
      if (!root || !(target instanceof Node)) return;
      const inside = root.contains(target);
      const atOpener = target === opener.current || target === document.body;
      if (event.key === "Escape") {
        event.preventDefault();
        event.stopPropagation();
        if ((inside || atOpener) && opener.current?.isConnected) {
          opener.current.focus(keyboardFocus.current || inside ? { focusVisible: true } : undefined);
        }
        onClose();
        return;
      }
      if (event.defaultPrevented || event.altKey || event.ctrlKey || event.metaKey) return;
      // WebKitGTK can report Shift+Tab as Unidentified with code Tab.
      const tabKey = event.key === "Tab" || (event.key === "Unidentified" && event.code === "Tab");
      const tab = tabKey && (inside || atOpener) && root.getClientRects().length > 0;
      const arrow =
        inside && !event.shiftKey && ["ArrowLeft", "ArrowRight", "ArrowUp", "ArrowDown"].includes(event.key);
      if (tab || arrow) {
        // Tab belongs to the pane cycle outside the card, never inside it.
        event.preventDefault();
        event.stopPropagation();
        const buttons = [...root.querySelectorAll<HTMLButtonElement>("button:enabled")];
        const back = tab ? event.shiftKey : event.key === "ArrowLeft" || event.key === "ArrowUp";
        const index = target instanceof HTMLButtonElement ? buttons.indexOf(target) : -1;
        const next =
          index < 0
            ? back
              ? buttons.at(-1)
              : buttons[0]
            : buttons[(index + (back ? -1 : 1) + buttons.length) % buttons.length];
        keyboardFocus.current = true;
        next?.focus({ focusVisible: true });
      } else if (inside) {
        // Keep unmodified keys local; native Enter and Space click the button.
        event.stopPropagation();
        if (event.repeat && (event.key === "Enter" || event.key === " ")) event.preventDefault();
      }
    };
    const outside = (event: MouseEvent) => {
      if (event.target instanceof Node && !dialog.current?.contains(event.target)) onClose();
    };
    document.addEventListener("keydown", keydown, true);
    document.addEventListener("mousedown", outside);
    return () => {
      document.removeEventListener("keydown", keydown, true);
      document.removeEventListener("mousedown", outside);
    };
  }, [onClose]);
  const focusOpener = () => {
    if (opener.current?.isConnected) opener.current.focus({ preventScroll: true, focusVisible: true });
  };
  return (
    <div
      ref={dialog}
      role="dialog"
      aria-label={name}
      onFocus={(event) => {
        if (event.target instanceof HTMLButtonElement) lastButton.current = event.target;
      }}
      className={`fixed z-50 w-[320px] rounded-[10px] border border-separator bg-window p-4 shadow-lg${
        props.keyboardOpener ? " max-h-dvh overflow-y-auto" : ""
      }`}
      style={{ left: Math.max(0, Math.min(at.x, window.innerWidth - 320)), top: at.y }}
    >
      <header className="flex items-start gap-3">
        <Avatar name={name} email={address.address} photo={photo} size={48} />
        <div className="min-w-0 select-text">
          <h2 className="text-[15px] font-semibold leading-5">{name}</h2>
          <div className="break-words text-[12px] leading-4 text-secondary">{address.address}</div>
          {card?.person?.organization && (
            <div className="text-[12px] leading-4 text-secondary">{card.person.organization}</div>
          )}
        </div>
      </header>
      <div className="mt-4 flex flex-wrap items-center gap-2 text-[12px]">
        <button
          ref={message}
          type="button"
          className="h-7 rounded-md bg-accent px-2 text-accent-contrast"
          onClick={(event) => {
            if (event.detail === 0) focusOpener();
            onCompose();
          }}
        >
          Message
        </button>
        {card?.canAdd && (add === "idle" || typeof add === "object") && (
          <button type="button" className="h-7 rounded-md border border-separator px-2" onClick={onAdd}>
            Add to Contacts
          </button>
        )}
        {add === "adding" && <span className="text-secondary">Adding…</span>}
        {add === "added" && <span className="text-secondary">Added</span>}
        {card?.person && (
          <button
            type="button"
            className="h-7 rounded-md border border-separator px-2"
            onClick={() => card.person && onOpenPerson(card.person.id)}
          >
            Open in People
          </button>
        )}
        {/* Keep pending toggles focusable; WebKit blurs a natively disabled button. */}
        {props.onVip && (
          <button
            type="button"
            className="h-7 rounded-md border border-separator px-2"
            aria-disabled={props.vipBusy}
            onClick={props.vipBusy ? undefined : props.onVip}
          >
            {props.vip ? "Remove from VIPs" : "Add to VIPs"}
          </button>
        )}
        {props.onBlock && (
          <button
            type="button"
            className="h-7 rounded-md border border-separator px-2"
            aria-disabled={props.blockBusy}
            onClick={props.blockBusy ? undefined : props.onBlock}
          >
            {props.blocked ? "Unblock Contact" : "Block Contact"}
          </button>
        )}
      </div>
      {typeof add === "object" && (
        <p role="alert" className="mt-2 text-[12px]">
          {add.error}
        </p>
      )}
      {card && card.recent.length > 0 && (
        <section aria-labelledby={recentId} className="mt-4">
          <h3 id={recentId} className="mb-2 text-sidebar-section text-secondary uppercase">
            Recent Mail
          </h3>
          {card.recent.map((message) => {
            const subject = message.subject.trim();
            return (
              <button
                key={message.id}
                type="button"
                className="flex h-8 w-full items-center gap-3 text-left hover:bg-selection-inactive"
                onClick={(event) => {
                  if (event.detail === 0) (props.focusRecentMail ?? focusOpener)();
                  onOpenMessage(message.id);
                }}
              >
                <span className={`min-w-0 flex-1 truncate text-list-subject ${subject ? "" : "text-tertiary"}`}>
                  {subject || "(No Subject)"}
                </span>
                <span className="shrink-0 text-list-date text-secondary tabular-nums">
                  {formatListDate(new Date(message.date), now)}
                </span>
              </button>
            );
          })}
        </section>
      )}
      {props.upcoming && <div className="mt-4">{props.upcoming}</div>}
    </div>
  );
}
