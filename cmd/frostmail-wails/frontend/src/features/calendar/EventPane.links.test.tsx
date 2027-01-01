import { fireEvent, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";

import type { CalendarEvent } from "../../rpc/gen/api";
import { EventPane, type EventPaneProps } from "./EventPane";

const base: CalendarEvent = {
  id: 1,
  recurrenceId: "2026-10-08T13:00:00.000Z",
  calendarId: 1,
  accountId: 1,
  uid: "standup",
  summary: "Standup",
  location: "Room 4",
  description: "Line one\nLine two",
  allDay: false,
  start: "2026-10-08T13:00:00Z",
  end: "2026-10-08T13:15:00Z",
  startDate: "",
  endDate: "",
  timeZone: "Europe/Berlin",
  recurring: false,
  recurrence: "",
  status: "confirmed",
  transparent: false,
  organizer: undefined,
  attendees: [],
  answer: undefined,
  alarms: [],
  readOnly: false,
};

function pane(over: Partial<EventPaneProps> = {}) {
  const props: EventPaneProps = {
    event: base,
    calendar: { name: "Work", color: "#3366cc", account: "user@dav.test" },
    timeZone: "America/New_York",
    locale: "en-US",
    onPerson: vi.fn(),
    ...over,
  };
  render(<EventPane {...props} />);
  return props;
}

function opener() {
  return vi.spyOn(window, "open").mockReturnValue(null);
}

afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

describe("EventPane links", () => {
  it("links exact http and https addresses in the location and notes without shortening them", () => {
    const opened = opener();
    const fetched = vi.fn();
    vi.stubGlobal("fetch", fetched);
    const teams =
      "https://teams.microsoft.com/l/meetup-join/19%3Aabc%40thread.tacv2/0?context=%7B%22Tid%22%3A%22ten%22%7D";
    pane({
      event: {
        ...base,
        location: "Room 4, https://example.test/room?x=1&y=2",
        description: `Join ${teams} or http://example.test/plain\nNotes stay here.`,
      },
    });
    expect(opened).not.toHaveBeenCalled();
    expect(fetched).not.toHaveBeenCalled();
    const links = screen.getAllByRole("link");
    expect(links.map((a) => a.textContent)).toEqual([
      "https://example.test/room?x=1&y=2",
      teams,
      "http://example.test/plain",
    ]);
    expect(links.map((a) => a.getAttribute("href"))).toEqual([
      "https://example.test/room?x=1&y=2",
      teams,
      "http://example.test/plain",
    ]);
    const first = links[0];
    if (!first) throw new Error("no link");
    const ev = fireEvent.click(first);
    expect(ev).toBe(false);
    expect(opened).toHaveBeenCalledExactlyOnceWith(
      "https://example.test/room?x=1&y=2",
      "_blank",
      "noopener,noreferrer",
    );
    expect(fetched).not.toHaveBeenCalled();
  });

  it("links bare www addresses but leaves email, mailto and other schemes as text", () => {
    const opened = opener();
    pane({
      event: {
        ...base,
        location: "www.example.test ftp://www.example.test mailto:www.ann@example.test",
        description: "Email ann@www.example.test or visit www.example.test。次の文\nSee tel:+123456.",
      },
    });
    expect(screen.getAllByRole("link").map((link) => [link.textContent, link.getAttribute("href")])).toEqual([
      ["www.example.test", "https://www.example.test"],
      ["www.example.test", "https://www.example.test"],
    ]);
    expect(opened).not.toHaveBeenCalled();
  });

  it("leaves trailing periods, commas and closing brackets out of the address", () => {
    pane({
      event: {
        ...base,
        location: "https://example.test/location.",
        description:
          "See (https://example.test/path), https://zoom.us/j/123?pwd=abc, and https://zoom.us/j/456?pwd=def.\nDone",
      },
    });
    const links = screen.getAllByRole("link");
    expect(links.map((a) => a.textContent)).toEqual([
      "https://example.test/location",
      "https://example.test/path",
      "https://zoom.us/j/123?pwd=abc",
      "https://zoom.us/j/456?pwd=def",
    ]);
    expect(links.map((a) => a.getAttribute("href"))).toEqual(links.map((a) => a.textContent));
    expect(links[0]?.parentElement?.textContent).toBe("https://example.test/location.");
    expect(links[2]?.parentElement?.textContent).toContain("See (https://example.test/path), ");
  });

  it("keeps notes line breaks, spaces and selectable text around a link", () => {
    const text = "  Line one https://example.test/a  \n\nLine three https://example.test/b";
    pane({ event: { ...base, description: text } });
    const link = screen.getByText("https://example.test/a");
    const notes = link.parentElement;
    if (!notes) throw new Error("no notes");
    expect(notes.textContent).toBe(text);
    expect(notes.className).toContain("whitespace-pre-wrap");
    expect(notes.className).toContain("select-text");
    expect(notes.className).toContain("break-words");
    const range = document.createRange();
    range.selectNodeContents(notes);
    const selection = window.getSelection();
    selection?.removeAllRanges();
    selection?.addRange(range);
    expect(selection?.toString()).toBe(text);
  });

  it("wraps a very long address inside the pane", () => {
    const long = `https://example.test/${"a".repeat(240)}?token=${"b".repeat(80)}`;
    pane({ event: { ...base, location: long, description: long } });
    const links = screen.getAllByRole("link");
    expect(links.map((a) => a.textContent)).toEqual([long, long]);
    for (const link of links) expect(link.parentElement?.className).toContain("break-words");
  });

  it("opens a focused link with Enter", async () => {
    const opened = opener();
    const user = userEvent.setup();
    pane({
      event: { ...base, location: "https://example.test/location", description: "https://example.test/notes" },
    });
    const links = screen.getAllByRole("link");
    for (const [i, link] of links.entries()) {
      link.focus();
      expect(document.activeElement).toBe(link);
      await user.keyboard("{Enter}");
      expect(opened).toHaveBeenLastCalledWith(
        i === 0 ? "https://example.test/location" : "https://example.test/notes",
        "_blank",
        "noopener,noreferrer",
      );
    }
  });

  it("leaves closing brackets outside an address but keeps balanced ones inside it", () => {
    pane({
      event: {
        ...base,
        location: "Or [https://zoom.us/j/1?pwd=abc]",
        description: [
          "Join {https://example.test/brace} and [https://example.test/bracket].",
          "IPv6 https://[::1]/meeting?x=1] and balanced https://example.test/a[b]?c=[2] and https://example.test/a(b)]",
          "Parenthesised (https://example.test/paren) and balanced (https://example.test/a(b)).",
        ].join("\n"),
      },
    });
    const links = screen.getAllByRole("link");
    expect(links.map((a) => a.textContent)).toEqual([
      "https://zoom.us/j/1?pwd=abc",
      "https://example.test/brace",
      "https://example.test/bracket",
      "https://[::1]/meeting?x=1",
      "https://example.test/a[b]?c=[2]",
      "https://example.test/a(b)",
      "https://example.test/paren",
      "https://example.test/a(b)",
    ]);
    expect(links.map((a) => a.getAttribute("href"))).toEqual(links.map((a) => a.textContent));
    expect(links[0]?.parentElement?.textContent).toBe("Or [https://zoom.us/j/1?pwd=abc]");
    const notes = links[1]?.parentElement?.textContent ?? "";
    expect(notes).toContain("Join {https://example.test/brace} and [https://example.test/bracket].\n");
    expect(notes).toContain("Parenthesised (https://example.test/paren) and balanced (https://example.test/a(b)).");
    expect(links[3]?.parentElement?.textContent).toContain("IPv6 https://[::1]/meeting?x=1] and ");
  });

  it("does not start editing or close the details when a link is clicked", async () => {
    const opened = opener();
    const onEdit = vi.fn();
    const onDelete = vi.fn();
    const user = userEvent.setup();
    pane({
      event: { ...base, location: "https://example.test/location", description: "See https://example.test/notes" },
      onEdit,
      onDelete,
    });
    const link = screen.getByRole("link", { name: "https://example.test/notes" });
    await user.click(link);
    expect(opened).toHaveBeenCalledExactlyOnceWith("https://example.test/notes", "_blank", "noopener,noreferrer");
    expect(onEdit).not.toHaveBeenCalled();
    expect(onDelete).not.toHaveBeenCalled();
    expect(screen.getByRole("heading", { name: "Standup" })).toBeTruthy();
  });
});
