// Line-based JSON-RPC for the desktop window. The shell owns framing and I/O.
// The original session implementation is MIT-licensed; see LICENSE.session.

/** EventEnvelope is the params of the "event" notification. */
export interface EventEnvelope {
  /** A durable event's sequence number, when the app numbers its events. */
  seq?: number;
  /** Its name, such as "items.changed". */
  event: string;
  /** Its data, shaped by the app. */
  data?: unknown;
}

/** Transport is what the app's client calls: a call, events, and a close. */
export interface Transport {
  /** call sends one request and answers its result. */
  call<T>(method: string, params: unknown): Promise<T>;
  /** onEvent hears each event; it returns the unsubscribe. */
  onEvent(handler: (event: EventEnvelope) => void): () => void;
  /** onClose hears a connection's end; it returns the unsubscribe. */
  onClose(handler: (reason: string) => void): () => void;
  /**
   * blobURL is where an app's file loads from by its hash and extension,
   * when the transport serves one.
   */
  blobURL?(hash: string, ext: string): string;
}

/**
 * CodeNotConnected is a call's error while the socket is down. It is the
 * client's own code; the JSON-RPC range starts at -32768.
 */
export const CodeNotConnected = -32001;

/** RPCError is a JSON-RPC error from the app's daemon. */
export class RPCError extends Error {
  readonly code: number;
  readonly data: unknown;

  constructor(code: number, message: string, data?: unknown) {
    super(message);
    this.name = "RPCError";
    this.code = code;
    this.data = data;
  }
}

interface Pending {
  resolve: (value: unknown) => void;
  reject: (reason: Error) => void;
}

interface Incoming {
  id?: number | string | null;
  method?: string;
  params?: unknown;
  result?: unknown;
  error?: { code: number; message: string; data?: unknown };
}

/** EVENT_METHOD is the kit's notification method. */
export const EVENT_METHOD = "event";

/** SessionOptions configure a session. */
export interface SessionOptions {
  /** The URL an app's file loads from by its hash; see Transport.blobURL. */
  blobURL?: (hash: string, ext: string) => string;
}

/**
 * JsonRpcSession implements Transport over a line channel: the caller
 * supplies how to send a line, and feeds each received line to receive().
 */
export class JsonRpcSession implements Transport {
  readonly blobURL?: (hash: string, ext: string) => string;
  private nextId = 0;
  private readonly pending = new Map<number, Pending>();
  private readonly eventHandlers = new Set<(event: EventEnvelope) => void>();
  private readonly closeHandlers = new Set<(reason: string) => void>();
  private closedReason: string | undefined;
  private readonly sendLine: (line: string) => Promise<void>;

  constructor(sendLine: (line: string) => Promise<void>, options: SessionOptions = {}) {
    this.sendLine = sendLine;
    if (options.blobURL !== undefined) this.blobURL = options.blobURL;
  }

  call<T>(method: string, params: unknown): Promise<T> {
    if (this.closedReason !== undefined) {
      return Promise.reject(new RPCError(CodeNotConnected, `the connection closed: ${this.closedReason}`));
    }
    const id = ++this.nextId;
    const line = JSON.stringify({ jsonrpc: "2.0", id, method, params: params ?? {} });
    return new Promise<T>((resolve, reject) => {
      this.pending.set(id, { resolve: resolve as (value: unknown) => void, reject });
      this.sendLine(line).catch((err: unknown) => {
        this.pending.delete(id);
        reject(err instanceof Error ? err : new Error(String(err)));
      });
    });
  }

  onEvent(handler: (event: EventEnvelope) => void): () => void {
    this.eventHandlers.add(handler);
    return () => this.eventHandlers.delete(handler);
  }

  onClose(handler: (reason: string) => void): () => void {
    if (this.closedReason !== undefined) {
      handler(this.closedReason);
      return () => {};
    }
    this.closeHandlers.add(handler);
    return () => this.closeHandlers.delete(handler);
  }

  /** receive handles one line from the daemon. */
  receive(line: string): void {
    let msg: Incoming;
    try {
      msg = JSON.parse(line) as Incoming;
    } catch {
      this.close(`a malformed message: ${line.slice(0, 120)}`);
      return;
    }
    if (msg.id === undefined || msg.id === null) {
      if (msg.method === EVENT_METHOD && msg.params !== undefined) this.event(msg.params);
      return;
    }
    if (typeof msg.id !== "number") return;
    const pending = this.pending.get(msg.id);
    if (pending === undefined) return;
    this.pending.delete(msg.id);
    if (msg.error !== undefined) pending.reject(new RPCError(msg.error.code, msg.error.message, msg.error.data));
    else pending.resolve(msg.result ?? null);
  }

  /** close fails the pending calls and tells the close handlers; idempotent. */
  close(reason: string): void {
    if (this.closedReason !== undefined) return;
    this.closedReason = reason;
    for (const pending of this.pending.values()) {
      pending.reject(new RPCError(CodeNotConnected, `the connection closed: ${reason}`));
    }
    this.pending.clear();
    for (const handler of this.closeHandlers) handler(reason);
    this.closeHandlers.clear();
  }

  /** event hands an envelope to the event handlers; anything else is dropped. */
  private event(params: unknown): void {
    if (typeof params !== "object" || params === null) return;
    const envelope = params as EventEnvelope;
    if (typeof envelope.event !== "string") return;
    for (const handler of this.eventHandlers) handler(envelope);
  }
}
