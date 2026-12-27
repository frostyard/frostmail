// A save over a field that changed elsewhere since the editor opened is
// refused, and the draft stays (docs/design/calendar-write-states.md, PR 3).
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { Session } from "../data/session";
import { useUI } from "../data/stores";
import { Client } from "../rpc/gen/api";
import { mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { MainWindow } from "./MainWindow";

const picked = { contentType: "image/jpeg", data: "bWluZQ==" };
vi.mock("../lib/photo", async (original) => ({
  ...(await original<typeof import("../lib/photo")>()),
  scalePhoto: () => Promise.resolve(picked),
}));

const png = (data: string) => ({ contentType: "image/png", data: btoa(data) });
const pane = () => screen.getByRole("region", { name: "Contact details" });
const field = (name: string) => within(pane()).getByRole("textbox", { name }) as HTMLInputElement;
const type = (name: string, value: string) => fireEvent.change(field(name), { target: { value } });
const done = () => fireEvent.click(within(pane()).getByRole("button", { name: "Done" }));

async function edit(photo?: ReturnType<typeof png>) {
  const mock = new MockTransport(mockData({ inbox: 5, now: new Date("2026-10-08T12:00:00Z") }));
  const other = new Client(mock);
  if (photo) await other.people.setPhoto({ id: 201, photo });
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>connecting</div>}>
      <MainWindow />
    </Session>,
  );
  await screen.findByRole("tree", { name: "Mailboxes" });
  fireEvent.keyDown(window, { key: "3", ctrlKey: true });
  await screen.findByRole("tree", { name: "Address Books" });
  const contacts = screen.getByRole("listbox", { name: "Contacts" });
  fireEvent.click(await within(contacts).findByRole("option", { name: /Ann Smith/ }));
  await within(pane()).findByRole("heading", { name: "Ann Smith", level: 2 });
  fireEvent.click(within(pane()).getByRole("button", { name: "Edit Contact" }));
  if (photo) await within(pane()).findByRole("button", { name: "Remove Photo" });
  const person = async () => {
    const found = (await other.people.list({})).find((p) => p.displayName === "Ann Smith");
    return other.people.get({ id: found?.id ?? 0 });
  };
  const contact = async () => (await person()).contacts.find((c) => c.id === 201);
  // Another device's change, once the window has loaded it.
  const elsewhere = async (change: () => Promise<unknown>) => {
    const loads = mock.calls.filter((c) => c.method === "people.get").length;
    await act(change);
    await waitFor(() => expect(mock.calls.filter((c) => c.method === "people.get").length).toBeGreaterThan(loads));
    await act(async () => {});
  };
  return { other, person, contact, elsewhere, calls: (m: string) => mock.calls.filter((c) => c.method === m) };
}

const pick = () => {
  const file = new File(["x"], "photo.jpg", { type: "image/jpeg" });
  fireEvent.change(within(pane()).getByLabelText("Photo file"), { target: { files: [file] } });
};
const refused = async () =>
  expect((await within(pane()).findByRole("alert")).textContent).toContain("nothing was saved");

beforeEach(() => {
  useUI.setState(useUI.getInitialState());
});

describe("a stale contact save", () => {
  it("is refused, and keeps the draft", async () => {
    const { other, contact, elsewhere } = await edit();
    type("Company", "Mine");
    await elsewhere(() => other.people.update({ id: 201, fields: { organization: "Elsewhere" } }));
    done();
    await refused();
    expect(field("Company").value).toBe("Mine");
    expect((await contact())?.organization).toBe("Elsewhere");
  });

  it("does not take back another field that changed while the editor was open", async () => {
    const { other, contact, elsewhere, calls } = await edit();
    await elsewhere(() => other.people.update({ id: 201, fields: { note: "From elsewhere" } }));
    type("Company", "Mine");
    done();
    await waitFor(() => expect(useUI.getState().peopleEditing).toBeNull());
    expect(calls("people.update").at(-1)?.params).toMatchObject({ fields: { organization: "Mine" } });
    expect(await contact()).toMatchObject({ organization: "Mine", note: "From elsewhere" });
  });

  it.each(["replaced", "removed"])("is refused for a photo that is %s here", async (how) => {
    const { other, person, elsewhere } = await edit(png("one"));
    if (how === "removed") fireEvent.click(within(pane()).getByRole("button", { name: "Remove Photo" }));
    else {
      pick();
      await waitFor(() =>
        expect(pane().querySelector(`img[src="data:${picked.contentType};base64,${picked.data}"]`)).toBeTruthy(),
      );
    }
    await elsewhere(() => other.people.setPhoto({ id: 201, photo: png("two") }));
    done();
    await refused();
    expect(await other.people.photo({ id: (await person()).id })).toEqual(png("two"));
    expect(useUI.getState().peopleEditing).toBe(201);
  });

  // The fields and the photo are 2 writes: the fields may be saved when the
  // photo is refused, and the next Done must not take them for a change
  // from elsewhere.
  it("goes on from the fields it saved when the photo was refused", async () => {
    const { other, contact, elsewhere, calls } = await edit(png("one"));
    type("Company", "Mine");
    fireEvent.click(within(pane()).getByRole("button", { name: "Remove Photo" }));
    await elsewhere(() => other.people.setPhoto({ id: 201, photo: png("two") }));
    done();
    await refused();
    expect((await contact())?.organization).toBe("Mine");
    type("Company", "Mine again");
    done();
    await waitFor(async () => expect((await contact())?.organization).toBe("Mine again"));
    expect(calls("people.update")).toHaveLength(2);
  });
});
