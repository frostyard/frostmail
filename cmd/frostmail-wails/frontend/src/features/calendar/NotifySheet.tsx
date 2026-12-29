import { useCallback, useRef, useState } from "react";
import { noticeText, noticeTitle } from "../../lib/notify";
import type { InviteNotice } from "../../rpc/gen/api";
import { Sheet } from "../../ui/Sheet";
import { BUTTON, PRIMARY_BUTTON } from "../settings/labels";

/** NotifySheetProps supplies the notice and the user's choice callbacks. */
export interface NotifySheetProps {
  notice: InviteNotice;
  onSend: () => void;
  onCancel: () => void;
}

/** NotifySheet asks before a calendar write tells invitees by email. */
export function NotifySheet({ notice, onSend, onCancel }: NotifySheetProps) {
  const sendButton = useRef<HTMLButtonElement>(null);
  return (
    <Sheet
      title={noticeTitle(notice.kind)}
      width={420}
      className="rounded-[10px]"
      titleClassName="text-[13px] font-semibold"
      showClose={false}
      closeOnOverlay={false}
      initialFocus={sendButton}
      onClose={onCancel}
    >
      {/* biome-ignore lint/a11y/noStaticElementInteractions: the Sheet's frame is the dialog; this wrapper only keeps Tab and the keys inside it */}
      <div
        onKeyDown={(event) => {
          if (event.key !== "Tab") return;
          const controls = Array.from(event.currentTarget.querySelectorAll<HTMLButtonElement>("button"));
          const index = controls.indexOf(document.activeElement as HTMLButtonElement);
          event.preventDefault();
          controls[(index + (event.shiftKey ? controls.length - 1 : 1)) % controls.length]?.focus();
        }}
        onKeyUp={(event) => event.stopPropagation()}
      >
        <p className="mb-4 text-[13px] leading-[18px]">{noticeText(notice.count)}</p>
        <div className="flex justify-end gap-2">
          <button type="button" className={BUTTON} onClick={onCancel}>
            Cancel
          </button>
          <button ref={sendButton} type="button" className={PRIMARY_BUTTON} onClick={onSend}>
            Send
          </button>
        </div>
      </div>
    </Sheet>
  );
}

type Ask = (notice: InviteNotice) => Promise<boolean>;

/** useNotify shows a sheet and resolves its question with the user's choice. */
export function useNotify() {
  const [pending, setPending] = useState<{
    notice: InviteNotice;
    resolve: (send: boolean) => void;
  } | null>(null);
  const asking = useRef(false);
  const checking = useRef(0);
  const ask = useCallback<Ask>((notice) => {
    asking.current = true;
    return new Promise<boolean>((resolve) => setPending({ notice, resolve }));
  }, []);
  // A calendar action can already need the window before the daemon says
  // whether it needs a question. Once it asks, the sheet owns that guard.
  const track = useCallback(
    async <T,>(run: (ask: Ask) => Promise<T>) => {
      checking.current++;
      let checkingThis = true;
      const done = () => {
        if (checkingThis) checking.current--;
        checkingThis = false;
      };
      try {
        return await run((notice) => {
          const answer = ask(notice);
          done();
          return answer;
        });
      } finally {
        done();
      }
    },
    [ask],
  );
  const isBusy = useCallback(() => asking.current || checking.current > 0, []);
  const answer = (send: boolean) => {
    pending?.resolve(send);
    asking.current = false;
    setPending(null);
  };
  const sheet = pending ? (
    <NotifySheet notice={pending.notice} onSend={() => answer(true)} onCancel={() => answer(false)} />
  ) : null;
  return { ask, sheet, track, isBusy };
}
