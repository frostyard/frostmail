// Editable task details and the flagged message's actions.
import { Lock, X } from "lucide-react";
import { type ReactNode, type Ref, useState } from "react";
import { displayName, formatHeaderDate } from "../../lib/format";
import type { MessageSummary, Task } from "../../rpc/gen/api";

/** TaskEdit is one change the pane commits. */
export interface TaskEdit {
  title?: string;
  notes?: string;
  /** YYYY-MM-DD, or "" to clear. */
  due?: string;
}

/** UnsavedEdit is what was refused of a task's edits: the draft, what the pane showed for it, and why. */
export interface UnsavedEdit {
  edit: TaskEdit;
  shown: TaskEdit;
  error: string;
}

/** TaskPaneProps are the task pane's inputs. */
export interface TaskPaneProps {
  task: Task | null;
  /** The selected flagged message, in Flagged Mail. */
  message: MessageSummary | null;
  /** The task's list and its account's email. */
  list: { name: string; account: string } | null;
  timeZone: string;
  locale: string;
  /** Now, for the message's date. */
  now: Date;
  /** The Title field, which the container focuses for Enter. */
  titleRef?: Ref<HTMLInputElement>;
  /** Commits an edit, with what the pane showed for its fields when the user began it. */
  onChange: (id: number, edit: TaskEdit, shown: TaskEdit) => void;
  /** The task's edits that were refused; their drafts stay in the fields. */
  unsaved?: UnsavedEdit;
  /** Gives up the refused draft of a field. */
  onDiscard?: (id: number, field: keyof TaskEdit) => void;
  /** Adds a subtask of the task; offered for a task that can have one. */
  /** Its promise ends when the subtask is made, and rejects with why it was not. */
  onNewSubtask?: (parentId: number, title: string) => Promise<void> | void;
  onDelete: (id: number) => void;
  onOpenMessage: (messageId: number) => void;
  onClearFlag: (messageId: number) => void;
}

function Field({ label, children }: { label: string; children: ReactNode }) {
  return (
    <>
      <dt className="flex min-h-8 items-center justify-end text-[12px] leading-4 text-secondary">{label}</dt>
      <dd className="flex min-h-8 min-w-0 items-center text-[13px] leading-[18px]">{children}</dd>
    </>
  );
}

/**
 * NewSubtask is the field that adds a subtask of the task shown: Enter adds,
 * Escape clears. The title stays until the subtask is made: a creation that
 * fails keeps it, and says why under the field.
 */
function NewSubtask({ onAdd }: { onAdd: (title: string) => Promise<void> | void }) {
  const [title, setTitle] = useState("");
  const [adding, setAdding] = useState(false);
  const [error, setError] = useState("");
  const add = async (trimmed: string) => {
    setAdding(true);
    setError("");
    try {
      await onAdd(trimmed);
      // The field is ready for the next, unless the user typed on meanwhile.
      setTitle((current) => (current.trim() === trimmed ? "" : current));
    } catch (err) {
      setError(`The subtask was not added: ${err instanceof Error ? err.message : String(err)}`);
    } finally {
      setAdding(false);
    }
  };
  return (
    <div className="mb-4">
      <input
        aria-label="New Subtask"
        aria-invalid={error !== ""}
        placeholder="New Subtask"
        value={title}
        className="h-7 w-full rounded-md border border-separator bg-transparent px-2 text-[13px]"
        onChange={(event) => {
          setTitle(event.currentTarget.value);
          setError("");
        }}
        onKeyDown={(event) => {
          if (event.key === "Enter") {
            const trimmed = title.trim();
            // One creation at a time: a second Enter while one runs adds no second subtask.
            if (trimmed !== "" && !adding) void add(trimmed);
            else if (trimmed === "") setTitle("");
            event.preventDefault();
          } else if (event.key === "Escape" && title !== "") {
            setTitle("");
            setError("");
            event.stopPropagation();
          }
        }}
      />
      {error !== "" && (
        <p role="alert" className="mt-1 text-[12px] leading-4 text-flag-1">
          {error}
        </p>
      )}
    </div>
  );
}

