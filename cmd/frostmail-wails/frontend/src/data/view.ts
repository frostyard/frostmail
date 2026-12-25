// ViewModel: one maild view as the list sees it (docs/design/desktop.md, Live mail views).
import {
  type Client,
  ErrorCode,
  type Event,
  type MessageSummary,
  type ViewDelta,
  type ViewOp,
  type ViewQuery,
  type ViewRangeParams,
} from "../rpc/gen/api";
import { RPCError } from "../rpc/transport";

/** PAGE is how many rows one view.range request asks for. */
export const PAGE = 100;
// Pages kept on either side of the requested window; farther rows are
// dropped and fetched again if they come back into view.
const KEEP_PAGES = 20;

function shiftedIndex(i: number, op: ViewOp): number {
  if (i < op.at) return i;
  if (op.op === "insert") return i + op.count;
  return i >= op.at + op.count ? i - op.count : -1;
}

/**
 * ViewModel keeps a view's count and a sparse window of rows. It opens the
 * view on construction, applies view.delta, and fetches missing rows asked
 * for with ensure. Subscribers
 * are told about every change; the version number identifies a state for
 * useSyncExternalStore.
 */
export class ViewModel {
  /** The open error, if view.open failed. */
  error: string | null = null;
  /** True once view.open answered. */
  ready = false;

  private viewId: number | null = null;
  private total = 0;
  private rows = new Map<number, MessageSummary>();
  private loading = new Set<number>();
  private generation = 0;
  private legacy = false;
  private window: [number, number] = [0, 0];
  private version = 0;
  private closed = false;
  private early: ViewDelta[] = [];
  private selectedThread: { id: number; thread: number; candidates: Set<number> } | null = null;
  private readonly listeners = new Set<(expunged: readonly number[]) => void>();
  private readonly unsubscribe: () => void;

  constructor(
    private readonly client: Client,
    readonly query: ViewQuery,
  ) {
    this.unsubscribe = client.transport.onEvent((e) => this.onEvent(e));
    void this.open();
  }

  /** count is the number of rows in the view. */
  get count(): number {
    return this.total;
  }

  /** row returns the row at index i if it is loaded. */
  row(i: number): MessageSummary | undefined {
    return this.rows.get(i);
  }

  /** indexOf returns the index of a loaded row by message ID, or -1. */
  indexOf(id: number): number {
    for (const [i, r] of this.rows) if (r.id === id) return i;
    return -1;
  }

  /** Watch a single selected representative, not an explicitly revealed message. */
  watchSelection(id: number | undefined): void {
    if (this.selectedThread?.id === id) return;
    const thread = this.query.threads && id !== undefined ? this.row(this.indexOf(id))?.threadId : undefined;
    this.selectedThread = id !== undefined && thread ? { id, thread, candidates: new Set() } : null;
  }

  /** A replacement ID, null while inserts are unresolved, or undefined if there is none. */
  replacementFor(id: number): number | null | undefined {
    const selection = this.selectedThread;
    if (selection?.id !== id || selection.candidates.size === 0) return undefined;
    for (const [i, row] of this.rows) {
      if (row.threadId === selection.thread && selection.candidates.has(i)) return row.id;
    }
    return null;
  }

  /** ensure asks for rows [start, end) and remembers them as the visible window. */
  ensure(start: number, end: number): void {
    this.window = [Math.max(0, start), Math.max(0, end)];
    if (this.viewId === null || this.closed) return;
    const last = Math.min(this.window[1], this.total);
    for (let p = Math.floor(this.window[0] / PAGE); p * PAGE < last; p++) {
      if (!this.loading.has(p) && !this.pageLoaded(p)) void this.fetchPage(p);
    }
  }

  /** subscribe registers a change listener; it returns the unsubscribe function. */
  subscribe = (fn: (expunged: readonly number[]) => void): (() => void) => {
    this.listeners.add(fn);
    return () => this.listeners.delete(fn);
  };

  /** getVersion identifies the current state. */
  getVersion = (): number => this.version;

  /** close closes the view in maild and stops listening. */
  close(): void {
    if (this.closed) return;
    this.closed = true;
    this.unsubscribe();
    this.listeners.clear();
    if (this.viewId !== null) void this.client.view.close({ id: this.viewId }).catch(() => {});
  }

  private async open(): Promise<void> {
    try {
      const info = await this.client.view.open({ query: this.query });
      if (this.closed) {
        void this.client.view.close({ id: info.id }).catch(() => {});
        return;
      }
      this.viewId = info.id;
      this.total = info.count;
      this.ready = true;
      for (const d of this.early) if (d.id === info.id) this.applyDelta(d);
      this.early = [];
      this.notify();
      this.ensure(...this.window);
    } catch (err) {
      this.error = err instanceof Error ? err.message : String(err);
      this.notify();
    }
  }

  private onEvent(e: Event): void {
    if (this.closed) return;
    if (e.event === "view.delta") {
      // A delta can overtake the view.open reply; keep it until the ID is known.
      if (this.viewId === null) this.early.push(e.data);
      else if (e.data.id === this.viewId) this.applyDelta(e.data);
    } else if (this.legacy && e.event === "message.changed") {
      void this.refreshLegacy(e.data.ids);
    }
  }

