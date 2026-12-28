// The sidebar's Follow Up section, fed by maild (docs/specs/ui.md, Sidebar):
// conversations waiting on other people. A row opens its message where it
// lives, in Sent, and selects it, and can be dismissed.
import { useState } from "react";
import { useClient } from "../data/session";
import { FollowUpSection } from "../features/followup/FollowUp";
import type { AwaitingThread } from "../rpc/gen/api";
import { ContextMenu } from "../shell/ContextMenu";
import { dismissFollowUp } from "./mailActions";
import { revealMessage } from "./openMessage";
import { useFollowUp } from "./useFollowUp";

/** FollowUpContainer connects the Follow Up section to maild. onLeave takes
 *  the focus when ArrowUp leaves the section. */
export function FollowUpContainer({ onLeave }: { onLeave: () => void }) {
  const client = useClient();
  const { awaiting, drop, refresh } = useFollowUp();
  const [menu, setMenu] = useState<{ thread: AwaitingThread; x: number; y: number } | null>(null);
  const onOpen = (thread: AwaitingThread) => {
    void revealMessage(client, thread.message.id).catch((err: unknown) => console.warn("open follow up", err));
  };
  const onDismiss = (thread: AwaitingThread) => {
    drop(thread.threadId);
    // On success maild's event refreshes the list.
    void dismissFollowUp(client, thread.message).then((done) => {
      if (!done) refresh();
    });
  };
  return (
    <>
      <FollowUpSection
        awaiting={awaiting}
        onOpen={onOpen}
        onDismiss={onDismiss}
        onContextMenu={(thread, x, y) => setMenu({ thread, x, y })}
        onLeave={onLeave}
      />
      {menu && (
        <ContextMenu
          key={menu.thread.message.id}
          x={menu.x}
          y={menu.y}
          items={[{ kind: "item", id: "dismiss", label: "Dismiss" }]}
          onClose={() => setMenu(null)}
          onSelect={() => onDismiss(menu.thread)}
        />
      )}
    </>
  );
}
