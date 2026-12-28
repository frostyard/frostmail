import { act, createEvent, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { Session } from "../data/session";
import { Client, type DraftAttachDataParams } from "../rpc/gen/api";
import { mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { FILES_DROPPED } from "../shell/event";
import { ComposeWindow } from "./ComposeWindow";

const shell = vi.hoisted(() => ({
  handlers: new Map<string, (event: { payload: unknown }) => void>(),
  read: vi.fn<(_args: unknown) => Promise<{ size: number; data: string }>>(),
  openDialog: vi.fn(async () => null),
}));

vi.mock("../shell/core", async (importOriginal) => ({
  ...(await importOriginal<typeof import("../shell/core")>()),
  isDesktop: () => true,
  invoke: async (cmd: string, args: unknown) => {
    if (cmd !== "read_dropped_file") throw new Error(`unexpected shell command: ${cmd}`);
    return shell.read(args);
  },
}));
vi.mock("../shell/event", async (importOriginal) => ({
  ...(await importOriginal<typeof import("../shell/event")>()),
  composeCloseState: async () => {},
  listen: async (name: string, handler: (event: { payload: unknown }) => void) => {
    shell.handlers.set(name, handler);
    return () => shell.handlers.delete(name);
  },
}));
vi.mock("../shell/window", () => ({
  getCurrentWindow: () => ({
    isMaximized: async () => false,
    onResized: async () => () => {},
    setTitle: async () => {},
  }),
}));
vi.mock("../shell/dialog", async (importOriginal) => ({
  ...(await importOriginal<typeof import("../shell/dialog")>()),
  open: shell.openDialog,
}));
vi.mock("../rpc/transport/wails", () => ({
  inFlatpak: () => true,
  filesAsBytes: () => true,
}));

beforeEach(() => {
  shell.handlers.clear();
  shell.read.mockReset();
  shell.openDialog.mockClear();
});

class AttachTransport extends MockTransport {
  override async call<T>(method: string, params: unknown): Promise<T> {
    if (method !== "draft.attachData") return super.call(method, params);
    this.calls.push({ method, params });
    const p = params as DraftAttachDataParams;
    const received = p.offset + atob(p.data).length;
    const result = { uploadId: "u1", received };
    if (received < p.size) return result as T;
    return {
      ...result,
      attachment: { id: 1, filename: p.filename, size: p.size, contentType: "text/plain" },
    } as T;
  }
}

async function setup() {
  const mock = new AttachTransport(mockData({ inbox: 1 }));
  const draft = await new Client(mock).draft.create({ kind: "new" });
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>connecting</div>}>
      <ComposeWindow draftId={draft.id} fresh={false} />
    </Session>,
  );
  await screen.findByRole("toolbar", { name: "Compose" });
  const calls = () => mock.calls.filter((c) => c.method.startsWith("draft.attach"));
  return { id: draft.id, calls };
}

const path = "/run/user/1000/doc/0123abcd/notes.txt";

function dropPath() {
  // Invoke the Wails listener, not a DOM file drop. The portal path is only
  // meaningful to the shell; the maild mock sees just the bytes.
  act(() => shell.handlers.get(FILES_DROPPED)?.({ payload: [path] }));
}

describe("ComposeWindow in the Flatpak", () => {
  it("uploads bytes read by the shell after a native drop, not a DOM drop or daemon path", async () => {
    const { id, calls } = await setup();
    const body = screen.getByLabelText("Message body");
    expect(body.closest("[data-file-drop-target]")).not.toBeNull();
    const file = new File(["wrong"], "dom.txt");
    fireEvent(window, createEvent.drop(window, { dataTransfer: { types: ["Files"], files: [file] } }));
    shell.read
      .mockResolvedValueOnce({ size: 5, data: btoa("he") })
      .mockResolvedValueOnce({ size: 5, data: btoa("llo") });

    dropPath();

    await screen.findByRole("button", { name: "Remove notes.txt" });
    expect(shell.read.mock.calls).toEqual([[{ path, offset: 0 }], [{ path, offset: 2 }]]);
    expect(calls()).toEqual([
      { method: "draft.attachData", params: { id, filename: "notes.txt", size: 5, offset: 0, data: btoa("he") } },
      {
        method: "draft.attachData",
        params: { id, filename: "notes.txt", size: 5, offset: 2, data: btoa("llo"), uploadId: "u1" },
      },
    ]);
  });

  it("shows a failed drop without sending a path to maild", async () => {
    const { calls } = await setup();
    shell.read.mockRejectedValueOnce(new Error("read permission refused"));
    dropPath();
    expect((await screen.findByRole("alert")).textContent).toContain(
      "notes.txt was not attached: read permission refused",
    );
    expect(calls()).toEqual([]);
  });

  it("uses the webview's own chooser for Attach Files, and sends its file by bytes", async () => {
    const { id, calls } = await setup();
    const input = screen.getByLabelText("Files to attach") as HTMLInputElement;
    const click = vi.spyOn(input, "click").mockImplementation(() => {});
    fireEvent.click(screen.getByRole("button", { name: "Attach Files" }));
    await waitFor(() => expect(click).toHaveBeenCalled());
    expect(shell.openDialog).not.toHaveBeenCalled();

    fireEvent.change(input, { target: { files: [new File(["hello"], "notes.txt", { type: "text/plain" })] } });
    await screen.findByRole("button", { name: "Remove notes.txt" });
    expect(shell.read).not.toHaveBeenCalled();
    expect(calls()).toEqual([
      { method: "draft.attachData", params: { id, filename: "notes.txt", size: 5, offset: 0, data: btoa("hello") } },
    ]);
  });
});
