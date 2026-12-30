import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import axe from "axe-core";
import type { ReactNode } from "react";
import { afterEach, beforeEach, expect, it } from "vitest";

import { Session } from "../data/session";
import { useUI } from "../data/stores";
import { Client } from "../rpc/gen/api";
import { mockData } from "../rpc/mock/fixture";
import { MockTransport } from "../rpc/mock/mock";
import { ComposeWindow } from "./ComposeWindow";
import { MainWindow } from "./MainWindow";
import { SettingsWindow } from "./SettingsWindow";

async function seriousFindings() {
  const result = await axe.run(document.body, {
    // Audit the app's iframe element, not the sandboxed message document.
    iframes: false,
    resultTypes: ["violations"],
    rules: {
      // happy-dom has no rendered foreground/background colors.
      "color-contrast": { enabled: false },
      // This rule uses canvas to measure visible label text; happy-dom has no 2D context.
      "label-content-name-mismatch": { enabled: false },
      // The app's link colors and decoration require its rendered styles.
      "link-in-text-block": { enabled: false },
      // happy-dom has no layout from which to determine which regions actually scroll.
      "scrollable-region-focusable": { enabled: false },
    },
  });
  expect(result.incomplete.flatMap(({ id, error }) => (error ? [`${id}: ${error.message}`] : []))).toEqual([]);
  return result.violations.flatMap(({ id, nodes }) =>
    nodes
      .filter(({ impact }) => impact === "serious" || impact === "critical")
      .map(({ impact, target }) => `${impact}: ${id} at ${target.join(" > ")}`),
  );
}

function fixture() {
  return new MockTransport(mockData({ inbox: 5, now: new Date("2026-10-08T12:00:00Z") }));
}

function show(window: ReactNode, mock = fixture()) {
  render(
    <Session connect={() => Promise.resolve(mock)} fallback={<div>connecting</div>}>
      {window}
    </Session>,
  );
}

async function showMain(module?: "Calendar" | "People" | "Tasks") {
  show(<MainWindow />);
  await screen.findByRole("tree", { name: "Mailboxes" });
  if (module) {
    fireEvent.click(within(screen.getByRole("toolbar", { name: "Modules" })).getByRole("button", { name: module }));
  }
}

beforeEach(() => {
  localStorage.clear();
  useUI.setState(useUI.getInitialState());
});

afterEach(() => {
  document.title = "";
});

it("checks the main window with a message open", async () => {
  await showMain();
  const messages = await screen.findByRole("listbox", { name: "Messages" });
  fireEvent.click(await within(messages).findByRole("option", { name: /Re: Offsite plan/ }));
  const reader = screen.getByRole("region", { name: "Message" });
  await within(reader).findByRole("link", { name: "https://northwind.test/offsite" });
  expect(await seriousFindings()).toEqual([]);
});

it("checks the main window with an HTML message open", async () => {
  await showMain();
  const messages = await screen.findByRole("listbox", { name: "Messages" });
  fireEvent.click(await within(messages).findByRole("option", { name: /October product update/ }));
  const reader = screen.getByRole("region", { name: "Message" });
  await waitFor(() => expect(reader.querySelector("iframe")?.srcdoc).toContain("Read the blog"));
  expect(await seriousFindings()).toEqual([]);
});

it("checks a compose window with a draft open", async () => {
  const mock = fixture();
  const client = new Client(mock);
  const draft = await client.draft.create({ kind: "new" });
  await client.draft.update({
    id: draft.id,
    content: {
      ...draft.content,
      subject: "Lunch plans",
      to: [{ name: "Ann", address: "ann@example.test" }],
      html: "<p>How about lunch on Friday?</p>",
    },
  });
  show(<ComposeWindow draftId={draft.id} fresh={false} />, mock);
  await screen.findByText("How about lunch on Friday?");
  await waitFor(() => expect(screen.getByRole("button", { name: "Send" })).toHaveProperty("disabled", false));
  expect(await seriousFindings()).toEqual([]);
});

it("checks the settings window", async () => {
  show(<SettingsWindow />);
  await waitFor(() => expect(screen.getByLabelText("Email Address:")).toHaveProperty("value", "test1@mailtest.test"));
  // The account form can show before either its services or mailbox roles arrive.
  await screen.findByRole("heading", { name: "Contacts, Calendars and Tasks" });
  await waitFor(() => {
    expect(screen.getByLabelText("Erase deleted messages:")).toHaveProperty("disabled", false);
    expect(screen.getByLabelText("Erase junk messages:")).toHaveProperty("disabled", false);
  });
  expect(await seriousFindings()).toEqual([]);
  fireEvent.click(screen.getByRole("button", { name: "General" }));
  await waitFor(() => expect(screen.getByLabelText("Undo send delay:")).toHaveProperty("disabled", false));
  expect(await seriousFindings()).toEqual([]);
});

it("checks the calendar with an event open", async () => {
  useUI.setState({ calendarDate: "2026-10-08" });
  await showMain("Calendar");
  await screen.findByRole("checkbox", { name: "Work" });
  const day = await screen.findByRole("group", { name: "Thursday, October 8, 2026" });
  fireEvent.click(await within(day).findByRole("button", { name: /^Standup,/ }));
  await screen.findByRole("heading", { name: "Standup" });
  expect(await seriousFindings()).toEqual([]);
});

it("checks contacts with a person open", async () => {
  await showMain("People");
  await screen.findByRole("treeitem", { name: "Contacts" });
  const contacts = await screen.findByRole("listbox", { name: "Contacts" });
  fireEvent.click(await within(contacts).findByRole("option", { name: /Ann Smith/ }));
  await screen.findByRole("heading", { level: 2, name: "Ann Smith" });
  await screen.findByRole("region", { name: "Recent Mail" });
  expect(await seriousFindings()).toEqual([]);
});

it("checks tasks with a task open", async () => {
  await showMain("Tasks");
  fireEvent.click(await screen.findByRole("treeitem", { name: /^Errands/ }));
  const tasks = await screen.findByRole("listbox", { name: "Errands" });
  fireEvent.click(await within(tasks).findByRole("option", { name: /Buy oat milk/ }));
  await waitFor(() => expect(screen.getByRole("textbox", { name: "Title" })).toHaveProperty("value", "Buy oat milk"));
  expect(await seriousFindings()).toEqual([]);
});

it("detects serious and critical faults without flagging named controls", async () => {
  render(
    <>
      <button id="unnamed-button" type="button" />
      <button type="button">Named button</button>
      <div id="unnamed-dialog" role="dialog" />
    </>,
  );
  expect((await seriousFindings()).sort()).toEqual([
    "critical: button-name at #unnamed-button",
    "serious: aria-dialog-name at #unnamed-dialog",
  ]);
});
