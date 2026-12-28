// The people domain and account collections of MockTransport: address
// books and the people in them, with maild's matching, ordering and contact
// cards (docs/specs/pim-ui.md; internal/store/people.go).
import {
  type Account,
  type Address,
  type Collection,
  type Contact,
  type ContactCard,
  type ContactFields,
  ErrorCode,
  type Event,
  type MessageSummary,
  type Occurrence,
  type Person,
  type PersonSummary,
  type Photo,
  type ServiceKind,
  type ServiceSettings,
} from "../gen/api";
import { RPCError } from "../transport";
import { NOT_HANDLED } from "./compose";
import { MockContactEdits } from "./peopleEdits";

/** MockPeopleData is the address books and people the mock serves. */
export interface MockPeopleData {
  collections: Collection[];
  people: Person[];
  /** Photos by contact ID; a person has that of their first contact with one. */
  photos?: Record<number, Photo>;
  /** Services by account ID, contacts, calendar, tasks; absent means none on. */
  services?: Record<number, ServiceSettings[]>;
}

const SERVICE_KINDS: readonly ServiceKind[] = ["contacts", "calendar", "tasks"];

/** MOCK_UNREACHABLE is a server URL the mock's discovery cannot reach. */
export const MOCK_UNREACHABLE = "https://unreachable.test/";

/** MockMail is what contact cards need from the stored mail. */
export interface MockMail {
  summary: MessageSummary;
  to: Address[];
  cc: Address[];
}

type Params = Record<string, unknown>;

// Match maild's foldPeopleText: drop combining marks only after a Latin base.
function foldPeopleText(s: string): string {
  let folded = "";
  let latin = false;
  for (const c of s.normalize("NFD")) {
    if (/\p{M}/u.test(c)) {
      if (latin) continue;
    } else {
      latin = /\p{Script=Latin}/u.test(c);
    }
    folded += c.toLowerCase();
  }
  return folded.normalize("NFC");
}

const peopleWords = (s: string): string[] => foldPeopleText(s).match(/[\p{L}\p{Nd}]+/gu) ?? [];

/** sortKey files a person by the first contact's family name, else the name. */
function sortKey(p: Person): string {
  const c = p.contacts[0];
  const family = c?.familyName.trim() ?? "";
  return foldPeopleText((family !== "" ? `${family} ${c?.givenName ?? ""}` : p.displayName).trim());
}

// Go compares UTF-8 keys bytewise, which orders them by Unicode code point.
function compareSortKeys(a: string, b: string): number {
  let i = 0;
  for (const c of a) {
    if (i === b.length) return 1;
    const diff = (c.codePointAt(0) ?? 0) - (b.codePointAt(i) ?? 0);
    if (diff !== 0) return diff;
    i += c.length;
  }
  return a.length - b.length;
}

function firstEmail(p: Person): string {
  for (const c of p.contacts) {
    const e = c.emails[0];
    if (e) return e.value.toLowerCase();
  }
  return "";
}

/** MockPeople answers account.collections and the people domain. */
export class MockPeople {
  private nextId: number;
  private readonly edits: MockContactEdits;

  constructor(
    private readonly data: MockPeopleData,
    private readonly emit: (e: Event) => void,
    private readonly mail: () => MockMail[],
    private readonly accounts: () => Account[],
    private readonly upcoming?: (email: string) => Occurrence[],
  ) {
    this.nextId = 1 + Math.max(1000, ...data.people.flatMap((p) => [p.id, ...p.contacts.map((c) => c.id)]));
    this.edits = new MockContactEdits(
      data,
      emit,
      accounts,
      () => this.nextId++,
      () => this.writableBooks(),
    );
  }

