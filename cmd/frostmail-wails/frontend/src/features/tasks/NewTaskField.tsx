// The New Task input shared by the Tasks module and Mail's To-Do bar.
import { Plus } from "lucide-react";
import { type Ref, useId } from "react";
import { type NewTaskPlacement, updateNewTaskDraft, useNewTaskDrafts } from "../../data/newTaskDrafts";
import { taskCreateError } from "../../lib/taskCreate";

export const NO_TASK_LIST = "No task list can accept a new task.";

interface NewTaskFieldProps {
  /** The placement's own draft, which survives Session's reconnect remount. */
  placement: NewTaskPlacement;
  inputRef?: Ref<HTMLInputElement>;
  /** Creates one task. Its promise settles when maild has answered. */
  onCreate: (title: string) => Promise<void> | void;
  /** Tasks clears on Escape and moves focus here; the To-Do bar leaves Escape to Mail. */
  onEscape?: () => void;
  /** Lists are still loading, so typing cannot start yet. */
  disabled?: boolean;
  /** The loaded lists include none that can take a task. */
  noList?: boolean;
  /** The To-Do bar's smaller row, rather than the task list's 40px row. */
  compact?: boolean;
}

/**
 * NewTaskField keeps the title until the create succeeds. One request flies at
 * a time, and an edit made while it waits is a new draft the answer cannot
 * clear. A refusal stays beside the title; an unknown outcome says to check
 * before adding it again. The draft and its warning live outside Session's
 * removable window. Nothing retries on its own.
 */
export function NewTaskField({
  placement,
  inputRef,
  onCreate,
  onEscape,
  disabled = false,
  noList = false,
  compact = false,
}: NewTaskFieldProps) {
  const draft = useNewTaskDrafts((state) => state[placement]);
  const errorId = useId();

  const add = (trimmed: string) => {
    const current = useNewTaskDrafts.getState()[placement];
    if (current.sentRevision !== undefined) return;
    const revision = current.revision;
    const request = current.request + 1;
    updateNewTaskDraft(placement, (state) => ({ ...state, sentRevision: revision, request, error: "" }));
    const succeeded = () => {
      updateNewTaskDraft(placement, (state) => {
        if (state.request !== request) return state;
        return {
          ...state,
          // Compare editions, not strings: even retyping the same title is new text.
          title: state.revision === revision ? "" : state.title,
          sentRevision: undefined,
          error: "",
        };
      });
    };
    const failed = (err: unknown) => {
      const error = taskCreateError(err);
      updateNewTaskDraft(placement, (state) =>
        state.request === request ? { ...state, sentRevision: undefined, error } : state,
      );
    };
    try {
      const result = onCreate(trimmed);
      // Presentational callers without a promise retain their synchronous
      // success behavior; maild's callback always returns its promise.
      if (result && typeof result.then === "function") void Promise.resolve(result).then(succeeded, failed);
      else succeeded();
    } catch (err) {
      failed(err);
    }
  };

  return (
    <>
      {noList ? (
        <p
          role="status"
          className={`flex items-center text-[12px] leading-4 text-secondary ${compact ? "min-h-8" : "min-h-10"}`}
        >
          {NO_TASK_LIST}
        </p>
      ) : (
        <div className={`flex items-center gap-[10px] ${compact ? "h-8" : "h-10 gap-3"}`}>
          <Plus size={16} aria-hidden="true" className="shrink-0 text-tertiary" />
          <input
            ref={inputRef}
            aria-label="New Task"
            aria-invalid={draft.error !== ""}
            aria-busy={draft.sentRevision !== undefined}
            aria-describedby={draft.error === "" ? undefined : errorId}
            placeholder="New Task"
            disabled={disabled}
            value={draft.title}
            className={`min-w-0 flex-1 border-0 bg-transparent outline-none disabled:opacity-50 ${compact ? "h-8 text-[13px] leading-4" : "text-list-subject"}`}
            onChange={(event) => {
              const title = event.currentTarget.value;
              updateNewTaskDraft(placement, (state) => ({
                ...state,
                title,
                error: "",
                revision: state.revision + 1,
              }));
            }}
            onKeyDown={(event) => {
              if (event.key === "Enter") {
                event.preventDefault();
                event.stopPropagation();
                // A held key and an input method's confirming Enter are not new creates.
                if (event.repeat || event.nativeEvent.isComposing || event.keyCode === 229) return;
                const trimmed = draft.title.trim();
                if (trimmed === "") {
                  if (draft.sentRevision === undefined) {
                    updateNewTaskDraft(placement, (state) => ({ ...state, title: "" }));
                  }
                } else add(trimmed);
              } else if (event.key === "Escape" && onEscape) {
                event.preventDefault();
                event.stopPropagation();
                updateNewTaskDraft(placement, (state) => ({
                  ...state,
                  title: "",
                  error: "",
                  revision: state.revision + 1,
                }));
                onEscape();
              }
            }}
          />
        </div>
      )}
      {draft.error !== "" && (
        <p
          id={errorId}
          role="alert"
          className={`text-[12px] leading-4 text-flag-1 ${compact ? "mt-1 pl-[26px]" : "pb-2 pl-7"}`}
        >
          {draft.error}
        </p>
      )}
    </>
  );
}
