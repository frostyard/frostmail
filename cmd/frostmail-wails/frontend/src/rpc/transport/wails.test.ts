import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

// The shell's stream as the page sees it (bridge.go): the first frame is the
// greeting, every later one a line of maild's, and what the page sends are
// its lines to maild.
class FakeSocket {
  static last: FakeSocket | null = null;
  sent: string[] = [];
  closed = false;
  onmessage: ((event: MessageEvent) => void) | null = null;
  onclose: ((event: CloseEvent) => void) | null = null;
  onerror: ((event: Event) => void) | null = null;
  constructor(readonly name: string) {
    FakeSocket.last = this;
  }
  send(data: string): void {
    this.sent.push(data);
  }
  close(): void {
    this.closed = true;
  }
  /** frame delivers one frame, as bytes, the way the runtime does. */
  frame(value: unknown): void {
    const text = typeof value === "string" ? value : JSON.stringify(value);
    this.onmessage?.({ data: new TextEncoder().encode(text).buffer } as MessageEvent);
  }
  end(reason = ""): void {
    this.onclose?.({ reason } as CloseEvent);
  }
}

vi.mock("@wailsio/runtime", () => ({
  Stream: (name: string) => new FakeSocket(name),
  Call: { ByName: vi.fn(async () => null) },
}));

const { connectDesktop, CONNECT_MS, filesAsBytes, inFlatpak, maildKey, PING_MS, remoteMaild } = await import("./wails");

/** connect opens a connection and answers it with greeting. */
async function connect(greeting: unknown) {
  const pending = connectDesktop();
  const socket = FakeSocket.last;
  if (!socket) throw new Error("no stream was opened");
  socket.frame(greeting);
  return { transport: await pending, socket };
}

const LOCAL = { ok: true, remote: false, lodge: null, flatpak: false };
const LODGE = { ok: true, remote: true, lodge: "https://lodge.example.ts.net", flatpak: false };

describe("connectDesktop", () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  it("opens the shell's maild stream and carries lines both ways", async () => {
    const { transport, socket } = await connect(LOCAL);
    expect(socket.name).toBe("maild");
    const answer = transport.call<{ pong: boolean }>("rpc.ping", {});
    expect(socket.sent).toHaveLength(1);
    const request = JSON.parse(socket.sent[0] ?? "{}") as { id: number; method: string };
    expect(request.method).toBe("rpc.ping");
    socket.frame({ jsonrpc: "2.0", id: request.id, result: { pong: true } });
    await expect(answer).resolves.toEqual({ pong: true });
  });

  it("pings a maild behind lodge, and only that one", async () => {
    const remote = await connect(LODGE);
    expect(remoteMaild()).toBe(true);
    await vi.advanceTimersByTimeAsync(PING_MS);
    expect(remote.socket.sent.filter((l) => l.includes('"rpc.ping"'))).toHaveLength(1);

    const local = await connect(LOCAL);
    expect(remoteMaild()).toBe(false);
    await vi.advanceTimersByTimeAsync(PING_MS * 2);
    expect(local.socket.sent.filter((l) => l.includes('"rpc.ping"'))).toHaveLength(0);
  });

  it("stops pinging when the connection ends", async () => {
    const { socket } = await connect(LODGE);
    socket.end("maild closed the connection");
    await vi.advanceTimersByTimeAsync(PING_MS * 3);
    expect(socket.sent.filter((l) => l.includes('"rpc.ping"'))).toHaveLength(0);
  });

  it("attaches by bytes in the Flatpak, and on a maild behind lodge", async () => {
    await connect({ ...LOCAL, flatpak: true });
    expect(inFlatpak()).toBe(true);
    expect(filesAsBytes(), "the Flatpak's maild cannot read the window's paths").toBe(true);

    await connect(LOCAL);
    expect(inFlatpak()).toBe(false);
    expect(filesAsBytes()).toBe(false);

    await connect(LODGE);
    expect(filesAsBytes(), "a maild behind lodge cannot read this computer's paths").toBe(true);
  });

  it("names the maild it reaches: the local socket, or the one behind lodge", async () => {
    const local = await connect(LOCAL);
    expect(local.transport.maild).toBe("local");
    expect(maildKey()).toBe("local");
    const remote = await connect(LODGE);
    expect(remote.transport.maild).toBe("lodge:https://lodge.example.ts.net");
    expect(maildKey()).toBe("lodge:https://lodge.example.ts.net");
  });

  it("fails with the shell's reason when no maild answers", async () => {
    const pending = connectDesktop();
    const socket = FakeSocket.last;
    socket?.frame({ ok: false, error: "connect to maild: no such file" });
    await expect(pending).rejects.toThrow("connect to maild: no such file");
    expect(socket?.closed).toBe(true);
  });

  it("fails when the stream ends, or the shell says nothing, before a greeting", async () => {
    const ended = connectDesktop();
    FakeSocket.last?.end();
    await expect(ended).rejects.toThrow("maild closed the connection");

    const silent = connectDesktop();
    const socket = FakeSocket.last;
    const failed = expect(silent).rejects.toThrow("the app did not answer");
    await vi.advanceTimersByTimeAsync(CONNECT_MS);
    await failed;
    expect(socket?.closed).toBe(true);
  });

  it("tells the session when maild's connection ends", async () => {
    const { transport, socket } = await connect(LOCAL);
    const closed = vi.fn();
    transport.onClose(closed);
    socket.end("maild closed the connection");
    expect(closed).toHaveBeenCalledWith("maild closed the connection");
  });
});
