// New Task drafts outlive the connected window that Session removes while
// maild reconnects. They are window state, not persisted preferences.
import { create } from "zustand";

export type NewTaskPlacement = "tasks" | "todo";

export interface NewTaskDraft {
  title: string;
  error: string;
  pending: boolean;
  /** Every edit increments this, so an old answer cannot clear newer text. */
  revision: number;
  /** Identifies the call whose answer may settle this draft. */
  request: number;
}

export type NewTaskDrafts = Record<NewTaskPlacement, NewTaskDraft>;

const emptyDraft = (): NewTaskDraft => ({ title: "", error: "", pending: false, revision: 0, request: 0 });
const initialDrafts = (): NewTaskDrafts => ({ tasks: emptyDraft(), todo: emptyDraft() });

export const useNewTaskDrafts = create<NewTaskDrafts>(() => initialDrafts());

/** updateNewTaskDraft also works after the field that started a call unmounted. */
export function updateNewTaskDraft(placement: NewTaskPlacement, update: (current: NewTaskDraft) => NewTaskDraft): void {
  useNewTaskDrafts.setState((state) => ({ ...state, [placement]: update(state[placement]) }));
}

/** Test cleanup resets this deliberately connection-surviving store. */
export function resetNewTaskDrafts(): void {
  useNewTaskDrafts.setState(initialDrafts(), true);
}
