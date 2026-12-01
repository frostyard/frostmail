// The bridge's part for notifications (docs/specs/lodge-app.md, The web
// build, Notifications): whether a person can see Mail, which decides
// whether a due calendar reminder is announced, and how a notification's
// click brings Mail forward in lodge's shell at the route it opens
// (cmd/frostmail-nsgo/notify_web.go calls both).

/** The part of the lodge client the notices use. */
export interface NoticeLodge {
  /** Whether this frame is the one shown (lodge's `visible`). */
  readonly visible: boolean;
  open(url: string): void;
}

/** noticeBridge gives the bridge `hidden` and `show` for lodge and the page's document. */
export function noticeBridge(lodge: NoticeLodge, doc: Pick<Document, "visibilityState">) {
  return {
    /** hidden reports whether the tab is hidden or another lodge app is in front. */
    hidden: (): boolean => doc.visibilityState !== "visible" || !lodge.visible,
    /** show opens Mail at route in the shell, which brings it forward: a canonical lodge URL. */
    show: (route: string): void => lodge.open(`/mail${route.startsWith("/") ? route : `/${route}`}`),
  };
}
