// The settings window's search: a field in its toolbar that lists the
// settings a few typed words find, in any pane, and goes to the one chosen.
import { Search } from "lucide-react";
import { useId, useState } from "react";

import type { SettingsPane } from "../../app/settingsPane";
import { PANE_LABEL, type SettingEntry, type SettingsFacts, searchSettings } from "./settingsIndex";

export interface SettingsSearchProps {
  /** The panes this window has. */
  panes: readonly SettingsPane[];
  /** What decides which settings the window shows now: one it does not show is not found. */
  facts: SettingsFacts;
  /** A result was chosen: show its pane and go to its row. */
  onChoose: (entry: SettingEntry) => void;
}

/** SettingsSearch finds a setting by its words. */
export function SettingsSearch({ panes, facts, onChoose }: SettingsSearchProps) {
  const id = useId();
  const [query, setQuery] = useState("");
  const [active, setActive] = useState(0);
  const results = searchSettings(query, panes, facts);
  const open = query.trim() !== "";
  const choose = (entry: SettingEntry | undefined) => {
    if (!entry) return;
    setQuery("");
    setActive(0);
    onChoose(entry);
  };
  return (
    <div className="relative w-[170px] shrink-0">
      <Search size={13} className="pointer-events-none absolute top-[7px] left-2 text-secondary" aria-hidden="true" />
      <input
        type="search"
        role="combobox"
        aria-label="Search Settings"
        aria-expanded={open}
        aria-controls={`${id}-results`}
        aria-activedescendant={open && results[active] ? `${id}-option-${active}` : undefined}
        placeholder="Search"
        className="h-7 w-full rounded-md bg-badge pr-2 pl-7 text-[13px]"
        value={query}
        onChange={(event) => {
          setQuery(event.currentTarget.value);
          setActive(0);
        }}
        onKeyDown={(event) => {
          if (event.key === "ArrowDown" && results.length > 0) {
            setActive((i) => (i + 1) % results.length);
            event.preventDefault();
          } else if (event.key === "ArrowUp" && results.length > 0) {
            setActive((i) => (i - 1 + results.length) % results.length);
            event.preventDefault();
          } else if (event.key === "Enter") {
            choose(results[active]);
            event.preventDefault();
          } else if (event.key === "Escape" && query !== "") {
            setQuery("");
            event.stopPropagation();
            event.preventDefault();
          }
        }}
      />
      {open && (
        <div
          id={`${id}-results`}
          role="listbox"
          aria-label="Settings found"
          className="absolute top-8 right-0 z-10 max-h-[320px] w-[280px] overflow-y-auto rounded-md border border-separator bg-window py-1 shadow-[var(--popover-shadow)]"
        >
          {results.length === 0 ? (
            <p className="px-3 py-2 text-[13px] text-secondary">No setting matches</p>
          ) : (
            results.map((entry, i) => (
              <div
                key={`${entry.pane}:${entry.label}`}
                id={`${id}-option-${i}`}
                role="option"
                tabIndex={-1}
                aria-selected={i === active}
                className={`flex cursor-default items-baseline gap-2 px-3 py-1 text-[13px] ${i === active ? "bg-selection-inactive" : ""}`}
                onMouseEnter={() => setActive(i)}
                onMouseDown={(event) => {
                  // Before the field's blur, so the choice is not lost.
                  event.preventDefault();
                  choose(entry);
                }}
              >
                <span className="min-w-0 flex-1 truncate">{entry.label}</span>
                <span className="shrink-0 text-[11px] text-secondary">{PANE_LABEL[entry.pane]}</span>
              </div>
            ))
          )}
        </div>
      )}
    </div>
  );
}
