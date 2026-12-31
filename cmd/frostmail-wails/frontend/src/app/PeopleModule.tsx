// People panes share Mail's column widths and splitters.

import { defaultRangeExtractor, type Range, useVirtualizer, type VirtualItem } from "@tanstack/react-virtual";
import {
  forwardRef,
  type Ref,
  type RefObject,
  useCallback,
  useEffect,
  useImperativeHandle,
  useMemo,
  useRef,
  useState,
} from "react";
import { useClient } from "../data/session";
import { type Pane, useUI } from "../data/stores";
import { UpcomingList } from "../features/calendar/UpcomingList";
import { ContactEditor, type ContactEditorHandle, type ContactEditorProps } from "../features/people/ContactEditor";
import { PeopleSidebar } from "../features/people/PeopleSidebar";
import { PersonPane } from "../features/people/PersonPane";
import { IndexHeader, PersonRow, personRowId } from "../features/people/PersonRow";
import { PhotoWell } from "../features/people/PhotoWell";
import { ModuleBar } from "../features/sidebar/ModuleBar";
import { type ContactValues, shownFields } from "../lib/contactDraft";
import type { Command } from "../lib/keymap";
import { panePercent } from "../lib/panes";
import { type PeopleRow, peopleRows } from "../lib/peopleRows";
import { type PhotoChange, photoURL, scalePhoto } from "../lib/photo";
import type { Client, Contact, ContactPhoto, PersonSummary } from "../rpc/gen/api";
import { isDesktop } from "../shell/core";
import { ask } from "../shell/dialog";
import { Splitter } from "../ui/Splitter";
import { peoplePane, useNarrow } from "./narrow";
import { revealMessage } from "./openMessage";
import { rememberRestore } from "./pimUndo";
import { openLink } from "./ReaderContainer";
import { openOccurrence, useCalendarColors, useCalendarFrame } from "./useCalendar";
import { type PeopleData, writeToPerson } from "./usePeople";

/** PeopleHandle lets MainWindow cycle focus through the People panes. */
export interface PeopleHandle {
  focus: (pane: Pane) => void;
  /** requestClose asks before discarding an edited contact; true permits closing. */
  requestClose: () => Promise<boolean>;
}

interface PeopleEditorHandle {
  requestClose: () => Promise<boolean>;
}

/** peopleCommand moves the single selection through the people list. */
export function peopleCommand(command: Command, people: PersonSummary[]): boolean {
  const ui = useUI.getState();
  const current = people.findIndex((person) => person.id === ui.peopleSelected);
  let index: number;
  switch (command) {
    case "previous":
      index = current < 0 ? 0 : Math.max(0, current - 1);
      break;
    case "next":
      index = Math.min(people.length - 1, current + 1);
      break;
    case "first":
      index = 0;
      break;
    case "last":
      index = people.length - 1;
      break;
    default:
      return false;
  }
  const person = people[index];
  if (person) ui.selectPerson(person.id);
  return true;
}

// Keep the active letter and the selected person mounted even after they
// leave the visible range, so the listbox's aria-activedescendant can always
// name the selected row.
function peopleRange(rows: PeopleRow[], range: Range, selected: number): number[] {
  let header = range.startIndex;
  while (header > 0 && rows[header]?.kind !== "index") header--;
  return [...new Set([header, ...(selected >= 0 ? [selected] : []), ...defaultRangeExtractor(range)])].sort(
    (a, b) => a - b,
  );
}

function stickyHeaderTop(rows: PeopleRow[], index: number, start: number, offset: number): number {
  let next = start + 24;
  for (let i = index + 1; i < rows.length; i++) {
    if (rows[i]?.kind === "index") return Math.min(Math.max(start, offset), next - 24);
    next += 44;
  }
  return Math.max(start, offset);
}

const observePeopleRect: NonNullable<
  Parameters<typeof useVirtualizer<HTMLDivElement, HTMLDivElement>>[0]["observeElementRect"]
> = (instance, callback) => {
  const element = instance.scrollElement;
  const measure = () => callback({ width: element?.clientWidth ?? 0, height: element?.clientHeight || 800 });
  measure();
  if (!element) return;
  const observer = new ResizeObserver(measure);
  observer.observe(element);
  return () => observer.disconnect();
};

