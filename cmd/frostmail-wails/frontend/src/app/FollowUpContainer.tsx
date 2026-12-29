// The sidebar's Follow Up section, fed by maild (docs/specs/ui.md, Sidebar):
// conversations waiting on other people. A row opens its message where it
// lives, in Sent, and selects it, and can be dismissed.
import { useClient } from "../data/session";
import { FollowUpSection } from "../features/followup/FollowUp";
import type { AwaitingThread } from "../rpc/gen/api";
import { dismissFollowUp } from "./mailActions";
import { revealMessage } from "./openMessage";
import { useFollowUp } from "./useFollowUp";

/** FollowUpContainer connects the Follow Up section to maild. onLeave takes
 *  the focus when ArrowUp leaves the section. */
export function FollowUpContainer({ onLeave }: { onLeave: () => void }) {
  const client = useClient();
  const awaiting = useFollowUp();
  const onOpen = (thread: AwaitingThread) => {
    void revealMessage(client, thread.message.id).catch((err: unknown) => console.warn("open follow up", err));
  };
  const onDismiss = (thread: AwaitingThread) => {
    void dismissFollowUp(client, thread);
  };
  return <FollowUpSection awaiting={awaiting} onOpen={onOpen} onDismiss={onDismiss} onLeave={onLeave} />;
}
