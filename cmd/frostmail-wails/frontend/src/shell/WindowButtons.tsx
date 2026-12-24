// A title bar's window buttons, as the desktop lays them out: GNOME's
// default has Close alone, KDE's has all three, and the user may have
// chosen otherwise (GTK's decoration layout, through shell/chrome.ts).

import { Copy, Minus, Square, X } from "lucide-react";
import { IconButton } from "../ui/IconButton";

import { useChrome, windowButtons } from "./chrome";

export interface CloseButtonProps {
  onClose: () => void;
  disabled?: boolean;
  /** The classes of the window's Close button. */
  className: string;
  /** The icon's size, 16 by default. */
  size?: number;
}

/** CloseButton is the Close of a window with no other window buttons. */
export function CloseButton(props: CloseButtonProps) {
  return (
    <button
      type="button"
      aria-label="Close"
      title="Close"
      disabled={props.disabled}
      onClick={props.onClose}
      className={props.className}
    >
      <X size={props.size ?? 16} aria-hidden="true" />
    </button>
  );
}

interface WindowButtonsProps {
  maximized: boolean;
  onWindow: (command: { kind: "minimize" } | { kind: "toggleMaximize" } | { kind: "close" }) => void;
  className?: string;
}

/** WindowButtons draws the window buttons the desktop's layout names, in its order. */
export function WindowButtons(props: WindowButtonsProps) {
  const left = useChrome((s) => s.left);
  const right = useChrome((s) => s.right);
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
