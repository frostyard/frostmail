// Announce mail when the daemon has no session bus, and keep the fixture preview usable.

import { useMail, useUI } from "../data/stores";
import type { Client } from "../rpc/gen/api";
import { invoke, isDesktop } from "../shell/core";
import { revealMessage } from "./openMessage";
import { openReminders } from "./reminders";

/** browserNotifications reports whether this page can ask for and show notifications. */
export function browserNotifications(): boolean {
  return !isDesktop() && typeof Notification !== "undefined";
}

/**
 * notify shows one notification, when the browser allows them, and runs
 * onClick when it is clicked. A browser with no Notification constructor
 * shows it through the preview’s service worker, when registered.
 */
export async function notify(title: string, body: string, tag: string, onClick: () => void): Promise<void> {
  if (!browserNotifications() || Notification.permission !== "granted") return;
  try {
    const n = new Notification(title, { body, tag });
    n.onclick = () => {
      window.focus();
      n.close();
      onClick();
    };
  } catch {
    const registration = await navigator.serviceWorker?.getRegistration();
    await registration?.showNotification(title, { body, tag });
  }
}

/**
 * pageHidden reports whether the preview page is hidden.
 */
export function pageHidden(): boolean {
  return document.visibilityState === "hidden";
}

function show(): void {
  const ui = useUI.getState();
  if (ui.module !== "people" || ui.peopleEditing === null) ui.setModule("mail");
}

function showReminders(): void {
  show();
  void openReminders();
}

/** watchAnnouncements shows new mail and, while the page is hidden, due reminders; it returns the cleanup. */
export function watchAnnouncements(client: Client): () => void {
  if (isDesktop()) {
    return client.transport.onEvent((event) => {
      if (event.event === "message.announced")
        void invoke("notify_mail", { accountId: event.data.accountId, notes: event.data.notes }).catch((err: unknown) =>
          console.warn("notify", err),
        );
    });
  }
  if (!browserNotifications()) return () => {};
  const reminded = new Set<string>();
  const openMessage = (id: number) => {
    void revealMessage(client, id)
      .then(show)
      .catch((err: unknown) => console.warn("open announced message", err));
  };
  const openInbox = (accountId: number) => {
    const inbox = useMail.getState().mailboxes.find((mb) => mb.accountId === accountId && mb.role === "inbox");
    useUI.getState().setSource(inbox ? { kind: "mailbox", mailboxId: inbox.id } : { kind: "allInboxes" });
    show();
  };
  const remind = () => {
    void client.calendar
      .reminders({})
      .then((rows) => {
        for (const r of rows) {
          if (reminded.has(r.id)) continue;
          reminded.add(r.id);
          void notify(
            r.summary || "(no title)",
            r.location ? `Reminder · ${r.location}` : "Reminder",
            `reminder:${r.id}`,
            showReminders,
          );
        }
      })
      .catch((err: unknown) => console.warn("reminders", err));
  };
  return client.transport.onEvent((event) => {
    if (event.event === "message.announced") {
      const { accountId, notes } = event.data;
      for (const n of notes) {
        const id = n.messageId;
        const tag = id === undefined ? `mail:${accountId}` : `mail:${accountId}:${id}`;
        void notify(n.title, n.body, tag, () => (id === undefined ? openInbox(accountId) : openMessage(id)));
      }
    } else if (event.event === "calendar.reminders" && event.data.count > 0 && pageHidden()) {
      remind();
    }
  });
}