function usePeopleVirtualizer(rows: PeopleRow[], scroller: RefObject<HTMLDivElement | null>, selected: number | null) {
  const selectedIndex = rows.findIndex((row) => row.kind === "person" && row.person.id === selected);
  const virtualizer = useVirtualizer({
    count: rows.length,
    getScrollElement: () => scroller.current,
    estimateSize: (index) => (rows[index]?.kind === "index" ? 24 : 44),
    getItemKey: (index) => {
      const row = rows[index];
      return row?.kind === "person" ? `person:${row.person.id}` : `index:${row?.letter}`;
    },
    observeElementRect: observePeopleRect,
    rangeExtractor: (range) => peopleRange(rows, range, selectedIndex),
    overscan: 8,
  });
  useEffect(() => {
    const index = rows.findIndex((row) => row.kind === "person" && row.person.id === selected);
    if (index >= 0) virtualizer.scrollToIndex(index, { align: "auto" });
  }, [rows, selected, virtualizer]);
  return virtualizer;
}

interface VirtualRowProps {
  row: PeopleRow | undefined;
  item: VirtualItem;
  rows: PeopleRow[];
  offset: number;
  selected: number | null;
  focused: boolean;
  position?: number;
  count: number;
  onSelect: (id: number) => void;
}

function PeopleVirtualRow({ row, item, rows, offset, selected, focused, position, count, onSelect }: VirtualRowProps) {
  const header = row?.kind === "index";
  const top = header ? stickyHeaderTop(rows, item.index, item.start, offset) : item.start;
  return (
    <div style={{ position: "absolute", top, left: 0, right: 0, zIndex: header ? 1 : 0 }}>
      {row?.kind === "index" ? (
        <IndexHeader letter={row.letter} />
      ) : (
        row && (
          <PersonRow
            person={row.person}
            selected={selected === row.person.id}
            focused={focused}
            position={position}
            count={count}
            onSelect={onSelect}
          />
        )
      )}
    </div>
  );
}

function PeopleList({ people }: { people: PersonSummary[] }) {
  const ui = useUI();
  const scroller = useRef<HTMLDivElement>(null);
  const rows = useMemo(() => peopleRows(people), [people]);
  const positions = useMemo(() => new Map(people.map((person, index) => [person.id, index + 1])), [people]);
  const selected =
    ui.peopleSelected !== null && rows.some((row) => row.kind === "person" && row.person.id === ui.peopleSelected)
      ? ui.peopleSelected
      : null;
  const virtualizer = usePeopleVirtualizer(rows, scroller, ui.peopleSelected);
  const onSelect = (id: number) => {
    ui.selectPerson(id);
    ui.setPeopleFocus("list");
    scroller.current?.focus();
  };
  return (
    <div
      ref={scroller}
      role="listbox"
      aria-label="Contacts"
      aria-activedescendant={selected === null ? undefined : personRowId(selected)}
      tabIndex={0}
      onFocus={() => ui.setPeopleFocus("list")}
      className="h-full overflow-y-auto bg-window outline-none"
    >
      {people.length === 0 ? (
        <div className="flex h-full items-center justify-center text-empty text-secondary">
          {ui.peopleSearch ? "No Results" : "No Contacts"}
        </div>
      ) : (
        <div style={{ height: virtualizer.getTotalSize(), position: "relative" }}>
          {virtualizer.getVirtualItems().map((item) => {
            const row = rows[item.index];
            return (
              <PeopleVirtualRow
                key={item.key}
                row={row}
                item={item}
                rows={rows}
                offset={virtualizer.scrollOffset ?? 0}
                selected={ui.peopleSelected}
                focused={ui.peopleFocus === "list"}
                position={row?.kind === "person" ? positions.get(row.person.id) : undefined}
                count={people.length}
                onSelect={onSelect}
              />
            );
          })}
        </div>
      )}
    </div>
  );
}

// useOwnPhoto reads the contact's own photo once, as the editor opens: the
// one the editor shows until it closes, and the one a save replaces. It is
// undefined until it is there, and no other can be picked before.
function useOwnPhoto(
  client: Client,
  contact: Pick<Contact, "id" | "hasPhoto"> | null,
  onError: (error: string) => void,
) {
  const [photo, setPhoto] = useState<ContactPhoto | undefined>(contact?.hasPhoto ? undefined : {});
  const id = contact?.hasPhoto ? contact.id : undefined;
  const failed = useRef(onError);
  useEffect(() => {
    if (id === undefined) return;
    let live = true;
    void client.people
      .contactPhoto({ id })
      .then((own) => live && setPhoto((shown) => shown ?? own))
      .catch((err: unknown) => live && failed.current(err instanceof Error ? err.message : String(err)));
    return () => {
      live = false;
    };
  }, [client, id]);
  return photo;
}

