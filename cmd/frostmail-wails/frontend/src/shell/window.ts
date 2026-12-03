// The window the page runs in, as the shell's toolbars use it: every window
// of the app draws its own title bar (docs/specs/ui.md, Layout), so the
// page asks for what a title bar does.
import { Window } from "@wailsio/runtime";

import { invoke } from "./core";

export interface AppWindow {
  close(): Promise<void>;
  minimize(): Promise<void>;
  toggleMaximize(): Promise<void>;
  isMaximized(): Promise<boolean>;
  /** setTitle names the window for the desktop's window list. */
  setTitle(title: string): Promise<void>;
  /** show shows the window, which starts hidden until its first frame. */
  show(): Promise<void>;
  /** onResized calls handler after each change of size; it resolves to the cleanup. */
  onResized(handler: () => void): Promise<() => void>;
}

const current: AppWindow = {
  close: () => Window.Close(),
  minimize: () => Window.Minimise(),
  toggleMaximize: () => Window.ToggleMaximise(),
  isMaximized: () => Window.IsMaximised(),
  setTitle: (title) => {
    document.title = title;
    return invoke("window_title", { title });
  },
  show: () => invoke("window_ready"),
  onResized: (handler) => {
    window.addEventListener("resize", handler);
    return Promise.resolve(() => window.removeEventListener("resize", handler));
  },
};

/** getCurrentWindow is the window this page runs in. */
export function getCurrentWindow(): AppWindow {
  return current;
}
