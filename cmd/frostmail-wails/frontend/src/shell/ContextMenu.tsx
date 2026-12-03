// A menu at a point of the window. In the desktop app it is the desktop's
// own menu, a GTK popover the shell shows (cmd/frostmail-wails,
// native_linux.go), with the desktop's theme, keys and placement; in a
// browser, in lodge and as a narrow window's sheet it is the kit's.
import { Menu, type MenuEntry, type MenuProps } from "@frostyard/lodge-ui/react";
import { useEffect, useRef } from "react";

import { invoke, isDesktop } from "./core";

export type MenuItem = MenuEntry;

/** A row as the shell takes it: what a native menu can show. */
export interface NativeEntry {
  kind: "item" | "separator" | "submenu";
  id: string;
  label: string;
  checked: boolean | null;
  disabled: boolean;
  items: NativeEntry[];
}

/** toNative reads the kit's rows into the shell's: icons and key hints are the kit's own drawing. */
export function toNative(items: MenuEntry[]): NativeEntry[] {
  return items.map((entry): NativeEntry => {
    if (entry.kind === "separator")
      return { kind: "separator", id: "", label: "", checked: null, disabled: false, items: [] };
    if (entry.kind === "submenu")
      return {
        kind: "submenu",
        id: entry.id ?? "",
        label: entry.label,
        checked: null,
        disabled: entry.disabled === true,
        items: toNative(entry.items),
      };
    return {
      kind: "item",
      id: entry.id,
      label: entry.label,
      checked: entry.checked ?? null,
      disabled: entry.disabled === true,
      items: [],
    };
  });
}

/** nativeMenus reports whether menus are the desktop's own here. */
export function nativeMenus(): boolean {
  return isDesktop() && !/\bWindows\b/.test(navigator.userAgent);
}

/** ContextMenu shows items at x, y: the desktop's menu in the desktop app, the kit's elsewhere. */
export function ContextMenu(props: MenuProps) {
  const native = nativeMenus() && props.sheet !== true;
  const latest = useRef(props);
  latest.current = props;
  const { x, y } = props;
  // One menu for each place it is asked at: a parent's later render hands
  // over new rows for the same menu, which must not show it again.
  // biome-ignore lint/correctness/useExhaustiveDependencies: x and y say when a new menu is asked for.
  useEffect(() => {
    if (!native) return;
    // What the menu was opened with answers it: by the time the user
    // chooses, this component may show another menu, whose ids are of
    // other things.
    const opened = latest.current;
    let live = true;
    invoke<string>("context_menu", {
      items: toNative(opened.items),
      x: Math.round(opened.x ?? 0),
      y: Math.round(opened.y ?? 0),
    })
      .then((id) => {
        if (id !== "") opened.onSelect(id);
      })
      .catch((err: unknown) => console.warn("menu", err))
      .finally(() => {
        if (live) latest.current.onClose();
      });
    return () => {
      live = false;
    };
  }, [native, x, y]);
  if (native) return null;
  return <Menu {...props} />;
}
