// The desktop app's text scale, from maild's settings (lib/textSize.ts): the
// number for what is sized by hand, and --text-scale on the page's root for
// what the stylesheet zooms (styles/app.css, .text-scale).
import { useEffect } from "react";

import { useMail } from "../data/stores";
import { textScale } from "../lib/textSize";
import { isDesktop } from "../shell/core";

/** useTextScale is how much larger than usual this window draws its mail text: 1 outside the desktop app. */
export function useTextScale(): number {
  const settings = useMail((s) => s.settings);
  const scale = isDesktop() ? textScale(settings) : 1;
  useEffect(() => {
    const root = document.documentElement;
    if (scale === 1) root.style.removeProperty("--text-scale");
    else root.style.setProperty("--text-scale", String(scale));
  }, [scale]);
  return scale;
}