// Only values the editor opened with or sent in a successful save are a
// baseline for later edits (ADR-0081). Only an opened card has a Delete action.
type SavedContact = ContactValues &
  Pick<Contact, "id" | "hasPhoto" | "unshown"> & {
    opened?: Pick<Contact, "collectionId" | "displayName">;
  };

function PeopleEditor({
  contact: current,
  books,
  editorRef,
}: Pick<ContactEditorProps, "books"> & {
  contact: Contact | null;
  editorRef: RefObject<PeopleEditorHandle | null>;
}) {
  const client = useClient();
  const [contact, setContact] = useState<SavedContact | null>(() => (current ? { ...current, opened: current } : null));
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string>();
  const ownPhoto = useOwnPhoto(client, contact, setError);
  const [photo, setPhoto] = useState<PhotoChange>();
  const [scaling, setScaling] = useState(false);
  const photoRequest = useRef(0);
  const editor = useRef<ContactEditorHandle>(null);
  const latest = useRef({ busy, scaling, photo });
  latest.current = { busy, scaling, photo };
  const updateBusy = (value: boolean) => {
    latest.current = { ...latest.current, busy: value };
    setBusy(value);
  };
  const updateScaling = (value: boolean) => {
    latest.current = { ...latest.current, scaling: value };
    setScaling(value);
  };
  const updatePhoto = (value: PhotoChange | undefined) => {
    latest.current = { ...latest.current, photo: value };
    setPhoto(value);
  };
  const closeAnswer = useRef<Promise<boolean> | null>(null);
  useEffect(
    () => () => {
      photoRequest.current++;
    },
    [],
  );
  const pick = async (file: File) => {
    if (busy || !ownPhoto) return;
    const request = ++photoRequest.current;
    updateScaling(true);
    setError(undefined);
    try {
      const scaled = await scalePhoto(file);
      if (request === photoRequest.current) updatePhoto(scaled);
    } catch (err: unknown) {
      if (request === photoRequest.current) setError(err instanceof Error ? err.message : String(err));
    } finally {
      if (request === photoRequest.current) updateScaling(false);
    }
  };
  const cancel = useCallback(() => useUI.getState().editContact(null), []);
  const requestClose = useCallback((): Promise<boolean> => {
    // A repeated native Close or Quit shares the question already open. In
    // particular, Wails broadcasts Quit once for every window taking part.
    if (closeAnswer.current) return closeAnswer.current;
    const answer = (async () => {
      // Do not discard a draft while its save or photo scaling is in flight.
      // The next Close tries again after that work has settled.
      if (latest.current.busy || latest.current.scaling) return false;
      if (!editor.current?.hasUnsaved() && latest.current.photo === undefined) return true;
      const text = "Discard the unsaved changes to this contact?";
      try {
        const discard = isDesktop()
          ? await ask(text, {
              title: "Discard Contact Changes?",
              kind: "warning",
              okLabel: "Discard",
              cancelLabel: "Keep editing",
            })
          : window.confirm(text);
        if (!discard) return false;
        cancel();
        return true;
      } catch (err: unknown) {
        setError(err instanceof Error ? err.message : String(err));
        return false;
      }
    })();
    closeAnswer.current = answer;
    void answer.then(
      () => {
        if (closeAnswer.current === answer) closeAnswer.current = null;
      },
      () => {
        if (closeAnswer.current === answer) closeAnswer.current = null;
      },
    );
    return answer;
  }, [cancel]);
  useImperativeHandle(editorRef, () => ({ requestClose }), [requestClose]);
  const save: ContactEditorProps["onSave"] = async (fields, bookId) => {
    if (busy || scaling) return;
    if (contact && Object.keys(fields).length === 0 && photo === undefined) {
      cancel();
      return;
    }
    updateBusy(true);
    setError(undefined);
    let saved = false;
    try {
      let id = contact?.id;
      if (contact) {
        if (Object.keys(fields).length > 0) {
          const result = await client.people.update({
            id: contact.id,
            fields,
            shown: shownFields(contact, fields),
            ...(contact.unshown === undefined ? {} : { unshown: contact.unshown }),
          });
          saved = true;
          rememberRestore({ module: "people", restoreId: result.restoreId });
          // The photo may still be refused. Another Done goes on from what
          // was sent: the contact in the answer is not shown, and may hold
          // another device's change.
          setContact({ ...contact, ...fields });
        }
      } else {
        const result = await client.people.create({
          fields,
          ...(bookId === undefined ? {} : { collectionId: bookId }),
        });
        rememberRestore({ module: "people", restoreId: result.restoreId });
        id = result.contactId;
        saved = true;
        // Keep the ID even if the photo fails. Compare the next submission
        // to what we created, not to an unseen change in the returned person.
        setContact({
          id,
          givenName: "",
          familyName: "",
          nickname: "",
          organization: "",
          title: "",
          emails: [],
          phones: [],
          addresses: [],
          urls: [],
          birthday: "",
          note: "",
          ...fields,
        });
        if (result.person) useUI.getState().selectPerson(result.person.id);
      }
      if (photo !== undefined && id !== undefined) {
        const { restoreId } = await client.people.setPhoto({
          id,
          ...(photo === null ? {} : { photo }),
          shown: ownPhoto ?? {},
        });
        rememberRestore({ module: "people", restoreId });
      }
      cancel();
    } catch (err: unknown) {
      const why = err instanceof Error ? err.message : String(err);
      setError(saved ? `The contact was saved, but not its photo: ${why}` : why);
    } finally {
      updateBusy(false);
    }
  };
  const deleteContact = async () => {
    if (!contact?.opened || busy || scaling) return;
    updateBusy(true);
    setError(undefined);
    try {
      const { collectionId, displayName } = contact.opened;
      const book = books?.find((item) => item.id === collectionId)?.label ?? String(collectionId);
      const text = `Delete "${displayName}" from ${book}? It is removed from every device that syncs this address book.`;
      const confirmed = isDesktop()
        ? await ask(text, { title: "Delete Contact?", kind: "warning", okLabel: "Delete" })
        : window.confirm(text);
      if (confirmed) {
        const { restoreId } = await client.people.delete({ id: contact.id });
        rememberRestore({ module: "people", restoreId });
        cancel();
      }
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      updateBusy(false);
    }
  };
  const shownPhoto = photo === undefined ? ownPhoto?.photo : photo;
  return (
    <ContactEditor
      ref={editor}
      contact={contact}
      books={books}
      busy={busy || scaling}
      error={error}
      onSave={save}
      onCancel={cancel}
      onDelete={contact?.opened ? deleteContact : undefined}
      photo={
        <PhotoWell
          name={contact?.opened?.displayName ?? ""}
          email={contact?.emails[0]?.value ?? ""}
          photo={shownPhoto ? photoURL(shownPhoto) : undefined}
          disabled={!ownPhoto}
          onPick={pick}
          onRemove={() => {
            if (busy) return;
            photoRequest.current++;
            updateScaling(false);
            // A new card did not have a photo: drop the pending pick,
            // not the photo of an existing card.
            updatePhoto(contact?.opened ? null : undefined);
          }}
        />
      }
    />
  );
}

