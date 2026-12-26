import { useEffect } from "react";
import { useClient } from "../data/session";
import { Sheet } from "../ui/Sheet";
import { describeMessage, messageCount, undoMailAction, useMailAction } from "./mailActions";
import { useUndo } from "./undo";

export function MailActionFeedback() {
  const client = useClient();
  const { notice, confirm } = useMailAction();
  const newestUndo = useUndo((state) => state.entries.at(-1));
  const dismiss = () => useMailAction.setState({ notice: null });
  useEffect(() => () => useMailAction.getState().confirm?.finish(false), []);
  useEffect(() => {
    if (!notice || notice.problems.length > 0) return;
    const timer = setTimeout(() => {
      if (useMailAction.getState().notice === notice) useMailAction.setState({ notice: null });
    }, 8_000);
    return () => clearTimeout(timer);
  }, [notice]);
  return (
    <>
      {notice && (
        <div className="fixed start-4 bottom-4 z-20 max-w-[min(24rem,90vw)] rounded-lg border border-separator bg-window p-3 text-sm shadow-popover">
          <div role={notice.problems.length ? "alert" : "status"}>
            <p>{notice.text}</p>
            {notice.problems.length > 0 && (
              <ul
                aria-label="Messages not changed or verified"
                className="my-1 max-h-36 list-disc overflow-auto ps-5 text-secondary"
              >
                {notice.problems.map(({ row, reason }) => (
                  <li key={row.id}>
                    {describeMessage(row)}: {reason}
                  </li>
                ))}
              </ul>
            )}
          </div>
          <div className="mt-1 flex gap-3 text-accent">
            {notice.entry && notice.entry === newestUndo && (
              <button type="button" onClick={() => void undoMailAction(client, notice.entry)}>
                Undo
              </button>
            )}
            <button type="button" onClick={dismiss}>
              Dismiss
            </button>
          </div>
        </div>
      )}
      {confirm && (
        <Sheet
          title={`Permanently delete ${messageCount(confirm.count)}?`}
          description="This cannot be undone."
          role="alertdialog"
          initialFocus="first"
          showClose={false}
          onClose={() => confirm.finish(false)}
        >
          <div className="flex justify-end gap-2">
            <button
              type="button"
              className="rounded border border-separator px-4 py-1.5"
              onClick={() => confirm.finish(false)}
            >
              Cancel
            </button>
            <button
              type="button"
              className="rounded border border-separator px-4 py-1.5 text-accent"
              onClick={() => confirm.finish(true)}
            >
              Delete Permanently
            </button>
          </div>
        </Sheet>
      )}
    </>
  );
}
