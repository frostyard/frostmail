// New Task drafts outlive the connected window that Session removes while
// maild reconnects. They are window state, not persisted preferences.
import { create } from "zustand";

export type NewTaskPlacement = "tasks" | "todo";

export interface NewTaskDraft {
  title: string;
  error: string;
  /** Revision handed off by the pending request, if any. */
  sentRevision?: number;
  /** Every edit increments this, so an old answer cannot clear newer text. */
  revision: number;
  /** Identifies the call whose answer may settle this draft. */
  request: number;
}

export type NewTaskDrafts = Record<NewTaskPlacement, NewTaskDraft>;

export const emptyNewTaskDraft = (): NewTaskDraft => ({ title: "", error: "", revision: 0, request: 0 });

/** A title still in the field is not necessarily part of the pending create. */
export const hasUnsentTitle = (draft: NewTaskDraft): boolean =>
  draft.title !== "" && draft.revision !== draft.sentRevision;
const initialDrafts = (): NewTaskDrafts => ({ tasks: emptyNewTaskDraft(), todo: emptyNewTaskDraft() });

export const useNewTaskDrafts = create<NewTaskDrafts>(() => initialDrafts());

/** updateNewTaskDraft also works after the field that started a call unmounted. */
export function updateNewTaskDraft(placement: NewTaskPlacement, update: (current: NewTaskDraft) => NewTaskDraft): void {
  useNewTaskDrafts.setState((state) => ({ ...state, [placement]: update(state[placement]) }));
}

/** Test cleanup resets this deliberately connection-surviving store. */
export function resetNewTaskDrafts(): void {
  useNewTaskDrafts.setState(initialDrafts(), true);
}
