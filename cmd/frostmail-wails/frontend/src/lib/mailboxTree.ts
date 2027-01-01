// The sidebar's sections and rows, built from accounts and mailboxes
// (docs/specs/ui.md, Sidebar). Favorites comes first, then one section per
// account: role mailboxes at depth 0 in role order, then folders by label,
// nested by the hierarchy delimiter. A folder whose parent mailbox is not in
// the list gets a synthesized, non-selectable parent row.
import type { Account, Mailbox, MailboxRole, SmartMailbox, ViewCount, Vip } from "../rpc/gen/api";

import { flagLabel } from "./flags";

/** SidebarIcon names a Lucide icon for a sidebar row. */
export type SidebarIcon =
  | "inbox"
  | "file"
  | "send"
  | "shield-alert"
  | "trash-2"
  | "archive"
  | "flag"
  | "folder-cog"
  | "folder"
  | "star"
  | "user";

/** SidebarItem is one row of a sidebar section. */
export interface SidebarItem {
  /** "all-inboxes", "role:<role>", "flagged", "favorite:<id>", "mailbox:<id>", or "path:<accountId>:<path>" for a parent not in the list. */
  key: string;
  label: string;
  icon: SidebarIcon;
  /** 0 for top-level rows; one more per ancestor. */
  depth: number;
  unread: number;
  /** False for parents that are not in the mailbox list. */
  selectable: boolean;
  /** The mailbox's ID; absent for built-in sources and synthesized parents. */
  mailboxId?: number;
  /** The flag color, only for Flagged's color rows. */
  flagColor?: number;
}

/** VipGroup is one person or standalone VIP address in list order. */
export interface VipGroup {
  key: string;
  label: string;
  addresses: string[];
}

/** vipGroups groups a person's addresses, retaining the first VIP's label. */
export function vipGroups(vips: Vip[]): VipGroup[] {
  const groups = new Map<string, VipGroup>();
  for (const vip of vips) {
    const identity = vip.personId === undefined ? `address:${vip.address}` : `person:${vip.personId}`;
    const group = groups.get(identity);
    if (group) group.addresses.push(vip.address);
    else groups.set(identity, { key: `vip:${vip.address}`, label: vip.name || vip.address, addresses: [vip.address] });
  }
  return [...groups.values()];
}

/** SidebarCounts holds message counts for Favorites' built-in sources. */
export interface SidebarCounts {
  vips: ViewCount;
  vip: Record<string, ViewCount>;
  flagged: ViewCount;
  colors: ViewCount[];
}

/** SidebarExtras supplies VIPs, custom flag names, favorites and their counts. */
export interface SidebarExtras {
  favorites?: Mailbox[];
  vips?: Vip[];
  flagNames?: readonly string[];
  counts?: SidebarCounts;
  smarts?: SmartMailbox[];
  smartCounts?: Record<number, ViewCount>;
}

function extraRows({ vips = [], flagNames, counts }: SidebarExtras): SidebarItem[] {
  const rows: SidebarItem[] = [];
  if (vips.length > 0) {
    rows.push({
      key: "vips",
      label: "VIPs",
      icon: "star",
      depth: 0,
      unread: counts?.vips.unread ?? 0,
      selectable: true,
    });
    for (const group of vipGroups(vips)) {
      rows.push({
        key: group.key,
        label: group.label,
        icon: "user",
        depth: 1,
        unread: counts?.vip[group.key]?.unread ?? 0,
        selectable: true,
      });
    }
  }
  rows.push({
    key: "flagged",
    label: "Flagged",
    icon: "flag",
    depth: 0,
    unread: counts?.flagged.total ?? 0,
    selectable: true,
  });
  for (let color = 1; color <= 7; color++) {
    const total = counts?.colors[color - 1]?.total ?? 0;
    if (total > 0)
      rows.push({
        key: `flag:${color}`,
        label: flagLabel(color, flagNames),
        icon: "flag",
        depth: 1,
        unread: total,
        selectable: true,
        flagColor: color,
      });
  }
  return rows;
}

/** SidebarSection is "Favorites" or one account. */
export interface SidebarSection {
  /** "favorites" or "account:<id>". */
  key: string;
  title: string;
  addLabel?: string;
  /** Absent for Favorites. */
  accountId?: number;
  /** Rows in display order, parents before their children. */
  items: SidebarItem[];
}

