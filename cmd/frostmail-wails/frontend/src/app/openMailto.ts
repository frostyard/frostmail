import { useMail } from "../data/stores";
import type { Client } from "../rpc/gen/api";
import { invoke, isDesktop } from "../shell/core";
import { listen } from "../shell/event";
import { newMessageAccount } from "./commands";
import { type NewMessagePrefill, reportComposeOpening, startNewMessage } from "./compose";

/** Compose links queued on launch, after the main window has loaded its accounts. */
export function watchMailto(client: Client): () => void {
  if (!isDesktop()) return () => {};
  let active = true;
  const take = async () => {
    if (!active) return;
    const links = await invoke<NewMessagePrefill[] | null>("take_mailto");
    if (!active || !links?.length || useMail.getState().accounts.length === 0) return;
    for (const link of links) {
      void reportComposeOpening(() => startNewMessage(client, newMessageAccount(), link));
    }
  };
  const receive = () => {
    void take().catch((err: unknown) => console.warn("read pending mail links", err));
  };
  // Subscribe before draining the queue: an event sent before the page
  // listens (including a second launch during startup) need not arrive.
  const off = listen("frostmail:mailto", receive);
  void off.then(() => {
    if (active) receive();
  });
  return () => {
    active = false;
    void off.then((unsubscribe) => unsubscribe());
  };
}
