// The New Task input shared by the Tasks module and Mail's To-Do bar.
import { Plus } from "lucide-react";
import { type Ref, useId, useRef, useState } from "react";
import { taskCreateError } from "../../lib/taskCreate";

export const NO_TASK_LIST = "No task list can accept a new task.";

interface NewTaskFieldProps {
  inputRef?: Ref<HTMLInputElement>;
  /** Creates one task. Its promise settles when maild has answered. */
  onCreate: (title: string) => Promise<void> | void;
  /** Focus moves here after Escape, when the placement has a list. */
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
 * before adding it again. Nothing retries on its own.
 */
export function NewTaskField({
  inputRef,
  onCreate,
  onEscape,
  disabled = false,
  noList = false,
  compact = false,
}: NewTaskFieldProps) {
  const [title, setTitle] = useState("");
  const [pending, setPending] = useState(false);
  const [error, setError] = useState("");
  const pendingRef = useRef(false);
  const editVersion = useRef(0);
  const errorId = useId();

  const add = (trimmed: string) => {
    if (pendingRef.current) return;
    const version = editVersion.current;
    pendingRef.current = true;
    setPending(true);
    setError("");
    const done = () => {
      pendingRef.current = false;
      setPending(false);
    };
    const succeeded = () => {
      // Compare editions, not strings: even retyping the same title is new text.
      if (editVersion.current === version) setTitle("");
      done();
    };
    const failed = (err: unknown) => {
      setError(taskCreateError(err));
      done();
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
            aria-invalid={error !== ""}
            aria-busy={pending}
            aria-describedby={error === "" ? undefined : errorId}
            placeholder="New Task"
            disabled={disabled}
            value={title}
            className={`min-w-0 flex-1 border-0 bg-transparent outline-none disabled:opacity-50 ${compact ? "h-8 text-[13px] leading-4" : "text-list-subject"}`}
            onChange={(event) => {
              editVersion.current++;
              setTitle(event.currentTarget.value);
              setError("");
            }}
            onKeyDown={(event) => {
              if (event.key === "Enter") {
                event.preventDefault();
                event.stopPropagation();
                const trimmed = title.trim();
                if (trimmed === "") {
                  if (!pendingRef.current) setTitle("");
                } else add(trimmed);
              } else if (event.key === "Escape") {
                event.preventDefault();
                event.stopPropagation();
                editVersion.current++;
                setTitle("");
                setError("");
                onEscape?.();
              }
            }}
          />
        </div>
      )}
      {error !== "" && (
        <p
          id={errorId}
          role="alert"
          className={`text-[12px] leading-4 text-flag-1 ${compact ? "mt-1 pl-[26px]" : "pb-2 pl-7"}`}
        >
          {error}
        </p>
      )}
    </>
  );
}
