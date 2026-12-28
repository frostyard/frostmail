import { useCallback, useEffect, useId, useRef, useState } from "react";
import { useClient } from "../data/session";
import type { Client, KeptCopy } from "../rpc/gen/api";
import { isDesktop } from "../shell/core";
import { save } from "../shell/dialog";

const KINDS = {
  event: { untitled: "an event with no title", place: "calendar", ext: "ics", filter: "iCalendar File" },
  contact: { untitled: "a contact with no name", place: "contacts", ext: "vcf", filter: "vCard File" },
  task: { untitled: "a task with no title", place: "tasks", ext: "ics", filter: "iCalendar File" },
} as const;

/** keptText says what may not be saved, and once maild gave it up where to look. */
export function keptText(copy: KeptCopy): string {
  const { untitled, place } = KINDS[copy.kind];
  const { change = "create" } = copy; // an older maild sends only creations
  const title = copy.title.trim();
  // A delete with no title may be of an item that had one.
  const item = title ? `“${title}”` : change === "delete" ? untitled.replace(/ with .*/, "") : untitled;
  const what = {
    create: `${item} was saved`,
    edit: `the change to ${item} was saved`,
    delete: `${item} was deleted`,
  }[change];
  if (copy.waiting) return `Frostmail hasn't confirmed yet that ${what}. The change is still waiting.`;
  const again = change === "create" ? " before adding it again" : "";
  return `Frostmail couldn't confirm that ${what}. Check your ${place}${again}.`;
}

/** saveCopy asks where, and maild writes the copy there; the copy stays. */
async function saveCopy(client: Client, copy: KeptCopy): Promise<void> {
  if (!isDesktop()) return;
  const { ext, filter } = KINDS[copy.kind];
  // Neither a separator nor a leading dot: the file is to be found again.
  const name =
    copy.title
      .trim()
      .replace(/[/\\\p{Cc}]/gu, "-")
      .replace(/^\.+/, "")
      .slice(0, 80) || copy.kind;
  const path = await save({
    title: "Save as File",
    defaultPath: `${name}.${ext}`,
    filters: [{ name: filter, extensions: [ext] }],
  });
  if (path !== null) await client.kept.save({ id: copy.id, path });
}

/**
 * KeptCopies shows a notice for each change to an event, contact or task
 * that maild could not confirm was saved, or that has waited long, until the
 * user dismisses it or a waiting one ends (docs/specs/pim-ui.md). The notices take the window's foot, not an overlay:
 * they stay for as long as the user likes and must cover nothing.
 */
export function KeptCopies() {
  const client = useClient();
  const [copies, setCopies] = useState<KeptCopy[]>([]);
  const request = useRef(0);

  const refresh = useCallback(() => {
    const revision = ++request.current;
    void client.kept
      .list()
      .then((result) => {
        if (revision === request.current) setCopies(result);
      })
      .catch(() => {});
  }, [client]);

  useEffect(() => {
    // An account takes its copies with it.
    const off = client.transport.onEvent((event) => {
      if (event.event === "kept.changed" || (event.event === "account.changed" && event.data.deleted)) refresh();
    });
    refresh();
    return () => {
      request.current++;
      off();
    };
  }, [client, refresh]);

  if (copies.length === 0) return null;
  return (
    <section
      aria-label="Items that may not be saved"
      className="max-h-40 shrink-0 overflow-y-auto border-t border-separator bg-toolbar text-[13px] leading-[18px]"
    >
      {copies.map((copy) => (
        <Notice key={copy.id} client={client} copy={copy} onGone={refresh} />
      ))}
    </section>
  );
}

function Notice({ client, copy, onGone }: { client: Client; copy: KeptCopy; onGone: () => void }) {
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const act = async (what: string, action: () => Promise<void>) => {
    setBusy(true);
    setError("");
    try {
      await action();
    } catch (err) {
      setError(`${what}: ${err instanceof Error ? err.message : String(err)}`);
      onGone(); // another window may have dismissed it
    }
    setBusy(false);
  };
  const text = useId();
  return (
    <div className="flex flex-wrap items-center gap-x-4 gap-y-1 px-4 py-2">
      <div className="min-w-0 flex-1 basis-64 break-words">
        <p id={text} role="status">
          {keptText(copy)}
        </p>
        {error && (
          <p role="alert" className="text-secondary">
            {error}
          </p>
        )}
      </div>
      <div className="flex shrink-0 gap-4 text-accent">
        {copy.hasFile !== false && (
          <button
            type="button"
            aria-describedby={text}
            disabled={busy}
            onClick={() => void act("The file was not saved", () => saveCopy(client, copy))}
          >
            Save as File…
          </button>
        )}
        <button
          type="button"
          aria-describedby={text}
          disabled={busy}
          onClick={() => void act("The notice was not dismissed", () => client.kept.dismiss({ id: copy.id }))}
        >
          Dismiss
        </button>
      </div>
    </div>
  );
}
