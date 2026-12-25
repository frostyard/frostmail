// Save As of a whole message (docs/specs/ui.md, More Actions), for the
// reader's menu and Raw Source's sheet.

import type { Client } from "../rpc/gen/api";
import { isDesktop } from "../shell/core";
import { save } from "../shell/dialog";

/**
 * saveMessage is Save As, the message as the server holds it in an .eml
 * file: the desktop asks where, then maild writes it there. The dialog is GTK's file chooser, which
 * in the Flatpak is the file chooser portal's: the sandbox can write nowhere
 * else (ADR-0046, Files in the sandbox).
 */
export async function saveMessage(client: Client, id: number, subject: string): Promise<void> {
  if (!isDesktop()) return;
  const name = (subject.trim() || "(no subject)").replace(/[/\\]/g, "-");
  const path = await save({
    title: "Save Message",
    defaultPath: `${name}.eml`,
    filters: [{ name: "Email Message", extensions: ["eml"] }],
  });
  if (path === null) return;
  await client.message.save({ id, path });
}
