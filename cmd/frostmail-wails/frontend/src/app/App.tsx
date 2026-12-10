// The app root: the connection to maild around the main window, a compose
// window's draft, an event editor, the reminders, or the settings window
// (docs/design/app.md).

import { useCallback, useEffect, useState } from "react";
import { type Connect, Session } from "../data/session";
import { useMail } from "../data/stores";
import { BUTTON } from "../features/settings/labels";
import { useFrameWindow } from "../lodge/frameWindow";
import { IN_LODGE } from "../lodge/lodge";
import { isDesktop } from "../shell/core";
import { getCurrentWindow } from "../shell/window";
import { ActivityWindow } from "./ActivityWindow";
import { isActivityWindow } from "./activity";
import { ComposeWindow } from "./ComposeWindow";
import { composeTarget } from "./compose";
import { EventWindow } from "./EventWindow";
import { MainWindow } from "./MainWindow";
import { editorTarget } from "./openEvent";
import { RemindersWindow } from "./RemindersWindow";
import { isRemindersWindow } from "./reminders";
import { SettingsWindow } from "./SettingsWindow";
import { isSettingsWindow, openSettings } from "./settings";

/**
 * Connecting fills the window while it has no maild. In the desktop app a
 * lost connection also offers the Server pane, so the mode is reachable while
 * lodge is down (docs/specs/settings-ui.md, Server pane).
 */
export function Connecting() {
  const connection = useMail((s) => s.connection);
  const lost = connection.state === "lost";
  const text = lost ? `Reconnecting to maild… (${connection.reason})` : "Connecting to maild…";
  return (
    <div data-drag-region className="flex h-full items-center justify-center bg-window text-empty text-secondary">
      <div data-drag-region className="flex flex-col items-center">
        <span>{text}</span>
        {lost && isDesktop() && (
          <button
            type="button"
            className={`${BUTTON} mt-3`}
            onClick={() => void openSettings("server").catch((err: unknown) => console.warn("settings", err))}
          >
            Server Settings…
          </button>
        )}
      </div>
    </div>
  );
}

/** useHash re-renders on hash changes (a browser may open #/compose/<id>, #/event/<id>, #/reminders or #/settings in the same tab). */
function useHash() {
  const [hash, setHash] = useState(window.location.hash);
  useEffect(() => {
    const update = () => setHash(window.location.hash);
    window.addEventListener("hashchange", update);
    return () => window.removeEventListener("hashchange", update);
  }, []);
  return hash;
}

/** LodgeFrame is the app in lodge's frame: the main window, covered by the
 * window a route names, which keeps the main window mounted underneath
 * (lodge/frameWindow.ts). */
function LodgeFrame() {
  const open = useFrameWindow((s) => s.open);
  const connection = useMail((s) => s.connection.state);
  if (open?.kind !== "compose" && connection !== "ready") return <Connecting />;
  return (
    <>
      <div className="h-full" hidden={open !== null}>
        <MainWindow />
      </div>
      {open?.kind === "compose" && (
        <ComposeWindow key={open.openedAs ?? open.draftId} draftId={open.draftId} fresh={open.fresh} />
      )}
      {open?.kind === "event" && <EventWindow key={JSON.stringify(open.target)} target={open.target} />}
      {open?.kind === "reminders" && <RemindersWindow />}
      {open?.kind === "settings" && <SettingsWindow />}
    </>
  );
}

/** LEFT_DRAFT and LEFT_EVENT fill a window that the app left its maild with. */
const LEFT_DRAFT = "This draft is on the maild you left.";
const LEFT_EVENT = "This event is on the maild you left.";

/** LeftMaild fills a compose or event window whose draft or event belongs to
 *  the maild the app left (docs/specs/settings-ui.md, Server pane). */
function LeftMaild(props: { text: string }) {
  return (
    <div data-drag-region className="flex h-full items-center justify-center bg-window text-empty text-secondary">
      <span>{props.text}</span>
    </div>
  );
}

/** App connects to maild with connect and shows the main window, a compose window's draft, an event editor, reminders, or settings. */
export function App(props: { connect: Connect }) {
  useHash();
  const target = composeTarget();
  const event = editorTarget();
  const settings = isSettingsWindow();
  // Tauri creates windows hidden; show this one now that it has rendered,
  // so it never flashes WebKit's blank white page (src-tauri main.rs).
  useEffect(() => {
    if (isDesktop()) void getCurrentWindow().show();
  }, []);
  // A compose window's draft and an event window's event belong to the maild
  // they opened on: on another maild their ids name other data, so the window
  // closes instead of loading them there.
  const desktopCompose = target !== null;
  const keepCompose = useCallback(
    () => desktopCompose || (IN_LODGE && useFrameWindow.getState().open?.kind === "compose"),
    [desktopCompose],
  );
  const ownMaild = !IN_LODGE && (target !== null || event !== null);
  const leave = useCallback((): false => {
    if (isDesktop()) {
      getCurrentWindow()
        .close()
        .catch((err: unknown) => console.warn("close the window", err));
    }
    return false;
  }, []);
  return (
    // The settings window keeps its toolbar and its Server pane without a
    // maild, so a change of mode is always reachable (M6).
    <Session
      connect={props.connect}
      keepOnDisconnect={keepCompose}
      fallback={settings && !IN_LODGE ? <SettingsWindow offline /> : <Connecting />}
      onOtherMaild={ownMaild ? leave : undefined}
      owner={ownMaild ? window.__frostmailMaild : undefined}
      left={<LeftMaild text={target !== null ? LEFT_DRAFT : LEFT_EVENT} />}
    >
      {IN_LODGE ? (
        <LodgeFrame />
      ) : target !== null ? (
        <ComposeWindow draftId={target.draftId} fresh={target.fresh} />
      ) : event !== null ? (
        <EventWindow target={event} />
      ) : isRemindersWindow() ? (
        <RemindersWindow />
      ) : isActivityWindow() ? (
        <ActivityWindow />
      ) : settings ? (
        <SettingsWindow />
      ) : (
        <MainWindow />
      )}
    </Session>
  );
}
