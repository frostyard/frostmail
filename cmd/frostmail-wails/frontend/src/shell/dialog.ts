// The desktop's own dialogs: GTK's alert and file chooser, which in the
// Flatpak are the portal's (GTK 4 asks it by itself).
import { Dialogs } from "@wailsio/runtime";

export interface AskOptions {
  title?: string;
  kind?: "info" | "warning" | "error";
  okLabel?: string;
  cancelLabel?: string;
}

/** ask shows a question with a named action and Cancel, and resolves true for the action. */
export async function ask(text: string, options: AskOptions = {}): Promise<boolean> {
  const ok = options.okLabel ?? "OK";
  const cancel = options.cancelLabel ?? "Cancel";
  const show = options.kind === "warning" ? Dialogs.Warning : Dialogs.Question;
  const answer = await show({
    Title: options.title ?? "Frostmail",
    Message: text,
    Buttons: [
      { Label: cancel, IsCancel: true },
      { Label: ok, IsDefault: true },
    ],
  });
  return answer === ok;
}

export interface OpenOptions {
  title?: string;
  multiple?: boolean;
  directory?: boolean;
}

/** open asks for files to read, and resolves null when the user cancels. */
export async function open(options: OpenOptions = {}): Promise<string[] | null> {
  const picked: string | string[] = await Dialogs.OpenFile({
    Title: options.title ?? "",
    CanChooseFiles: options.directory !== true,
    CanChooseDirectories: options.directory === true,
    AllowsMultipleSelection: options.multiple === true,
  });
  const paths = (Array.isArray(picked) ? picked : [picked]).filter((p) => typeof p === "string" && p !== "");
  return paths.length === 0 ? null : paths;
}

export interface SaveOptions {
  title?: string;
  defaultPath?: string;
  filters?: { name: string; extensions: string[] }[];
}

/** save asks where a file goes, and resolves null when the user cancels. */
export async function save(options: SaveOptions = {}): Promise<string | null> {
  const path = await Dialogs.SaveFile({
    Title: options.title ?? "",
    Filename: options.defaultPath ?? "",
    CanCreateDirectories: true,
    Filters: (options.filters ?? []).map((f) => ({
      DisplayName: f.name,
      Pattern: f.extensions.map((e) => `*.${e}`).join(";"),
    })),
  });
  return typeof path === "string" && path !== "" ? path : null;
}