interface Draft {
  draft: string;
  /** What the field showed when the user began the draft. */
  shown: string;
  /** The task's value at the last render. */
  value: string;
  /** The draft last committed. */
  sent?: string;
}

// useDraft is a text field's draft over the task's value. A field the user
// has not changed follows the task. A changed one keeps the draft and what
// it was made over, so a change from elsewhere neither replaces it nor is
// written over unseen (ADR-0081).
function useDraft(value: string, refused: string | undefined, refusedOver: string | undefined) {
  const [state, setState] = useState<Draft>({ draft: refused ?? value, shown: refusedOver ?? value, value });
  let now = state;
  if (value !== state.value) {
    if (state.draft === state.shown || state.draft === value) now = { draft: value, shown: value, value };
    else if (state.sent === value) now = { draft: state.draft, shown: value, value };
    else now = { ...state, value };
    setState(now);
  }
  return {
    draft: now.draft,
    shown: now.shown,
    type: (draft: string) => setState((current) => ({ ...current, draft })),
    commit: (draft: string) => setState((current) => ({ ...current, draft, sent: draft })),
    reset: () => setState({ draft: value, shown: value, value }),
  };
}

function Refused({ error, onDiscard }: { error: string; onDiscard: () => void }) {
  return (
    <p role="alert" className="mt-1 text-[12px] leading-4 text-flag-1">
      Not saved: {error}.{" "}
      <button type="button" className="underline" onClick={onDiscard}>
        Discard My Change
      </button>
    </p>
  );
}

interface DraftProps extends Pick<TaskPaneProps, "onChange" | "unsaved" | "onDiscard"> {
  task: Task;
}

function DraftTitle({ task, titleRef, onChange, unsaved, onDiscard }: DraftProps & Pick<TaskPaneProps, "titleRef">) {
  const refused = unsaved?.edit.title;
  const field = useDraft(task.title, refused, unsaved?.shown.title);
  const reset = () => {
    field.reset();
    if (refused !== undefined) onDiscard?.(task.id, "title");
  };
  const commit = (input: HTMLInputElement) => {
    if (task.readOnly) return;
    const title = input.value.trim();
    if (title === "" || title === task.title || title === field.shown) {
      input.value = task.title;
      reset();
      return;
    }
    input.value = title;
    field.commit(title);
    onChange(task.id, { title }, { title: field.shown });
  };
  return (
    <>
      <input
        ref={titleRef}
        aria-label="Title"
        readOnly={task.readOnly}
        value={field.draft}
        className="w-full rounded-md border border-transparent bg-transparent text-[17px] font-semibold leading-[22px] hover:border-separator focus:border-separator"
        onChange={(event) => field.type(event.currentTarget.value)}
        onBlur={(event) => commit(event.currentTarget)}
        onKeyDown={(event) => {
          if (event.key === "Enter") {
            event.preventDefault();
            commit(event.currentTarget);
          } else if (event.key === "Escape") {
            event.preventDefault();
            event.stopPropagation();
            event.currentTarget.value = task.title;
            reset();
            event.currentTarget.blur();
          }
        }}
      />
      {refused !== undefined && <Refused error={unsaved?.error ?? ""} onDiscard={reset} />}
    </>
  );
}

function DraftNotes({ task, onChange, unsaved, onDiscard }: DraftProps) {
  const refused = unsaved?.edit.notes;
  const field = useDraft(task.notes, refused, unsaved?.shown.notes);
  const reset = () => {
    field.reset();
    if (refused !== undefined) onDiscard?.(task.id, "notes");
  };
  return (
    <>
      <textarea
        aria-label="Notes"
        readOnly={task.readOnly}
        value={field.draft}
        className="min-h-[120px] w-full rounded-md border border-separator bg-transparent p-2 text-[13px] leading-[18px]"
        onChange={(event) => field.type(event.currentTarget.value)}
        onBlur={(event) => {
          if (task.readOnly) return;
          const notes = event.currentTarget.value;
          if (notes === task.notes || notes === field.shown) reset();
          else {
            field.commit(notes);
            onChange(task.id, { notes }, { notes: field.shown });
          }
        }}
      />
      {refused !== undefined && <Refused error={unsaved?.error ?? ""} onDiscard={reset} />}
    </>
  );
}

