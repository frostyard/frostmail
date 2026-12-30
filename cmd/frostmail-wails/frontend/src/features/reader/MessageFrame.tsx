// The sandboxed HTML body (ADR-0005; docs/specs/ui.md, Reader). The frame
// never gets allow-scripts. allow-same-origin lets this component size the
// frame; maild has already sanitized the HTML and the app CSP forbids the
// network. Links target _blank and allow-popups lets them ask for a new
// window, which the app shell opens in the system browser without creating
// one (ADR-0036): WebKit runs no event listener, not even the parent's,
// inside a frame sandboxed without scripts.
import { useEffect, useMemo, useRef, useState } from "react";
import { toPageParts } from "../../lib/partURL";
import { zoomStyle } from "../../lib/textSize";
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
export function frameDocument(html: string, scale = 1): string {
  // The page loads mail parts from its own origin (lib/partURL.ts).
  const body = toPageParts(html);
  // The text size's layer comes first in the page, before any the message has.
  return `<!doctype html><html><head><meta charset="utf-8"><meta name="color-scheme" content="light"><base target="_blank"><style>${zoomStyle(scale)}${PAGE_STYLE}</style></head><body>${body}</body></html>`;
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
export function MessageFrame({ html, onOpenLink, quoteSource, scale = 1 }: MessageFrameProps) {
  const frame = useRef<HTMLIFrameElement>(null);
  const scroll = useRef<HTMLDivElement>(null);
  const [height, setHeight] = useState(0);
  const [offerWidth, setOfferWidth] = useState(0);
  const [expanded, setExpanded] = useState<{ width: number; normalHeight: number }>();
  const fullWidth = expanded?.width ?? 0;
  const doc = useMemo(() => frameDocument(html, scale), [html, scale]);
  const openLink = useRef(onOpenLink);
  openLink.current = onOpenLink;
  const layout = useRef({ scale, fullWidth });
  layout.current = { scale, fullWidth };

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
      const loaded = el.contentDocument;
      if (!loaded || loaded === page) return;
      observer?.disconnect();
      page = loaded;
      const root = loaded.documentElement;
      setExpanded(undefined);
      const measure = () => {
        setHeight(root.scrollHeight);
        const current = layout.current;
        if (!current.fullWidth) {
          setOfferWidth(current.scale > 1 ? clippedWidth(loaded, el.clientWidth, current.scale) : 0);
        }
      };
      measure();
      observer = new ResizeObserver(measure);
      observer.observe(el);
      observer.observe(root);
      if (page.body) observer.observe(page.body);
      page.addEventListener("click", onClick, true);
      page.addEventListener("auxclick", onClick, true);
      page.addEventListener("submit", onSubmit, true);
    };
    el.addEventListener("load", onLoad);
    // The message may have loaded before this effect ran; it would stay 0px
    // tall waiting for a load event that has already fired.
    const loaded = el.contentDocument;
    if (loaded?.URL === "about:srcdoc" && loaded.readyState === "complete") onLoad();
    return () => {
      el.removeEventListener("load", onLoad);
      observer?.disconnect();
      page?.removeEventListener("click", onClick, true);
      page?.removeEventListener("auxclick", onClick, true);
      page?.removeEventListener("submit", onSubmit, true);
    };
  }, []);

  return (
    <>
      {scale > 1 && (offerWidth > 0 || fullWidth > 0) && (
        <button
          type="button"
          data-full-width-stop=""
          aria-pressed={fullWidth > 0}
          className="mx-5 mt-2 rounded border border-separator bg-window px-2 py-0.5 text-reader-meta text-secondary hover:text-primary focus-visible:outline-2 focus-visible:outline-focus aria-pressed:bg-accent aria-pressed:text-accent-contrast print:hidden"
          onClick={() => {
            if (expanded) {
              if (scroll.current) scroll.current.scrollLeft = 0;
              // scrollHeight cannot measure below the current viewport.
              setHeight(expanded.normalHeight);
              setExpanded(undefined);
            } else {
              setExpanded({ width: offerWidth, normalHeight: height });
            }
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
          ref={frame}
          title="Message"
          data-quote-source={quoteSource}
          sandbox="allow-same-origin allow-popups"
          referrerPolicy="no-referrer"
          srcDoc={doc}
          className="block w-full border-0 print:min-w-0!"
          style={{ height, minWidth: fullWidth || undefined }}
        />
      </div>
    </>
  );
}
