// Each window has its own line stream over the local Unix socket.
// The shell never parses a line: JSON-RPC stays in the page.
import { Stream } from "@wailsio/runtime";

import { asTransport, JsonRpcSession, ServerModeError, StoreTooNewError, type Transport } from "../transport";

/** CONNECT_MS bounds the wait for the shell's first word of a connection. */
export const CONNECT_MS = 20_000;

/** What the shell says first on a stream: the maild it reached, or why not. */
type Greeting =
  | { ok: true; flatpak: boolean }
  | { ok: false; error: string; storeTooNew?: boolean; serverMode?: boolean };

let flatpak = false;
let maild: string | undefined;

/** maildKey is the key of the maild this window's last connection reached
 *  (rpc/transport.ts): "local". It is undefined before any
 *  connection. An opener passes it with a draft or an event, so that window
 *  compares every connection, the first one too, with the maild that owns
 *  what it shows. */
export function maildKey(): string | undefined {
  return maild;
}

/** inFlatpak reports whether the app runs in its Flatpak (ADR-0046, Files in
 * the sandbox): its maild then cannot read the paths the window sees. */
export function inFlatpak(): boolean {
  return flatpak;
}

/** filesAsBytes reports whether attaching sends a file's bytes (draft.attachData)
 * rather than its path, because the Flatpak maild cannot read the window’s paths. */
export function filesAsBytes(): boolean {
  return flatpak;
}

const decoder = new TextDecoder();

function text(data: unknown): string {
  if (typeof data === "string") return data;
  if (data instanceof ArrayBuffer) return decoder.decode(data);
  if (ArrayBuffer.isView(data)) return decoder.decode(data);
  return "";
}

/**
 * connectDesktop opens this window's connection to maild. The stream's first
 * frame is the shell's greeting; every later one is a line of maild's. The
 * stream's end is the connection's.
 */
export function connectDesktop(): Promise<Transport> {
  return new Promise<Transport>((resolve, reject) => {
    const socket = Stream("maild");
    let session: JsonRpcSession | null = null;
    let settled = false;
    const fail = (reason: string, refusal = new Error(reason)) => {
      clearTimeout(wait);
      if (session) {
        session.close(reason);
        return;
      }
      if (settled) return;
      settled = true;
      reject(refusal);
    };
    const wait = setTimeout(() => {
      fail("the app did not answer");
      socket.close();
    }, CONNECT_MS);
    socket.onmessage = (event: MessageEvent) => {
      const line = text(event.data);
      if (session) {
        session.receive(line);
        return;
      }
      let greeting: Greeting;
      try {
        greeting = JSON.parse(line) as Greeting;
      } catch {
        fail("the app sent no greeting");
        socket.close();
        return;
      }
      if (!greeting.ok) {
        const { error } = greeting;
        if (greeting.storeTooNew) fail(error, new StoreTooNewError(error));
        else if (greeting.serverMode) fail(error, new ServerModeError(error));
        else fail(error);
        socket.close();
        return;
      }
      clearTimeout(wait);
      settled = true;
      flatpak = greeting.flatpak;
      const opened = new JsonRpcSession((out) => {
        socket.send(out);
        return Promise.resolve();
      });
      session = opened;
      const transport = asTransport(opened);
      maild = "local";
      transport.maild = maild;
      resolve(transport);
    };
    socket.onclose = (event: CloseEvent) => fail(event.reason || "maild closed the connection");
    socket.onerror = () => fail("the connection to maild failed");
  });
}
