// Editable task details and the flagged message's actions.
import { Lock, X } from "lucide-react";
import { type FocusEvent, type ReactNode, type Ref, useEffectEvent, useLayoutEffect, useRef } from "react";
import { displayName, formatHeaderDate } from "../../lib/format";
import { type TaskDrafts, type TaskField, useTaskDrafts } from "../../lib/taskDrafts";
import type { MessageSummary, Task } from "../../rpc/gen/api";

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
  /** The container checks the existing field before a notification switches modules. */
  newSubtaskRef?: Ref<HTMLInputElement>;
  /** What the user typed over the tasks' fields; it saves them. */
  drafts: TaskDrafts;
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
function NewSubtask({
  inputRef,
  onAdd,
  id,
  drafts,
}: {
  inputRef?: Ref<HTMLInputElement>;
  id: number;
  drafts: TaskDrafts;
  onAdd: (title: string) => Promise<void> | void;
}) {
  const { title, error } = drafts.subtask(id);
  const edit = (title: string) =>
    drafts.updateSubtask(id, (draft) => ({ ...draft, title, revision: draft.revision + 1, error: "" }));
  const add = async (trimmed: string) => {
    const { revision, sentRevision } = drafts.subtask(id);
    if (sentRevision !== undefined) return;
    drafts.updateSubtask(id, (draft) => ({ ...draft, sentRevision: revision, error: "" }));
    try {
      await onAdd(trimmed);
      drafts.updateSubtask(id, (draft) => ({
        ...draft,
        title: draft.revision === revision ? "" : draft.title,
        sentRevision: undefined,
      }));
    } catch (err) {
      drafts.updateSubtask(id, (draft) => ({
        ...draft,
        sentRevision: undefined,
        error: `The subtask was not added: ${err instanceof Error ? err.message : String(err)}`,
      }));
    }
  };
  return (
    <div className="mb-4">
      <input
        ref={inputRef}
        aria-label="New Subtask"
        aria-invalid={error !== ""}
        placeholder="New Subtask"
        value={title}
        className="h-7 w-full rounded-md border border-separator bg-transparent px-2 text-[13px]"
        onChange={(event) => {
          edit(event.currentTarget.value);
        }}
        onKeyDown={(event) => {
          if (event.key === "Enter") {
            const trimmed = title.trim();
            // One creation at a time: a second Enter while one runs adds no second subtask.
            if (trimmed !== "") void add(trimmed);
            else edit("");
            event.preventDefault();
          } else if (event.key === "Escape" && title !== "") {
            edit("");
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

interface DraftProps {
  task: Task;
  drafts: TaskDrafts;
}

// Refused says why a field's draft was not saved. The field keeps the draft,
// to read and to copy, until the user discards it.
function Refused({ task, field, drafts }: DraftProps & { field: TaskField }) {
  const error = drafts.get(task.id, field)?.error;
  if (error === undefined) return null;
  return (
    <p role="alert" className="mt-1 text-[12px] leading-4 text-flag-1">
      Not saved: {error}.{" "}
      <button type="button" className="underline" onClick={() => drafts.reset(task, field)}>
        Discard My Change
      </button>
    </p>
  );
}

// A field can be removed while focused (for example, Notes on Escape or
// either field on a layout change). Save as on blur, before removal, without
// depending on the browser to dispatch a blur event for the old element.
function useCommitOnLeave<T extends HTMLInputElement | HTMLTextAreaElement>(
  id: number,
  field: TaskField,
  drafts: TaskDrafts,
  commit: (input: T) => void,
  capture: (input: T) => void,
) {
  const focused = useRef<T | null>(null);
  const commitFocused = useEffectEvent(() => {
    const input = focused.current;
    if (input && input.ownerDocument.activeElement === input) commit(input);
  });
  const captureFocused = useEffectEvent(() => {
    const input = focused.current;
    if (input && input.ownerDocument.activeElement === input && !input.readOnly) capture(input);
  });
  useLayoutEffect(() => drafts.watchInput(() => captureFocused()), [drafts]);
  useLayoutEffect(
    () => () => {
      commitFocused();
      drafts.leave(id, field);
    },
    [id, field, drafts],
  );
  return {
    onFocus: (event: FocusEvent<T>) => {
      focused.current = event.currentTarget;
    },
    onBlur: (event: FocusEvent<T>) => {
      focused.current = null;
      if (!drafts.checkingClose) commit(event.currentTarget);
    },
  };
}

function DraftTitle({ task, drafts, titleRef }: DraftProps & Pick<TaskPaneProps, "titleRef">) {
  const draft = drafts.get(task.id, "title");
  const commit = (input: HTMLInputElement) => {
    if (input.readOnly) return;
    const title = input.value.trim();
    if (title === "") input.value = drafts.reset(task, "title");
    else drafts.commit(task, "title", title);
  };
  const focus = useCommitOnLeave(task.id, "title", drafts, commit, (input) => drafts.type(task, "title", input.value));
  return (
    <>
      <input
        ref={titleRef}
        aria-label="Title"
        readOnly={task.readOnly || draft?.error !== undefined}
        value={draft?.text ?? task.title}
        className="w-full rounded-md border border-transparent bg-transparent text-[17px] font-semibold leading-[22px] hover:border-separator focus:border-separator"
        onChange={(event) => drafts.type(task, "title", event.currentTarget.value)}
        {...focus}
        onKeyDown={(event) => {
          if (event.key === "Enter") {
            event.preventDefault();
            commit(event.currentTarget);
          } else if (event.key === "Escape") {
            event.preventDefault();
            event.stopPropagation();
            event.currentTarget.value = drafts.reset(task, "title");
            event.currentTarget.blur();
          }
        }}
      />
      <Refused task={task} field="title" drafts={drafts} />
    </>
  );
}

function DraftNotes({ task, drafts }: DraftProps) {
  const draft = drafts.get(task.id, "notes");
  const focus = useCommitOnLeave(
    task.id,
    "notes",
    drafts,
    (input: HTMLTextAreaElement) => {
      if (!input.readOnly) drafts.commit(task, "notes", input.value);
    },
    (input) => drafts.type(task, "notes", input.value),
  );
  return (
    <>
      <textarea
        aria-label="Notes"
        readOnly={task.readOnly || draft?.error !== undefined}
        value={draft?.text ?? task.notes}
        className="min-h-[120px] w-full rounded-md border border-separator bg-transparent p-2 text-[13px] leading-[18px]"
        onChange={(event) => drafts.type(task, "notes", event.currentTarget.value)}
        {...focus}
      />
      <Refused task={task} field="notes" drafts={drafts} />
    </>
  );
}

function DraftDue({ task, drafts }: DraftProps) {
  const draft = drafts.get(task.id, "due");
  const due = draft?.text ?? task.due;
  const fixed = task.readOnly || draft?.error !== undefined;
  return (
    <>
      <input
        type="date"
        aria-label="Due"
        disabled={fixed}
        value={due}
        className="min-w-0 bg-transparent"
        onChange={(event) => drafts.commit(task, "due", event.currentTarget.value)}
      />
      {due && !fixed && (
        <button
          type="button"
          aria-label="Clear Due Date"
          className="ml-1 text-secondary"
          onClick={() => drafts.commit(task, "due", "")}
        >
          <X size={14} aria-hidden="true" />
        </button>
      )}
    </>
  );
}

/** TaskPane shows and edits the selected task, or the flagged message. */
export function TaskPane(props: TaskPaneProps) {
  const { task, message, list, timeZone, locale, titleRef, onNewSubtask, onDelete, onOpenMessage, onClearFlag } = props;
  const drafts = useTaskDrafts(props.drafts);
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
  return (
    <div className="h-full overflow-y-auto bg-window p-5">
      <DraftTitle key={`title ${task.id}`} task={task} drafts={drafts} titleRef={titleRef} />
      {task.readOnly && (
        <div className="mt-1 flex items-center gap-1 text-[12px] leading-4 text-tertiary">
          <Lock size={12} aria-hidden="true" />
          <span>Read-only</span>
        </div>
      )}
      <dl className="my-5 grid grid-cols-[80px_minmax(0,1fr)] gap-x-3">
        <Field label="Due">
          <DraftDue task={task} drafts={drafts} />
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
      <Refused task={task} field="due" drafts={drafts} />
      {onNewSubtask && !task.readOnly && task.parentId === undefined && (
        <NewSubtask
          key={task.id}
          id={task.id}
          drafts={drafts}
          inputRef={props.newSubtaskRef}
          onAdd={(title) => onNewSubtask(task.id, title)}
        />
      )}
      <h3 className="mb-2 text-[12px] leading-4 text-secondary">Notes</h3>
      <DraftNotes key={`notes ${task.id}`} task={task} drafts={drafts} />
      {!task.readOnly && (
        <button type="button" className="mt-5 text-[13px] leading-4 text-flag-1" onClick={() => onDelete(task.id)}>
          Delete Task
        </button>
      )}
    </div>
  );
}
