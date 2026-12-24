// Printing the window's page (docs/specs/ui.md).
import { invoke, isDesktop } from "./core";

/**
 * printPage prints the window's page. When the desktop shell does not
 * handle the request (or in the web build), the web view prints the page.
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