/** TaskPane shows and edits the selected task, or the flagged message. */
export function TaskPane(props: TaskPaneProps) {
  const { task, message, list, timeZone, locale, titleRef, onChange, onDelete, onOpenMessage, onClearFlag } = props;
  const { onNewSubtask, unsaved, onDiscard } = props;
  if (!task && !message)
    return (
      <div className="flex h-full items-center justify-center bg-window p-5 text-[13px] leading-4 text-tertiary">
        No Task Selected
      </div>
    );
  if (!task && message)
    return (
      <div className="h-full overflow-y-auto bg-window p-5">
        <h2 className="text-[17px] font-semibold leading-[22px]">{message.subject || "No Subject"}</h2>
        <div className="text-[13px] leading-[18px] text-secondary">
          {displayName(message.from)} · {formatHeaderDate(new Date(message.date), locale)}
        </div>
        <div className="mt-5 flex gap-3 text-accent">
          <button type="button" onClick={() => onOpenMessage(message.id)}>
            Open in Mail
          </button>
          <button type="button" onClick={() => onClearFlag(message.id)}>
            Clear Flag
          </button>
        </div>
      </div>
    );
  if (!task) return null;
  const drafts = { task, onChange, unsaved, onDiscard };
  // A refused date stays in the field, as a refused text does.
  const due = unsaved?.edit.due ?? task.due;
  const setDue = (value: string) => {
    if (!task.readOnly) onChange(task.id, { due: value }, { due: unsaved?.shown.due ?? task.due });
  };
  return (
    <div className="h-full overflow-y-auto bg-window p-5">
      <DraftTitle key={`title ${task.id}`} {...drafts} titleRef={titleRef} />
      {task.readOnly && (
        <div className="mt-1 flex items-center gap-1 text-[12px] leading-4 text-tertiary">
          <Lock size={12} aria-hidden="true" />
          <span>Read-only</span>
        </div>
      )}
      <dl className="my-5 grid grid-cols-[80px_minmax(0,1fr)] gap-x-3">
        <Field label="Due">
          <input
            type="date"
            aria-label="Due"
            disabled={task.readOnly}
            value={due}
            className="min-w-0 bg-transparent"
            onChange={(event) => setDue(event.currentTarget.value)}
          />
          {due && !task.readOnly && (
            <button
              type="button"
              aria-label="Clear Due Date"
              className="ml-1 text-secondary"
              onClick={() => setDue("")}
            >
              <X size={14} aria-hidden="true" />
            </button>
          )}
        </Field>
        {list && (
          <Field label="List">
            <span className="truncate" title={`${list.name} · ${list.account}`}>
              {list.name}
              <span className="text-tertiary"> · {list.account}</span>
            </span>
          </Field>
        )}
        {task.completed && (
          <Field label="Completed">
            {task.completedAt
              ? new Intl.DateTimeFormat(locale, { dateStyle: "medium", timeStyle: "short", timeZone }).format(
                  new Date(task.completedAt),
                )
              : ""}
          </Field>
        )}
        {task.messageId !== undefined && (
          <Field label="From mail">
            <button
              type="button"
              className="text-accent"
              onClick={() => {
                if (task.messageId !== undefined) onOpenMessage(task.messageId);
              }}
            >
              Open Message
            </button>
          </Field>
        )}
      </dl>
      {unsaved?.edit.due !== undefined && (
        <div className="mb-4">
          <Refused error={unsaved.error} onDiscard={() => onDiscard?.(task.id, "due")} />
        </div>
      )}
      {onNewSubtask && !task.readOnly && task.parentId === undefined && (
        <NewSubtask key={task.id} onAdd={(title) => onNewSubtask(task.id, title)} />
      )}
      <h3 className="mb-2 text-[12px] leading-4 text-secondary">Notes</h3>
      <DraftNotes key={`notes ${task.id}`} {...drafts} />
      {!task.readOnly && (
        <button type="button" className="mt-5 text-[13px] leading-4 text-flag-1" onClick={() => onDelete(task.id)}>
          Delete Task
        </button>
      )}
    </div>
  );
}
