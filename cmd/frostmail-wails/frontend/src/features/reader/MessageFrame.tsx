// The sandboxed HTML body (ADR-0005; docs/specs/ui.md, Reader). The frame
// never gets allow-scripts. allow-same-origin lets this component size the
// frame; maild has already sanitized the HTML and the app CSP forbids the
// network. Links target _blank and allow-popups lets them ask for a new
// window, which the app shell opens in the system browser without creating
// one (ADR-0036): WebKit runs no event listener, not even the parent's,
// inside a frame sandboxed without scripts.
import { type RefObject, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { toPageParts } from "../../lib/partURL";
import { zoomStyle } from "../../lib/textSize";
import type { ReadingFont } from "../../rpc/gen/api";
import { clippedWidth } from "./clippedWidth";

/** MessageFrameProps are the frame's inputs. */
export interface MessageFrameProps {
  /** Sanitized HTML from message.render. */
  html: string;
  /** The reader message whose selection can start a reply. */
  quoteSource?: number;
  /** A link was clicked: an http, https or mailto URL. */
  onOpenLink: (url: string) => void;
  /** How much larger than usual the page draws, in the desktop app (lib/textSize.ts); 1 by default. */
  scale?: number;
  /** The outer reader scroller, whose width is independent of its scrollbars. */
  readerPane?: RefObject<HTMLElement | null>;
  /** The mail reading font; Default keeps the frame's existing font fallback. */
  readingFont?: ReadingFont;
}

const OPENABLE = new Set(["http:", "https:", "mailto:"]);

// The page around the message: white paper in both color schemes, as in
// docs/specs/ui.md (Reader: Body). Colors here belong to the message page,
// not the app, so they are literal.
const PAGE_STYLE = [
  "html{color-scheme:light}",
  'body{margin:0;padding:20px;background:#fff;color:#000;font:14px/1.45 "Inter Variable",system-ui,sans-serif;overflow-wrap:anywhere}',
  "img{max-width:100%;height:auto}",
  // The find bar's marks, in this page's own document (ADR-0052): the app's
  // 2 colors, as literals, like the page's other colors.
  "::highlight(frostmail-find){background-color:rgba(255,204,0,.4)}",
  "::highlight(frostmail-find-current){background-color:rgba(255,149,0,.6)}",
].join("");

/** frameDocument wraps sanitized HTML in the frame's page. */
export function frameDocument(html: string, scale = 1, readingFont: ReadingFont = "default"): string {
  // The page loads mail parts from its own origin (lib/partURL.ts).
  const body = toPageParts(html);
  // Reading-font overrides are screen-only. PAGE_STYLE keeps the frame's
  // existing default stack for both Default on screen and the printed page.
  const screenFont =
    readingFont === "system"
      ? "@media screen{body{font:14px/1.45 system-ui,sans-serif}}"
      : readingFont === "serif"
        ? '@media screen{body{font:14px/1.45 Georgia,"Times New Roman",serif}}'
        : "";
  const screenStyle = zoomStyle(scale) + screenFont;
  const screen = screenStyle ? `<style data-reader-screen>${screenStyle}</style>` : "";
  return `<!doctype html><html><head><meta charset="utf-8"><meta name="color-scheme" content="light"><base target="_blank"><style>${PAGE_STYLE}</style>${screen}</head><body>${body}</body></html>`;
}

/** linkTarget returns the URL a click should open, or null. */
export function linkTarget(target: EventTarget | null): string | null {
  if (!target || !("closest" in target) || typeof target.closest !== "function") return null;
  const a = (target as Element).closest("a[href]");
  const href = a?.getAttribute("href");
  if (!href) return null;
  try {
    const url = new URL(href);
    return OPENABLE.has(url.protocol) ? url.href : null;
  } catch {
    return null;
  }
}

/** MessageFrame shows sanitized HTML in a sandboxed, content-sized frame. */
export function MessageFrame({
  html,
  onOpenLink,
  quoteSource,
  scale = 1,
  readerPane,
  readingFont = "default",
}: MessageFrameProps) {
  const frame = useRef<HTMLIFrameElement>(null);
  const scroll = useRef<HTMLDivElement>(null);
  const [height, setHeight] = useState(0);
  const [frameVersion, setFrameVersion] = useState(0);
  const [offerWidth, setOfferWidth] = useState(0);
  const [expanded, setExpanded] = useState<{ doc: string; width: number; height?: number }>();
  const doc = useMemo(() => frameDocument(html, scale, readingFont), [html, scale, readingFont]);
  const wide = expanded?.doc === doc ? expanded : undefined;
  const fullWidth = wide?.width ?? 0;
  const openLink = useRef(onOpenLink);
  openLink.current = onOpenLink;
  const layout = useRef({ scale, fullWidth });
  layout.current = { scale, fullWidth };

  const leaveFullWidth = useCallback(() => {
    if (scroll.current) scroll.current.scrollLeft = 0;
    // Reopen the same srcdoc at the current reader width, carrying over no height.
    setExpanded(undefined);
    setHeight(0);
    setFrameVersion((version) => version + 1);
  }, []);

  useLayoutEffect(() => {
    if (!fullWidth) return;
    // Measure once after widening, from the normal height. Measuring again
    // after applying that result could chase viewport-relative overflow.
    const height = frame.current?.contentDocument?.documentElement.scrollHeight;
    setExpanded((current) => (current ? { ...current, height } : current));

    const pane = readerPane?.current;
    if (!pane) return;
    // Watch the pane's border box, not the iframe or the scrollport:
    // showing a scrollbar or changing only the height should not close the mode.
    const width = pane.getBoundingClientRect().width;
    const observer = new ResizeObserver(() => {
      if (pane.getBoundingClientRect().width !== width) {
        observer.disconnect();
        // The parent document reports focus inside the frame on the iframe itself.
        // Move it before the region loses its tab stop and the frame is replaced.
        if (scroll.current?.contains(pane.ownerDocument.activeElement)) {
          pane.focus({ preventScroll: true });
        }
        leaveFullWidth();
      }
    });
    observer.observe(pane, { box: "border-box" });
    return () => observer.disconnect();
  }, [fullWidth, readerPane, leaveFullWidth]);

  // biome-ignore lint/correctness/useExhaustiveDependencies: frameVersion replaces the iframe this effect observes.
  useEffect(() => {
    const el = frame.current;
    if (!el) return;
    let observer: ResizeObserver | undefined;
    let page: Document | null = null;
    // WebKitGTK does not run these listeners in the sandboxed frame.
    // Links reach the desktop shell as new-window requests instead.
    const onClick = (e: MouseEvent) => {
      // Cancel every navigation; only links open, outside the app.
      e.preventDefault();
      e.stopPropagation();
      const url = linkTarget(e.target);
      if (url) openLink.current(url);
    };
    const onSubmit = (e: Event) => e.preventDefault();
    const onLoad = () => {
      page = el.contentDocument;
      if (!page) return;
      const loaded = page;
      const { documentElement: root, body } = loaded;
      setExpanded(undefined);
      const measure = () => setHeight(root.scrollHeight);
      const offer = () => {
        // Wait for the frame to size before replacing the offer. A 0px
        // viewport on reopen could briefly remove the focused toggle.
        if (!el.clientHeight) return;
        const { scale } = layout.current;
        setOfferWidth(scale > 1 ? clippedWidth(loaded, el.clientWidth, scale) : 0);
      };
      measure();
      observer?.disconnect();
      observer = new ResizeObserver((entries) => {
        if (layout.current.fullWidth) return;
        // The frame's own resize only updates the offer.
        if (entries.some(({ target }) => target !== el)) measure();
        offer();
      });
      observer.observe(root);
      if (body) observer.observe(body);
      if (layout.current.scale > 1) observer.observe(el);
      offer();
      page.addEventListener("click", onClick, true);
      page.addEventListener("auxclick", onClick, true);
      page.addEventListener("submit", onSubmit, true);
    };
    const preparePrint = () => {
      el.style.removeProperty("--message-print-height");
      const screen = page?.head.querySelector<HTMLStyleElement>("style[data-reader-screen]");
      if (!page || !screen || !el.clientWidth) return;
      // WebKit switches media after beforeprint. Measure at the normal reader
      // width with only our screen typography disabled, as at Default on load.
      // In particular, do not keep a shorter Serif or Smaller screen height.
      const { height, minWidth } = el.style;
      screen.disabled = true;
      el.style.height = "0px";
      el.style.minWidth = "";
      const printHeight = page.documentElement.scrollHeight;
      el.style.height = height;
      el.style.minWidth = minWidth;
      screen.disabled = false;
      if (printHeight) el.style.setProperty("--message-print-height", `${printHeight}px`);
    };
    el.addEventListener("load", onLoad);
    window.addEventListener("beforeprint", preparePrint);
    // The message may have loaded before this effect ran; it would stay 0px
    // tall waiting for a load event that has already fired.
    const loaded = el.contentDocument;
    if (loaded?.URL === "about:srcdoc" && loaded.readyState === "complete") onLoad();
    return () => {
      el.removeEventListener("load", onLoad);
      window.removeEventListener("beforeprint", preparePrint);
      observer?.disconnect();
      page?.removeEventListener("click", onClick, true);
      page?.removeEventListener("auxclick", onClick, true);
      page?.removeEventListener("submit", onSubmit, true);
    };
  }, [frameVersion]);

  return (
    <>
      {scale > 1 && (offerWidth > 0 || fullWidth > 0) && (
        <button
          type="button"
          data-full-width-stop=""
          aria-pressed={fullWidth > 0}
          className="mx-5 mt-2 rounded border border-separator bg-window px-2 py-0.5 text-reader-meta text-secondary hover:text-primary focus-visible:outline-2 focus-visible:outline-focus aria-pressed:bg-accent aria-pressed:text-accent-contrast print:hidden"
          onClick={() => {
            if (wide) leaveFullWidth();
            else setExpanded({ doc, width: offerWidth });
          }}
          onKeyDown={(event) => {
            // Space pages the reader at window level. Here it clicks the button.
            if (event.key === " " || event.key === "Enter") event.stopPropagation();
          }}
        >
          Full width
        </button>
      )}
      <div
        ref={scroll}
        {...(fullWidth
          ? { role: "region", "aria-label": "Scrollable message body", "data-full-width-stop": "", tabIndex: 0 }
          : {})}
        className={
          fullWidth
            ? "overflow-x-auto focus-visible:-outline-offset-2 focus-visible:outline-2 focus-visible:outline-focus print:overflow-visible"
            : undefined
        }
      >
        <iframe
          key={frameVersion}
          ref={frame}
          title="Message"
          data-quote-source={quoteSource}
          sandbox="allow-same-origin allow-popups"
          referrerPolicy="no-referrer"
          srcDoc={doc}
          className="block w-full border-0 print:[--message-frame-height:var(--message-print-height)] print:min-w-0!"
          style={{
            height: `var(--message-frame-height, ${wide?.height ?? height}px)`,
            minWidth: fullWidth || undefined,
          }}
        />
      </div>
    </>
  );
}
