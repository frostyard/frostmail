// The selected settings pane outlives the window’s connection to maild.
import { create } from "zustand";

/** SETTINGS_PANES are the settings window's panes, in tab order. */
export const SETTINGS_PANES = ["general", "accounts", "signatures", "snippets", "rules", "signin"] as const;

/** SettingsPane names a pane of the settings window. */
export type SettingsPane = (typeof SETTINGS_PANES)[number];

/** paneFrom is the pane a value names, or null for anything else. */
export function paneFrom(value: unknown): SettingsPane | null {
  if (typeof value !== "string") return null;
  return SETTINGS_PANES.find((pane) => pane === value) ?? null;
}

/** SettingsPaneState is the settings window's own state. */
export interface SettingsPaneState {
  /** The pane shown: the one the window's opener named, else Accounts. */
  pane: SettingsPane;
  setPane: (pane: SettingsPane) => void;
}

/** useSettingsPane is the settings window's store. */
export const useSettingsPane = create<SettingsPaneState>((set) => ({
  // The shell's initialization script names the pane the opener asked for
  // (app/src-tauri, open_settings).
  pane: paneFrom(window.__frostmailSettingsPane) ?? "accounts",
  setPane: (pane) => set({ pane }),
}));
