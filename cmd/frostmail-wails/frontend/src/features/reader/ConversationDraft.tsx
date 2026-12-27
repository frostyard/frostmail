// A status and optional action on the normal message reader, not a preview.
import { useState } from "react";

export function ConversationDraft({
  blockedReason,
  onResume,
  newer,
}: {
  blockedReason: string;
  /** This computer holds a newer version than the copy the reader shows. */
  newer: boolean;
  onResume: (() => Promise<boolean>) | undefined;
}) {
  const [opening, setOpening] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function resume() {
    if (!onResume) return;
    setOpening(true);
    setError(null);
    try {
      if (!(await onResume())) setError(blockedReason);
    } catch {
      setError("Could not open this draft. Try again, or look for it in Drafts.");
    } finally {
      setOpening(false);
    }
  }

  return (
    <div className="bg-banner px-5 py-2">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="text-reader-meta font-semibold text-secondary">Draft</span>
        {onResume && (
          <button
            type="button"
            className="rounded border border-separator bg-window px-3 py-1.5 text-reader-meta text-accent disabled:opacity-50"
            disabled={opening}
            onClick={() => void resume()}
          >
            Continue Writing
          </button>
        )}
      </div>
      {newer && (
        <p role="status" className="mt-1 text-reader-meta text-secondary">
          This is an older copy. A newer version of this draft is on this computer, not yet saved to the server.
        </p>
      )}
      {error && (
        <p role="alert" className="mt-2 text-reader-meta text-secondary">
          {error}
        </p>
      )}
    </div>
  );
}