  /** dispatch answers a method of these domains, or returns NOT_HANDLED. */
  dispatch(method: string, p: Params): unknown {
    switch (method) {
      case "account.collections":
        return this.data.collections.filter(
          (c) =>
            (typeof p.accountId !== "number" || c.accountId === p.accountId) &&
            (typeof p.kind !== "string" || c.kind === p.kind),
        );
      case "people.list":
        return this.list(
          typeof p.query === "string" ? p.query : "",
          typeof p.collectionId === "number" ? p.collectionId : undefined,
        );
      case "people.get":
        return this.person(Number(p.id));
      case "people.card":
        return this.card(String(p.email ?? ""));
      case "people.senders": {
        const addresses = ((p.addresses ?? []) as string[]).map((a) => String(a).trim().toLowerCase());
        if (addresses.length > 500) throw new RPCError(ErrorCode.invalidParams, "at most 500 addresses");
        return [...new Set(addresses)].sort().flatMap((address) => {
          const person = this.byEmail(address);
          return person && this.edits.personPhoto(person) ? [{ address, personId: person.id }] : [];
        });
      }
      case "people.photo": {
        const person = this.data.people.find((each) => each.id === Number(p.id));
        const photo = person && this.edits.personPhoto(person);
        if (!photo) throw new RPCError(ErrorCode.notFound, `person photo ${Number(p.id)} does not exist`);
        return structuredClone(photo);
      }
      case "people.contactPhoto":
        return this.edits.contactPhoto(Number(p.id));
      case "people.add":
        return this.add(String(p.email ?? ""), typeof p.name === "string" ? p.name : "");
      case "people.create":
        return this.edits.create(p.fields as ContactFields, p.collectionId as number | undefined);
      case "people.update":
        return this.edits.update(Number(p.id), p.fields as ContactFields, p.shown);
      case "people.delete":
        return this.edits.delete(Number(p.id));
      case "people.setPhoto":
        return this.edits.setPhoto(Number(p.id), p.photo as Photo | undefined, p.shown);
      case "people.restore":
        return this.edits.restore(String(p.restoreId));
      case "account.services":
        return this.services(Number(p.id)).map((s) => ({ ...s }));
      case "account.setService":
        return this.setService(Number(p.id), p.service as ServiceKind, p.enabled === true, p.url);
      default:
        return NOT_HANDLED;
    }
  }

  /** authorize marks the stored services covered by the account's sign-in. */
  authorize(accountId: number): void {
    for (const service of this.services(accountId)) service.signedIn = true;
  }

  /** services are an account's three services, as maild reports them. */
  private services(accountId: number): ServiceSettings[] {
    const account = this.accounts().find((a) => a.id === accountId);
    if (!account) throw new RPCError(ErrorCode.notFound, `account ${accountId} does not exist`);
    this.data.services ??= {};
    const known = this.data.services[accountId];
    if (known) return known;
    const google = (account.kind === "gmail" || account.kind === "microsoft") && account.auth === "oauth2";
    const fresh = SERVICE_KINDS.map(
      (service): ServiceSettings => ({
        service,
        available: !((account.kind === "icloud" || account.kind === "microsoft") && service === "tasks"),
        reason:
          account.kind === "icloud" && service === "tasks"
            ? "Apple Reminders can't be reached by apps outside Apple's (since iOS 13)."
            : account.kind === "microsoft" && service === "tasks"
              ? "Microsoft To Do isn't supported yet."
              : undefined,
        enabled: false,
        url: "",
        signedIn: !google,
      }),
    );
    this.data.services[accountId] = fresh;
    return fresh;
  }

  /** setService turns a service on or off; MOCK_UNREACHABLE, and an IMAP
   * account without a URL, fail discovery as maild's would. */
  private setService(accountId: number, service: ServiceKind, enabled: boolean, url: unknown): ServiceSettings {
    const list = this.services(accountId);
    const s = list.find((x) => x.service === service) as ServiceSettings;
    if (!s.available) throw new RPCError(ErrorCode.invalidParams, `no ${service} for this account`);
    const account = this.accounts().find((a) => a.id === accountId) as Account;
    const given = typeof url === "string" && url.trim() !== "" ? url.trim() : undefined;
    if (enabled && (given === MOCK_UNREACHABLE || (!given && s.url === "" && account.kind === "imap"))) {
      throw new RPCError(ErrorCode.unavailable, `found no ${service} server for ${account.email}; enter its address`);
    }
    s.enabled = enabled;
    if (enabled) s.url = given ?? (s.url || `https://dav.${account.email.split("@")[1] ?? "test"}/`);
    this.emit({ event: "account.changed", data: { id: accountId, deleted: false } });
    return { ...s };
  }

