// The toolbar's search field and the scope bar under the toolbar
// (docs/specs/ui.md, Behavior: Search).
import { CircleX, Search } from "lucide-react";
import { type ChangeEvent, type KeyboardEvent, type Ref, useCallback, useEffect, useRef } from "react";

/** SearchFieldProps are the search field's inputs. */
export interface SearchFieldProps {
  /** The text shown; the field is controlled. */
  value: string;
  placeholder?: string;
  /** Every edit, at once. */
  onChange: (text: string) => void;
  /** The trimmed text, 250 ms after the last edit, or at once on Enter. */
  onSearch: (text: string) => void;
  /** Escape or the clear button. */
  onClear: () => void;
  inputRef?: Ref<HTMLInputElement>;
  /** Takes the keyboard when it appears: a field opened by a command. */
  autoFocus?: boolean;
  /** The keyboard left the field. */
  onBlur?: () => void;
}

function useSearchHandlers(props: SearchFieldProps) {
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null);
  const cancel = useCallback(() => {
    if (timer.current !== null) {
      clearTimeout(timer.current);
      timer.current = null;
    }
  }, []);
  useEffect(() => cancel, [cancel]);
  useEffect(() => {
    if (props.value === "") cancel();
  }, [props.value, cancel]);

  const handleChange = (event: ChangeEvent<HTMLInputElement>) => {
    const text = event.target.value;
    props.onChange(text);
    cancel();
    timer.current = setTimeout(() => props.onSearch(text.trim()), 250);
  };

  const handleKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
    if (event.key === "Enter") {
      cancel();
      props.onSearch(props.value.trim());
    } else if (event.key === "Escape") {
      // The window must not handle the same Escape after the search closes.
      event.stopPropagation();
      cancel();
      props.onClear();
    }
  };

  const clear = () => {
    cancel();
    props.onClear();
  };

  return { handleChange, handleKeyDown, clear };
}

/** SearchField is the toolbar's search box: it reports edits at once and
 * searches the trimmed text 250 ms after the last one. */
export function SearchField(props: SearchFieldProps) {
  const { handleChange, handleKeyDown, clear } = useSearchHandlers(props);
  return (
    <div className="flex h-[28px] w-full items-center rounded-md bg-selection-inactive px-[6px] narrow:h-8 narrow:gap-1.5">
      <Search size={14} className="text-tertiary" />
      <input
        type="search"
        aria-label="Search"
        placeholder={props.placeholder ?? "Search"}
        className="min-w-0 flex-1 border-0 bg-transparent text-[13px] outline-none narrow:text-[16px]"
        value={props.value}
        ref={props.inputRef}
        // biome-ignore lint/a11y/noAutofocus: only a field the user just opened asks for it.
        autoFocus={props.autoFocus}
        onBlur={props.onBlur}
        onChange={handleChange}
        onKeyDown={handleKeyDown}
      />
      {props.value !== "" && (
        <button type="button" aria-label="Clear search" onClick={clear}>
          <CircleX size={14} className="text-tertiary" />
        </button>
      )}
    </div>
  );
}

/** Scope is one choice of where to search. */
export interface Scope {
  key: string;
  label: string;
}

/** ScopeBarProps are the scope bar's inputs. */
export interface ScopeBarProps {
  scopes: Scope[];
  selected: string;
  onSelect: (key: string) => void;
  onSave?: () => void;
  /** How far back the search looked, on a line under the row
   * (docs/specs/ui.md, Search coverage). */
  coverage?: string | null;
}

/** ScopeBar picks where a search looks: all mailboxes or the current one. */
export function ScopeBar(props: ScopeBarProps) {
  return (
    <div className="border-b border-separator bg-toolbar">
      <div className="flex h-[28px] items-center gap-2 pl-3">
        <span className="text-[12px] text-secondary">Search:</span>
        {props.scopes.map((scope) => {
          const active = scope.key === props.selected;
          const style = active ? "bg-selection-inactive text-primary" : "bg-transparent text-secondary";
          return (
            <button
              key={scope.key}
              type="button"
              aria-pressed={active}
              onClick={() => props.onSelect(scope.key)}
              className={`flex h-[20px] items-center rounded border-0 px-2 text-[12px] ${style}`}
            >
              {scope.label}
            </button>
          );
        })}
        {props.onSave && (
          <button
            type="button"
            aria-label="Save as Smart Mailbox"
            onClick={props.onSave}
            className="ml-auto mr-3 text-[12px] leading-4 text-accent"
          >
            Save
          </button>
        )}
      </div>
      {props.coverage ? <p className="px-3 pb-1 text-[12px] leading-4 text-secondary">{props.coverage}</p> : null}
    </div>
  );
}