const ROLE_ORDER: MailboxRole[] = ["inbox", "drafts", "sent", "junk", "trash", "archive", "all", "flagged"];

const ROLE_LABEL: Record<MailboxRole, string> = {
  none: "",
  inbox: "Inbox",
  drafts: "Drafts",
  sent: "Sent",
  junk: "Junk",
  trash: "Trash",
  archive: "Archive",
  all: "All Mail",
  flagged: "Flagged",
};

/** mailboxLabel is the name the sidebar shows for a mailbox: its role's fixed
 *  label ("Inbox", "Sent", "Trash"), or its own name for an ordinary folder. */
export function mailboxLabel(mailbox: Mailbox): string {
  const label = ROLE_LABEL[mailbox.role];
  return label === "" ? mailbox.name : label;
}

const ROLE_ICON: Record<MailboxRole, SidebarIcon> = {
  none: "folder",
  inbox: "inbox",
  drafts: "file",
  sent: "send",
  junk: "shield-alert",
  trash: "trash-2",
  archive: "archive",
  all: "archive",
  flagged: "flag",
};

interface Node {
  item: SidebarItem;
  children: Node[];
}

function lastComponent(path: string, delimiter: string): string {
  if (!delimiter) return path;
  return path.split(delimiter).pop() ?? path;
}

function parentPath(path: string, delimiter: string): string | null {
  if (!delimiter) return null;
  const idx = path.lastIndexOf(delimiter);
  return idx < 0 ? null : path.slice(0, idx);
}

function byLabel(a: Node, b: Node): number {
  return a.item.label.localeCompare(b.item.label, undefined, { sensitivity: "base" });
}

function flatten(nodes: Node[], depth: number, out: SidebarItem[]): void {
  for (const node of nodes) {
    node.item.depth = depth;
    out.push(node.item);
    node.children.sort(byLabel);
    flatten(node.children, depth + 1, out);
  }
}

function accountRows(account: Account, mailboxes: Mailbox[]): SidebarItem[] {
  const own = mailboxes.filter((m) => m.accountId === account.id);
  const byPath = new Map<string, Mailbox>();
  for (const m of own) byPath.set(m.path, m);

  const roleNodes = new Map<string, Node>();
  const roots: Node[] = [];
  for (const role of ROLE_ORDER) {
    for (const m of own.filter((x) => x.role === role)) {
      const node: Node = {
        item: {
          key: `mailbox:${m.id}`,
          label: mailboxLabel(m),
          icon: ROLE_ICON[role],
          depth: 0,
          unread: m.unread,
          selectable: true,
          mailboxId: m.id,
        },
        children: [],
      };
      roleNodes.set(m.path, node);
      roots.push(node);
    }
  }

  const nodes = new Map<string, Node>();
  const topFolders: Node[] = [];
  const folderNode = (path: string, delimiter: string): Node => {
    const existing = nodes.get(path);
    if (existing) return existing;
    const real = byPath.get(path);
    const node: Node = {
      item: {
        key: real ? `mailbox:${real.id}` : `path:${account.id}:${path}`,
        label: real ? real.name : lastComponent(path, delimiter),
        icon: "folder",
        depth: 0,
        unread: real?.unread ?? 0,
        selectable: real !== undefined,
        ...(real ? { mailboxId: real.id } : {}),
      },
      children: [],
    };
    nodes.set(path, node);
    const parent = parentPath(path, delimiter);
    if (parent === null) topFolders.push(node);
    else if (roleNodes.has(parent)) roleNodes.get(parent)?.children.push(node);
    else folderNode(parent, delimiter).children.push(node);
    return node;
  };
  for (const m of own) {
    if (m.role === "none") folderNode(m.path, m.delimiter);
  }

  topFolders.sort(byLabel);
  const out: SidebarItem[] = [];
  flatten(roots, 0, out);
  flatten(topFolders, 0, out);
  return out;
}

/** UNIFIED are the roles Favorites unifies across accounts, after All Inboxes, with their labels. */
const UNIFIED: [MailboxRole, string][] = [
  ["drafts", "All Drafts"],
  ["sent", "All Sent"],
  ["junk", "All Junk"],
  ["trash", "All Trash"],
  ["archive", "All Archives"],
];

