// A save over a field that changed elsewhere since the editor opened is
// refused, and the draft stays (docs/design/calendar-write-states.md, PR 3).
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { Session } from "../data/session";
import { useUI } from "../data/stores";
import { Client, type Contact } from "../rpc/gen/api";
import { mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { MainWindow } from "./MainWindow";
import { NARROW } from "./narrow";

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

async function edit(photo?: ReturnType<typeof png>, card = 201, holdPhoto = false, unshown?: string) {
  const data = mockData({ inbox: 5, now: new Date("2026-10-08T12:00:00Z") });
  const ann = data.pim?.people.find((p) => p.id === 201);
  if (unshown && ann?.contacts[0]) ann.contacts[0].unshown = unshown;
  // Ann has a second card, whose photo is not the one shown for her.
  if (card !== 201) ann?.contacts.push({ ...(ann.contacts[0] as Contact), id: card });
  const mock = new MockTransport(data);
  const other = new Client(mock);
  // Holds the next answer to a method until reply runs. A change made by
  // then comes before maild reads that answer, so its own takes the place.
  const hold = (method: string, then: () => Promise<unknown> = async () => {}) => {
    const call = mock.call.bind(mock);
    let reply = () => {};
    const held = new Promise<void>((resolve) => {
      reply = resolve;
    });
    const spy = vi.spyOn(mock, "call");
    spy.mockImplementation(async <T,>(name: string, params: unknown) => {
      const answer = await call<T>(name, params);
      if (name !== method) return answer;
      spy.mockRestore();
      const read = (await then()) as T | undefined;
      await held;
      return read ?? answer;
    });
    return () => act(async () => reply());
  };
  if (photo) await other.people.setPhoto({ id: card, photo });
  if (card !== 201) await other.people.setPhoto({ id: 201, photo: png("first") });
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
  const loading = holdPhoto ? hold("people.contactPhoto") : undefined;
  fireEvent.click(within(pane()).getAllByRole("button", { name: "Edit Contact" }).at(-1) as HTMLElement);
  if (photo && !loading) await within(pane()).findByRole("button", { name: "Remove Photo" });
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
  return {
    other,
    person,
    contact,
    elsewhere,
    hold,
    loading,
    calls: (m: string) => mock.calls.filter((c) => c.method === m),
  };
}

const pick = () => {
  const file = new File(["x"], "photo.jpg", { type: "image/jpeg" });
  fireEvent.change(within(pane()).getByLabelText("Photo file"), { target: { files: [file] } });
};
const refused = async () => expect((await within(pane()).findByRole("alert")).textContent).toContain("changed nothing");

const shows = (photo: { contentType: string; data: string }) =>
  waitFor(() => expect(pane().querySelector(`img[src="data:${photo.contentType};base64,${photo.data}"]`)).toBeTruthy());

beforeEach(() => {
  useUI.setState(useUI.getInitialState());
});

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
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

  it("keeps the refused draft and its original values when the window changes width", async () => {
    const matchMedia = window.matchMedia.bind(window);
    const query = Object.assign(new EventTarget(), { matches: false });
    vi.stubGlobal("matchMedia", (media: string) => (media === NARROW ? query : matchMedia(media)));
    const resize = (narrow: boolean) => {
      query.matches = narrow;
      act(() => query.dispatchEvent(new Event("change")));
      expect(Boolean(pane().closest('[data-narrow-pane="person"]'))).toBe(narrow);
    };

    const { other, contact, elsewhere } = await edit();
    type("Company", "Mine");
    await elsewhere(() => other.people.update({ id: 201, fields: { organization: "Elsewhere" } }));
    done();
    await refused();

    for (const narrow of [true, false]) {
      resize(narrow);
      expect(field("Company").value).toBe("Mine");
      expect(within(pane()).getByRole("alert").textContent).toContain("changed nothing");
    }
    done();
    await refused();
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
      await shows(picked);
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
    // The message must not deny what was saved.
    const alert = () => within(pane()).getByRole("alert").textContent;
    expect(alert()).toMatch(/^The contact was saved, but not its photo: the photo of this contact changed/);
    expect((await contact())?.organization).toBe("Mine");
    done(); // the photo alone
    await waitFor(() => expect(alert()).toMatch(/^the photo of this contact changed/));
    type("Company", "Mine again");
    done();
    await waitFor(async () => expect((await contact())?.organization).toBe("Mine again"));
    expect(calls("people.update")).toHaveLength(2);
  });

  it("sends back what the contact has that it cannot show", async () => {
    const { calls } = await edit(undefined, 201, false, "NOTE:12ab");
    type("Company", "Mine");
    done();
    await waitFor(() => expect(useUI.getState().peopleEditing).toBeNull());
    expect(calls("people.update").at(-1)?.params).toMatchObject({ shown: {}, unshown: "NOTE:12ab" });
  });

  it("does not write over a change that came with the answer to its own save", async () => {
    const { other, contact, elsewhere, calls, hold } = await edit(png("one"));
    type("Company", "Mine");
    fireEvent.click(within(pane()).getByRole("button", { name: "Remove Photo" }));
    await elsewhere(() => other.people.setPhoto({ id: 201, photo: png("two") }));
    const real = calls("people.update").length;
    const reply = hold("people.update", () => other.people.update({ id: 201, fields: { organization: "Elsewhere" } }));
    done();
    await reply();
    await refused();
    done();
    await waitFor(() =>
      expect(calls("people.setPhoto").filter((c) => "shown" in (c.params as object))).toHaveLength(2),
    );
    await refused();
    expect((await contact())?.organization).toBe("Elsewhere");
    type("Company", "Mine again");
    done();
    await waitFor(() => expect(calls("people.update")).toHaveLength(real + 3));
    await refused();
    expect((await contact())?.organization).toBe("Elsewhere");
    expect(field("Company").value).toBe("Mine again");
  });

  it("shows and guards the photo of the card that is edited, not the person's", async () => {
    const { other, elsewhere } = await edit(png("second"), 900);
    await shows(png("second"));
    pick();
    await shows(picked);
    await elsewhere(() => other.people.setPhoto({ id: 900, photo: png("newer") }));
    done();
    await refused();
    expect(await other.people.contactPhoto({ id: 900 })).toEqual({ photo: png("newer") });
    expect(await other.people.contactPhoto({ id: 201 })).toEqual({ photo: png("first") });
  });

  it("takes no photo before it shows the one there is", async () => {
    const { calls, loading } = await edit(png("one"), 201, true);
    expect(within(pane()).getByRole("button", { name: "Change Photo" })).toHaveProperty("disabled", true);
    pick();
    await act(async () => {});
    expect(within(pane()).queryByRole("button", { name: "Remove Photo" })).toBeNull();
    await loading?.();
    await shows(png("one"));
    pick();
    await shows(picked);
    done();
    await waitFor(() => expect(useUI.getState().peopleEditing).toBeNull());
    expect(calls("people.setPhoto").at(-1)?.params).toEqual({ id: 201, photo: picked, shown: { photo: png("one") } });
  });

  it("is refused for a second pick after a photo that came unseen", async () => {
    const { other, elsewhere } = await edit(png("one"));
    pick();
    await shows(picked);
    await elsewhere(() => other.people.setPhoto({ id: 201, photo: png("two") }));
    pick();
    await act(async () => {});
    done();
    await refused();
    expect(await other.people.contactPhoto({ id: 201 })).toEqual({ photo: png("two") });
  });
});