function PeopleDetail({ data, editorRef }: { data: PeopleData; editorRef: RefObject<PeopleEditorHandle | null> }) {
  const editing = useUI((state) => state.peopleEditing);
  const editContact = useUI((state) => state.editContact);
  const contact = data.person?.contacts.find((item) => item.id === editing);
  const frame = useCalendarFrame();
  const colors = useCalendarColors();
  const client = useClient();
  const openMessage = (id: number) => {
    void revealMessage(client, id)
      .then(() => useUI.getState().setModule("mail"))
      .catch((err: unknown) => console.warn("open message", err));
  };
  const openURL = openLink;
  return (
    <PersonPane
      editing={editing}
      onEdit={editContact}
      editor={
        editing !== null && (editing === "new" || contact) ? (
          <PeopleEditor editorRef={editorRef} key={editing} contact={contact ?? null} books={data.writableBooks} />
        ) : undefined
      }
      person={data.person}
      books={data.books}
      recent={data.recent}
      photo={data.photo}
      now={frame.now}
      upcoming={
        <UpcomingList
          occurrences={data.upcoming}
          colors={colors}
          timeZone={frame.timeZone}
          locale={frame.locale}
          now={frame.now}
          onOpen={(occurrence) => openOccurrence(occurrence, frame.timeZone)}
        />
      }
      onCompose={(email) => writeToPerson(client, email)}
      onOpenMessage={openMessage}
      onOpenURL={openURL}
    />
  );
}

