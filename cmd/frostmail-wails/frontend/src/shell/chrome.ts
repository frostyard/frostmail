// How the desktop draws a window, as far as the app's own title bars follow
// it (cmd/frostmail-wails, chrome.go): which window buttons a title bar has,
// the desktop's accent color, and what a double click on a title bar does.
// A browser, lodge's frame and the tests have none of it and keep the
// defaults: the three buttons and the app's own accent.
import { create } from "zustand";

import { invoke, isDesktop } from "./core";
import { listen } from "./event";
import { getCurrentWindow } from "./window";

export type WindowButton = "minimize" | "maximize" | "close";

export interface Chrome {
  left: WindowButton[];
  right: WindowButton[];
  /** "#rrggbb", or "" when the desktop names no accent. */
  accent: string;
  dark: boolean;
  doubleClick: "toggle-maximize" | "minimize" | "none";
}

/** DEFAULT_CHROME is a title bar with no desktop to follow. */
export const DEFAULT_CHROME: Chrome = {
  left: [],
  right: ["minimize", "maximize", "close"],
  accent: "",
  dark: false,
  doubleClick: "toggle-maximize",
};

/** useChrome holds the desktop's chrome for every title bar of this window. */
export const useChrome = create<Chrome>(() => DEFAULT_CHROME);

/** windowButtons are a title bar's buttons in the desktop's order, left side first. */
export function windowButtons(chrome: Pick<Chrome, "left" | "right">): WindowButton[] {
  return [...chrome.left, ...chrome.right];
}

const BUTTONS = new Set<string>(["minimize", "maximize", "close"]);

function buttons(value: unknown): WindowButton[] {
  return Array.isArray(value) ? value.filter((b): b is WindowButton => typeof b === "string" && BUTTONS.has(b)) : [];
}

/** toChrome reads what the shell said into a Chrome, keeping the defaults for what it did not say. */
export function toChrome(value: unknown): Chrome {
  if (typeof value !== "object" || value === null) return DEFAULT_CHROME;
  const v = value as Record<string, unknown>;
  const accent = typeof v.accent === "string" && /^#[0-9a-f]{6}$/i.test(v.accent) ? v.accent : "";
  const doubleClick =
    v.doubleClick === "minimize" || v.doubleClick === "none" ? v.doubleClick : DEFAULT_CHROME.doubleClick;
  return { left: buttons(v.left), right: buttons(v.right), accent, dark: v.dark === true, doubleClick };
}

/** contrastOn is the text color that reads on a background: near black on a light one, white on a dark one. */
export function contrastOn(hex: string): string {
  const channel = (i: number) => {
    const c = Number.parseInt(hex.slice(i, i + 2), 16) / 255;
    return c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
  };
  const luminance = 0.2126 * channel(1) + 0.7152 * channel(3) + 0.0722 * channel(5);
  return luminance > 0.4 ? "#02131f" : "#ffffff";
}

/** applyAccent gives the page the desktop's accent, or the app's own back when there is none. */
export function applyAccent(accent: string, root: HTMLElement = document.documentElement): void {
  if (accent === "") {
    for (const name of ["--accent", "--accent-contrast", "--focus-ring"]) root.style.removeProperty(name);
    return;
  }
  const part = (i: number) => Number.parseInt(accent.slice(i, i + 2), 16);
  root.style.setProperty("--accent", accent);
  root.style.setProperty("--accent-contrast", contrastOn(accent));
  root.style.setProperty("--focus-ring", `rgb(${part(1)} ${part(3)} ${part(5)} / 0.75)`);
}

function isRegion(target: EventTarget | null): boolean {
  return target instanceof Element && target.hasAttribute("data-drag-region");
}

let lastDoubleClick = 0;

/** titleBarDoubleClick does what the desktop does for a double click on a title bar. */
export function titleBarDoubleClick(now = Date.now()): void {
  // The page's own dblclick and the shell's report of the same presses may
  // both arrive; one of them acts.
  if (now - lastDoubleClick < 400) return;
  lastDoubleClick = now;
  const action = useChrome.getState().doubleClick;
  if (action === "toggle-maximize") void getCurrentWindow().toggleMaximize();
  else if (action === "minimize") void getCurrentWindow().minimize();
}

/**
 * startChrome reads the desktop's chrome, follows its changes, and gives
 * the page's title bars what a native one has: a double click acts as the
 * desktop says, and a right click shows the desktop's window menu.
 */
export function startChrome(): void {
  if (!isDesktop()) return;
  const set = (value: unknown) => {
    const chrome = toChrome(value);
    useChrome.setState(chrome, true);
    applyAccent(chrome.accent);
  };
  void invoke<unknown>("chrome")
    .then(set)
    .catch((err: unknown) => console.warn("chrome", err));
  void listen<unknown>("frostmail:chrome", (event) => set(event.payload));
  document.addEventListener("dblclick", (event) => {
    if (isRegion(event.target)) titleBarDoubleClick();
  });
  // A press on a title bar starts the window's move, after which the page
  // hears no double click of its own; the shell tells of the double press
  // instead (native_linux.go).
  (window as unknown as { __frostmailDoublePress?: (x: number, y: number) => void }).__frostmailDoublePress = (
    x,
    y,
  ) => {
    if (isRegion(document.elementFromPoint(x, y))) titleBarDoubleClick();
  };
  document.addEventListener("contextmenu", (event) => {
    if (!isRegion(event.target)) return;
    event.preventDefault();
    void invoke("window_menu").catch((err: unknown) => console.warn("window menu", err));
  });
}