/** unifiedRows are Favorites' rows for roles that two or more accounts have. */
function unifiedRows(mailboxes: Mailbox[]): SidebarItem[] {
  return UNIFIED.flatMap(([role, label]) => {
    const own = mailboxes.filter((m) => m.role === role);
    if (new Set(own.map((m) => m.accountId)).size < 2) return [];
    const unread = own.reduce((sum, m) => sum + m.unread, 0);
    return [{ key: `role:${role}`, label, icon: ROLE_ICON[role], depth: 0, unread, selectable: true }];
  });
}

/** buildSidebar builds the sidebar from accounts and their mailboxes. */
export function buildSidebar(accounts: Account[], mailboxes: Mailbox[], extras: SidebarExtras = {}): SidebarSection[] {
  const allInboxes = mailboxes.filter((m) => m.role === "inbox").reduce((sum, m) => sum + m.unread, 0);
  const favorites: SidebarSection = {
    key: "favorites",
    title: "Favorites",
    items: [
      { key: "all-inboxes", label: "All Inboxes", icon: "inbox", depth: 0, unread: allInboxes, selectable: true },
      ...unifiedRows(mailboxes),
      ...extraRows(extras),
      ...(extras.favorites ?? []).map((mailbox) => ({
        key: `favorite:${mailbox.id}`,
        label: mailbox.name,
        icon: ROLE_ICON[mailbox.role],
        depth: 0,
        unread: mailbox.unread,
        selectable: true,
        mailboxId: mailbox.id,
      })),
    ],
  };
  const sections: SidebarSection[] = accounts.map((a) => ({
    key: `account:${a.id}`,
    title: a.email,
    accountId: a.id,
    ...(a.readOnly ? {} : { addLabel: "New Mailbox" }),
    items: accountRows(a, mailboxes),
  }));
  const smart: SidebarSection[] =
    extras.smarts === undefined
      ? []
      : [
          {
            key: "smart",
            title: "Smart Mailboxes",
            addLabel: "New Smart Mailbox",
            items: extras.smarts.map((mailbox) => ({
              key: `smart:${mailbox.id}`,
              label: mailbox.name,
              icon: "folder-cog",
              depth: 0,
              unread: extras.smartCounts?.[mailbox.id]?.unread ?? 0,
              selectable: true,
            })),
          },
        ];
  return [favorites, ...smart, ...sections];
}

/** One destination in a flat mailbox menu and its display label. */
export interface MailboxMenuEntry {
  mailbox: Mailbox;
  label: string;
}

/**
 * mailboxMenuEntries puts one account's targets in sidebar order and names
 * them for a flat menu. Parents, including synthesized ones, stay in front;
 * a target without a sidebar row keeps its path. Equal names in one account
 * keep their paths in parentheses so the destinations remain distinguishable.
 */
export function mailboxMenuEntries(accounts: Account[], mailboxes: Mailbox[], targets: Mailbox[]): MailboxMenuEntry[] {
  if (targets.length === 0) return [];
  const rows = new Map<string, { label: string; section: number; index: number }>();
  buildSidebar(accounts, mailboxes).forEach((section, sectionIndex) => {
    if (section.accountId === undefined) return;
    const parents: SidebarItem[] = [];
    section.items.forEach((item, index) => {
      if (item.mailboxId !== undefined && item.selectable) {
        const lineage = [...parents.slice(0, item.depth), item];
        rows.set(`${section.accountId}\0${item.mailboxId}`, {
          label: lineage.map((row) => row.label).join(" / "),
          section: sectionIndex,
          index,
        });
      }
      parents[item.depth] = item;
      parents.length = item.depth + 1;
    });
  });
  const entries = targets.map((mailbox, original) => {
    const row = rows.get(`${mailbox.accountId}\0${mailbox.id}`);
    return { mailbox, original, row, label: row?.label ?? mailbox.path };
  });
  const counts = new Map<string, number>();
  for (const entry of entries) {
    const key = `${entry.mailbox.accountId}\0${entry.label}`;
    counts.set(key, (counts.get(key) ?? 0) + 1);
  }
  return entries
    .sort((a, b) => {
      if (a.row === undefined || b.row === undefined) {
        if (a.row !== b.row) return a.row === undefined ? 1 : -1;
        return a.original - b.original;
      }
      return a.row.section - b.row.section || a.row.index - b.row.index || a.original - b.original;
    })
    .map((entry) => ({
      mailbox: entry.mailbox,
      label:
        (counts.get(`${entry.mailbox.accountId}\0${entry.label}`) ?? 0) > 1
          ? `${entry.label} (${entry.mailbox.path})`
          : entry.label,
    }));
}
