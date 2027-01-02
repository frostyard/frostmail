import { hasUnsentTitle, useNewTaskDrafts } from "../data/newTaskDrafts";
import type { TaskDrafts } from "../lib/taskDrafts";
import type { Client } from "../rpc/gen/api";
import { ask } from "../shell/dialog";

const HANDOFF_MS = 1000;
const newTitles = () => Object.values(useNewTaskDrafts.getState());

async function handedOff(client: Client): Promise<boolean> {
  // The ping follows the writes on the same line stream. maild admits each
  // request in order, but can answer the ping before those writes finish.
  let timer: ReturnType<typeof setTimeout> | undefined;
  try {
    return await Promise.race([
      client.rpc.ping().then(
        () => true,
        () => false,
      ),
      new Promise<boolean>((resolve) => {
        timer = setTimeout(() => resolve(false), HANDOFF_MS);
      }),
    ]);
  } finally {
    clearTimeout(timer);
  }
}

/** Check the main page's editors before answering its existing Close or Quit request. */
export async function checkTaskClose(
  client: Client,
  drafts: TaskDrafts,
  checkContact: () => Promise<boolean> | undefined,
): Promise<boolean> {
  const focused = document.activeElement;
  drafts.captureInputs();
  drafts.checkingClose = true;
  try {
    if ((await checkContact()) === false) return false;
    const saving = () => drafts.saving() || newTitles().some((draft) => draft.sentRevision !== undefined);
    const started = () => drafts.writeVersion + newTitles().reduce((total, draft) => total + draft.request, 0);
    const version = started();
    const confirmed = !saving() || ((await handedOff(client)) && version === started());
    drafts.captureInputs();
    if (drafts.hasUnwritten() || newTitles().some(hasUnsentTitle) || (!confirmed && saving())) {
      return await ask("Discard the unsaved task changes?", {
        title: "Discard Task Changes?",
        kind: "warning",
        okLabel: "Discard",
        cancelLabel: "Keep editing",
      });
    }
    return true;
  } finally {
    drafts.checkingClose = false;
    if (document.activeElement === document.body && focused instanceof HTMLElement && focused.isConnected)
      focused.focus();
  }
}
