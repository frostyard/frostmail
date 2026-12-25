import { describe, expect, it } from "vitest";

import { Client, ErrorCode, type Event, type MessageSummary, type ViewRangeParams } from "../rpc/gen/api";
import { FIXTURE, mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { RPCError, type Transport } from "../rpc/transport";
import { ViewModel } from "./view";

const settle = () => new Promise((r) => setTimeout(r, 0));

function setup(inbox = 60) {
  const mock = new MockTransport(mockData({ inbox, now: new Date("2026-10-07T12:00:00Z") }));
  return { mock, client: new Client(mock) };
}

describe("ViewModel with MockTransport", () => {
  it("opens the view and loads the requested window", async () => {
    const { client } = setup(250);
    const vm = new ViewModel(client, { mailboxId: FIXTURE.inbox });
    vm.ensure(0, 30);
    await settle();
    await settle();
    expect(vm.ready).toBe(true);
    expect(vm.count).toBe(250);
    expect(vm.row(0)).toBeDefined();
    expect(vm.row(99)).toBeDefined();
    expect(vm.row(100)).toBeUndefined();
    vm.ensure(180, 220);
    await settle();
    expect(vm.row(150)).toBeDefined();
    expect(vm.row(249)).toBeDefined();
  });

  it("shifts rows on inserts and fetches the new row", async () => {
    const { mock, client } = setup();
    const vm = new ViewModel(client, { mailboxId: FIXTURE.inbox });
    vm.ensure(0, 20);
    await settle();
    await settle();
    const first = vm.row(0);
    const copy = mock.message(first?.id ?? 0);
    if (!first || !copy) throw new Error("no first row");
    const fresh: MessageSummary = { ...first, id: 9999, subject: "Brand new", date: "2026-10-07T12:00:00Z" };
    mock.add([{ ...copy, summary: fresh }]);
    await settle();
    await settle();
    expect(vm.count).toBe(61);
    expect(vm.row(0)?.subject).toBe("Brand new");
    expect(vm.row(1)?.id).toBe(first.id);
  });

  it("updates cached flags outside the requested window without refetching", async () => {
    const { mock, client } = setup(250);
    const vm = new ViewModel(client, { mailboxId: FIXTURE.inbox });
    vm.ensure(0, 20);
    await settle();
    await settle();
    const row = vm.row(2);
    if (!row) throw new Error("no row");
    vm.ensure(150, 180);
    await settle();
    const before = mock.calls.length;
    await client.message.setFlags({ ids: [row.id], changes: { flagColor: 4 } });
    await settle();
    await settle();
    expect(vm.row(vm.indexOf(row.id))?.flags.flagColor).toBe(4);
    expect(mock.calls.slice(before).map((c) => c.method)).toEqual(["message.setFlags"]);
  });

  it("removes rows and closes the view on close", async () => {
    const { mock, client } = setup();
    const vm = new ViewModel(client, { mailboxId: FIXTURE.inbox });
    vm.ensure(0, 20);
    await settle();
    await settle();
    const gone = vm.row(0)?.id ?? 0;
    mock.remove([gone]);
    await settle();
    await settle();
    expect(vm.count).toBe(59);
    expect(vm.indexOf(gone)).toBe(-1);
    vm.close();
    await settle();
    expect(mock.calls.some((c) => c.method === "view.close")).toBe(true);
  });
});

it("loads plain ranges and refreshes offscreen flags if older maild rejects live ranges", async () => {
  const attempts: ViewRangeParams[] = [];
  class OlderMaild extends MockTransport {
    override call<T>(method: string, params: unknown): Promise<T> {
      if (method === "view.range") {
        const range = params as ViewRangeParams;
        attempts.push(range);
        if (range.live)
          return Promise.reject(new RPCError(ErrorCode.invalidParams, 'unknown object member name "live"'));
      }
      return super.call(method, params);
    }
  }
  const mock = new OlderMaild(mockData({ inbox: 250, now: new Date("2026-10-07T12:00:00Z") }));
  const client = new Client(mock);
  const vm = new ViewModel(client, { mailboxId: FIXTURE.inbox, threads: true });
  vm.ensure(0, 20);
  await settle();
  const first = vm.row(0);
  expect(first).toBeDefined();
  if (!first) throw new Error("no fallback rows");
  expect(first.threadUnread).toBeUndefined();
  expect(attempts).toEqual([
    { id: attempts[0]?.id, start: 0, end: 100, live: true },
    { id: attempts[0]?.id, start: 0, end: 100 },
  ]);
  vm.ensure(130, 170);
  await settle();
  expect(vm.row(150)).toBeDefined();
  expect(attempts.at(-1)).toEqual({ id: attempts[0]?.id, start: 100, end: 200 });
  const before = mock.calls.length;
  await client.message.setFlags({ ids: [first.id], changes: { flagColor: 4 } });
  await settle();
  expect(vm.row(0)?.flags.flagColor).toBe(4);
  expect(mock.calls.slice(before)).toEqual([
    { method: "message.setFlags", params: { ids: [first.id], changes: { flagColor: 4 } } },
    { method: "message.summaries", params: { ids: [first.id] } },
  ]);
  vm.close();
});

// A transport whose replies the test releases by hand.
class ManualTransport implements Transport {
  readonly pending: { method: string; params: unknown; resolve: (v: unknown) => void }[] = [];
  private handler: ((e: Event) => void) | null = null;
  call<T>(method: string, params: unknown): Promise<T> {
    return new Promise<T>((resolve) => {
      this.pending.push({ method, params, resolve: resolve as (v: unknown) => void });
    });
  }
  onEvent(h: (e: Event) => void) {
    this.handler = h;
    return () => {};
  }
  onClose() {
    return () => {};
  }
  send(e: Event) {
    this.handler?.(e);
  }
  take(method: string) {
    const i = this.pending.findIndex((p) => p.method === method);
    const [p] = this.pending.splice(i, 1);
    if (!p) throw new Error(`no pending ${method}`);
    return p;
  }
}

const row = (id: number) => ({ id, subject: `m${id}` }) as MessageSummary;

describe("ViewModel ordering", () => {
  it("drops a range reply that a delta overtook, and asks again", async () => {
    const t = new ManualTransport();
    const vm = new ViewModel(new Client(t), {});
    vm.ensure(0, 10);
    t.take("view.open").resolve({ id: 7, count: 3 });
    await settle();
    const stale = t.take("view.range");
    t.send({ event: "view.delta", data: { id: 7, count: 4, ops: [{ op: "insert", at: 0, count: 1 }] } });
    stale.resolve([row(1), row(2), row(3)]);
    await settle();
    expect(vm.row(0)).toBeUndefined();
    t.take("view.range").resolve([row(4), row(1), row(2), row(3)]);
    await settle();
    expect([0, 1, 2, 3].map((i) => vm.row(i)?.id)).toEqual([4, 1, 2, 3]);
  });

  it("looks for a replacement outside the loaded window and drops overtaken replies", async () => {
    const t = new ManualTransport();
    const vm = new ViewModel(new Client(t), { threads: true });
    vm.ensure(0, 10);
    t.take("view.open").resolve({ id: 7, count: 205 });
    await settle();
    const firstPage = Array.from({ length: 100 }, (_, i) => ({ ...row(i + 1), threadId: i + 1 }));
    t.take("view.range").resolve(firstPage);
    await settle();
    vm.watchSelection(2);

    const moveRepresentative = (at: number, arrivals?: { previousId: number; id: number; index: number }[]) =>
      t.send({
        event: "view.delta",
        data: {
          id: 7,
          count: 205,
          ops: [
            { op: "remove", at, count: 1 },
            { op: "insert", at: 201, count: 1 },
          ],
          arrivals,
        },
      });
    const fillVisible = () => {
      const page = t.take("view.range");
      expect(page.params).toMatchObject({ start: 0 });
      page.resolve([...firstPage.slice(0, 1), ...firstPage.slice(2), row(101)]);
    };
    moveRepresentative(1, [{ previousId: 2, id: 206, index: 201 }]);
    expect(vm.replacementFor(2)).toBeNull();
    fillVisible();
    const stale = t.take("view.range");
    expect(stale.params).toMatchObject({ start: 200 });
    await settle();
    expect(vm.replacementFor(2)).toBeNull();

    moveRepresentative(201, [{ previousId: 206, id: 207, index: 201 }]);
    stale.resolve([{ ...row(206), threadId: 2, viewIndex: 201 }]);
    await settle();
    expect(vm.replacementFor(2)).toBeNull();
    const current = t.take("view.range");
    expect(current.params).toMatchObject({ start: 200 });
    const tail = [201, 207, 203, 204, 205].map((id, i) => ({ ...row(id), threadId: id, viewIndex: 200 + i }));
    current.resolve(tail.map((r) => (r.id === 207 ? { ...r, threadId: 2 } : r)));
    await settle();
    expect(vm.replacementFor(2)).toBe(207);

    // No arrival: a departure must not page in an older representative.
    vm.watchSelection(207);
    moveRepresentative(201);
    expect(vm.replacementFor(207)).toBeUndefined();
    expect(t.pending).toEqual([]);
    vm.close();
  });

  it("applies a delta that arrived before the view.open reply", async () => {
    const t = new ManualTransport();
    const vm = new ViewModel(new Client(t), {});
    vm.ensure(0, 10);
    const open = t.take("view.open");
    t.send({ event: "view.delta", data: { id: 3, count: 1, ops: [{ op: "remove", at: 1, count: 1 }] } });
    open.resolve({ id: 3, count: 2 });
    await settle();
    expect(vm.count).toBe(1);
  });
});

describe("live rows during paging", () => {
  it("keeps snapshot indices in a short range before the expunge delta", async () => {
    const t = new ManualTransport();
    const vm = new ViewModel(new Client(t), {});
    vm.ensure(0, 10);
    t.take("view.open").resolve({ id: 7, count: 3 });
    await settle();
    t.send({ event: "message.removed", data: { accountId: 1, ids: [1] } });
    t.take("view.range").resolve([
      { ...row(2), viewIndex: 1 },
      { ...row(3), viewIndex: 2 },
    ]);
    await settle();
    expect([0, 1, 2].map((i) => vm.row(i)?.id)).toEqual([undefined, 2, 3]);
    t.send({ event: "view.delta", data: { id: 7, count: 2, ops: [{ op: "remove", at: 0, count: 1 }], expunged: [1] } });
    expect([0, 1].map((i) => vm.row(i)?.id)).toEqual([2, 3]);
    expect(t.pending).toHaveLength(0);
  });

  it.each([true, false])(
    "fills the newly visible partial page around a row update (scroll first: %s)",
    async (scrollFirst) => {
      const t = new ManualTransport();
      const vm = new ViewModel(new Client(t), { threads: true });
      vm.ensure(0, 5);
      t.take("view.open").resolve({ id: 7, count: 211 });
      await settle();
      t.take("view.range").resolve(Array.from({ length: 100 }, (_, i) => ({ ...row(i + 1), threadUnread: 1 })));
      await settle();
      t.send({ event: "view.delta", data: { id: 7, count: 212, ops: [{ op: "insert", at: 0, count: 1 }] } });
      const firstPage = t.take("view.range");
      if (scrollFirst) vm.ensure(100, 150);
      const stale = scrollFirst ? t.take("view.range") : undefined;
      t.send({ event: "view.delta", data: { id: 7, count: 212, ops: [], rows: [{ ...row(100), threadUnread: 0 }] } });
      expect(vm.row(100)?.threadUnread).toBe(0);
      if (!scrollFirst) {
        t.take("view.range"); // first page retry, still contains a hole
        vm.ensure(100, 150);
      }
      firstPage.resolve([]);
      stale?.resolve(Array.from({ length: 100 }, (_, i) => ({ ...row(i + 100), threadUnread: 1 })));
      await settle();
      expect(vm.row(100)?.threadUnread).toBe(0);
      expect(vm.row(101)).toBeUndefined();
      const retry = t.take("view.range");
      expect(retry.params).toMatchObject({ start: 100, end: 200 });
      retry.resolve(Array.from({ length: 100 }, (_, i) => ({ ...row(i + 100), threadUnread: 0 })));
      await settle();
      expect(vm.row(100)?.threadUnread).toBe(0);
      expect(vm.row(101)?.id).toBe(101);
      expect(vm.row(149)?.id).toBe(149);
    },
  );
});
