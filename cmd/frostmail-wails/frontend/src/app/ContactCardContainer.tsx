// Opens the contact card for an address in the reader (docs/specs/pim-ui.md).
import { useEffect, useMemo, useRef, useState } from "react";
import { useClient } from "../data/session";
import { useMail, useUI } from "../data/stores";
import { UpcomingList } from "../features/calendar/UpcomingList";
import { type AddState, ContactPopover } from "../features/people/ContactPopover";
import { isVip, vipSet } from "../lib/vips";
import type { Address, ContactCard } from "../rpc/gen/api";
import { composeTo } from "./compose";
import { revealMessage } from "./openMessage";
import { openOccurrence, useCalendarColors, useCalendarFrame } from "./useCalendar";

/** ContactCardContainerProps say which card is open. */
export interface ContactCardContainerProps {
  address: Address;
  at: { x: number; y: number };
  keyboardOpener?: HTMLElement;
  focusRecentMail?: () => void;
  focusUpcoming?: () => void;
  onClose: () => void;
}

/** ContactCardContainer loads a contact card and carries out its actions. */
export function ContactCardContainer({
  address,
  at,
  keyboardOpener,
  focusRecentMail,
  focusUpcoming,
  onClose,
}: ContactCardContainerProps) {
  const frame = useCalendarFrame();
  const colors = useCalendarColors();
  const client = useClient();
  const [card, setCard] = useState<ContactCard | null>(null);
  const [photo, setPhoto] = useState<string | undefined>();
  const [add, setAdd] = useState<AddState>("idle");
  const vips = useMail((s) => s.vips);
  const vipAddresses = useMemo(() => vipSet(vips), [vips]);
  const vip = isVip(address.address, vipAddresses);
  const [vipBusy, setVipBusy] = useState(false);
  const changingVip = useRef(false);
  const blocked = useMail((s) => s.blocked.some((sender) => sender.address === address.address.toLowerCase()));
  const [blockBusy, setBlockBusy] = useState(false);
  const changingBlock = useRef(false);
  const name = card?.name.trim() || address.name.trim();

  useEffect(() => {
    let stopped = false;
    void client.people
      .card({ email: address.address })
      .then((result) => {
        if (!stopped) setCard(result);
      })
      .catch((err: unknown) => console.warn("people card", err));
    return () => {
      stopped = true;
    };
  }, [client, address.address]);

  const person = card?.person;
  useEffect(() => {
    let stopped = false;
    setPhoto(undefined);
    if (person?.hasPhoto) {
      void client.people
        .photo({ id: person.id })
        .then((result) => {
          if (!stopped) setPhoto(`data:${result.contentType};base64,${result.data}`);
        })
        .catch((err: unknown) => console.warn("people photo", err));
    }
    return () => {
      stopped = true;
    };
  }, [client, person]);

  const addContact = async () => {
    if (add === "adding" || add === "added") return;
    setAdd("adding");
    try {
      await client.people.add({ email: address.address, ...(name ? { name } : {}) });
      const fresh = await client.people.card({ email: address.address });
      setCard(fresh);
      setAdd("added");
    } catch (err: unknown) {
      setAdd({ error: err instanceof Error ? err.message : String(err) });
    }
  };

  const toggleVip = async () => {
    if (changingVip.current) return;
    changingVip.current = true;
    setVipBusy(true);
    try {
      const params = person ? { personId: person.id } : { addresses: [address.address] };
      if (vip) await client.vip.remove(params);
      else await client.vip.add(params);
    } catch (err: unknown) {
      console.warn("change VIP", err);
    } finally {
      changingVip.current = false;
      setVipBusy(false);
    }
  };

  const toggleBlock = async () => {
    if (changingBlock.current) return;
    changingBlock.current = true;
    setBlockBusy(true);
    try {
      const params = { addresses: [address.address] };
      if (blocked) await client.block.remove(params);
      else await client.block.add(params);
    } catch (err: unknown) {
      console.warn("change blocked sender", err);
    } finally {
      changingBlock.current = false;
      setBlockBusy(false);
    }
  };

  return (
    <ContactPopover
      address={address}
      card={card}
      photo={photo}
      at={at}
      keyboardOpener={keyboardOpener}
      focusRecentMail={focusRecentMail}
      now={frame.now}
      upcoming={
        card &&
        card.upcoming.length > 0 && (
          <UpcomingList
            occurrences={card?.upcoming ?? []}
            colors={colors}
            timeZone={frame.timeZone}
            locale={frame.locale}
            now={frame.now}
            onKeyboardOpen={focusUpcoming}
            onOpen={(occurrence) => {
              openOccurrence(occurrence, frame.timeZone);
              onClose();
            }}
          />
        )
      }
      add={add}
      vip={vip}
      vipBusy={vipBusy}
      onVip={() => void toggleVip()}
      blocked={blocked}
      blockBusy={blockBusy}
      onBlock={() => void toggleBlock()}
      onClose={onClose}
      onCompose={() => {
        void composeTo(client, address.address, name).catch((err: unknown) => console.warn("compose", err));
        onClose();
      }}
      onAdd={() => void addContact()}
      onOpenPerson={(id) => {
        const ui = useUI.getState();
        ui.setModule("people");
        // Return to an open draft rather than replacing the person it is on.
        if (ui.peopleEditing === null) {
          ui.setPeopleBook("all");
          ui.clearPeopleSearch();
          ui.selectPerson(id);
        }
        onClose();
      }}
      onOpenMessage={(id) => {
        void revealMessage(client, id).catch((err: unknown) => console.warn("open message", err));
        onClose();
      }}
    />
  );
}
