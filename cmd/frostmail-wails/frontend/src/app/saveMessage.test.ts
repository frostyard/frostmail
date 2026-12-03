// Save As in the desktop app: GTK's file chooser picks the path, which in
// the Flatpak is the file chooser portal's (ADR-0046, Files in the sandbox),
// and maild writes the message there (message.save) or the app downloads it
// from lodge's content node there (save_content) (docs/specs/ui.md, More
// Actions).
import { beforeEach, describe, expect, it, vi } from "vitest";

import { Client } from "../rpc/gen/api";
import { mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { saveMessage } from "./saveMessage";

/** SAVED is the path the dialog answers; in the Flatpak the document portal's. */
const SAVED = "/run/user/1000/doc/5c1e/Lunch.eml";

/** shell is the desktop as the app sees it: its dialog, the commands the app
 * invokes, and what remoteMaild answers. */
const shell = vi.hoisted(() => {
  const state: { remote: boolean; desktop: boolean; picked: string | null } = {
    remote: false,
    desktop: true,
    picked: "",
  };
  return {
    state,
    save: vi.fn(async (_options?: unknown) => state.picked),
    invoke: vi.fn(async (_cmd: string, _args?: unknown): Promise<unknown> => null),
  };
});

vi.mock("../shell/dialog", () => ({ save: shell.save }));
vi.mock("../shell/core", () => ({ invoke: shell.invoke, isDesktop: () => shell.state.desktop }));
vi.mock("../rpc/transport/wails", () => ({ remoteMaild: () => shell.state.remote }));

beforeEach(() => {
  shell.state.remote = false;
  shell.state.desktop = true;
  shell.state.picked = SAVED;
  shell.save.mockClear();
  shell.invoke.mockClear();
});

/** setup gives a client on mock data and the first message's id. */
function setup() {
  const data = mockData({ inbox: 3, now: new Date("2026-10-08T12:00:00Z") });
  const mock = new MockTransport(data);
  const client = new Client(mock);
  const first = data.messages[0]?.summary.id;
  if (first === undefined) throw new Error("the mock has no message");
  const calls = (method: string) => mock.calls.filter((c) => c.method === method).map((c) => c.params);
  const commands = (cmd: string) => shell.invoke.mock.calls.filter(([c]) => c === cmd).map(([, args]) => args);
  return { client, id: first, calls, commands };
}

describe("Save As in the desktop app", () => {
  it("asks the dialog for an .eml file named for the subject, then has maild write the message there", async () => {
    const { client, id, calls } = setup();
    await saveMessage(client, id, "Lunch / plans");
    expect(shell.save.mock.calls).toEqual([
      [
        {
          title: "Save Message",
          defaultPath: "Lunch - plans.eml",
          filters: [{ name: "Email Message", extensions: ["eml"] }],
        },
      ],
    ]);
    expect(calls("message.save")).toEqual([{ id, path: SAVED }]);
  });

  it("downloads the message there on a maild behind lodge", async () => {
    const { client, id, calls, commands } = setup();
    shell.state.remote = true;
    await saveMessage(client, id, "Lunch");
    expect(calls("message.source")).toEqual([{ id, content: true }]);
    expect(commands("save_content")).toEqual([{ contentPath: `m/mockmac/${id}/message.eml`, path: SAVED }]);
    expect(calls("message.save")).toEqual([]);
  });

  it("writes nothing when the dialog is cancelled", async () => {
    const { client, id, calls, commands } = setup();
    shell.state.picked = null;
    await saveMessage(client, id, "Lunch");
    expect(shell.save).toHaveBeenCalledTimes(1);
    expect(calls("message.save")).toEqual([]);
    expect(calls("message.source")).toEqual([]);
    expect(commands("save_content")).toEqual([]);
  });

  it("does nothing in a browser outside lodge, which has no file to write", async () => {
    const { client, id, calls } = setup();
    shell.state.desktop = false;
    await saveMessage(client, id, "Lunch");
    expect(shell.save).not.toHaveBeenCalled();
    expect(calls("message.save")).toEqual([]);
  });
});
