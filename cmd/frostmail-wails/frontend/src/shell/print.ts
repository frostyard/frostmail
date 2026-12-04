// Printing the window's page (docs/design/desktop.md, On Windows' desktop).
import { invoke, isDesktop } from "./core";

/**
 * printPage prints the window's page. The desktop app asks the shell
 * first: on Windows it shows the system's print dialog, since the engine's
 * own prints a browser's header and footer on every sheet. Where the shell
 * shows none (Linux, where the engine's is GTK's), where it fails, and in
 * a browser, the engine prints.
 */
export function printPage(): void {
  if (!isDesktop()) {
    window.print();
    return;
  }
  void invoke<boolean>("print").then(
    (shown) => {
      if (!shown) window.print();
    },
    (err: unknown) => {
      console.warn("print", err);
      window.print();
    },
  );
}
