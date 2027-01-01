import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { type LinkOptions, linkNodes, WEB_LINK_PATTERN } from "./links";

const web = "https://example.com";
const cases = [
  ...[..."。、，．！？：；（）「」『』【】《》"].map((mark) => [`${web}${mark}次の文`, web]),
  [`読んで“${web}”次の文`, web],
  ["http://example.com。次の文", "http://example.com"],
  ["www.example.com。次の文", "www.example.com", "https://www.example.com"],
  [`${web}/x’`, `${web}/x`],
  [`${web}/x»`, `${web}/x`],
  [`${web}/x’».,`, `${web}/x`],
  [`${web}/a’b»c`, `${web}/a’b»c`],
  ["https://ja.wikipedia.org/wiki/日本", "https://ja.wikipedia.org/wiki/日本"],
  [`(${web}/x).,;:!?`, `${web}/x`],
];

function check(text: string, label: string, href: string, options?: LinkOptions) {
  const open = vi.fn();
  const { container } = render(<div>{linkNodes(text, "links", open, options)}</div>);
  expect(container.textContent).toBe(text);
  const links = screen.getAllByRole("link");
  expect(links.map((link) => [link.textContent, link.getAttribute("href")])).toEqual([[label, href]]);
  const link = screen.getByRole("link", { name: label });
  expect(fireEvent.click(link)).toBe(false);
  expect(open).toHaveBeenCalledExactlyOnceWith(href);
}

const eventDetail: LinkOptions = { pattern: WEB_LINK_PATTERN, balancedBrackets: true };

describe.each([
  { surface: "mail", options: undefined },
  { surface: "event details", options: eventDetail },
])("plain-text links in $surface", ({ options }) => {
  it.each(cases)("links %s as %s without changing the text", (text, label, href) => {
    check(text, label, href ?? label, options);
  });
});

it.each([
  [`[${web}/a]`, `${web}/a]`, `${web}/a`],
  [`{${web}/a}`, `${web}/a}`, `${web}/a`],
  [`${web}/a(b)`, `${web}/a(b`, `${web}/a(b)`],
  ["https://[::1]", "https://[::1]", "https://[::1]"],
])("keeps the existing bracket rules for %s", (text, mail, event) => {
  const { unmount } = render(<div>{linkNodes(text, "mail", () => {})}</div>);
  expect(screen.getByRole("link").getAttribute("href")).toBe(mail);
  unmount();
  check(text, event, event, eventDetail);
});

it("keeps recognizing the same mail address in a mail body", () => {
  check("“ann+news@example.com”次の文", "ann+news@example.com", "mailto:ann+news@example.com");
});
