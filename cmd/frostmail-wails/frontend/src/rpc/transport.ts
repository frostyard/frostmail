// Bind the generated Client’s typed events to the local JSON-RPC session.

import type { Event } from "./gen/api";
import type { Transport as RpcTransport } from "./session";

export type { EventEnvelope } from "./session";
export { JsonRpcSession, RPCError } from "./session";

/** StoreTooNewError is a startup refusal signalled by the desktop shell. */
export class StoreTooNewError extends Error {}

/** ServerModeError is the shell's refusal while app.json still selects a server (ADR-0085). */
export class ServerModeError extends Error {}

/** Transport is what the app's client calls, with maild's events typed. */
export interface Transport {
  call<T>(method: string, params: unknown): Promise<T>;
  /** Subscribe to server events; returns an unsubscribe function. */
  onEvent(handler: (event: Event) => void): () => void;
  /** Called once when the connection ends. */
  onClose(handler: (reason: string) => void): () => void;
  /** Where a mail part loads from, when the transport serves one. */
  blobURL?(hash: string, ext: string): string;
  /**
   * A key that names the maild this transport reaches, when it can tell:
   * "local" for the desktop app’s Unix socket.
   */
  maild?: string;
}

/** asTransport is the local session with maild's events (gen/api.ts). */
export function asTransport(session: RpcTransport): Transport {
  const transport: Transport = {
    call: <T>(method: string, params: unknown) => session.call<T>(method, params),
    onEvent: (handler) => session.onEvent((envelope) => handler(envelope as Event)),
    onClose: (handler) => session.onClose(handler),
  };
  const blobURL = session.blobURL;
  if (blobURL !== undefined) transport.blobURL = blobURL;
  return transport;
}
