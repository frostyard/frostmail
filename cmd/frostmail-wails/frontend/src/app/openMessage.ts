// Opening a message from outside the window: a notification runs
// frostmail --open-message <id>, and its Reply runs frostmail
// --reply-message <id>, which shows the message and starts a reply to it
// (docs/design/desktop.md, One app instance). The first launch asks for its
// request once; later launches arrive as the open-message event, whose
// payload is the message's id, or the id with reply set.

import { useMail, useUI } from "../data/stores";
import type { Client, MessageSummary } from "../rpc/gen/api";
import { CodeNotConnected } from "../rpc/session";
import { RPCError } from "../rpc/transport";
import { invoke, isDesktop } from "../shell/core";
import { listen } from "../shell/event";
import { openResponse } from "./compose";

type Source = ReturnType<typeof useUI.getState>["source"];
interface Target {
  source: Source;
  summary: MessageSummary;
}

/** lookup finds what to show for a message: its account's inbox (or its first mailbox), or null. */
async function lookup(client: Client, id: number): Promise<Target | null> {
  const [s] = await client.message.summaries({ ids: [id] });
  if (!s) return null;
  const inbox = useMail.getState().mailboxes.find((mb) => mb.accountId === s.accountId && mb.role === "inbox");
  const mailboxId = inbox && s.mailboxIds.includes(inbox.id) ? inbox.id : s.mailboxIds[0];
  const source: Source = mailboxId === undefined ? { kind: "allInboxes" } : { kind: "mailbox", mailboxId };
  return { source, summary: s };
}

function apply(t: Target): void {
  const ui = useUI.getState();
  // A list filter could hide the message: revealing it shows it.
  if (ui.listFilter !== "all") ui.setListFilter("all");
  ui.setSource(t.source);
  ui.select([t.summary.id], t.summary.id);
  // The list keeps the message selected with its summary, loaded or not.
  ui.setRevealing(t.summary);
}

/** revealMessage shows a message in its account's inbox (or its first mailbox) and selects it. */
export async function revealMessage(client: Client, id: number): Promise<void> {
  const t = await lookup(client, id);
  if (t) apply(t);
}

// One request waits here until a connected window can show it. The window
// loses its client whenever maild stops (an update replaces it), and the
// notification click that follows can arrive before the next client exists
// (issue #149). So the listeners live as long as the webview, not as long as
// one client. Each request is an object: a late answer for an older request
// finds that pending is another object, and changes nothing.
interface Request {
  id: number;
  /** Start a reply to the message once it shows. */
  reply: boolean;
  switchToMail: boolean;
}

/** What the shell says of a launch: a message's id, or the id with whether to reply. */
type Launch = number | { message: number; reply?: boolean };
let pending: Request | null = null;
interface Connection {
  client: Client;
  canSwitchToMail: () => boolean;
}
let current: Connection | null = null;
let inFlight: { connection: Connection; req: Request } | null = null;
let listening = false;

/** lostConnection tells a lost connection to maild from maild's own refusal. */
function lostConnection(err: unknown): boolean {
  if (!(err instanceof RPCError)) return true; // not a maild answer: keep the request
  return err.code === CodeNotConnected; // JsonRpcSession's error for a closed connection
}

function deliver(): void {
  const connection = current;
  const req = pending;
  if (connection === null || req === null) return;
  const { client, canSwitchToMail } = connection;
  if (inFlight?.connection === connection && inFlight.req === req) return;
  const mine = { connection, req };
  inFlight = mine;
  lookup(client, req.id)
    .then(async (t) => {
      if (pending !== req) return; // replaced, or delivered by another client
      if (t && req.switchToMail && canSwitchToMail()) {
        // The desktop owns its editor windows. If it cannot answer, keep
        // the active module and reveal the message as before.
        const editorOpen = await invoke<boolean>("editor_open").catch(() => true);
        if (pending !== req || current !== connection) return;
        // The user may have started an edit while the shell was answering.
        if (editorOpen === false && canSwitchToMail()) useUI.getState().setModule("mail");
      }
      if (t) apply(t);
      pending = null;
      if (t && req.reply) {
        void openResponse(client, "reply", req.id);
      }
    })
    .catch((err: unknown) => {
      if (lostConnection(err)) return; // the next client delivers it
      console.warn("open message", err);
      if (pending === req) pending = null;
    })
    .finally(() => {
      if (inFlight === mine) inFlight = null;
    });
}

function request(launch: Launch, later: boolean): void {
  const id = typeof launch === "number" ? launch : launch.message;
  if (typeof id !== "number" || !Number.isSafeInteger(id) || id <= 0) return;
  const reply = typeof launch !== "number" && launch.reply === true;
  pending = { id, reply, switchToMail: later && !reply };
  deliver();
}

function startListening(): void {
  if (listening) return;
  listening = true;
  void invoke<Launch | null>("startup_message").then((launch) => {
    if (launch !== null) request(launch, false);
  });
  void listen<Launch>("open-message", (e) => request(e.payload, true));
}

/** watchOpenRequests shows the launch's message and every later one in this client's window; it returns the cleanup. */
export function watchOpenRequests(client: Client, canSwitchToMail = () => false): () => void {
  if (!isDesktop()) return () => {};
  startListening();
  const connection = { client, canSwitchToMail };
  current = connection;
  deliver();
  return () => {
    if (current === connection) current = null;
  };
}
