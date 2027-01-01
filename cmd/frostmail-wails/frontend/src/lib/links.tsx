// The plain-text link finder shared by mail bodies and calendar event details.

import type { ReactNode } from "react";

// These marks end a web address even if the next sentence starts without a space.
const URL_BODY = /[^\s<>"。、，．！？：；（）「」『』【】《》”]+/;
const HTTP_URL = `https?:\\/\\/${URL_BODY.source}`;
const MAIL_ADDRESS = /[\w.+-]+@[\w-]+(?:\.[\w-]+)+/;

/** LINK_PATTERN finds an http(s) URL, a www. address or a mail address. */
export const LINK_PATTERN = new RegExp(`${HTTP_URL}|www\\.${URL_BODY.source}|${MAIL_ADDRESS.source}`);

// In events, match bare www. rather than starting a link after @ or a URL slash.
const BARE_WWW = /(?<![\w./@%+-])www\.(?![\w.+-]*@)/;
export const WEB_LINK_PATTERN = new RegExp(`${HTTP_URL}|${BARE_WWW.source}${URL_BODY.source}`);

const TRAILING_PUNCTUATION = ".,;:!?)’»";
const CLOSING_BRACKETS: Record<string, string> = { ")": "(", "]": "[", "}": "{" };

function countChar(text: string, ch: string): number {
  let n = 0;
  for (const c of text) if (c === ch) n += 1;
  return n;
}

// Mail trims a trailing ASCII parenthesis without balancing it,
// but keeps square and curly brackets.
function endOfMail(full: string): number {
  let cut = full.length;
  while (cut > 0 && TRAILING_PUNCTUATION.includes(full[cut - 1] ?? "")) cut -= 1;
  return cut;
}

// endOfEvent is the end of an address in an event detail: trailing punctuation
// is left out, and a closing bracket stays only when it closes an opening one
// inside the address, so "[https://zoom.us/j/1]" links the address and
// "https://[::1]" keeps its bracketed host.
function endOfEvent(full: string): number {
  let cut = full.length;
  while (cut > 0) {
    const last = full[cut - 1] ?? "";
    if (last !== ")" && TRAILING_PUNCTUATION.includes(last)) {
      cut -= 1;
      continue;
    }
    const open = CLOSING_BRACKETS[last];
    if (open === undefined) break;
    const prefix = full.slice(0, cut);
    if (countChar(prefix, last) <= countChar(prefix, open)) break;
    cut -= 1;
  }
  return cut;
}

/** hrefFor is the address a matched link opens. */
export function hrefFor(match: string): string {
  if (match.startsWith("www.")) return `https://${match}`;
  if (/^https?:\/\//.test(match)) return match;
  return `mailto:${match}`;
}

/** LinkOptions are the choices linkNodes takes besides its pattern. */
export interface LinkOptions {
  /** The pattern an address must match; LINK_PATTERN by default. */
  pattern?: RegExp;
  /**
   * Keep a closing bracket only when it closes an opening bracket in the
   * address. This applies to event details, not plain-text mail.
   */
  balancedBrackets?: boolean;
}

/** linkNodes renders text with each address matched by the pattern as a link. */
export function linkNodes(
  text: string,
  key: string,
  onOpenLink: (url: string) => void,
  options: LinkOptions = {},
): ReactNode[] {
  const pattern = options.pattern ?? LINK_PATTERN;
  const endOf = options.balancedBrackets ? endOfEvent : endOfMail;
  const re = new RegExp(pattern.source, pattern.flags.includes("g") ? pattern.flags : `${pattern.flags}g`);
  const nodes: ReactNode[] = [];
  let last = 0;
  let n = 0;
  let match = re.exec(text);
  while (match !== null) {
    const full = match[0] ?? "";
    const cut = endOf(full);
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