  private applyDelta(d: ViewDelta): void {
    this.generation++;
    const selection = this.selectedThread;
    const track = d.ops.length > 0 && selection && (selection.candidates.size > 0 || this.indexOf(selection.id) >= 0);
    for (const op of d.ops) {
      const next = new Map<number, MessageSummary>();
      for (const [i, row] of this.rows) {
        const at = shiftedIndex(i, op);
        if (at >= 0) next.set(at, row);
      }
      this.rows = next;
    }
    if (track) {
      if (this.indexOf(selection.id) >= 0) selection.candidates.clear();
      else {
        for (const op of d.ops) {
          const candidates = new Set<number>();
          for (const i of selection.candidates) {
            const at = shiftedIndex(i, op);
            if (at >= 0) candidates.add(at);
          }
          // Only inserted rows can replace a vanished representative.
          if (op.op === "insert") for (let i = op.at; i < op.at + op.count; i++) candidates.add(i);
          selection.candidates = candidates;
        }
      }
    }
    if (d.rows?.length) this.replaceRows(d.rows);
    this.total = d.count;
    // Replies to requests sent before this delta carry stale indices; they
    // are dropped by the generation check, so ask again.
    this.loading.clear();
    this.notify(d.expunged);
    this.ensure(...this.window);
    this.fetchSelectionPage();
  }

  private fetchSelectionPage(): void {
    const selection = this.selectedThread;
    if (this.closed || !selection || this.replacementFor(selection.id) !== null) return;
    const i = selection.candidates.values().next().value;
    if (i === undefined) return;
    const p = Math.floor(i / PAGE);
    // Look even outside the visible window, one candidate page at a time.
    if (!this.loading.has(p)) void this.fetchPage(p);
  }

  private async fetchPage(p: number): Promise<void> {
    const id = this.viewId;
    if (id === null) return;
    const gen = this.generation;
    this.loading.add(p);
    try {
      const rows = await this.range({ id, start: p * PAGE, end: (p + 1) * PAGE });
      if (this.closed || gen !== this.generation) return;
      this.loading.delete(p);
      const selection = this.selectedThread;
      rows.forEach((r, i) => {
        // An expunged message can be missing before the structural delta.
        // Never compact a live range into that missing row's index.
        const at = r.viewIndex ?? p * PAGE + i;
        this.rows.set(at, r);
        if (selection?.id === r.id) selection.candidates.clear();
        else if (selection && r.threadId !== selection.thread) selection.candidates.delete(at);
      });
      this.evict();
      this.notify();
      // A short reply leaves a hole to be resolved by the next delta, not
      // by repeatedly requesting the same page or selecting a neighbour.
      if (rows.length === Math.min(PAGE, this.total - p * PAGE)) this.fetchSelectionPage();
    } catch {
      if (gen === this.generation) this.loading.delete(p);
    }
  }

  private async range(params: ViewRangeParams): Promise<MessageSummary[]> {
    if (!this.legacy) {
      try {
        return await this.client.view.range({ ...params, live: true });
      } catch (err) {
        if (!(err instanceof RPCError) || err.code !== ErrorCode.invalidParams) throw err;
        // An older maild rejects the new optional parameter.
        this.legacy = true;
      }
    }
    const rows = await this.client.view.range(params);
    // The old server cannot keep conversation counts current. Draw and
    // refresh the representative's own flags, as the old client did.
    return rows.map((row) => ({ ...row, threadUnread: undefined }));
  }

  private async refreshLegacy(ids: number[]): Promise<void> {
    const wanted = new Set(ids);
    const hit = [...this.rows.values()].filter((row) => wanted.has(row.id)).map((row) => row.id);
    if (hit.length === 0) return;
    try {
      const rows = await this.client.message.summaries({ ids: hit });
      if (!this.closed && this.replaceRows(rows)) this.notify();
    } catch {
      // Keep the cached rows until the next successful refresh.
    }
  }

  private replaceRows(rows: MessageSummary[]): boolean {
    const fresh = new Map(rows.map((row) => [row.id, row]));
    let changed = false;
    for (const [i, row] of this.rows) {
      const update = fresh.get(row.id);
      if (update) {
        this.rows.set(i, update);
        changed = true;
      }
    }
    return changed;
  }

  private pageLoaded(p: number): boolean {
    const end = Math.min((p + 1) * PAGE, this.total);
    for (let i = p * PAGE; i < end; i++) if (!this.rows.has(i)) return false;
    return true;
  }

  private evict(): void {
    const lo = (Math.floor(this.window[0] / PAGE) - KEEP_PAGES) * PAGE;
    const hi = (Math.ceil(this.window[1] / PAGE) + KEEP_PAGES) * PAGE;
    const selection = this.selectedThread;
    for (const [i, row] of this.rows) {
      // Keep the selected representative and its replacement even if the
      // reply landed in an offscreen page.
      if (selection && (row.id === selection.id || (selection.candidates.has(i) && row.threadId === selection.thread)))
        continue;
      if (i < lo || i >= hi) this.rows.delete(i);
    }
  }

  private notify(expunged: readonly number[] = []): void {
    this.version++;
    for (const fn of this.listeners) fn(expunged);
  }
}