  private list(query: string, collectionId: number | undefined): PersonSummary[] {
    // maild splits the query only at whitespace but indexes letters and digits in the contact fields.
    const q = foldPeopleText(query).match(/[^\p{White_Space}]+/gu) ?? [];
    return this.data.people
      .filter((p) => collectionId === undefined || p.contacts.some((c) => c.collectionId === collectionId))
      .filter((p) => {
        if (q.length === 0) return true;
        const ws = [p.displayName, p.organization, ...p.contacts.flatMap((c) => c.emails.map((e) => e.value))].flatMap(
          peopleWords,
        );
        return q.every((w) => ws.some((x) => x.startsWith(w)));
      })
      .map((p) => {
        const key = sortKey(p);
        return { p, key, index: /^[a-z]/.test(key) ? key.charAt(0).toUpperCase() : "#" };
      })
      .sort(
        (a, b) => Number(a.index === "#") - Number(b.index === "#") || compareSortKeys(a.key, b.key) || a.p.id - b.p.id,
      )
      .map(({ p, index }) => ({
        id: p.id,
        displayName: p.displayName,
        organization: p.organization,
        email: firstEmail(p),
        hasPhoto: p.hasPhoto,
        index,
      }));
  }

  /** emailsOf names a person and lists their addresses, lowercased; undefined for no such person. */
  emailsOf(id: number): { name: string; emails: string[] } | undefined {
    const p = this.data.people.find((x) => x.id === id);
    if (!p) return undefined;
    const emails = p.contacts.flatMap((c) => c.emails.map((e) => e.value.toLowerCase()));
    return { name: p.displayName, emails: [...new Set(emails)].sort() };
  }

  /** personOf is the person with an address, by ID and name. */
  personOf(address: string): { id: number; name: string } | undefined {
    const p = this.byEmail(address.toLowerCase());
    return p ? { id: p.id, name: p.displayName } : undefined;
  }

  private person(id: number): Person {
    const p = this.data.people.find((x) => x.id === id);
    if (!p) throw new RPCError(ErrorCode.notFound, `person ${id} does not exist`);
    return structuredClone(p);
  }

  private byEmail(email: string): Person | undefined {
    return this.data.people.find((p) => p.contacts.some((c) => c.emails.some((e) => e.value.toLowerCase() === email)));
  }

  private card(raw: string): ContactCard {
    const email = raw.trim().toLowerCase();
    if (!email.includes("@")) throw new RPCError(ErrorCode.invalidParams, "email must contain @");
    const person = this.byEmail(email);
    const mine = (a: Address) => a.address.toLowerCase() === email;
    const recent = this.mail()
      .filter((m) => mine(m.summary.from) || m.to.some(mine) || m.cc.some(mine))
      .map((m) => m.summary)
      .sort((a, b) => b.date.localeCompare(a.date))
      .slice(0, 5);
    const seen = this.mail()
      .flatMap((m) => [m.summary.from, ...m.to, ...m.cc])
      .find(mine);
    return {
      email,
      name: person?.displayName ?? seen?.name ?? "",
      person: person ? structuredClone(person) : undefined,
      recent,
      upcoming: this.upcoming?.(email) ?? [],
      canAdd: !person && this.writableBooks().length > 0,
    };
  }

  private writableBooks(): Collection[] {
    const readOnly = new Set(
      this.accounts()
        .filter((a) => a.readOnly)
        .map((a) => a.id),
    );
    return this.data.collections.filter(
      (c) => c.kind === "addressbook" && c.enabled && !c.readOnly && !readOnly.has(c.accountId),
    );
  }

  private add(raw: string, name: string): Person {
    const email = raw.trim().toLowerCase();
    if (!email.includes("@")) throw new RPCError(ErrorCode.invalidParams, "email must contain @");
    if (this.byEmail(email)) throw new RPCError(ErrorCode.conflict, `a contact for ${email} already exists`);
    const book = this.writableBooks()[0];
    if (!book) throw new RPCError(ErrorCode.notFound, "no address book can take a contact");
    const id = this.nextId++;
    const parts = name
      .trim()
      .split(/\s+/)
      .filter((w) => w !== "");
    const contact: Contact = {
      id,
      collectionId: book.id,
      accountId: book.accountId,
      displayName: name.trim() || email,
      givenName: parts.length > 1 ? parts.slice(0, -1).join(" ") : (parts[0] ?? ""),
      familyName: parts.length > 1 ? (parts[parts.length - 1] ?? "") : "",
      nickname: "",
      organization: "",
      title: "",
      emails: [{ label: "", value: email }],
      phones: [],
      addresses: [],
      urls: [],
      birthday: "",
      note: "",
      readOnly: false,
    };
    const person: Person = {
      id,
      displayName: contact.displayName,
      organization: "",
      hasPhoto: false,
      contacts: [contact],
    };
    this.data.people.push(person);
    this.emit({ event: "people.changed", data: { accountId: book.accountId } });
    return structuredClone(person);
  }
}
