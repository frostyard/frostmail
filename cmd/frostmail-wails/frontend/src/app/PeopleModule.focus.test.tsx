// Screen-reader focus for the Contacts list (frostyard/frostmail#200): the
// listbox names the selected row, each row has its ID and its place, and a
// selected row outside the virtualized view is mounted so Orca can read it.
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it } from "vitest";
import { Session } from "../data/session";
import { useUI } from "../data/stores";
import { personRowId } from "../features/people/PersonRow";
import { Client, type Person } from "../rpc/gen/api";
import { BOOKS, FIXTURE, mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { MainWindow } from "./MainWindow";

const now = new Date("2026-10-08T12:00:00Z");

async function setup(data = mockData({ inbox: 5, now })) {
  localStorage.clear();
  useUI.setState(useUI.getInitialState());
  const mock = new MockTransport(data);
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>connecting</div>}>
      <MainWindow />
    </Session>,
  );
  await screen.findByRole("tree", { name: "Mailboxes" });
  fireEvent.keyDown(window, { key: "3", ctrlKey: true });
  await screen.findByRole("tree", { name: "Address Books" });
  const contacts = await screen.findByRole("listbox", { name: "Contacts" });
  return { mock, contacts };
}

function extraPerson(index: number): Person {
  const givenName = `Zed${String(index).padStart(3, "0")}`;
  const displayName = `${givenName} Zzz`;
  return {
    id: 5000 + index,
    displayName,
    organization: "",
    hasPhoto: false,
    contacts: [
      {
        id: 6000 + index,
        collectionId: BOOKS.contacts,
        accountId: FIXTURE.accountId,
        displayName,
        givenName,
        familyName: "Zzz",
        nickname: "",
        organization: "",
        title: "",
        emails: [{ label: "", value: `zed${index}@zzz.test` }],
        phones: [],
        addresses: [],
        urls: [],
        birthday: "",
        note: "",
        readOnly: false,
      },
    ],
  };
}

beforeEach(() => {
  localStorage.clear();
  useUI.setState(useUI.getInitialState());
});

describe("the Contacts listbox and screen readers", () => {
  it("names the selected contact and its place, by the pointer and by the keyboard", async () => {
    const { contacts } = await setup();
    const ann = await within(contacts).findByRole("option", { name: /Ann Smith/ });
    expect(contacts.getAttribute("aria-activedescendant")).toBeNull();
    const id = Number(ann.getAttribute("data-person-id"));
    const options = within(contacts).getAllByRole("option");
    const place = options.indexOf(ann) + 1;
    expect(place).toBeGreaterThan(0);

    fireEvent.click(ann);
    expect(contacts.getAttribute("aria-activedescendant")).toBe(personRowId(id));
    const active = document.getElementById(personRowId(id));
    expect(active).toBe(ann);
    expect(ann.getAttribute("aria-selected")).toBe("true");
    expect(ann.getAttribute("aria-posinset")).toBe(String(place));
    expect(ann.getAttribute("aria-setsize")).toBe(String(options.length));
    expect(document.activeElement).toBe(contacts);

    fireEvent.keyDown(contacts, { key: "ArrowDown" });
    const next = options[place];
    expect(next).toBeTruthy();
    const nextId = Number(next?.getAttribute("data-person-id"));
    expect(contacts.getAttribute("aria-activedescendant")).toBe(personRowId(nextId));
    expect(document.getElementById(personRowId(nextId))).toBe(next);
    expect(next?.getAttribute("aria-selected")).toBe("true");
    expect(next?.getAttribute("aria-posinset")).toBe(String(place + 1));
    expect(ann.getAttribute("aria-selected")).toBe("false");
  });

  it("keeps no active descendant on an empty list or when the search finds nothing", async () => {
    const data = mockData({ inbox: 1, now });
    data.pim = { ...data.pim, collections: data.pim?.collections ?? [], people: [] };
    const { contacts } = await setup(data);
    expect(within(contacts).getByText("No Contacts")).toBeTruthy();
    expect(within(contacts).queryAllByRole("option")).toEqual([]);
    expect(contacts.getAttribute("aria-activedescendant")).toBeNull();
  });

  it("drops the active descendant when a search has no results", async () => {
    const user = userEvent.setup();
    const { contacts } = await setup();
    fireEvent.click(await within(contacts).findByRole("option", { name: /Ann Smith/ }));
    await waitFor(() => expect(contacts.getAttribute("aria-activedescendant")).not.toBeNull());
    await user.type(screen.getByPlaceholderText("Search Contacts"), "zzzzzz");
    await within(contacts).findByText("No Results");
    await waitFor(() => expect(within(contacts).queryAllByRole("option")).toEqual([]));
    expect(contacts.getAttribute("aria-activedescendant")).toBeNull();
  });

  it("mounts the selected row for a contact far down a long list", async () => {
    const data = mockData({ inbox: 1, now });
    for (let i = 0; i < 120; i++) data.pim?.people.push(extraPerson(i));
    const { mock, contacts } = await setup(data);
    const people = await new Client(mock).people.list({});
    const last = people.at(-1);
    if (!last) throw new Error("no people");
    expect(people.length).toBeGreaterThan(100);
    await within(contacts).findAllByRole("option");
    expect(document.getElementById(personRowId(last.id))).toBeNull();

    contacts.focus();
    fireEvent.keyDown(contacts, { key: "End" });
    await waitFor(() => expect(useUI.getState().peopleSelected).toBe(last.id));
    expect(contacts.getAttribute("aria-activedescendant")).toBe(personRowId(last.id));
    const row = document.getElementById(personRowId(last.id));
    expect(row).not.toBeNull();
    expect(row?.getAttribute("role")).toBe("option");
    expect(row?.getAttribute("aria-selected")).toBe("true");
    expect(row?.getAttribute("aria-posinset")).toBe(String(people.length));
    expect(row?.getAttribute("aria-setsize")).toBe(String(people.length));
  });
});
