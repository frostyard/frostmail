import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { assert, beforeEach, describe, expect, it, vi } from "vitest";

import { Session } from "../data/session";
import { useUI } from "../data/stores";
import { Client } from "../rpc/gen/api";
import { mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { MainWindow } from "./MainWindow";
import { usePimUndo } from "./pimUndo";

const picked = { contentType: "image/jpeg", data: "cGhvdG8=" };
vi.mock("../lib/photo", async (original) => ({
  ...(await original<typeof import("../lib/photo")>()),
  scalePhoto: () => Promise.resolve(picked),
}));

const pane = () => within(screen.getByRole("region", { name: "Contact details" }));
const click = (name: string) => fireEvent.click(pane().getByRole("button", { name }));
const type = (name: string, value: string) =>
  fireEvent.change(pane().getByRole("textbox", { name }), { target: { value } });
const ctrl = (key: string) => fireEvent.keyDown(window, { key, ctrlKey: true });

async function start(failedMethod = "people.setPhoto") {
  const mock = new MockTransport(mockData({ inbox: 5, now: new Date("2026-10-08T12:00:00Z") }));
  const client = new Client(mock);
  const call = mock.call.bind(mock);
  const failure = failedMethod === "people.setPhoto" ? "Photo refused" : "No create reply";
  let fail = true;
  const rpc = vi.spyOn(mock, "call").mockImplementation(async <T,>(method: string, params: unknown) => {
    if (method === failedMethod && fail) {
      fail = false;
      throw new Error(failure);
    }
    return call<T>(method, params);
  });
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>connecting</div>}>
      <MainWindow />
    </Session>,
  );
  await screen.findByRole("tree", { name: "Mailboxes" });
  ctrl("3");
  await screen.findByRole("tree", { name: "Address Books" });
  fireEvent.click(screen.getByRole("button", { name: "New Contact" }));
  await pane().findByRole("heading", { name: "New Contact" });
  type("First", "Kai");
  type("Company", "First company");
  const file = new File(["jpeg"], "photo.jpg", { type: "image/jpeg" });
  fireEvent.change(pane().getByLabelText("Photo file"), { target: { files: [file] } });
  await pane().findByRole("button", { name: "Remove Photo" });
  click("Done");
  const alert = await pane().findByRole("alert");
  expect(alert.textContent).toBe(
    failedMethod === "people.setPhoto" ? `The contact was saved, but not its photo: ${failure}` : failure,
  );
  return {
    client,
    calls: (name: string) => rpc.mock.calls.filter(([method]) => method === name).map(([, params]) => params),
    matches: () => client.people.list({ query: "Kai" }),
  };
}

beforeEach(() => {
  useUI.setState(useUI.getInitialState());
  usePimUndo.setState(usePimUndo.getInitialState());
});

describe("a new contact with a refused photo", () => {
  it.each([false, true])("retries on the same contact (fields changed: %s)", async (editFields) => {
    const { client, calls, matches } = await start();
    const [person] = await matches();
    assert(person, "create saved a person");
    const [card] = (await client.people.get({ id: person.id })).contacts;
    assert(card, "create saved a contact");
    const { id } = card;
    if (editFields) type("Company", "Second company");
    click("Done");
    await pane().findByRole("heading", { name: "Kai" });
    expect(calls("people.create")).toHaveLength(1);
    expect(calls("people.setPhoto")).toEqual(Array(2).fill({ id, photo: picked, shown: {} }));
    expect(calls("people.update")).toEqual(
      editFields ? [{ id, fields: { organization: "Second company" }, shown: { organization: "First company" } }] : [],
    );
    expect(await matches()).toMatchObject([{ id: person.id, hasPhoto: true }]);
    expect(await client.people.contactPhoto({ id })).toEqual({ photo: picked });
    const company = async () => (await client.people.get({ id: person.id })).contacts[0]?.organization;
    expect(await company()).toBe(editFields ? "Second company" : "First company");

    ctrl("z");
    await waitFor(async () => expect(await client.people.contactPhoto({ id })).toEqual({}));
    if (editFields) {
      ctrl("z");
      await waitFor(async () => expect(await company()).toBe("First company"));
    }
    ctrl("z");
    await waitFor(async () => expect(await matches()).toEqual([]));
  });

  it.each(["Done", "Cancel"])("keeps the saved contact without the photo on %s", async (action) => {
    const { calls, matches } = await start();
    const before = await matches();
    expect(before).toMatchObject([{ displayName: "Kai", organization: "First company", hasPhoto: false }]);
    if (action === "Done") click("Remove Photo");
    else type("Company", "Discard this edit");
    click(action);
    await pane().findByRole("heading", { name: "Kai" });
    expect(pane().queryByRole("alert")).toBeNull();
    expect(calls("people.create")).toHaveLength(1);
    expect(calls("people.setPhoto")).toHaveLength(1);
    expect(calls("people.update")).toHaveLength(0);
    expect(await matches()).toEqual(before);
    ctrl("z");
    await waitFor(async () => expect(await matches()).toEqual([]));
  });

  it("still creates on the next Done when create gave no answer", async () => {
    const { calls, matches } = await start("people.create");
    expect(calls("people.setPhoto")).toHaveLength(0);
    expect(await matches()).toEqual([]);
    click("Done");
    await pane().findByRole("heading", { name: "Kai" });
    expect(calls("people.create")).toHaveLength(2);
    expect(calls("people.setPhoto")).toHaveLength(1);
    expect(await matches()).toMatchObject([{ displayName: "Kai", hasPhoto: true }]);
  });
});
