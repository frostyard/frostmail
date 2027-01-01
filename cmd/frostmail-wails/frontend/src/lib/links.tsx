// The plain-text link finder shared by mail bodies and calendar event details.

import type { ReactNode } from "react";

/** LINK_PATTERN finds an http(s) URL, a www. address or a mail address. */
export const LINK_PATTERN = /https?:\/\/[^\s<>"]+|www\.[^\s<>"]+|[\w.+-]+@[\w-]+(?:\.[\w-]+)+/;

/** HTTP_LINK_PATTERN finds only an address that starts with http:// or https://. */
export const HTTP_LINK_PATTERN = /https?:\/\/[^\s<>"]+/;

const TRAILING_PUNCTUATION = ".,;:!?)";

/** hrefFor is the address a matched link opens. */
export function hrefFor(match: string): string {
  if (match.startsWith("www.")) return `https://${match}`;
  if (/^https?:\/\//.test(match)) return match;
  return `mailto:${match}`;
}

/** linkNodes renders text with each address matched by pattern as a link. */
export function linkNodes(
  text: string,
  key: string,
  onOpenLink: (url: string) => void,
  pattern: RegExp = LINK_PATTERN,
): ReactNode[] {
  const re = new RegExp(pattern.source, pattern.flags.includes("g") ? pattern.flags : `${pattern.flags}g`);
  const nodes: ReactNode[] = [];
  let last = 0;
  let n = 0;
  let match = re.exec(text);
  while (match !== null) {
    const full = match[0] ?? "";
    let cut = full.length;
    while (cut > 0 && TRAILING_PUNCTUATION.includes(full[cut - 1] ?? "")) cut -= 1;
    if (cut > 0) {
      const matched = full.slice(0, cut);
      if (match.index > last) nodes.push(text.slice(last, match.index));
      const href = hrefFor(matched);
      nodes.push(
        <a
          key={`${key}-${n}`}
          href={href}
          className="text-accent"
          onClick={(event) => {
            event.preventDefault();
            onOpenLink(href);
          }}
        >
          {matched}
        </a>,
      );
      last = match.index + cut;
      n += 1;
    }
    match = re.exec(text);
  }
  if (last < text.length) nodes.push(text.slice(last));
  return nodes;
}
