// The app root: the connection to maild around the main window, a compose
// window's draft, an event editor, the reminders, or the settings window
// (docs/design/desktop.md).

import { useEffect, useRef, useState } from "react";
import { type Connect, Session } from "../data/session";
import { useMail } from "../data/stores";
import { isDesktop } from "../shell/core";
import { getCurrentWindow } from "../shell/window";
import { ActivityWindow } from "./ActivityWindow";
import { isActivityWindow } from "./activity";
import { type ComposeHandoff, ComposeWindow } from "./ComposeWindow";
import { composeTarget } from "./compose";
import { connectionText } from "./connectionText";
import { EventWindow } from "./EventWindow";
import { MainWindow } from "./MainWindow";
import { editorTarget } from "./openEvent";
import { RemindersWindow } from "./RemindersWindow";
import { isRemindersWindow } from "./reminders";
import { ServerMode } from "./ServerMode";
import { SettingsWindow } from "./SettingsWindow";
import { isSettingsWindow } from "./settings";

/** Connecting fills the window while it has no maild. */
export function Connecting() {
  const connection = useMail((s) => s.connection);
  if (connection.state === "server-mode") return <ServerMode />;
  return (
    <div data-drag-region className="flex h-full items-center justify-center bg-window text-empty text-secondary">
      <span role="status" className="max-w-lg select-text p-4 text-center">
        {connectionText(connection)}
      </span>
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

/** App connects to maild with connect and shows the main window, a compose window's draft, an event editor, reminders, or settings. */
export function App(props: { connect: Connect }) {
  useHash();
  const target = composeTarget();
  // Session can remount its children after reconnecting. A fresh draft
  // edited before that reconnect is no longer eligible for auto-discard.
  const touched = useRef(false);
  const handoff = useRef<ComposeHandoff>({});
  const event = editorTarget();
  const settings = isSettingsWindow();
  // Wails starts this window hidden; show it once the page has rendered
  // instead of flashing WebKit's blank page.
  useEffect(() => {
    if (isDesktop()) void getCurrentWindow().show();
  }, []);
  return (
    <Session connect={props.connect} fallback={settings ? <SettingsWindow offline /> : <Connecting />}>
      {target !== null ? (
        <ComposeWindow draftId={target.draftId} fresh={target.fresh} touched={touched} handoff={handoff} />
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
