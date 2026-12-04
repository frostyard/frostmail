// A title bar's window buttons, as the desktop lays them out: GNOME's
// default has Close alone, KDE's has all three, and the user may have
// chosen otherwise (GTK's decoration layout, through shell/chrome.ts). On
// Windows they are the kit's caption buttons.
import {
  IconButton,
  WindowControls,
  type WindowControlsProps,
  type WindowPlatform,
  windowPlatform,
} from "@frostyard/lodge-ui/react";
import { Copy, Minus, Square, X } from "lucide-react";

import { useChrome, windowButtons } from "./chrome";
import { isDesktop } from "./core";

/**
 * WINDOW_PLATFORM is whose title bar buttons a window of the desktop app
 * draws: Windows' caption buttons on Windows, and the desktop's layout on
 * Linux (docs/specs/ui.md, Toolbar; ADR-0038). A browser draws its own
 * window, so the web build is "linux" on every system: its Close buttons
 * close a window shown in the frame. It is read once, at load.
 */
export const WINDOW_PLATFORM: WindowPlatform = isDesktop() ? windowPlatform() : "linux";

/** CAPTION_CLOSE is Windows' caption close button: 46 wide, the row's height, flat, red under the pointer. */
const CAPTION_CLOSE =
  "flex w-[46px] shrink-0 items-center justify-center self-stretch rounded-none text-secondary hover:bg-[#c42b1c] hover:text-white disabled:opacity-40";

/** The margin that takes a caption button to the window's edge, over the row's own padding. */
const EDGE = { "2": "-mr-2", "3": "-mr-3" } as const;

export interface CloseButtonProps {
  onClose: () => void;
  disabled?: boolean;
  /** The classes of the window's own Close button, where Windows' is not drawn. */
  className: string;
  /** The icon's size where Windows' button is not drawn. Windows' is 16. */
  size?: number;
  /** The row's right padding, in the scale's steps: Windows' button goes to the window's edge over it. */
  edge: keyof typeof EDGE;
  /** Whose button is drawn; the window's own platform by default. */
  platform?: WindowPlatform;
}

/**
 * CloseButton is the Close of a window that has no other window button
 * (Settings, an event, Activity, the reminders). On Windows it is the
 * caption's close button, at the window's right edge and the row's full
 * height; elsewhere it is the window's own.
 */
export function CloseButton(props: CloseButtonProps) {
  const windows = (props.platform ?? WINDOW_PLATFORM) === "windows";
  return (
    <button
      type="button"
      aria-label="Close"
      title="Close"
      disabled={props.disabled}
      onClick={props.onClose}
      className={windows ? `${CAPTION_CLOSE} ${EDGE[props.edge]}` : props.className}
    >
      <X size={windows ? 16 : (props.size ?? 16)} aria-hidden="true" />
    </button>
  );
}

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
