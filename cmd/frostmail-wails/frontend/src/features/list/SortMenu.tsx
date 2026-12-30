import { ChevronDown } from "lucide-react";
import { useLayoutEffect, useRef, useState } from "react";
import type { ViewSort } from "../../rpc/gen/api";
import { ContextMenu, type MenuItem } from "../../shell/ContextMenu";

/** SORTS are the list's sort fields in display order. */
export const SORTS: { key: ViewSort; label: string }[] = [
  { key: "date", label: "Date" },
  { key: "from", label: "From" },
  { key: "to", label: "To" },
  { key: "subject", label: "Subject" },
  { key: "size", label: "Size" },
  { key: "flags", label: "Flags" },
  { key: "unread", label: "Unread" },
  { key: "attachments", label: "Attachments" },
];

/** SortMenuProps are the list's sort and view options and their handlers. */
export interface SortMenuProps {
  sort: ViewSort;
  ascending: boolean;
  conversations: boolean;
  contactPhotos: boolean;
  onSort: (sort: ViewSort) => void;
  onAscending: (ascending: boolean) => void;
  onOrderChosen?: () => void;
  onConversations: (conversations: boolean) => void;
  onContactPhotos: (contactPhotos: boolean) => void;
}

/** SortMenu offers the list's ordering and view options. */
export function SortMenu(props: SortMenuProps) {
  const [menu, setMenu] = useState<{ x: number; y: number } | null>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  const orderChosen = useRef(false);
  const { onOrderChosen } = props;
  useLayoutEffect(() => {
    if (menu !== null || !orderChosen.current) return;
    orderChosen.current = false;
    // After the menu closes and restores focus to its trigger. Don't pull
    // focus back from another control or on cancellation/view toggles.
    if (document.activeElement === trigger.current) onOrderChosen?.();
  }, [menu, onOrderChosen]);
  const items: MenuItem[] = [
    ...SORTS.map(({ key, label }): MenuItem => ({ kind: "item", id: key, label, checked: key === props.sort })),
    { kind: "separator" },
    { kind: "item", id: "ascending", label: "Ascending", checked: props.ascending },
    { kind: "item", id: "descending", label: "Descending", checked: !props.ascending },
    { kind: "separator" },
    { kind: "item", id: "conversations", label: "Conversations", checked: props.conversations },
    { kind: "item", id: "contactPhotos", label: "Contact Photos", checked: props.contactPhotos },
  ];
  const choose = (id: string) => {
    const field = SORTS.find(({ key }) => key === id);
    if (field) {
      orderChosen.current = true;
      props.onSort(field.key);
    } else if (id === "ascending" || id === "descending") {
      orderChosen.current = true;
      props.onAscending(id === "ascending");
    } else if (id === "conversations") props.onConversations(!props.conversations);
    else if (id === "contactPhotos") props.onContactPhotos(!props.contactPhotos);
  };
  return (
    <>
      <button
        ref={trigger}
        type="button"
        aria-haspopup="menu"
        aria-expanded={menu !== null}
        className="flex h-[22px] shrink-0 items-center gap-1 rounded-md border-0 bg-transparent px-2 text-[12px] leading-4 text-secondary hover:text-primary"
        onClick={(event) => {
          const rect = event.currentTarget.getBoundingClientRect();
          setMenu({ x: rect.left, y: rect.bottom });
        }}
      >
        Sort by {SORTS.find(({ key }) => key === props.sort)?.label}
        <ChevronDown size={12} aria-hidden="true" />
      </button>
      {menu ? (
        <ContextMenu items={items} x={menu.x} y={menu.y} onSelect={choose} onClose={() => setMenu(null)} />
      ) : null}
    </>
  );
}
