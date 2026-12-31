// The settings window (docs/specs/settings-ui.md): the pane tabs and the
// containers that connect the General, Accounts, Signatures, Snippets, Rules and Sign-In
// panes to maild.

import { AtSign, KeyRound, ListFilter, PenLine, ScrollText, Settings2 } from "lucide-react";
import { type ReactNode, useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { useClient } from "../data/session";
import { useMail } from "../data/stores";
import { newRuleDraft, type RuleDraft, RuleSheet } from "../features/organize/RuleSheet";
import { type AccountFieldIssue, accountFieldIssue } from "../features/settings/AccountFieldError";
import {
  AccountForm,
  type AccountFormValue,
  type DiscoveryState,
  defaultServices,
} from "../features/settings/AccountForm";
import { AccountList } from "../features/settings/AccountList";
import { GeneralPane } from "../features/settings/GeneralPane";
import { type IdentityChange, IdentityEditor } from "../features/settings/IdentityEditor";
import { OAuthClientForm } from "../features/settings/OAuthClientForm";
import { RulesPane } from "../features/settings/RulesPane";
import { ServicesSection } from "../features/settings/ServicesSection";
import { SettingsSearch } from "../features/settings/SettingsSearch";
import { type SnippetChange, SnippetsPane } from "../features/settings/SnippetsPane";
import { locateSetting } from "../features/settings/settingsIndex";
import type {
  Account,
  AccountUpdateParams,
  Client,
  Identity,
  MailboxRole,
  OAuthClient,
  OAuthProvider,
  Rule,
  ServerConfig,
  ServiceKind,
  ServiceSettings,
  SettingsSetParams,
} from "../rpc/gen/api";
import { ErrorCode } from "../rpc/gen/api";
import { RPCError } from "../rpc/transport";
import { invoke, isDesktop } from "../shell/core";
import { ask } from "../shell/dialog";
import { listen } from "../shell/event";
import { CloseButton } from "../shell/WindowButtons";
import { getCurrentWindow } from "../shell/window";
import { browserNotifications } from "./announce";
import { connectionText } from "./connectionText";
import { openInBrowser } from "./settings";
import { paneFrom, type SettingsPane, useSettingsPane } from "./settingsPane";
import { useSnippets } from "./useSnippets";

const TABS: { pane: SettingsPane; label: string; icon: ReactNode }[] = [
  { pane: "general", label: "General", icon: <Settings2 size={18} /> },
  { pane: "accounts", label: "Accounts", icon: <AtSign size={18} /> },
  { pane: "signatures", label: "Signatures", icon: <PenLine size={18} /> },
  { pane: "snippets", label: "Snippets", icon: <ScrollText size={18} /> },
  { pane: "rules", label: "Rules", icon: <ListFilter size={18} /> },
  { pane: "signin", label: "Sign-In", icon: <KeyRound size={18} /> },
];

/** SettingsWindow is the settings window's content; offline, it is the window without a maild (M6). */
export function SettingsWindow({ offline = false }: { offline?: boolean }) {
  // The pane outlives the window's connection, so a reconnection keeps it.
  const pane = useSettingsPane((s) => s.pane);
  const setPane = useSettingsPane((s) => s.setPane);
  // The search's choice: once its pane has drawn, the window shows the
  // setting's row and puts the keyboard in its control.
  const content = useRef<HTMLDivElement>(null);
  const goTo = useRef<readonly string[] | null>(null);
  const [went, setWent] = useState(0);
  // biome-ignore lint/correctness/useExhaustiveDependencies: went is the trigger; pane says the choice's pane has drawn.
  useEffect(() => {
    const targets = goTo.current;
    if (targets === null) return;
    // A pane may draw its rows a little after it shows: one that loads what
    // it lists first. The row is looked for until it is there, for a second.
    let frame = 0;
    let tries = 60;
    const look = () => {
      const found = content.current ? locateSetting(content.current, targets) : null;
      if (!found) {
        tries--;
        if (tries > 0) frame = requestAnimationFrame(look);
        else goTo.current = null;
        return;
      }
      goTo.current = null;
      found.show.scrollIntoView?.({ block: "center" });
      found.focus?.focus();
    };
    frame = requestAnimationFrame(look);
    return () => cancelAnimationFrame(frame);
  }, [went, pane]);
  // Opening the window puts the keyboard on the open pane's tab, a named
  // control; Tab and Shift+Tab wrap at the window's first and last controls
  // instead of leaving onto the web view's unnamed document, never from the
  // document body or while a modal sheet has the keys.
  const root = useRef<HTMLDivElement>(null);
  const tabs = useRef<Partial<Record<SettingsPane, HTMLButtonElement | null>>>({});
  const openedPane = useRef(pane);
  useLayoutEffect(() => {
    tabs.current[openedPane.current]?.focus();
  }, []);
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      // WebKitGTK reports Shift+Tab with key "Unidentified" and code "Tab".
      const tab = event.key === "Tab" || (event.key === "Unidentified" && event.code === "Tab");
      if (event.defaultPrevented || !tab || event.ctrlKey || event.altKey || event.metaKey) return;
      // A modal sheet owns the keys inside it; never wrap onto controls behind it.
      if (document.querySelector('[aria-modal="true"]') !== null) return;
      const box = root.current;
      if (!box) return;
      const controls = Array.from(
        box.querySelectorAll<HTMLElement>(
          "button, a[href], input:not([type='hidden']), select, textarea, [tabindex]:not([tabindex='-1'])",
        ),
      ).filter(
        (element) =>
          !element.hasAttribute("disabled") &&
          element.getAttribute("aria-hidden") !== "true" &&
          element.closest("[hidden], [inert]") === null &&
          element.tabIndex >= 0,
      );
      const first = controls[0];
      const last = controls[controls.length - 1];
      if (!first || !last) return;
      const active = document.activeElement;
      // Only wrap at the window's ends; let native Tab move from the body or
      // from a control in the middle of the window.
      if (!event.shiftKey && active === last) {
        event.preventDefault();
        first.focus();
      } else if (event.shiftKey && active === first) {
        event.preventDefault();
        last.focus();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);
  // What decides which settings the search finds: the ones the window shows.
  const accountCount = useMail((s) => s.accounts.length);
  const [tray, setTray] = useState(false);
  useEffect(() => {
    if (!isDesktop()) return;
    let live = true;
    invoke<{ on: boolean; hosted: boolean }>("tray_choice")
      .then((choice) => {
        if (live) setTray(choice.hosted || choice.on);
      })
      .catch(() => {});
    return () => {
      live = false;
    };
  }, []);
  useEffect(() => {
    document.title = "Settings";
  }, []);
  // An open settings window switches to the pane its opener names (M6).
  useEffect(() => {
    if (!isDesktop()) return;
    let stop: (() => void) | null = null;
    let stopped = false;
    void listen<string>("settings-pane", (event) => {
      const next = paneFrom(event.payload);
      if (next !== null) setPane(next);
    }).then((unlisten) => {
      if (stopped) unlisten();
      else stop = unlisten;
    });
    return () => {
      stopped = true;
      stop?.();
    };
  }, [setPane]);
  const close = () => {
    if (isDesktop()) void getCurrentWindow().close();
    else window.close();
  };
  return (
    <div ref={root} className="flex h-full flex-col bg-window text-primary">
      <div data-drag-region className="flex h-[52px] shrink-0 items-center border-b border-separator bg-toolbar px-2">
        <div data-drag-region className="flex-1" />
        {TABS.map((t) => (
          <button
            key={t.pane}
            ref={(element) => {
              tabs.current[t.pane] = element;
            }}
            type="button"
            aria-pressed={pane === t.pane}
            className={`flex h-11 w-[72px] flex-col items-center justify-center gap-0.5 rounded-md text-[11px] leading-[13px] ${
              pane === t.pane ? "bg-selection-inactive text-primary" : "text-secondary"
            }`}
            onClick={() => setPane(t.pane)}
          >
            {t.icon}
            {t.label}
          </button>
        ))}
        <div data-drag-region className="flex-1" />
        <SettingsSearch
          panes={offline ? [] : TABS.map((t) => t.pane)}
          facts={{ desktop: isDesktop(), tray, accounts: accountCount }}
          onChoose={(entry) => {
            setPane(entry.pane);
            goTo.current = entry.targets;
            setWent((n) => n + 1);
          }}
        />
        <CloseButton
          onClose={close}
          className="flex h-7 w-7 items-center justify-center rounded-md text-secondary hover:bg-selection-inactive"
        />
      </div>
      <div ref={content} className="min-h-0 flex-1">
        <PaneContent pane={pane} offline={offline} />
      </div>
    </div>
  );
}

/** PANES are the settings window's panes, each with its container. */
const PANES: Record<SettingsPane, () => ReactNode> = {
  general: () => <GeneralPaneContainer />,
  accounts: () => <AccountsPane />,
  signatures: () => <SignaturesPane />,
  snippets: () => <SnippetsPaneContainer />,
  rules: () => <RulesPaneContainer />,
  signin: () => <SignInPane />,
};

/** PaneContent shows the current pane or the connection error. */
function PaneContent({ pane, offline }: { pane: SettingsPane; offline: boolean }) {
  if (offline) return <OfflinePane />;
  const Content = PANES[pane];
  return <Content />;
}

/** OfflinePane is a pane without a maild: the main window's connecting text. */
function OfflinePane() {
  const connection = useMail((s) => s.connection);
  return (
    <div className="flex h-full items-center justify-center text-empty text-secondary">
      {connectionText(connection)}
    </div>
  );
}

function message(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}

// A browser shows notifications once the user allows them (announce.ts).
function useBrowserNotifications() {
  const [permission, setPermission] = useState(() => (browserNotifications() ? Notification.permission : null));
  if (permission === null) return undefined;
  return {
    permission,
    onAllow: () => {
      void Notification.requestPermission().then(setPermission);
    },
  };
}

function GeneralPaneContainer() {
  const client = useClient();
  const browser = useBrowserNotifications();
  const settings = useMail((s) => s.settings);
  const smarts = useMail((s) => s.smarts);
  const blocked = useMail((s) => s.blocked);
  const [error, setError] = useState<string>();
  // The close-to-tray choice is this computer's, kept by the shell, not maild's.
  const [tray, setTray] = useState<{ on: boolean; hosted: boolean } | null>(null);
  useEffect(() => {
    if (!isDesktop()) return;
    let live = true;
    invoke<{ on: boolean; hosted: boolean }>("tray_choice")
      .then((choice) => {
        if (live) setTray(choice);
      })
      .catch((err: unknown) => console.warn("tray choice", err));
    return () => {
      live = false;
    };
  }, []);
  const chooseTray = async (on: boolean) => {
    try {
      await invoke("set_tray_choice", { on });
      setTray((choice) => (choice ? { ...choice, on } : choice));
      setError(undefined);
    } catch (err) {
      setError(message(err));
    }
  };
  const change = async (params: SettingsSetParams) => {
    try {
      await client.settings.set(params);
      setError(undefined);
    } catch (err) {
      setError(message(err));
    }
  };
  const unblock = async (address: string) => {
    try {
      await client.block.remove({ addresses: [address] });
      setError(undefined);
    } catch (err) {
      setError(message(err));
    }
  };
  return (
    <GeneralPane
      settings={settings}
      smarts={smarts}
      blocked={blocked}
      error={error}
      onChange={(params) => void change(params)}
      onUnblock={(address) => void unblock(address)}
      browser={browser}
      tray={tray ? { ...tray, onChange: (on) => void chooseTray(on) } : undefined}
      textSize={isDesktop()}
    />
  );
}

type RuleSheetState = { id?: number; initial: RuleDraft };

function RuleSheetContainer({
  state,
  onClose,
  onSaved,
}: {
  state: RuleSheetState;
  onClose: () => void;
  onSaved: () => void;
}) {
  const client = useClient();
  const { accounts, mailboxes, settings } = useMail();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string>();
  const date = new Date();
  const today = `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, "0")}-${String(date.getDate()).padStart(2, "0")}`;
  const save = async ({ name, conditions, actions }: RuleDraft) => {
    if (busy) return;
    setBusy(true);
    setError(undefined);
    try {
      if (state.id === undefined) await client.rule.create({ name, conditions, actions });
      else await client.rule.update({ id: state.id, name, conditions, actions });
      onSaved();
      onClose();
    } catch (err) {
      setError(message(err));
    } finally {
      setBusy(false);
    }
  };
  return (
    <RuleSheet
      title={state.id === undefined ? "New Rule" : "Edit Rule"}
      initial={state.initial}
      accounts={accounts}
      mailboxes={mailboxes}
      flagNames={settings?.flagNames}
      today={today}
      busy={busy}
      error={error}
      onSave={(draft) => void save(draft)}
      onCancel={onClose}
    />
  );
}

function RulesPaneContainer() {
  const client = useClient();
  const rules = useMail((s) => s.rules);
  const [error, setError] = useState<string>();
  const [sheet, setSheet] = useState<RuleSheetState | null>(null);
  const change = async (request: () => Promise<unknown>) => {
    try {
      const result = await request();
      if (result !== false) setError(undefined);
    } catch (err) {
      setError(message(err));
    }
  };
  const duplicate = (rule: Rule) =>
    change(async () => {
      const copy = await client.rule.create({
        name: `${rule.name} Copy`,
        conditions: rule.conditions,
        actions: rule.actions,
        enabled: rule.enabled,
      });
      await client.rule.move({ id: copy.id, position: rule.position + 1 });
    });
  const remove = (rule: Rule) =>
    change(async () => {
      const text = `Remove the rule "${rule.name}"?`;
      const confirmed = isDesktop()
        ? await ask(text, { title: "Remove Rule?", kind: "warning", okLabel: "Remove" })
        : window.confirm(text);
      if (!confirmed) return false;
      await client.rule.delete({ id: rule.id });
    });
  return (
    <>
      <RulesPane
        rules={rules}
        error={error}
        onToggle={(rule, enabled) => void change(() => client.rule.update({ id: rule.id, enabled }))}
        onAdd={() => setSheet({ initial: newRuleDraft(rules.length + 1) })}
        onEdit={(rule) =>
          setSheet({ id: rule.id, initial: { name: rule.name, conditions: rule.conditions, actions: rule.actions } })
        }
        onDuplicate={(rule) => void duplicate(rule)}
        onRemove={(rule) => void remove(rule)}
        onMove={(rule, position) => void change(() => client.rule.move({ id: rule.id, position }))}
      />
      {sheet && (
        <RuleSheetContainer
          state={sheet}
          onSaved={() => setError(undefined)}
          onClose={() => setSheet((current) => (current === sheet ? null : current))}
        />
      )}
    </>
  );
}

/** useRequest runs one request at a time and keeps its error. */
function useRequest() {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const run = useCallback(async (f: () => Promise<void>, explain?: (err: unknown) => string | null) => {
    setBusy(true);
    setError(null);
    try {
      await f();
    } catch (err) {
      setError(explain?.(err) ?? message(err));
    } finally {
      setBusy(false);
    }
  }, []);
  return { busy, error, setError, run };
}

const SERVER: Record<"imap" | "smtp", ServerConfig> = {
  imap: { host: "", port: 993, tls: "tls", username: "" },
  smtp: { host: "", port: 465, tls: "tls", username: "" },
};

/** emptyAccount is a new account's form: writable, since M5 (parity P-952). */
function emptyAccount(): AccountFormValue {
  return {
    kind: "imap",
    email: "",
    displayName: "",
    auth: "password",
    imap: { ...SERVER.imap },
    smtp: { ...SERVER.smtp },
    readOnly: false,
    notify: true,
    syncDays: 0,
    eraseTrashDays: 0,
    eraseJunkDays: 0,
    password: "",
    services: [],
  };
}

/** eraseDays is a stored erase setting as the form offers it: anything but 1, 7 or 30 is Never (ADR-0051). */
function eraseDays(days: number | undefined): 0 | 1 | 7 | 30 {
  return days === 1 || days === 7 || days === 30 ? days : 0;
}

function accountValue(a: Account): AccountFormValue {
  return {
    kind: a.kind,
    email: a.email,
    displayName: a.displayName,
    auth: a.auth,
    imap: { ...a.imap },
    smtp: { ...a.smtp },
    readOnly: a.readOnly,
    notify: a.notify,
    syncDays: a.syncDays,
    eraseTrashDays: eraseDays(a.eraseTrashDays),
    eraseJunkDays: eraseDays(a.eraseJunkDays),
    password: "",
  };
}

function noClient(err: unknown): string | null {
  return err instanceof RPCError && err.code === ErrorCode.unavailable
    ? "Set up your Google client under Sign-In first."
    : null;
}

/** SIGN_IN_WAIT_MS is how long maild waits for a sign-in's return (internal/oauth's FlowTimeout). */
const SIGN_IN_WAIT_MS = 5 * 60 * 1000;

async function signIn(client: Client, id: number): Promise<void> {
  const r = await client.account.authorize({ id });
  await openInBrowser(r.url);
}

async function enableServices(client: Client, id: number, services: ServiceKind[]): Promise<string | null> {
  const names: Record<ServiceKind, string> = { contacts: "Contacts", calendar: "Calendars", tasks: "Tasks" };
  let error: string | null = null;
  for (const service of services) {
    try {
      await client.account.setService({ id, service, enabled: true });
    } catch (err) {
      error ??= `Could not turn on ${names[service]}: ${message(err)}`;
    }
  }
  return error;
}

async function confirmRemove(client: Client, { id, email }: Account): Promise<boolean> {
  // The account takes its kept copies with it (app/KeptCopies.tsx). maild can
  // keep one while the question is open: then the answer was not about it,
  // and the question comes again. An older maild sends no hasFile.
  const copies = async () =>
    (await client.kept.list()).filter((copy) => copy.accountId === id && copy.hasFile !== false).map((copy) => copy.id);
  let kept = await copies();
  for (;;) {
    let text = `Remove ${email}? Its mail is deleted from this computer, not from the server.`;
    if (kept.length > 0) {
      text += ` Its kept copies of items that may not be saved (${kept.length}) are deleted too. To keep them, choose Save as File in the main window first.`;
    }
    const yes = isDesktop()
      ? await ask(text, { title: "Remove Account?", kind: "warning", okLabel: "Remove" })
      : window.confirm(text);
    if (!yes) return false;
    const named = kept;
    kept = await copies();
    if (kept.every((copy) => named.includes(copy))) return true;
  }
}

// Keyed by the selected ID so requests and field state cannot follow the
// user to another account, including one created before the list reloads.
function AccountServices(props: {
  id: number;
  provider: string;
  onSignIn: () => void;
  onError: (error: string) => void;
}) {
  const client = useClient();
  const { id, onError } = props;
  const [services, setServices] = useState<ServiceSettings[]>([]);
  const [busy, setBusy] = useState<ServiceKind | null>(null);
  const [errors, setErrors] = useState<Partial<Record<ServiceKind, string>>>({});
  const active = useRef(true);
  const revision = useRef(0);
  const load = useCallback(async () => {
    const request = ++revision.current;
    try {
      const result = await client.account.services({ id });
      if (active.current && request === revision.current) setServices(result);
    } catch (err) {
      if (active.current && request === revision.current) onError(message(err));
    }
  }, [client, id, onError]);
  useEffect(() => {
    active.current = true;
    void load();
    const off = client.transport.onEvent((event) => {
      if (event.event === "account.changed" && event.data.id === id) void load();
    });
    return () => {
      active.current = false;
      ++revision.current;
      off();
    };
  }, [client, id, load]);
  const toggle = async (service: ServiceKind, enabled: boolean, url?: string) => {
    setBusy(service);
    try {
      await client.account.setService({ id, service, enabled, ...(url === undefined ? {} : { url }) });
      if (!active.current) return;
      setErrors((current) => {
        const next = { ...current };
        delete next[service];
        return next;
      });
      await load();
    } catch (err) {
      if (active.current) setErrors((current) => ({ ...current, [service]: message(err) }));
    } finally {
      if (active.current) setBusy((current) => (current === service ? null : current));
    }
  };
  return (
    <ServicesSection
      services={services}
      busy={busy}
      errors={errors}
      now={new Date()}
      onToggle={(service, enabled, url) => void toggle(service, enabled, url)}
      onSignIn={props.onSignIn}
      provider={props.provider}
    />
  );
}

function AccountsPane() {
  const client = useClient();
  const accounts = useMail((s) => s.accounts);
  const [selected, setSelected] = useState<number | "new" | null>(null);
  const [value, setValue] = useState<AccountFormValue>(emptyAccount);
  const [discovery, setDiscovery] = useState<DiscoveryState>({ kind: "idle" });
  const [fieldIssue, setFieldIssue] = useState<AccountFieldIssue | null>(null);
  const [creating, setCreating] = useState(false);
  // The sign-in this window started, while it waits: its account, and
  // whether that account was signed in before. Only that sign-in can finish
  // from a pasted address (ADR-0043).
  const [waiting, setWaiting] = useState<{ id: number; wasSignedIn: boolean } | null>(null);
  const { busy, error, setError, run } = useRequest();
  const account = accounts.find((a) => a.id === selected);
  // The mailboxes the mailbox behaviors erase: the selected account's trash
  // and junk roles, read again when the account's mailboxes change (ADR-0051).
  const [eraseMailboxes, setEraseMailboxes] = useState<{ trash?: string; junk?: string }>({});
  const editing = typeof selected === "number" ? selected : null;
  useEffect(() => {
    if (editing === null) return;
    setEraseMailboxes({});
    let active = true;
    // Each read is numbered: a reply to an older mailbox.list can arrive after
    // a newer one, and must not overwrite the names it brings, nor clear them
    // with its own failure.
    let generation = 0;
    const load = async () => {
      const request = ++generation;
      const latest = () => active && request === generation;
      try {
        const list = await client.mailbox.list({ accountId: editing });
        if (!latest()) return;
        const nameOf = (role: MailboxRole) => list.find((mb) => mb.role === role)?.name;
        const trash = nameOf("trash");
        const junk = nameOf("junk");
        setEraseMailboxes({ ...(trash === undefined ? {} : { trash }), ...(junk === undefined ? {} : { junk }) });
      } catch {
        // Without the names the form offers no behavior, so nothing is erased.
        if (latest()) setEraseMailboxes({});
      }
    };
    void load();
    const off = client.transport.onEvent((event) => {
      if (event.event === "mailbox.changed") void load();
    });
    return () => {
      active = false;
      off();
    };
  }, [client, editing]);

  const select = useCallback(
    (next: number | "new") => {
      setSelected(next);
      setWaiting((current) => (current?.id === next ? current : null));
      setError(null);
      setFieldIssue(null);
      setDiscovery({ kind: "idle" });
      const a = accounts.find((x) => x.id === next);
      setValue(a ? accountValue(a) : emptyAccount());
    },
    [accounts, setError],
  );
  // A selected account that leaves the list was removed, and the form
  // moves to the first. One the list has not shown yet stays selected: a
  // new account's create returns before the list reloads on maild's event.
  const listed = useRef(new Set<number>());
  useEffect(() => {
    for (const a of accounts) listed.current.add(a.id);
    const removed =
      typeof selected === "number" && listed.current.has(selected) && !accounts.some((a) => a.id === selected);
    if (selected === null || removed) select(accounts[0]?.id ?? "new");
  }, [accounts, selected, select]);

  // A sign-in that finished elsewhere hides the field: an account that was
  // not signed in now says it is. Signing a signed-in account in again shows
  // no such change, so the field also goes when maild's sign-in expires.
  useEffect(() => {
    if (waiting && !waiting.wasSignedIn && accounts.some((a) => a.id === waiting.id && a.signedIn)) setWaiting(null);
  }, [accounts, waiting]);
  useEffect(() => {
    if (!waiting) return;
    const timer = setTimeout(() => setWaiting(null), SIGN_IN_WAIT_MS);
    return () => clearTimeout(timer);
  }, [waiting]);

  const startSignIn = useCallback(
    async (id: number) => {
      const wasSignedIn = accounts.find((a) => a.id === id)?.signedIn ?? false;
      setWaiting({ id, wasSignedIn });
      try {
        await signIn(client, id);
      } catch (err) {
        setWaiting(null);
        throw err;
      }
    },
    [accounts, client],
  );

  const discover = () =>
    run(async () => {
      setFieldIssue(null);
      setDiscovery({ kind: "finding" });
      try {
        const email = value.email.trim();
        const d = await client.account.discover({ email });
        const withUser = (s: ServerConfig | undefined, cur: ServerConfig) =>
          s ? { ...s, username: s.username === "" ? email : s.username } : cur;
        setValue((v) => ({
          ...v,
          kind: d.kind,
          services: defaultServices(d.kind),
          auth: d.auth[0] ?? "password",
          imap: withUser(d.imap, v.imap),
          smtp: withUser(d.smtp, v.smtp),
        }));
        setDiscovery({ kind: "found", source: d.source });
      } catch (err) {
        setDiscovery({ kind: "failed", message: message(err) });
      }
    });

  const save = (write: () => Promise<void>) =>
    run(async () => {
      setFieldIssue(null);
      try {
        await write();
      } catch (err) {
        const issue = accountFieldIssue(err);
        if (!issue) throw err;
        setFieldIssue(issue);
      }
    });

  const submit = () => {
    if (selected === "new") {
      void save(async () => {
        // maild probes the store before adding the account. If the store
        // opens a prompt, leave the request pending for the user's answer.
        setCreating(true);
        const a = await client.account
          .create({
            kind: value.kind,
            email: value.email.trim(),
            displayName: value.displayName,
            auth: value.auth,
            ...(value.imap.host.trim() === "" ? {} : { imap: value.imap }),
            ...(value.smtp.host.trim() === "" ? {} : { smtp: value.smtp }),
            readOnly: value.readOnly,
            notify: value.notify,
          })
          .finally(() => setCreating(false));
        setSelected(a.id);
        setValue(accountValue(a));
        if (value.auth === "password" && value.password !== "")
          await client.account.setPassword({ id: a.id, password: value.password });
        const serviceError = await enableServices(client, a.id, value.services ?? []);
        // Only the sign-in step can mean a missing OAuth client. A create or
        // password failure keeps maild's own message, such as the secret
        // store's.
        if (value.auth === "oauth2") {
          try {
            await startSignIn(a.id);
          } catch (err) {
            throw new Error(noClient(err) ?? message(err));
          }
        }
        if (serviceError) throw new Error(serviceError);
      });
    } else if (account) {
      void save(async () => {
        const update: AccountUpdateParams = {
          id: account.id,
          displayName: value.displayName,
          imap: value.imap,
          smtp: value.smtp,
          readOnly: value.readOnly,
          notify: value.notify,
          ...(value.syncDays === undefined ? {} : { syncDays: value.syncDays }),
        };
        // A behavior whose mailbox the account has not got, or whose name has
        // not loaded, shows Never in a select the user cannot use: leave its
        // setting out, so this Save keeps the stored value instead of
        // applying a choice the form only appeared to make.
        if (eraseMailboxes.trash !== undefined && value.eraseTrashDays !== undefined)
          update.eraseTrashDays = value.eraseTrashDays;
        if (eraseMailboxes.junk !== undefined && value.eraseJunkDays !== undefined)
          update.eraseJunkDays = value.eraseJunkDays;
        const a = await client.account.update(update);
        if (value.password !== "") await client.account.setPassword({ id: a.id, password: value.password });
        setValue(accountValue(a));
      });
    }
  };

  const remove = (id: number) => {
    const a = accounts.find((x) => x.id === id);
    if (!a) return;
    void run(async () => {
      if (await confirmRemove(client, a)) await client.account.delete({ id });
    });
  };

  const authorize = () => {
    if (typeof selected === "number") void run(() => startSignIn(selected), noClient);
  };

  // finishSignIn ends the waiting sign-in with the address of the page the
  // browser could not open. Its errors show like every other request's.
  const finishSignIn = (url: string) =>
    run(async () => {
      await client.account.finishSignIn({ url });
      setWaiting(null);
    });

  return (
    <div className="flex h-full narrow:flex-col">
      <AccountList
        accounts={accounts}
        selected={selected}
        onSelect={select}
        onAdd={() => select("new")}
        onRemove={remove}
      />
      {selected !== null && (
        <AccountForm
          mode={selected === "new" ? "add" : "edit"}
          value={value}
          onChange={(next) => {
            setFieldIssue(null);
            setValue(next);
          }}
          discovery={discovery}
          onDiscover={() => void discover()}
          signedIn={account?.signedIn ?? false}
          onSignIn={authorize}
          signInWaiting={typeof selected === "number" && waiting?.id === selected}
          onFinishSignIn={finishSignIn}
          eraseMailboxes={editing === null ? undefined : eraseMailboxes}
          services={
            typeof selected === "number" && (
              <AccountServices
                key={selected}
                id={selected}
                provider={account?.kind === "microsoft" ? "Microsoft" : "Google"}
                onSignIn={authorize}
                onError={setError}
              />
            )
          }
          busy={busy}
          creating={creating}
          error={error}
          fieldIssue={fieldIssue}
          onSubmit={submit}
          onCancel={() => select(accounts[0]?.id ?? "new")}
        />
      )}
    </div>
  );
}

function SnippetsPaneContainer() {
  const client = useClient();
  const snippets = useSnippets();
  const { busy, error, run } = useRequest();
  const create = (change: SnippetChange) =>
    void run(async () => {
      await client.snippet.create(change);
    });
  const save = (id: number, change: SnippetChange) =>
    void run(async () => {
      await client.snippet.update({ id, ...change });
    });
  const remove = (id: number) => {
    const snippet = snippets.find((item) => item.id === id);
    if (!snippet) return;
    void run(async () => {
      const text = `Remove the snippet “${snippet.name}”?`;
      const confirmed = isDesktop()
        ? await ask(text, { title: "Remove Snippet?", kind: "warning", okLabel: "Remove" })
        : window.confirm(text);
      if (!confirmed) return;
      await client.snippet.delete({ id });
    });
  };
  return (
    <SnippetsPane snippets={snippets} busy={busy} error={error} onCreate={create} onSave={save} onRemove={remove} />
  );
}

function SignaturesPane() {
  const client = useClient();
  const accounts = useMail((s) => s.accounts);
  const [identities, setIdentities] = useState<Identity[]>([]);
  const { busy, error, run } = useRequest();
  // The identities of the accounts shown, reloaded when accounts change.
  const load = useCallback(async () => {
    const list = await client.identity.list({});
    setIdentities(list.filter((i) => accounts.some((a) => a.id === i.accountId)));
  }, [client, accounts]);
  useEffect(() => {
    void load().catch(() => {});
  }, [load]);
  const save = (id: number, change: IdentityChange) =>
    void run(async () => {
      await client.identity.update({ id, ...change });
      await load();
    });
  const add = (accountId: number, email: string, name: string) =>
    void run(async () => {
      await client.identity.create({ accountId, email, ...(name === "" ? {} : { name }) });
      await load();
    });
  const remove = (id: number) => {
    const identity = identities.find((i) => i.id === id);
    const account = accounts.find((a) => a.id === identity?.accountId);
    if (!identity || !account) return;
    void run(async () => {
      const text = `Remove ${identity.email}? Drafts from it will be sent from ${account.email}.`;
      const confirmed = isDesktop()
        ? await ask(text, { title: "Remove Address?", kind: "warning", okLabel: "Remove" })
        : window.confirm(text);
      if (!confirmed) return;
      await client.identity.delete({ id });
      await load();
    });
  };
  return (
    <IdentityEditor
      accounts={accounts}
      identities={identities}
      busy={busy}
      error={error}
      onSave={save}
      onAdd={add}
      onRemove={remove}
    />
  );
}

function SignInPane() {
  return (
    <div className="h-full overflow-y-auto">
      <ProviderClient provider="google" />
      <ProviderClient provider="microsoft" />
    </div>
  );
}

/** ProviderClient loads and saves one provider's sign-in client. */
function ProviderClient({ provider }: { provider: OAuthProvider }) {
  const client = useClient();
  const [stored, setStored] = useState<OAuthClient | null>(null);
  const { busy, error, setError, run } = useRequest();
  useEffect(() => {
    client.oauth.getClient({ provider }).then(setStored, (err: unknown) => {
      if (!(err instanceof RPCError && err.code === ErrorCode.notFound)) setError(message(err));
    });
  }, [client, provider, setError]);
  const save = (clientId: string, clientSecret: string) =>
    void run(async () => {
      setStored(
        await client.oauth.setClient({
          provider,
          clientId,
          ...(clientSecret === "" ? {} : { clientSecret }),
        }),
      );
    });
  return <OAuthClientForm provider={provider} client={stored} busy={busy} error={error} onSave={save} />;
}
