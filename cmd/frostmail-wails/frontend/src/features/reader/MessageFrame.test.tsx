import { render } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { frameDocument, linkTarget, MessageFrame } from "./MessageFrame";

describe("frameDocument", () => {
  it("wraps the HTML in a light page", () => {
    const doc = frameDocument("<p>x</p>");
    expect(doc.startsWith('<!doctype html><html><head><meta charset="utf-8">')).toBe(true);
    expect(doc).toContain('<meta name="color-scheme" content="light">');
    expect(doc).toContain("<body><p>x</p></body>");
  });

  it("makes every link ask for a new window, which the app shell opens in the browser", () => {
    expect(frameDocument('<a href="https://example.test">x</a>')).toContain('<base target="_blank">');
  });

  it("keeps the frame's Default fallback and applies reading choices only on screen", () => {
    const defaultDoc = frameDocument("<p>x</p>");
    expect(defaultDoc).toContain('font:14px/1.45 "Inter Variable",system-ui,sans-serif');
    expect(defaultDoc).not.toContain("@media screen{body{font:");
    expect(frameDocument("<p>x</p>", 1, "system")).toContain(
      "@media screen{body{font:14px/1.45 system-ui,sans-serif}}",
    );
    expect(frameDocument("<p>x</p>", 1, "serif")).toContain(
      '@media screen{body{font:14px/1.45 Georgia,"Times New Roman",serif}}',
    );
  });

  it("leaves a mail's own inline font in the body", () => {
    const doc = frameDocument('<p style="font-family:Courier New,monospace">own</p>', 1, "serif");
    expect(doc).toContain("font-family:Courier New,monospace");
  });

  it("carries the find bar's 2 highlight rules, which this page's document needs", () => {
    const doc = frameDocument("<p>x</p>");
    expect(doc).toContain("::highlight(frostmail-find){background-color:rgba(255,204,0,.4)}");
    expect(doc).toContain("::highlight(frostmail-find-current){background-color:rgba(255,149,0,.6)}");
  });

  it("keeps maild's mailpart URLs outside the desktop app, whose page loads them from its own origin", () => {
    // The test's page is no desktop window (lib/partURL.test.ts has both forms).
    const html = '<img src="mailpart://localhost/m/1/2.png">';
    expect(frameDocument(html)).toContain('src="mailpart://localhost/m/1/2.png"');
  });
});

describe("linkTarget", () => {
  const link = (href: string) => {
    const a = document.createElement("a");
    a.setAttribute("href", href);
    const span = document.createElement("span");
    a.appendChild(span);
    return span;
  };

  it("opens http, https and mailto links from anywhere inside them", () => {
    expect(linkTarget(link("https://example.test/a?b=1"))).toBe("https://example.test/a?b=1");
    expect(linkTarget(link("http://example.test"))).toBe("http://example.test/");
    expect(linkTarget(link("mailto:a@example.test"))).toBe("mailto:a@example.test");
  });

  it("opens nothing else", () => {
    for (const href of ["javascript:alert(1)", "file:///etc/passwd", "#top", "/relative", "data:text/html,x"]) {
      expect(linkTarget(link(href))).toBeNull();
    }
    expect(linkTarget(document.createElement("p"))).toBeNull();
    expect(linkTarget(null)).toBeNull();
  });
});

describe("MessageFrame", () => {
  it("marks only a reader frame's message for reply selections", () => {
    const { container, rerender } = render(<MessageFrame html="<p>hello</p>" onOpenLink={() => {}} quoteSource={12} />);
    expect(container.querySelector("iframe")?.getAttribute("data-quote-source")).toBe("12");
    rerender(<MessageFrame html="<p>hello</p>" onOpenLink={() => {}} />);
    expect(container.querySelector("iframe")?.hasAttribute("data-quote-source")).toBe(false);
  });

  it("is a sandboxed srcdoc frame without scripts, whose links may ask for a window", () => {
    const { container } = render(<MessageFrame html="<p>hello</p>" onOpenLink={() => {}} />);
    const frame = container.querySelector("iframe");
    expect(frame?.getAttribute("sandbox")).toBe("allow-same-origin allow-popups");
    expect(frame?.getAttribute("srcdoc")).toContain("<p>hello</p>");
    expect(frame?.getAttribute("referrerpolicy")).toBe("no-referrer");
  });
});
