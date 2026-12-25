// A saved draft belongs to the conversation, but not to its mail timeline.
import { useState } from "react";
import type { MessageSummary } from "../../rpc/gen/api";

export function ConversationDraft({
  summary,
  blockedReason,
  onResume,
}: {
  summary: MessageSummary;
  blockedReason: string;
  onResume: () => Promise<boolean>;
}) {
  const [opening, setOpening] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const subject = summary.subject.trim() || "(No Subject)";

  async function resume() {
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
    <article aria-label={`Draft: ${subject}`} className="bg-banner px-5 py-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="min-w-0">
          <p className="text-reader-meta font-semibold text-secondary">Draft</p>
          <p className="break-words text-list-subject">{subject}</p>
        </div>
        {summary.editableDraft === true && (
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
      {summary.preview && <p className="mt-1 line-clamp-2 text-list-preview text-secondary">{summary.preview}</p>}
      {summary.editableDraft === false && !error && (
        <p className="mt-2 text-reader-meta text-secondary">{blockedReason}</p>
      )}
      {error && (
        <p role="alert" className="mt-2 text-reader-meta text-secondary">
          {error}
        </p>
      )}
    </article>
  );
}
