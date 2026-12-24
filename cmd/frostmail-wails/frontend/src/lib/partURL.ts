// URLs of the parts cache (docs/specs/rpc-protocol.md): maild writes
// mailpart://localhost/<path> (render.PartURL). The
// desktop shell serves the same files on the page's own origin, under
// /mailpart/ (cmd/frostmail-wails, assets.go), so the app turns maild's
// URLs into that form for the page, and back into maild's when HTML returns
// to maild (a draft).

/** PART_URL is the prefix maild writes. */
export const PART_URL = "mailpart://localhost/";

/** PART_PATH is where the shell serves the parts cache on the page's origin. */
export const PART_PATH = "/mailpart/";

/** pagePartURL is the parts cache as this page loads it: on its own origin in the desktop app, maild's form elsewhere. */
export function pagePartURL(location: Pick<Location, "protocol" | "host" | "hostname"> | undefined = here()): string {
  if (location === undefined) return PART_URL;
  // Linux uses wails://localhost/. Keep the legacy HTTP origin mapping
  // unchanged, in step with the shell and its desktop-origin check.
  const desktop = location.protocol === "wails:" || location.hostname === "wails.localhost";
  return desktop ? `${location.protocol}//${location.host}${PART_PATH}` : PART_URL;
}

function here(): Location | undefined {
  return typeof window === "undefined" ? undefined : window.location;
}

/** toPageParts gives HTML from maild the parts URLs the page loads. */
export function toPageParts(html: string, page = pagePartURL()): string {
  return page === PART_URL ? html : html.replaceAll(PART_URL, page);
}

/** toMaildParts gives HTML for maild its own parts URLs back. */
export function toMaildParts(html: string, page = pagePartURL()): string {
  return page === PART_URL ? html : html.replaceAll(page, PART_URL);
}

/** isPartURL reports whether src names the parts cache, as the page loads it. */
export function isPartURL(src: string, page = pagePartURL()): boolean {
  const s = src.toLowerCase();
  return s.startsWith("mailpart:") || (page !== PART_URL && s.startsWith(page.toLowerCase()));
}
