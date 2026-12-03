// A title bar's window buttons, as the desktop lays them out: GNOME's
// default has Close alone, KDE's has all three, and the user may have
// chosen otherwise (GTK's decoration layout, through shell/chrome.ts). On
// Windows they are the kit's caption buttons.
import { IconButton, WindowControls, type WindowControlsProps } from "@frostyard/lodge-ui/react";
import { Copy, Minus, Square, X } from "lucide-react";

import { useChrome, windowButtons } from "./chrome";

/** WindowButtons draws the window buttons the desktop's layout names, in its order. */
export function WindowButtons(props: WindowControlsProps) {
  const left = useChrome((s) => s.left);
  const right = useChrome((s) => s.right);
  if (props.platform === "windows") return <WindowControls {...props} />;
  const { maximized, onWindow, className } = props;
  const shown = windowButtons({ left, right });
  if (shown.length === 0) return null;
  return (
    // biome-ignore lint/a11y/useSemanticElements: a fieldset draws a border and a legend; this is a row of buttons.
    <div
      role="group"
      aria-label="Window controls"
      className={["flex shrink-0 items-center gap-1", className].filter(Boolean).join(" ")}
    >
      {shown.map((button) => {
        if (button === "minimize")
          return (
            <IconButton key={button} label="Minimize" icon={Minus} onClick={() => onWindow({ kind: "minimize" })} />
          );
        if (button === "maximize")
          return (
            <IconButton
              key={button}
              label={maximized ? "Restore" : "Maximize"}
              icon={maximized ? Copy : Square}
              onClick={() => onWindow({ kind: "toggleMaximize" })}
            />
          );
        return <IconButton key={button} label="Close" icon={X} onClick={() => onWindow({ kind: "close" })} />;
      })}
    </div>
  );
}
