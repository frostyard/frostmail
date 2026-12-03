// The production transport: lines travel over a Wails stream (bridge.go's
// "maild") to maild's socket, or to lodge's /app/mail/api for a maild
// behind lodge (docs/design/desktop.md, On a maild behind lodge), which
// closes a session that sends nothing for 90 s. Each window has a stream
// of its own, so each has its own connection (docs/design/send.md, Compose
// windows). The shell never parses a line: JSON-RPC stays in the page.
import { Stream } from "@wailsio/runtime";

import { invoke } from "../../shell/core";
import { asTransport, JsonRpcSession, type Transport } from "../transport";

/** PING_MS is how often the app pings a maild behind lodge. */
export const PING_MS = 30_000;

/** CONNECT_MS bounds the wait for the shell's first word of a connection. */
export const CONNECT_MS = 20_000;

/** What the shell says first on a stream: the maild it reached, or why not. */
type Greeting = { ok: true; remote: boolean; lodge: string | null; flatpak: boolean } | { ok: false; error: string };

let remote = false;
let flatpak = false;
let maild: string | undefined;

/** remoteMaild reports whether the last connection reached maild through lodge. */
export function remoteMaild(): boolean {
  return remote;
}

/** maildKey is the key of the maild this window's last connection reached
 *  (rpc/transport.ts): "local", or "lodge:<url>". It is undefined before any
 *  connection. An opener passes it with a draft or an event, so that window
 *  compares every connection, the first one too, with the maild that owns
 *  what it shows (docs/specs/settings-ui.md, Server pane). */
export function maildKey(): string | undefined {
  return maild;
}

/** inFlatpak reports whether the app runs in its Flatpak (ADR-0046, Files in
 * the sandbox): its maild then cannot read the paths the window sees. */
export function inFlatpak(): boolean {
  return flatpak;
}

/** filesAsBytes reports whether attaching sends a file's bytes (draft.attachData)
 * rather than its path, because maild cannot read a path the window sees: on a
 * maild behind lodge, and in the Flatpak (docs/specs/compose-ui.md, Attachments). */
export function filesAsBytes(): boolean {
  return remote || flatpak;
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
    let ping: ReturnType<typeof setInterval> | undefined;
    let settled = false;
    const fail = (reason: string) => {
      clearInterval(ping);
      clearTimeout(wait);
      if (session) {
        session.close(reason);
        return;
      }
      if (settled) return;
      settled = true;
      reject(new Error(reason));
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
        fail(greeting.error);
        socket.close();
        return;
      }
      clearTimeout(wait);
      settled = true;
      remote = greeting.remote;
      flatpak = greeting.flatpak;
      const opened = new JsonRpcSession((out) => {
        socket.send(out);
        return Promise.resolve();
      });
      session = opened;
      if (remote) ping = setInterval(() => void opened.call("rpc.ping", {}).catch(() => {}), PING_MS);
      const transport = asTransport(opened);
      maild = greeting.lodge === null ? "local" : `lodge:${greeting.lodge}`;
      transport.maild = maild;
      resolve(transport);
    };
    socket.onclose = (event: CloseEvent) => fail(event.reason || "maild closed the connection");
    socket.onerror = () => fail("the connection to maild failed");
  });
}

/** connection asks the shell which maild the app is set to reach, without connecting. */
export function connection(): Promise<{ remote: boolean; lodge: string | null; flatpak: boolean }> {
  return invoke("connection");
}
