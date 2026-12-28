import { describe, expect, it } from "vitest";

import { Client } from "../gen/api";
import { BOOKS, mockData } from "./fixture";
import { MockTransport } from "./mock";

function client() {
  const mock = new MockTransport(mockData({ inbox: 5, now: new Date("2026-10-08T12:00:00Z") }));
  return { mock, c: new Client(mock) };
}

describe("MockTransport people", () => {
  it("lists people by family name, filed by letter", async () => {
    const { c } = client();
    const list = await c.people.list({});
    expect(list.map((p) => p.index).join("")).toBe("GHKLMNORSTV#");
    expect(list[0]?.displayName).toBe("Farah Garcia");
    expect(list.at(-1)?.displayName).toBe("42 Club");
    expect((await c.people.list({ query: "north" })).map((p) => p.displayName)).toEqual(["Farah Garcia", "Ann Smith"]);
    expect((await c.people.list({ collectionId: BOOKS.shared })).map((p) => p.displayName)).toEqual(["Elif Tanaka"]);
  });

  it("files people by their folded family name, using ID to break ties", async () => {
    const { c } = client();
    const sofia = await c.people.add({ email: "sofia@example.test", name: "Sofía Álvarez" });
    const avila = await c.people.add({ email: "alvaro@example.test", name: "A\u0301lvaro A\u0301vila" });
    const plain = await c.people.add({ email: "sofia2@example.test", name: "Sofia Alvarez" });
    const greek = await c.people.add({ email: "delta@example.test", name: "Δέλτα" });
    const list = await c.people.list({});
    expect(list.slice(0, 3).map(({ id, displayName, index }) => [id, displayName, index])).toEqual([
      [sofia.id, "Sofía Álvarez", "A"],
      [plain.id, "Sofia Alvarez", "A"],
      [avila.id, "A\u0301lvaro A\u0301vila", "A"],
    ]);
    expect(list.slice(-2).map(({ displayName, index }) => [displayName, index])).toEqual([
      ["42 Club", "#"],
      [greek.displayName, "#"],
    ]);
  });

  it("matches folded word prefixes in names, organizations, and emails", async () => {
    const { c } = client();
    await c.people.create({
      fields: {
        givenName: "Sofía",
        familyName: "Álvarez",
        organization: "École",
        emails: [{ label: "", value: "sofia@café.test" }],
      },
    });
    const avila = await c.people.add({ email: "alvaro@example.test", name: "A\u0301lvaro A\u0301vila" });
    const greek = await c.people.add({ email: "delta@example.test", name: "Δέλτα" });
    for (const query of ["alvarez", "A\u0301LVAREZ sofi", "Álv ECO cafe"]) {
      expect((await c.people.list({ query })).map((p) => p.displayName)).toEqual(["Sofía Álvarez"]);
    }
    expect((await c.people.list({ query: "avila" })).map((p) => p.id)).toEqual([avila.id]);
    expect((await c.people.list({ query: "ΔΈΛ" })).map((p) => p.id)).toEqual([greek.id]);
    for (const query of ["alvarez missing", "sofia@cafe", "ΔΕΛ"]) {
      expect(await c.people.list({ query })).toEqual([]);
    }
  });

  it("answers contact cards for people and strangers", async () => {
    const { c } = client();
    const ann = await c.people.card({ email: "Ann.Smith@northwind.test" });
    expect(ann.person?.displayName).toBe("Ann Smith");
    expect(ann.recent.length).toBeGreaterThan(0);
    expect(ann.canAdd).toBe(false);
    const stranger = await c.people.card({ email: "nobody@example.test" });
    expect(stranger.person).toBeUndefined();
    expect(stranger.canAdd).toBe(true);
  });

  it("adds a contact and announces it", async () => {
    const { mock, c } = client();
    const events: string[] = [];
    mock.onEvent((e) => events.push(e.event));
    const p = await c.people.add({ email: "New@Example.test", name: "New Person" });
    expect(p.contacts[0]?.familyName).toBe("Person");
    await Promise.resolve();
    expect(events).toContain("people.changed");
    await expect(c.people.add({ email: "new@example.test" })).rejects.toThrow();
  });
});
