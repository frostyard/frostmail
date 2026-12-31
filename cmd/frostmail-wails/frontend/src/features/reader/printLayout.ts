// WebKit enters print media and lays out the top document before it visits
// its child frames. At beforeprint, even the top document still uses screen
// media. The print media event in the top document is also too early: the
// message frames have not switched media yet.
export function watchPrintLayout(pane: HTMLElement): () => void {
  const doc = pane.ownerDocument;
  const win = doc.defaultView;
  let probe: HTMLIFrameElement | undefined;
  let frames: HTMLIFrameElement[] = [];
  const clear = () => {
    probe?.remove();
    probe = undefined;
    for (const frame of frames) {
      frame.removeAttribute("data-print-sized");
      frame.style.removeProperty("--message-print-height");
    }
    frames = [];
  };
  const before = () => {
    clear();
    frames = [...pane.querySelectorAll<HTMLIFrameElement>("iframe[data-print-message-body]")];
    if (!frames.length) return;

    // Append a fresh app-owned, empty about:blank frame last. Its synchronous
    // print media change arrives after the existing message frames have laid
    // out at the actual paper width, with their own print styles applied.
    // No message HTML or URLs ever enter the probe. The message frames still
    // refuse scripts, including listeners attached to their own windows.
    probe = doc.createElement("iframe");
    probe.hidden = true;
    probe.title = "Print layout probe";
    doc.body.append(probe);
    const media = probe.contentWindow?.matchMedia("print");
    media?.addEventListener("change", (event) => {
      if (!event.matches) return;
      for (const frame of frames) {
        if (!frame.clientWidth) continue;
        const height = frame.contentDocument?.documentElement.scrollHeight;
        // Only grow the print viewport. Shrinking it can hide content that
        // is positioned or clipped relative to the message's viewport.
        if (height && height > frame.clientHeight) {
          frame.style.setProperty("--message-print-height", `${height}px`);
          frame.setAttribute("data-print-sized", "");
          frame.contentDocument?.documentElement.getBoundingClientRect();
        }
      }
      // Commit the new frame boxes before WebKit computes its page breaks.
      pane.getBoundingClientRect();
    });
  };
  win?.addEventListener("beforeprint", before);
  win?.addEventListener("afterprint", clear);
  return () => {
    win?.removeEventListener("beforeprint", before);
    win?.removeEventListener("afterprint", clear);
    clear();
  };
}