function PeopleSidebarPane({ data, elementRef }: { data: PeopleData; elementRef: Ref<HTMLFieldSetElement> }) {
  const ui = useUI();
  const narrow = useNarrow();
  return (
    <fieldset
      ref={elementRef}
      aria-label="People sidebar"
      inert={ui.peopleEditing !== null}
      onFocus={() => ui.setPeopleFocus("sidebar")}
      className="m-0 flex h-full min-w-0 shrink-0 flex-col border-0 bg-sidebar p-0"
      // A narrow window's address books take the whole width.
      style={narrow ? undefined : { width: ui.sidebarWidth }}
    >
      <div className="min-h-0 flex-1 overflow-y-auto">
        <PeopleSidebar
          sections={data.sections}
          selected={ui.peopleBook}
          focused={ui.peopleFocus === "sidebar"}
          onSelect={(book) => {
            ui.setPeopleBook(book);
            ui.setPeopleFocus("sidebar");
            // A narrow window shows the book's list, not a person picked before.
            if (narrow) ui.selectPerson(null);
          }}
        />
      </div>
      {!narrow && (
        <ModuleBar modules={["mail", "calendar", "people", "tasks"]} current={ui.module} onSelect={ui.setModule} />
      )}
    </fieldset>
  );
}

interface PeopleModuleProps {
  data: PeopleData;
  resizeSidebar: (delta: number) => void;
  resizeList: (delta: number) => void;
  endDrag: () => void;
}

/** PeopleModule shows address books, a virtualized list and the selected person. */
export const PeopleModule = forwardRef<PeopleHandle, PeopleModuleProps>(function PeopleModule(props, ref) {
  const ui = useUI();
  const narrow = useNarrow();
  const sidebar = useRef<HTMLFieldSetElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const reader = useRef<HTMLElement>(null);
  const editorRef = useRef<PeopleEditorHandle>(null);
  useImperativeHandle(
    ref,
    () => ({
      focus: (pane) => {
        if (pane === "sidebar") sidebar.current?.querySelector<HTMLElement>("[tabindex='0']")?.focus();
        else if (pane === "list") list.current?.querySelector<HTMLElement>("[role='listbox']")?.focus();
        else reader.current?.focus();
      },
      requestClose: () => editorRef.current?.requestClose() ?? Promise.resolve(true),
    }),
    [],
  );
  const pane = narrow ? peoplePane(ui.booksOpen, ui.peopleSelected, ui.peopleEditing) : undefined;
  return (
    <div className={narrow ? "relative flex min-h-0 flex-1 flex-col" : "flex min-h-0 flex-1"} data-narrow-pane={pane}>
      {narrow ? (
        // The address books or the person cover the list, which stays mounted
        // and inert under them (docs/specs/ui.md, Narrow windows).
        <>
          <div ref={list} inert={pane !== "people"} className="min-h-0 flex-1">
            <PeopleList people={props.data.people} />
          </div>
          {pane === "books" && (
            <div className="absolute inset-0 z-10">
              <PeopleSidebarPane elementRef={sidebar} data={props.data} />
            </div>
          )}
        </>
      ) : (
        <>
          {ui.sidebarVisible && (
            <>
              <PeopleSidebarPane elementRef={sidebar} data={props.data} />
              <Splitter
                orientation="vertical"
                label="Resize sidebar"
                value={panePercent(ui.sidebarWidth)}
                onStart={props.endDrag}
                onMove={props.resizeSidebar}
                onEnd={props.endDrag}
              />
            </>
          )}
          <div ref={list} inert={ui.peopleEditing !== null} className="h-full shrink-0" style={{ width: ui.listWidth }}>
            <PeopleList people={props.data.people} />
          </div>
          <Splitter
            orientation="vertical"
            label="Resize contacts list"
            value={panePercent(ui.listWidth)}
            onStart={props.endDrag}
            onMove={props.resizeList}
            onEnd={props.endDrag}
          />
        </>
      )}
      {/* Keep the editor and its shown values mounted across the width breakpoint. */}
      {(!narrow || pane === "person") && (
        <section
          ref={reader}
          aria-label="Contact details"
          tabIndex={-1}
          onFocus={() => ui.setPeopleFocus("reader")}
          className={narrow ? "absolute inset-0 z-10 bg-window outline-none" : "h-full min-w-0 flex-1 outline-none"}
        >
          <PeopleDetail data={props.data} editorRef={editorRef} />
        </section>
      )}
    </div>
  );
});
